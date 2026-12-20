// Package transport membuka koneksi TCP, mengirim payload, lalu
// menyerahkan aliran data mulai dari banner SSH.
package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	maxPreamble = 64 * 1024
	splitDelay  = 200 * time.Millisecond
)

// Expand mengganti tag payload dan memecahnya di setiap [split].
func Expand(payload, addr string) []string {
	host, port, _ := net.SplitHostPort(addr)
	r := strings.NewReplacer(
		"[crlf]", "\r\n", "[cr]", "\r", "[lf]", "\n",
		"[host]", host, "[port]", port, "[host_port]", addr,
		"[protocol]", "HTTP/1.1",
	)
	return strings.Split(r.Replace(payload), "[split]")
}

// Lookup mencari alamat IP sebuah nama (boleh nil: pakai resolver bawaan).
type Lookup func(ctx context.Context, host string) (ips []string, via string, err error)

func dialTarget(ctx context.Context, target string, lookup Lookup) (net.Conn, error) {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	ips := []string{host}
	if lookup != nil && net.ParseIP(host) == nil {
		if ips, _, err = lookup(ctx, host); err != nil {
			return nil, err
		}
	}
	d := net.Dialer{Timeout: 8 * time.Second}
	var last error
	for i, ip := range ips {
		if i == 3 {
			break
		}
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// Dial terhubung ke proxy (atau langsung ke server) dan menjalankan payload.
func Dial(ctx context.Context, addr, proxy, payload string, lookup Lookup) (net.Conn, error) {
	target := addr
	if proxy != "" {
		target = proxy
	}
	conn, err := dialTarget(ctx, target, lookup)
	if err != nil {
		return nil, err
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	if payload != "" {
		for i, part := range Expand(payload, addr) {
			if i > 0 {
				time.Sleep(splitDelay)
			}
			if _, err := io.WriteString(conn, part); err != nil {
				conn.Close()
				return nil, fmt.Errorf("kirim payload: %w", err)
			}
		}
	}
	rest, err := skipToBanner(conn)
	if err != nil {
		remote := conn.RemoteAddr().String()
		conn.Close()
		// Sebut alamat yang menolak, supaya terlihat apakah hanya sebagian IP yang bermasalah.
		return nil, fmt.Errorf("%w [ke %s]", err, remote)
	}
	conn.SetDeadline(time.Time{})
	return &prefixConn{Conn: conn, r: io.MultiReader(bytes.NewReader(rest), conn)}, nil
}

// skipToBanner membuang balasan HTTP sampai "SSH-" ditemukan.
func skipToBanner(r io.Reader) ([]byte, error) {
	var buf []byte
	chunk := make([]byte, 4096)
	for len(buf) < maxPreamble {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if i := bytes.Index(buf, []byte("SSH-")); i >= 0 {
			return buf[i:], nil
		}
		if err != nil {
			status, _, _ := strings.Cut(string(buf), "\r\n")
			return nil, fmt.Errorf("banner SSH tidak diterima (balasan: %q): %w", status, err)
		}
	}
	return nil, errors.New("balasan terlalu panjang tanpa banner SSH")
}

type prefixConn struct {
	net.Conn
	r io.Reader
}

func (c *prefixConn) Read(p []byte) (int, error) { return c.r.Read(p) }
