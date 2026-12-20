package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func muat(t *testing.T, isi string) *Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(isi), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestKunciTakDikenal(t *testing.T) {
	c := muat(t, `{"server":"a.test:80@u:p","keepalve":30,"foo":1}`)
	for _, want := range []string{`"keepalve"`, `"keepalive"`, `"foo"`} {
		if !strings.Contains(c.Notice, want) {
			t.Fatalf("Notice tidak memuat %s: %q", want, c.Notice)
		}
	}
	if c.KeepAlive != 60 {
		t.Fatalf("kunci salah ketik tidak boleh dipakai: %d", c.KeepAlive)
	}
}

func TestKunciDikenalTanpaPeringatan(t *testing.T) {
	// Huruf besar-kecil diterima encoding/json, jadi tidak boleh diperingatkan.
	c := muat(t, `{"Server":"a.test:80@u:p","payload":"","proxy":"","listen":"127.0.0.1:1080","dns":"1.1.1.1","keepalive":30,"remote_dns":"1.1.1.1"}`)
	if c.Notice != "" {
		t.Fatalf("tidak boleh ada peringatan: %q", c.Notice)
	}
}

func TestPeringatanBerganda(t *testing.T) {
	c := muat(t, `{"server":"a.test:80@u:p","remote_dns":"8.8.8.8:443","zzz":1}`)
	if !strings.Contains(c.Notice, "zzz") || !strings.Contains(c.Notice, "port web") {
		t.Fatalf("kedua peringatan harus ada: %q", c.Notice)
	}
}

func TestDNSPortOtomatis(t *testing.T) {
	c := &Config{Server: "a.test:80@u:p", DNS: "1.1.1.1", RemoteDNS: "2001:db8::1"}
	if err := c.parse(); err != nil {
		t.Fatal(err)
	}
	if c.DNS != "1.1.1.1:53" || c.RemoteDNS != "[2001:db8::1]:53" {
		t.Fatalf("%q %q", c.DNS, c.RemoteDNS)
	}
	c = &Config{Server: "a.test:80@u:p", RemoteDNS: "8.8.4.4:5353"}
	c.parse()
	if c.RemoteDNS != "8.8.4.4:5353" {
		t.Fatalf("port sendiri harus dipertahankan: %q", c.RemoteDNS)
	}
}

func TestParse(t *testing.T) {
	c := &Config{Server: "contoh.test:80@budi:p@ss:word"}
	if err := c.parse(); err != nil {
		t.Fatal(err)
	}
	if c.Addr != "contoh.test:80" || c.User != "budi" || c.Pass != "p@ss:word" {
		t.Fatalf("salah: %q %q %q", c.Addr, c.User, c.Pass)
	}
	if c.Listen != "127.0.0.1:1080" || c.RemoteDNS != "1.1.1.1:53" {
		t.Fatal("nilai kosong harus memakai bawaan")
	}
	for _, s := range []string{"", "host:80", "host:80@user", "host@u:p"} {
		if (&Config{Server: s}).parse() == nil {
			t.Fatalf("%q seharusnya ditolak", s)
		}
	}
}

func TestRemoteDNSPortWeb(t *testing.T) {
	for _, in := range []string{"8.8.8.8:80", "8.8.8.8:443"} {
		c := &Config{Server: "a.test:80@u:p", RemoteDNS: in}
		if err := c.parse(); err != nil {
			t.Fatal(err)
		}
		if c.RemoteDNS != "8.8.8.8:53" || c.Notice == "" {
			t.Fatalf("%s -> %q (%q)", in, c.RemoteDNS, c.Notice)
		}
	}
}

func TestListenHanyaLoopback(t *testing.T) {
	cases := []struct {
		in, want string
		warn     bool
	}{
		{"", "127.0.0.1:1080", false},
		{"127.0.0.1:1080", "127.0.0.1:1080", false},
		{"localhost:2000", "localhost:2000", false},
		{"[::1]:1080", "[::1]:1080", false},
		{"127.0.0.2:1081", "127.0.0.2:1081", false},
		{"0.0.0.0:1080", "127.0.0.1:1080", true},
		{"192.168.43.1:9050", "127.0.0.1:9050", true},
		{":1080", "127.0.0.1:1080", true},
		{"[::]:1080", "127.0.0.1:1080", true},
		{"sembarang", "127.0.0.1:1080", true},
		{"0.0.0.0:abc", "127.0.0.1:1080", true},
	}
	for _, k := range cases {
		c := &Config{Listen: k.in, Server: "h:22@u:p"}
		if err := c.parse(); err != nil {
			t.Fatalf("%q: %v", k.in, err)
		}
		if c.Listen != k.want {
			t.Errorf("listen %q menjadi %q, seharusnya %q", k.in, c.Listen, k.want)
		}
		if got := strings.Contains(c.Notice, "loopback"); got != k.warn {
			t.Errorf("listen %q: peringatan=%v, seharusnya %v (%q)", k.in, got, k.warn, c.Notice)
		}
	}
}
