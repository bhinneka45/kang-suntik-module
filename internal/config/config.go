// Package config membaca konfigurasi dari file JSON.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type Config struct {
	Server    string `json:"server"` // host:port@user:pass
	Payload   string `json:"payload"`
	Proxy     string `json:"proxy"`      // host:port, kosong = langsung ke server
	Listen    string `json:"listen"`     // alamat SOCKS5 lokal (dipakai bila socks=true)
	Socks     bool   `json:"socks"`      // nyalakan SOCKS5 lokal; bawaan mati karena jalur utama adalah pengalihan transparan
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
	for _, k := range unknownKeys(b) {
		c.note(k.warning())
	}
	return c, c.parse()
}

// note menambahkan satu peringatan ke Notice (beberapa peringatan dipisah "; ").
func (c *Config) note(s string) {
	if c.Notice != "" {
		c.Notice += "; "
	}
	c.Notice += s
}

type unknownKey struct{ name, hint string }

func (k unknownKey) warning() string {
	if k.hint != "" {
		return fmt.Sprintf("kunci %q tidak dikenal dan diabaikan (maksud Anda %q?)", k.name, k.hint)
	}
	return fmt.Sprintf("kunci %q tidak dikenal dan diabaikan", k.name)
}

// unknownKeys mencari kunci JSON di b yang bukan kolom Config, biasanya salah ketik.
// Pencocokan tidak membedakan huruf besar-kecil, sama seperti encoding/json.
func unknownKeys(b []byte) []unknownKey {
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	var known []string
	t := reflect.TypeOf(Config{})
	for i := 0; i < t.NumField(); i++ {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			known = append(known, name)
		}
	}
	var out []unknownKey
	for k := range m {
		ok := false
		for _, n := range known {
			if strings.EqualFold(k, n) {
				ok = true
				break
			}
		}
		if ok {
			continue
		}
		u := unknownKey{name: k}
		for _, n := range known {
			if editDistance(strings.ToLower(k), n) <= 2 {
				u.hint = n
				break
			}
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// editDistance menghitung jarak Levenshtein dua string pendek.
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// withPort menambahkan :53 bila alamat DNS ditulis tanpa port.
func withPort(a string) string {
	a = strings.TrimSpace(a)
	if _, _, err := net.SplitHostPort(a); err != nil {
		return net.JoinHostPort(strings.Trim(a, "[]"), "53")
	}
	return a
}

// checkListen menolak alamat SOCKS5 selain loopback: SOCKS5 tidak memakai kata sandi, jadi
// alamat lain membuat tunnel bisa dipakai siapa saja di jaringan yang sama.
func (c *Config) checkListen() {
	host, port, err := net.SplitHostPort(c.Listen)
	if err == nil {
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return
		}
	}
	if _, perr := strconv.ParseUint(port, 10, 16); err != nil || perr != nil {
		port = "1080"
	}
	fallback := net.JoinHostPort("127.0.0.1", port)
	c.note(fmt.Sprintf("listen %q bukan alamat loopback (SOCKS5 tanpa sandi akan terbuka untuk jaringan); dipakai %s", c.Listen, fallback))
	c.Listen = fallback
}

func (c *Config) parse() error {
	// Password boleh mengandung '@' atau ':', jadi potong di pemisah pertama.
	if c.Listen == "" {
		c.Listen = "127.0.0.1:1080"
	}
	c.checkListen()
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
		c.note(fmt.Sprintf("remote_dns %s memakai port web %s; dipakai port 53", c.RemoteDNS, p))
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
