package tunnel

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/bhinneka45/kang-suntik-module/internal/config"
)

// Klien SOCKS yang sudah selesai mengirim (half-close) tetap harus menerima balasan
// yang baru dikirim tujuan setelah ia melihat akhir data.
func TestSocksHalfClose(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	scfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	scfg.AddHostKey(signer)
	// Tujuan membaca sampai klien selesai kirim, baru membalas.
	backend := listen(t, func(c net.Conn) {
		defer c.Close()
		b, _ := io.ReadAll(c)
		c.Write(append([]byte("diterima:"), b...))
	})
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
				up, err := net.Dial("tcp", backend)
				if err != nil {
					ch.Close()
					return
				}
				go func() {
					io.Copy(up, ch)
					up.(*net.TCPConn).CloseWrite()
				}()
				io.Copy(ch, up)
				ch.Close()
			}()
		}
	})

	free, _ := net.Listen("tcp", "127.0.0.1:0")
	socksAddr := free.Addr().String()
	free.Close()
	tun := &Tunnel{
		Cfg:       &config.Config{Addr: server, User: "u", Pass: "p", Listen: socksAddr, Socks: true, KeepAlive: 60},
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
	c.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil || string(got) != "diterima:halo" {
		t.Fatalf("balasan setelah half-close hilang: %q (%v)", got, err)
	}
}

func publicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestHostKeyPeringatan(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	k1, k2 := publicKey(t), publicKey(t)
	tun := &Tunnel{Cfg: &config.Config{Addr: "a.test:22"}, KnownHost: filepath.Join(t.TempDir(), "known")}

	if err := tun.hostKey("", nil, k1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "pertama") {
		t.Fatalf("sambungan pertama harus dicatat di log: %q", buf.String())
	}
	buf.Reset()

	if err := tun.hostKey("", nil, k1); err != nil || buf.Len() != 0 {
		t.Fatalf("sidik jari sama tidak boleh menimbulkan log: %v %q", err, buf.String())
	}
	if err := tun.hostKey("", nil, k2); err == nil {
		t.Fatal("sidik jari berbeda untuk alamat yang sama harus ditolak")
	}

	// Alamat server berganti: tetap dicatat ulang (perilaku lama), tapi sekarang ada peringatan.
	tun.Cfg = &config.Config{Addr: "b.test:22"}
	if err := tun.hostKey("", nil, k2); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	if !strings.Contains(s, "PERHATIAN") || !strings.Contains(s, "a.test:22") || !strings.Contains(s, "b.test:22") {
		t.Fatalf("peringatan ganti server tidak lengkap: %q", s)
	}
}

func TestNextWaitDibatasi(t *testing.T) {
	w := 2 * time.Second
	var got []time.Duration
	for i := 0; i < 7; i++ {
		w = nextWait(w)
		got = append(got, w)
	}
	want := []time.Duration{4, 8, 16, 30, 30, 30, 30}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("langkah %d: %v, seharusnya %v", i, got[i], want[i]*time.Second)
		}
	}
}

// Tanpa socks=true tidak ada pendengar SOCKS5 sama sekali.
func TestSocksMatiBawaan(t *testing.T) {
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := free.Addr().String()
	free.Close()
	tun := &Tunnel{
		Cfg:       &config.Config{Addr: "127.0.0.1:1", User: "u", Pass: "p", Listen: addr, KeepAlive: 60},
		KnownHost: filepath.Join(t.TempDir(), "known"),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go tun.Run(ctx)
	time.Sleep(300 * time.Millisecond)
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
		t.Fatal("SOCKS5 tidak boleh mendengar bila socks=false")
	}
}
