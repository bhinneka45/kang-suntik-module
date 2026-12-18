package probe

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// dnsServer menjawab semua pertanyaan A dengan ip.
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
			end += 5
			if end > n {
				continue
			}
			resp := append([]byte(nil), q[:end]...)
			resp[2], resp[3] = 0x81, 0x80
			resp[6], resp[7], resp[8], resp[9], resp[10], resp[11] = 0, 1, 0, 0, 0, 0
			resp = append(resp, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
			resp = append(resp, net.ParseIP(ip).To4()...)
			pc.WriteTo(resp, from)
		}
	}()
	return pc.LocalAddr().String()
}

func web(t *testing.T) (host, port string) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/generate_204" {
			w.WriteHeader(204)
			return
		}
		w.Write([]byte("ok"))
	}))
	t.Cleanup(s.Close)
	h, p, _ := net.SplitHostPort(strings.TrimPrefix(s.URL, "http://"))
	return h, p
}

func TestRunLulus(t *testing.T) {
	host, port := web(t)
	o := Default(host)
	o.DNS, o.Port, o.TLSPort = dnsServer(t, host), port, ""
	var out bytes.Buffer
	if !Run(&out, o) {
		t.Fatal(out.String())
	}
	if strings.Count(out.String(), "\nOK   ")+strings.Count(out.String()[:5], "OK") != 5 || strings.Contains(out.String(), "GAGAL") {
		t.Fatal(out.String())
	}
}

func TestRunGagal(t *testing.T) {
	host, port := web(t)
	o := Default(host)
	o.DNS, o.Port, o.TLSPort = "127.0.0.1:1", port, "" // DNS mati
	var out bytes.Buffer
	if Run(&out, o) {
		t.Fatal("seharusnya gagal:\n" + out.String())
	}
	if !strings.Contains(out.String(), "GAGAL 2. DNS example.com") {
		t.Fatal(out.String())
	}
	// Alamat IP polos tetap diuji walau DNS mati.
	if !strings.HasPrefix(out.String(), "OK    1. HTTP") {
		t.Fatal(out.String())
	}
}

func TestKodeSalah(t *testing.T) {
	host, port := web(t)
	o := Options{Port: port, Targets: []Target{{Host: host, Path: "/", Want: 204}}}
	var out bytes.Buffer
	if Run(&out, o) || !strings.Contains(out.String(), "seharusnya 204") {
		t.Fatal(out.String())
	}
}

func TestTLS(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer s.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(s.URL, "https://"))
	if err := handshake("127.0.0.1", port, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if handshake("127.0.0.1", "1", "127.0.0.1") == nil {
		t.Fatal("port mati seharusnya gagal")
	}
}
