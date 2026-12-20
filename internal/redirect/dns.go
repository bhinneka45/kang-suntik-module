//go:build linux

package redirect

import (
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxCache  = 512
	maxCacheT = 300 // detik: batas atas lama jawaban disimpan, berapa pun TTL-nya
)

// dnsClient menjawab pertanyaan DNS lewat tunnel dengan tiga tambahan: jawaban disimpan sesuai TTL,
// pertanyaan kembar yang sedang berjalan digabung, dan ada server cadangan bila server utama gagal.
type dnsClient struct {
	ups  []string
	dial Dial
	now  func() time.Time
	pref atomic.Int32 // indeks server yang terakhir berhasil; dicoba lebih dulu

	mu    sync.Mutex
	cache map[string]cacheEntry
	fly   map[string]*flight
}

type cacheEntry struct {
	resp []byte
	offs []int // posisi TTL tiap RR (kecuali OPT)
	exp  time.Time
}

type flight struct {
	done chan struct{}
	resp []byte
	err  error
}

// fallbackFor memilih server cadangan yang berbeda dari server utama.
func fallbackFor(primary string) string {
	h, _, _ := net.SplitHostPort(primary)
	for _, c := range []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"} {
		if c != h {
			return net.JoinHostPort(c, "53")
		}
	}
	return ""
}

func newDNSClient(primary string, dial Dial) *dnsClient {
	return &dnsClient{
		ups:   []string{primary, fallbackFor(primary)},
		dial:  dial,
		now:   time.Now,
		cache: map[string]cacheEntry{},
		fly:   map[string]*flight{},
	}
}

// Query mengembalikan jawaban dan asalnya: "" (dari server), "cache", atau "digabung".
func (d *dnsClient) Query(q []byte) ([]byte, string, error) {
	key, ok := cacheKey(q)
	if !ok {
		r, err := d.fetch(q)
		return r, "", err
	}
	d.mu.Lock()
	if e, hit := d.cache[key]; hit {
		if rem := e.exp.Sub(d.now()); rem > 0 {
			r := e.render(q, rem)
			d.mu.Unlock()
			dnsCache.Add(1)
			return r, "cache", nil
		}
		delete(d.cache, key)
	}
	if f, busy := d.fly[key]; busy {
		d.mu.Unlock()
		<-f.done
		if f.err != nil {
			return nil, "", f.err
		}
		dnsMerged.Add(1)
		return withID(f.resp, q), "digabung", nil
	}
	f := &flight{done: make(chan struct{})}
	d.fly[key] = f
	d.mu.Unlock()

	resp, err := d.fetch(q)

	d.mu.Lock()
	f.resp, f.err = resp, err
	delete(d.fly, key)
	if err == nil {
		d.store(key, resp)
	}
	d.mu.Unlock()
	close(f.done)
	return resp, "", err
}

// fetch bertanya ke server yang terakhir berhasil, lalu ke yang lain bila gagal.
func (d *dnsClient) fetch(q []byte) ([]byte, error) {
	var last error
	n := int32(len(d.ups))
	start := d.pref.Load()
	for i := int32(0); i < n; i++ {
		idx := (start + i) % n
		if d.ups[idx] == "" {
			continue
		}
		r, err := query(q, d.ups[idx], d.dial)
		if err == nil {
			d.pref.Store(idx)
			return r, nil
		}
		last = err
	}
	return nil, last
}

// store menyimpan jawaban yang aman disimpan; pemanggil memegang d.mu.
func (d *dnsClient) store(key string, r []byte) {
	offs, ok := ttlOffsets(r)
	if !ok || len(r) < 12 || r[2]&0x80 == 0 || r[2]&0x02 != 0 || r[3]&0x0f != 0 || (int(r[6])<<8|int(r[7])) == 0 || len(offs) == 0 {
		return // bukan jawaban sukses yang utuh: tidak disimpan
	}
	ttl := uint32(maxCacheT)
	for _, o := range offs {
		if v := be32(r[o:]); v < ttl {
			ttl = v
		}
	}
	if ttl == 0 {
		return
	}
	if len(d.cache) >= maxCache {
		now := d.now()
		for k, e := range d.cache {
			if !e.exp.After(now) {
				delete(d.cache, k)
			}
		}
		for k := range d.cache { // masih penuh: buang sembarang satu
			if len(d.cache) < maxCache {
				break
			}
			delete(d.cache, k)
		}
	}
	d.cache[key] = cacheEntry{resp: append([]byte(nil), r...), offs: offs, exp: d.now().Add(time.Duration(ttl) * time.Second)}
}

// render menyalin jawaban tersimpan untuk pertanyaan q: ID disamakan, TTL dikurangi sisa waktunya.
func (e cacheEntry) render(q []byte, rem time.Duration) []byte {
	r := append([]byte(nil), e.resp...)
	r[0], r[1] = q[0], q[1]
	left := uint32((rem + time.Second - 1) / time.Second)
	for _, o := range e.offs {
		if be32(r[o:]) > left {
			putBE32(r[o:], left)
		}
	}
	return r
}

func withID(resp, q []byte) []byte {
	r := append([]byte(nil), resp...)
	r[0], r[1] = q[0], q[1]
	return r
}

// cacheKey: pertanyaan tunggal, tanpa membedakan huruf besar-kecil, plus bit RD dan ada-tidaknya EDNS.
func cacheKey(q []byte) (string, bool) {
	if len(q) < 17 || q[4] != 0 || q[5] != 1 || q[2]&0x80 != 0 {
		return "", false
	}
	i := 12
	for i < len(q) && q[i] != 0 {
		if q[i]&0xC0 != 0 {
			return "", false
		}
		i += 1 + int(q[i])
	}
	end := i + 5
	if end > len(q) {
		return "", false
	}
	flag := "-"
	if q[10] != 0 || q[11] != 0 {
		flag = "e"
	}
	return strings.ToLower(string(q[12:end])) + string(rune('0'+q[2]&1)) + flag, true
}

// skipName melewati satu nama DNS (boleh berkompresi) dan mengembalikan indeks sesudahnya, atau -1.
func skipName(b []byte, i int) int {
	for {
		if i >= len(b) {
			return -1
		}
		l := int(b[i])
		switch {
		case l == 0:
			return i + 1
		case l&0xC0 == 0xC0:
			if i+2 > len(b) {
				return -1
			}
			return i + 2
		case l&0xC0 != 0:
			return -1
		default:
			i += 1 + l
		}
	}
}

// ttlOffsets mengembalikan posisi bidang TTL tiap RR selain OPT.
func ttlOffsets(r []byte) ([]int, bool) {
	if len(r) < 12 {
		return nil, false
	}
	qd, an, ns, ar := int(r[4])<<8|int(r[5]), int(r[6])<<8|int(r[7]), int(r[8])<<8|int(r[9]), int(r[10])<<8|int(r[11])
	i := 12
	for k := 0; k < qd; k++ {
		if i = skipName(r, i); i < 0 || i+4 > len(r) {
			return nil, false
		}
		i += 4
	}
	var offs []int
	for k := 0; k < an+ns+ar; k++ {
		if i = skipName(r, i); i < 0 || i+10 > len(r) {
			return nil, false
		}
		typ, rdlen := int(r[i])<<8|int(r[i+1]), int(r[i+8])<<8|int(r[i+9])
		if typ != 41 {
			offs = append(offs, i+4)
		}
		if i += 10 + rdlen; i > len(r) {
			return nil, false
		}
	}
	return offs, true
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func putBE32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
}
