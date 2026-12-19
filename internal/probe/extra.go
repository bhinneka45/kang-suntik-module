package probe

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// Extra meniru kerja aplikasi sungguhan: HTTPS ke situs YouTube dan WhatsApp,
// unduhan besar, dan banyak koneksi sekaligus. Perlu internet sungguhan.
func Extra(w io.Writer, o Options) bool {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, o.DNS)
	}}
	d := &net.Dialer{Timeout: 10 * time.Second}
	dial := func(ctx context.Context, _, addr string) (net.Conn, error) {
		h, p, _ := net.SplitHostPort(addr)
		if net.ParseIP(h) == nil {
			ips, err := r.LookupIP(ctx, "ip4", h)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("DNS %s: %v", h, err)
			}
			h = ips[0].String()
		}
		return d.DialContext(ctx, "tcp4", net.JoinHostPort(h, p))
	}
	cl := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}
	all, n := true, 0
	line := func(ok bool, f string, a ...any) {
		n++
		tag := "OK   "
		if !ok {
			tag, all = "GAGAL", false
		}
		fmt.Fprintf(w, "%s X%d. %s\n", tag, n, fmt.Sprintf(f, a...))
	}
	get := func(url string, want int) {
		t0 := time.Now()
		resp, err := cl.Get(url)
		if err != nil {
			line(false, "%s: %v", url, err)
			return
		}
		defer resp.Body.Close()
		nb, _ := io.Copy(io.Discard, resp.Body)
		line(want == 0 || resp.StatusCode == want, "%s -> %d, %d B (%s)", url, resp.StatusCode, nb, since(t0))
	}
	get("https://www.youtube.com/generate_204", 204)
	get("https://i.ytimg.com/", 0)
	get("https://g.whatsapp.net/", 0)
	for _, a := range []string{"e1.whatsapp.net:5222", "e1.whatsapp.net:443"} {
		t0 := time.Now()
		c, err := dial(context.Background(), "tcp", a)
		if err != nil {
			line(false, "TCP %s: %v", a, err)
			continue
		}
		c.Close()
		line(true, "TCP %s tersambung (%s)", a, since(t0))
	}
	// Unduhan 1 MB: apakah data besar mengalir, dan seberapa cepat.
	t0 := time.Now()
	resp, err := cl.Get("https://speed.cloudflare.com/__down?bytes=1000000")
	if err != nil {
		line(false, "unduh 1 MB: %v", err)
	} else {
		nb, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		sec := time.Since(t0).Seconds()
		line(err == nil && nb >= 1000000, "unduh 1 MB: %d B dalam %.1f dtk (%.0f kB/dtk) err=%v", nb, sec, float64(nb)/1000/sec, err)
	}
	// 8 koneksi sekaligus, seperti aplikasi yang memuat banyak gambar.
	var wg sync.WaitGroup
	var mu sync.Mutex
	okc := 0
	t0 = time.Now()
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := cl.Get("https://speed.cloudflare.com/__down?bytes=100000")
			if err != nil {
				return
			}
			nb, _ := io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if nb >= 100000 {
				mu.Lock()
				okc++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	line(okc == 8, "8 unduhan sekaligus: %d dari 8 selesai (%s)", okc, since(t0))
	return all
}
