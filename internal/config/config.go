// Package config membaca konfigurasi dari file JSON.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
)

type Config struct {
	Server    string `json:"server"` // host:port@user:pass
	Payload   string `json:"payload"`
	Proxy     string `json:"proxy"`      // host:port, kosong = langsung ke server
	Listen    string `json:"listen"`     // alamat SOCKS5 lokal
	DNS       string `json:"dns"`        // dipakai untuk mencari alamat server/proxy
	KeepAlive int    `json:"keepalive"`  // detik
	Notice    string `json:"-"`          // peringatan hasil koreksi otomatis
	RemoteDNS string `json:"remote_dns"` // DNS yang ditanya lewat tunnel

	Addr, User, Pass string `json:"-"`
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{Listen: "127.0.0.1:1080", DNS: "8.8.8.8:53", RemoteDNS: "1.1.1.1:53", KeepAlive: 60}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("JSON tidak valid: %w", err)
	}
	return c, c.parse()
}

// withPort menambahkan :53 bila alamat DNS ditulis tanpa port.
func withPort(a string) string {
	a = strings.TrimSpace(a)
	if _, _, err := net.SplitHostPort(a); err != nil {
		return net.JoinHostPort(strings.Trim(a, "[]"), "53")
	}
	return a
}

func (c *Config) parse() error {
	// Password boleh mengandung '@' atau ':', jadi potong di pemisah pertama.
	if c.Listen == "" {
		c.Listen = "127.0.0.1:1080"
	}
	if c.DNS == "" {
		c.DNS = "8.8.8.8:53"
	}
	if c.RemoteDNS == "" {
		c.RemoteDNS = "1.1.1.1:53"
	}
	c.DNS, c.RemoteDNS = withPort(c.DNS), withPort(c.RemoteDNS)
	// Port web (80/443/8080) di kolom DNS hampir pasti salah ketik: server DNS tidak melayani
	// pencarian nama di sana, sehingga semua DNS aplikasi gagal. Pakai 53.
	if h, p, err := net.SplitHostPort(c.RemoteDNS); err == nil && (p == "80" || p == "443" || p == "8080") {
		c.Notice = fmt.Sprintf("remote_dns %s memakai port web %s; dipakai port 53", c.RemoteDNS, p)
		c.RemoteDNS = net.JoinHostPort(h, "53")
	}
	addr, cred, ok := strings.Cut(c.Server, "@")
	if !ok {
		return errors.New("server harus berformat host:port@user:pass")
	}
	user, pass, ok := strings.Cut(cred, ":")
	if !ok || user == "" {
		return errors.New("user:pass tidak lengkap")
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("alamat server salah: %w", err)
	}
	if c.Proxy != "" {
		if _, _, err := net.SplitHostPort(c.Proxy); err != nil {
			return fmt.Errorf("alamat proxy salah: %w", err)
		}
	}
	if c.KeepAlive < 15 {
		c.KeepAlive = 15
	}
	c.Addr, c.User, c.Pass = addr, user, pass
	return nil
}
