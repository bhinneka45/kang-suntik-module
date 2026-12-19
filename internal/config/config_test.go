package config

import "testing"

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
