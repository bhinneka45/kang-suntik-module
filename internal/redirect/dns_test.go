//go:build linux

package redirect

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// mkQuery membuat pertanyaan A untuk nama (tanpa EDNS).
func mkQuery(id uint16, name string) []byte {
	q := []byte{byte(id >> 8), byte(id), 0x01, 0x00, 0, 1, 0, 0, 0, 0, 0, 0}
	start := 0
	for i := 0; i <= len(name); i++ {
		if i == len(name) || name[i] == '.' {
			q = append(q, byte(i-start))
			q = append(q, name[start:i]...)
			start = i + 1
		}
	}
	return append(q, 0, 0, 1, 0, 1)
}

// mkAnswer membuat jawaban A dengan nama berkompresi; rcode dan ttl bisa diatur.
func mkAnswer(q []byte, ttl uint32, rcode byte, withAnswer bool) []byte {
	r := append([]byte(nil), q...)
	r[2], r[3] = 0x81, 0x80|rcode
	if withAnswer {
		r[7] = 1
		r = append(r, 0xC0, 0x0C, 0, 1, 0, 1, byte(ttl>>24), byte(ttl>>16), byte(ttl>>8), byte(ttl), 0, 4, 1, 2, 3, 4)
	}
	return r
}

type fakeDNS struct {
	mu     sync.Mutex
	calls  map[string]int
	delay  time.Duration
	failOn map[string]bool
	reply  func(q []byte) []byte
}

func (f *fakeDNS) dial(addr string) (net.Conn, error) {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[addr]++
	fail := f.failOn[addr]
	f.mu.Unlock()
	if fail {
		return nil, errors.New("belum tersambung")
	}
	c, s := net.Pipe()
	go func() {
		defer s.Close()
		var l [2]byte
		if _, err := io.ReadFull(s, l[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(l[:]))
		if _, err := io.ReadFull(s, q); err != nil {
			return
		}
		time.Sleep(f.delay)
		a := f.reply(q)
		s.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(a))), a...))
	}()
	return c, nil
}

func (f *fakeDNS) count(addr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[addr]
}

func newTestClient(f *fakeDNS) (*dnsClient, *atomic.Int64) {
	d := newDNSClient("1.1.1.1:53", f.dial)
	var offset atomic.Int64
	base := time.Now()
	d.now = func() time.Time { return base.Add(time.Duration(offset.Load())) }
	return d, &offset
}

func TestCacheMenjawabTanpaBertanyaLagi(t *testing.T) {
	f := &fakeDNS{reply: func(q []byte) []byte { return mkAnswer(q, 60, 0, true) }}
	d, off := newTestClient(f)
	r1, src, err := d.Query(mkQuery(0x1111, "claude.ai"))
	if err != nil || src != "" {
		t.Fatal(err, src)
	}
	off.Store(int64(20 * time.Second))
	r2, src, err := d.Query(mkQuery(0x2222, "Claude.AI")) // huruf besar-kecil tidak dibedakan
	if err != nil || src != "cache" {
		t.Fatalf("seharusnya dari cache: %v %q", err, src)
	}
	if f.count("1.1.1.1:53") != 1 {
		t.Fatalf("server ditanya %d kali, seharusnya 1", f.count("1.1.1.1:53"))
	}
	if r2[0] != 0x22 || r2[1] != 0x22 {
		t.Fatalf("ID jawaban harus mengikuti pertanyaan: %x", r2[:2])
	}
	offs, _ := ttlOffsets(r2)
	if got := be32(r2[offs[0]:]); got != 40 {
		t.Fatalf("TTL harus berkurang jadi 40, dapat %d", got)
	}
	if be32(r1[offs[0]:]) != 60 {
		t.Fatal("jawaban asli tidak boleh berubah")
	}
}

func TestCacheKedaluwarsa(t *testing.T) {
	f := &fakeDNS{reply: func(q []byte) []byte { return mkAnswer(q, 30, 0, true) }}
	d, off := newTestClient(f)
	d.Query(mkQuery(1, "a.test"))
	off.Store(int64(31 * time.Second))
	if _, src, _ := d.Query(mkQuery(2, "a.test")); src != "" {
		t.Fatalf("sudah kedaluwarsa, harus bertanya lagi: %q", src)
	}
	if f.count("1.1.1.1:53") != 2 {
		t.Fatalf("server ditanya %d kali, seharusnya 2", f.count("1.1.1.1:53"))
	}
}

func TestTidakDisimpan(t *testing.T) {
	cases := map[string]func(q []byte) []byte{
		"NXDOMAIN":    func(q []byte) []byte { return mkAnswer(q, 60, 3, false) },
		"tanpa jawab": func(q []byte) []byte { return mkAnswer(q, 60, 0, false) },
		"TTL 0":       func(q []byte) []byte { return mkAnswer(q, 0, 0, true) },
		"terpotong": func(q []byte) []byte {
			r := mkAnswer(q, 60, 0, true)
			r[2] |= 0x02
			return r
		},
	}
	for name, fn := range cases {
		f := &fakeDNS{reply: fn}
		d, _ := newTestClient(f)
		d.Query(mkQuery(1, "x.test"))
		d.Query(mkQuery(2, "x.test"))
		if f.count("1.1.1.1:53") != 2 {
			t.Errorf("%s: tidak boleh disimpan, server ditanya %d kali", name, f.count("1.1.1.1:53"))
		}
	}
}

