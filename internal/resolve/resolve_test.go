package resolve

import (
	"context"
	"net"
	"path/filepath"
	"reflect"
	"testing"
)

// dnsServer menjawab semua pertanyaan A dengan ip, dan AAAA dengan jawaban kosong.
func dnsServer(t *testing.T, ip string) string {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[:n]
			end := 12
			for end < n && q[end] != 0 {
				end += int(q[end]) + 1
			}
			end += 5 // nol penutup + tipe + kelas
			if end > n {
				continue
			}
			qtype := int(q[end-4])<<8 | int(q[end-3])
			resp := append([]byte(nil), q[:end]...)
			resp[2], resp[3] = 0x81, 0x80
			resp[6], resp[7], resp[8], resp[9], resp[10], resp[11] = 0, 0, 0, 0, 0, 0
			if qtype == 1 {
				resp[7] = 1
				resp = append(resp, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
				resp = append(resp, net.ParseIP(ip).To4()...)
			}
			pc.WriteTo(resp, from)
		}
	}()
	return pc.LocalAddr().String()
}

func TestFallbackAndCache(t *testing.T) {
	good := dnsServer(t, "203.0.113.7")
	servers := []string{"127.0.0.1:1", good} // yang pertama mati
	r := &Resolver{Servers: func() []string { return servers }, CacheFile: filepath.Join(t.TempDir(), "c.json")}

	ips, via, err := r.Lookup(context.Background(), "contoh.test")
	if err != nil || !reflect.DeepEqual(ips, []string{"203.0.113.7"}) || via != good {
		t.Fatalf("%v %v %v", ips, via, err)
	}

	servers = []string{"127.0.0.1:1"} // semua mati: pakai cache
	ips, via, err = r.Lookup(context.Background(), "contoh.test")
	if err != nil || ips[0] != "203.0.113.7" || via != "cache" {
		t.Fatalf("%v %v %v", ips, via, err)
	}
	if _, _, err = r.Lookup(context.Background(), "lain.test"); err == nil {
		t.Fatal("host tanpa cache seharusnya gagal")
	}
}

func TestLiteral(t *testing.T) {
	r := &Resolver{Servers: func() []string { t.Fatal("tidak boleh bertanya"); return nil }}
	ips, via, err := r.Lookup(context.Background(), "1.2.3.4")
	if err != nil || ips[0] != "1.2.3.4" || via != "literal" {
		t.Fatal(ips, via, err)
	}
}
