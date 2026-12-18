package config

import "testing"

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