func TestPertanyaanKembarDigabung(t *testing.T) {
	f := &fakeDNS{delay: 150 * time.Millisecond, reply: func(q []byte) []byte { return mkAnswer(q, 60, 0, true) }}
	d, _ := newTestClient(f)
	var wg sync.WaitGroup
	srcs := make([]string, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, src, err := d.Query(mkQuery(uint16(100+i), "claude.ai"))
			if err != nil || binary.BigEndian.Uint16(r) != uint16(100+i) {
				t.Errorf("jawaban %d salah: %v", i, err)
			}
			srcs[i] = src
		}(i)
		time.Sleep(10 * time.Millisecond)
	}
	wg.Wait()
	if f.count("1.1.1.1:53") != 1 {
		t.Fatalf("lima pertanyaan kembar harus jadi 1 permintaan, dapat %d", f.count("1.1.1.1:53"))
	}
}

func TestServerCadanganDanIngatYangBerhasil(t *testing.T) {
	f := &fakeDNS{failOn: map[string]bool{"1.1.1.1:53": true}, reply: func(q []byte) []byte { return mkAnswer(q, 60, 0, true) }}
	d, _ := newTestClient(f)
	if _, _, err := d.Query(mkQuery(1, "a.test")); err != nil {
		t.Fatalf("cadangan harus menjawab: %v", err)
	}
	if f.count("8.8.8.8:53") != 1 {
		t.Fatal("server cadangan belum dipakai")
	}
	d.Query(mkQuery(2, "b.test")) // nama lain: harus langsung ke server yang berhasil
	if f.count("1.1.1.1:53") != 1 {
		t.Fatalf("server utama dicoba lagi padahal cadangan sudah berhasil: %d", f.count("1.1.1.1:53"))
	}
}

func TestSemuaServerGagal(t *testing.T) {
	f := &fakeDNS{failOn: map[string]bool{"1.1.1.1:53": true, "8.8.8.8:53": true}, reply: nil}
	d, _ := newTestClient(f)
	if _, _, err := d.Query(mkQuery(1, "a.test")); err == nil {
		t.Fatal("harus gagal bila semua server gagal")
	}
	if len(d.fly) != 0 {
		t.Fatal("daftar pertanyaan berjalan harus kosong lagi")
	}
}

func TestFallbackFor(t *testing.T) {
	if got := fallbackFor("1.1.1.1:53"); got != "8.8.8.8:53" {
		t.Fatal(got)
	}
	if got := fallbackFor("8.8.8.8:53"); got != "1.1.1.1:53" {
		t.Fatal(got)
	}
	if got := fallbackFor("9.9.9.9:53"); got != "1.1.1.1:53" {
		t.Fatal(got)
	}
}

func TestTTLOffsetsNamaBerkompresi(t *testing.T) {
	q := mkQuery(1, "a.test")
	r := mkAnswer(q, 77, 0, true)
	offs, ok := ttlOffsets(r)
	if !ok || len(offs) != 1 || be32(r[offs[0]:]) != 77 {
		t.Fatalf("%v %v", offs, ok)
	}
	if _, ok := ttlOffsets(r[:len(r)-3]); ok {
		t.Fatal("jawaban terpotong harus ditolak")
	}
	if _, ok := ttlOffsets([]byte{1, 2, 3}); ok {
		t.Fatal("terlalu pendek harus ditolak")
	}
}

func TestCacheKeyEDNSDanBukanPertanyaan(t *testing.T) {
	a, _ := cacheKey(mkQuery(1, "a.test"))
	q := mkQuery(1, "a.test")
	q[11] = 1 // arcount=1 (EDNS)
	b, _ := cacheKey(q)
	if a == b {
		t.Fatal("pertanyaan dengan dan tanpa EDNS tidak boleh berbagi cache")
	}
	r := mkAnswer(mkQuery(1, "a.test"), 60, 0, true)
	if _, ok := cacheKey(r); ok {
		t.Fatal("jawaban bukan pertanyaan")
	}
}

func TestCacheTerbatas(t *testing.T) {
	f := &fakeDNS{reply: func(q []byte) []byte { return mkAnswer(q, 60, 0, true) }}
	d, _ := newTestClient(f)
	for i := 0; i < maxCache+50; i++ {
		d.Query(mkQuery(uint16(i), "h"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676))+".test"))
	}
	d.mu.Lock()
	n := len(d.cache)
	d.mu.Unlock()
	if n > maxCache {
		t.Fatalf("cache %d melebihi batas %d", n, maxCache)
	}
}
