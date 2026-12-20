package tunnel

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/bhinneka45/kang-suntik-module/internal/config"
)

func listen(t *testing.T, handle func(net.Conn)) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go handle(c)
		}
	}()
	return l.Addr().String()
}

// Uji ujung ke ujung: SOCKS5 -> SSH -> server gema.
func TestEndToEnd(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	scfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
		return nil, nil
	}}
	scfg.AddHostKey(signer)
	echo := listen(t, func(c net.Conn) { io.Copy(c, c); c.Close() })
	server := listen(t, func(c net.Conn) {
		_, chans, reqs, err := ssh.NewServerConn(c, scfg)
		if err != nil {
			return
		}
		// Seperti server asli yang tidak menjawab permintaan global.
		go func() {
			for range reqs {
			}
		}()
		for nc := range chans {
			ch, r, err := nc.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(r)
			go func() {
				up, err := net.Dial("tcp", echo)
				if err != nil {
					ch.Close()
					return
				}
				go io.Copy(up, ch)
				io.Copy(ch, up)
				ch.Close()
			}()
		}
	})

	free, _ := net.Listen("tcp", "127.0.0.1:0")
	socksAddr := free.Addr().String()
	free.Close()

	tun := &Tunnel{
		Cfg:       &config.Config{Addr: server, User: "u", Pass: "p", Listen: socksAddr, Socks: true, KeepAlive: 1},
		KnownHost: filepath.Join(t.TempDir(), "known"),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go tun.Run(ctx)
	for i := 0; tun.client.Load() == nil; i++ {
		if i > 100 {
			t.Fatal("tidak tersambung")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Dengan keepalive 1 detik dan server bisu, sambungan harus tetap hidup.
	first := tun.client.Load()
	time.Sleep(3 * time.Second)
	if tun.client.Load() != first || !alive(first) {
		t.Fatal("sambungan diputus padahal server hidup")
	}

	c, err := net.Dial("tcp", socksAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte{5, 1, 0})
	buf := make([]byte, 10)
	io.ReadFull(c, buf[:2])
	c.Write([]byte{5, 1, 0, 1, 127, 0, 0, 1, 0, 80})
	if _, err := io.ReadFull(c, buf); err != nil || buf[1] != 0 {
		t.Fatalf("SOCKS gagal: %v %v", err, buf)
	}
	c.Write([]byte("halo"))
	if _, err := io.ReadFull(c, buf[:4]); err != nil || string(buf[:4]) != "halo" {
		t.Fatalf("gema salah: %v %q", err, buf[:4])
	}
}

// SelfTest harus melewati tahap payload dan login, dan melaporkan DNS palsu sebagai gagal.
func TestSelfTest(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	scfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	scfg.AddHostKey(signer)
	echo := listen(t, func(c net.Conn) { io.Copy(c, c); c.Close() })
	server := listen(t, func(c net.Conn) {
		_, chans, reqs, err := ssh.NewServerConn(c, scfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for nc := range chans {
			ch, r, err := nc.Accept()
			if err != nil {
				return
			}
			go ssh.DiscardRequests(r)
			go func() {
				up, _ := net.Dial("tcp", echo)
				go io.Copy(up, ch)
				io.Copy(ch, up)
				ch.Close()
			}()
		}
	})
	tun := &Tunnel{
		Cfg:       &config.Config{Addr: server, User: "u", Pass: "p", DNS: "127.0.0.1:1", RemoteDNS: "127.0.0.1:53", KeepAlive: 60},
		KnownHost: filepath.Join(t.TempDir(), "known"),
	}
	var out bytes.Buffer
	ok := tun.SelfTest(context.Background(), &out)
	s := out.String()
	for _, want := range []string{"OK    2.", "OK    3.", "OK    4.", "bukan jawaban DNS", "OK    6."} {
		if !strings.Contains(s, want) {
			t.Fatalf("tidak ada %q di:\n%s", want, s)
		}
	}
	if strings.Contains(s, "belum tersambung") {
		t.Fatalf("tahap 5/6 tidak memakai sesi SSH:\n%s", s)
	}
	if ok {
		t.Fatal("DNS palsu seharusnya gagal")
	}
}
