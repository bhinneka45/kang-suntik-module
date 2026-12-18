// Package resolve mencari alamat IP dengan beberapa server DNS bergantian,
// dan menyimpan hasil terakhir yang berhasil sebagai cadangan.
package resolve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"sync"
	"time"
)

type Resolver struct {
	// Servers dipanggil tiap pencarian agar mengikuti jaringan yang sedang aktif.
	Servers   func() []string
	CacheFile string
	mu        sync.Mutex
}

// Lookup mengembalikan alamat IP (IPv4 lebih dulu) dan sumbernya:
// "literal", alamat server DNS yang menjawab, atau "cache".
func (r *Resolver) Lookup(ctx context.Context, host string) ([]string, string, error) {
	if net.ParseIP(host) != nil {
		return []string{host}, "literal", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var errs []error
	for _, s := range r.Servers() {
		if ctx.Err() != nil {
			break
		}
		addr := s
		if _, _, err := net.SplitHostPort(s); err != nil {
			addr = net.JoinHostPort(s, "53")
		}
		rs := &net.Resolver{PreferGo: true, Dial: func(c context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(c, network, addr)
		}}
		cctx, done := context.WithTimeout(ctx, 3*time.Second)
		ips, err := rs.LookupHost(cctx, host)
		done()
		if err == nil && len(ips) > 0 {
			ips = ipv4First(ips)
			r.save(host, ips)
			return ips, s, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", s, err))
	}
	if ips := r.load(host); len(ips) > 0 {
		return ips, "cache", nil
	}
	return nil, "", fmt.Errorf("semua DNS gagal: %w", errors.Join(errs...))
}

func ipv4First(ips []string) []string {
	out := append([]string(nil), ips...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := net.ParseIP(out[i]).To4() != nil, net.ParseIP(out[j]).To4() != nil
		return a && !b
	})
	return out
}

func (r *Resolver) read() map[string][]string {
	m := map[string][]string{}
	if b, err := os.ReadFile(r.CacheFile); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (r *Resolver) save(host string, ips []string) {
	if r.CacheFile == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.read()
	m[host] = ips
	b, _ := json.Marshal(m)
	tmp := r.CacheFile + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, r.CacheFile)
	}
}

func (r *Resolver) load(host string) []string {
	if r.CacheFile == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.read()[host]
}
