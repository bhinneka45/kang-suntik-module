// Paket probe menguji jalur yang dipakai aplikasi: DNS lewat UDP 53 dan HTTP
// lewat TCP 80, tanpa mengecualikan diri dari aturan iptables. Dijalankan
// sebagai root (yang ikut dibelokkan) agar hasilnya sama dengan aplikasi.
package probe

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// Target adalah satu pengecekan HTTP. Want 0 berarti kode apa pun dianggap lulus.
type Target struct {
	Host string // nama host atau alamat IP
	Path string
	Want int
}

// Options mengatur pengujian.
type Options struct {
	DNS     string // server DNS untuk nama host, mis. 8.8.8.8:53
	Port    string // port HTTP, bawaan 80
	TLSPort string // bila diisi, jabat tangan TLS ke port ini (HTTPS)
	Targets []Target
}

// Default memuat alamat IP polos (menguji TCP saja), sebuah situs biasa, dan
// alamat yang dipakai Android untuk memutuskan jaringan "ada internet".
func Default(ip string) Options {
	return Options{DNS: "8.8.8.8:53", Port: "80", TLSPort: "443", Targets: []Target{
		{Host: ip, Path: "/"},
		{Host: "example.com", Path: "/"},
		{Host: "connectivitycheck.gstatic.com", Path: "/generate_204", Want: 204},
	}}
}

// Run mencetak satu baris per langkah dan mengembalikan true bila semuanya lulus.
func Run(w io.Writer, o Options) bool {
	if o.Port == "" {
		o.Port = "80"
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, o.DNS)
	}}
	all, n := true, 0
	line := func(ok bool, f string, a ...any) {
		n++
		tag := "OK   "
		if !ok {
			tag, all = "GAGAL", false
		}
		fmt.Fprintf(w, "%s %d. %s\n", tag, n, fmt.Sprintf(f, a...))
	}
	for _, t := range o.Targets {
		ip := t.Host
		if net.ParseIP(ip) == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			t0 := time.Now()
			ips, err := r.LookupIP(ctx, "ip4", t.Host)
			cancel()
			if err != nil || len(ips) == 0 {
				line(false, "DNS %s lewat %s: %v", t.Host, o.DNS, err)
				continue
			}
			ip = ips[0].String()
			line(true, "DNS %s -> %s (%s) lewat %s", t.Host, ip, since(t0), o.DNS)
		}
		if o.TLSPort != "" {
			t1 := time.Now()
			if err := handshake(ip, o.TLSPort, t.Host); err != nil {
				line(false, "TLS %s di %s:%s: %v", t.Host, ip, o.TLSPort, err)
			} else {
				line(true, "TLS %s di %s:%s berhasil (%s)", t.Host, ip, o.TLSPort, since(t1))
			}
		}
		t0 := time.Now()
		code, first, err := get(ip, o.Port, t)
		switch {
		case err != nil:
			line(false, "HTTP %s%s di %s:%s: %v", t.Host, t.Path, ip, o.Port, err)
		case t.Want != 0 && code != t.Want:
			line(false, "HTTP %s%s: kode %d, seharusnya %d (%s)", t.Host, t.Path, code, t.Want, first)
		default:
			line(true, "HTTP %s%s di %s:%s -> %s (%s)", t.Host, t.Path, ip, o.Port, first, since(t0))
		}
	}
	return all
}

func handshake(ip, port, host string) error {
	d := &net.Dialer{Timeout: 10 * time.Second}
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if net.ParseIP(host) != nil {
		cfg.InsecureSkipVerify = true // alamat polos: cukup uji jabat tangan
	}
	c, err := tls.DialWithDialer(d, "tcp", net.JoinHostPort(ip, port), cfg)
	if err != nil {
		return err
	}
	return c.Close()
}

func since(t time.Time) string { return fmt.Sprintf("%.1f dtk", time.Since(t).Seconds()) }

func get(ip, port string, t Target) (int, string, error) {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), 10*time.Second)
	if err != nil {
		return 0, "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\nUser-Agent: ksd-probe\r\n\r\n", t.Path, t.Host); err != nil {
		return 0, "", err
	}
	first, err := bufio.NewReader(c).ReadString('\n')
	first = strings.TrimSpace(first)
	if err != nil && first == "" {
		return 0, "", fmt.Errorf("tersambung tapi tidak ada balasan: %w", err)
	}
	f := strings.Fields(first)
	if len(f) < 2 || !strings.HasPrefix(f[0], "HTTP/") {
		return 0, "", fmt.Errorf("balasan bukan HTTP: %q", first)
	}
	code, _ := strconv.Atoi(f[1])
	return code, first, nil
}
