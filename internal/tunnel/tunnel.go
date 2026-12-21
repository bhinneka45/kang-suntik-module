// Package tunnel menjalankan sesi SSH dan server SOCKS5 lokal di atasnya.
package tunnel

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/bhinneka45/kang-suntik-module/internal/config"
	"github.com/bhinneka45/kang-suntik-module/internal/transport"
)

var errNotConnected = errors.New("belum tersambung")

type Tunnel struct {
	Cfg       *config.Config
	KnownHost string                     // file sidik jari server (dipercaya saat pertama kali)
	OnState   func(state, detail string) // connecting | connected | failed
	Lookup    transport.Lookup
	client    atomic.Pointer[ssh.Client]
}

func (t *Tunnel) hostKey(_ string, _ net.Addr, key ssh.PublicKey) error {
	got := ssh.FingerprintSHA256(key)
	b, err := os.ReadFile(t.KnownHost)
	if errors.Is(err, os.ErrNotExist) {
		log.Printf("server %s dipercaya pada sambungan pertama; sidik jari %s dicatat", t.Cfg.Addr, got)
		return os.WriteFile(t.KnownHost, []byte(t.Cfg.Addr+" "+got), 0o600)
	}
	if err != nil {
		return err
	}
	addr, want, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	if addr != t.Cfg.Addr { // ganti server: catat ulang
		// Tidak ada pembanding untuk server baru, jadi minimal tercatat di log.
		log.Printf("PERHATIAN: server berganti dari %s ke %s; sidik jari baru %s dicatat tanpa pembanding", addr, t.Cfg.Addr, got)
		return os.WriteFile(t.KnownHost, []byte(t.Cfg.Addr+" "+got), 0o600)
	}
	if want != got {
		return fmt.Errorf("sidik jari server berubah; hapus %s jika memang disengaja", t.KnownHost)
	}
	return nil
}

func (t *Tunnel) connect(ctx context.Context) (*ssh.Client, error) {
	conn, err := transport.Dial(ctx, t.Cfg.Addr, t.Cfg.Proxy, t.Cfg.Payload, t.Lookup)
	if err != nil {
		return nil, err
	}
	return t.handshake(conn)
}

// handshake menyelesaikan SSH di atas koneksi yang payload-nya sudah lewat.
func (t *Tunnel) handshake(conn net.Conn) (*ssh.Client, error) {
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, t.Cfg.Addr, &ssh.ClientConfig{
		User:            t.Cfg.User,
		Auth:            []ssh.AuthMethod{ssh.Password(t.Cfg.Pass)},
		HostKeyCallback: t.hostKey,
	})
	if err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// alive membuka kanal ke port lokal server. Server wajib membalas (berhasil
// atau ditolak), jadi ini bukti sambungan hidup tanpa bergantung pada
// permintaan global yang tidak dijawab semua server.
func alive(c *ssh.Client) bool {
	res := make(chan bool, 1)
	go func() {
		ch, err := c.Dial("tcp", "127.0.0.1:1")
		if err == nil {
			ch.Close()
			res <- true
			return
		}
		var oe *ssh.OpenChannelError
		res <- errors.As(err, &oe)
	}()
	select {
	case ok := <-res:
		return ok
	case <-time.After(15 * time.Second):
		return false
	}
}

// keepAlive menutup sesi jika server dua kali tidak menjawab.
func (t *Tunnel) keepAlive(c *ssh.Client, done <-chan struct{}) {
	tick := time.NewTicker(time.Duration(t.Cfg.KeepAlive) * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		if alive(c) || alive(c) {
			continue
		}
		select {
		case <-done:
		default:
			log.Print("server tidak menjawab")
			c.Close()
		}
		return
	}
}

// Run menyambung ulang SSH sampai ctx dibatalkan, dan melayani SOCKS5 lokal bila diaktifkan.
func (t *Tunnel) Run(ctx context.Context) error {
	// SOCKS5 lokal tanpa sandi bisa dipakai aplikasi apa pun di HP, jadi hanya dibuka bila diminta.
	if t.Cfg.Socks {
		l, err := net.Listen("tcp", t.Cfg.Listen)
		if err != nil {
			return err
		}
		log.Printf("SOCKS5 lokal aktif di %s (tanpa sandi, hanya loopback)", t.Cfg.Listen)
		go func() { <-ctx.Done(); l.Close() }()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go t.socks(c)
			}
		}()
	}

	wait := 2 * time.Second
	for ctx.Err() == nil {
		t.emit("connecting", "")
		t0 := time.Now()
		c, err := t.connect(ctx)
		if err != nil {
			t.emit("failed", err.Error())
			// Lama percobaan memakai jam monotonik: bila jauh lebih singkat dari selisih jam di log,
			// HP sempat tertidur selama percobaan itu.
			log.Printf("gagal tersambung: %v (percobaan %v; ulang dalam %v)", err, time.Since(t0).Round(time.Second), wait)
		} else {
			log.Printf("tersambung (server %s)", c.ServerVersion())
			t.client.Store(c)
			t.emit("connected", t.Cfg.Addr)
			done := make(chan struct{})
			go t.keepAlive(c, done)
			stop := context.AfterFunc(ctx, func() { c.Close() })
			started := time.Now()
			werr := c.Wait()
			stop()
			close(done)
			t.client.Store(nil)
			if ctx.Err() != nil {
				log.Print("dihentikan")
				return nil
			}
			log.Printf("sambungan terputus setelah %v: %v", time.Since(started).Round(time.Second), werr)
			t.emit("failed", "sambungan terputus")
			// Sesi yang pernah berhasil: sambung ulang cepat, karena internet tertahan.
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		// Jeda bertambah agar radio tidak terus dibangunkan saat tidak ada sinyal.
		wait = nextWait(wait)
	}
	return nil
}

// MaxWait membatasi jeda antar percobaan sambung ulang. Jaringan seluler sering
// berganti, jadi jeda panjang hanya menunda pulih tanpa menghemat banyak daya.
const MaxWait = 30 * time.Second

func nextWait(w time.Duration) time.Duration { return min(w*2, MaxWait) }

func (t *Tunnel) emit(state, detail string) {
	if t.OnState != nil {
		t.OnState(state, detail)
	}
}

// DialTimeout membatasi waktu membuka satu kanal. Server yang tidak menjawab permintaan kanal
// tidak boleh menahan koneksi aplikasi tanpa batas.
const DialTimeout = 15 * time.Second

// dialLimit menjalankan f, tetapi berhenti menunggu setelah d. Koneksi yang baru jadi setelah
// batas lewat ditutup agar tidak bocor.
func dialLimit(d time.Duration, f func() (net.Conn, error)) (net.Conn, error) {
	type res struct {
		c   net.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() { c, err := f(); ch <- res{c, err} }()
	select {
	case r := <-ch:
		return r.c, r.err
	case <-time.After(d):
		go func() {
			if r := <-ch; r.c != nil {
				r.c.Close()
			}
		}()
		return nil, errors.New("server tidak menjawab permintaan kanal (batas waktu)")
	}
}

// HoldWait adalah lama koneksi baru menunggu bila sesi SSH sedang putus (penyambungan ulang
// biasanya selesai dalam beberapa detik), supaya aplikasi tidak langsung mendapat galat.
// Harus lebih pendek dari batas waktu DNS di paket redirect.
var HoldWait = 4 * time.Second

// waitClient mengembalikan sesi aktif, menunggu sampai HoldWait bila belum ada.
func (t *Tunnel) waitClient() *ssh.Client {
	if cl := t.client.Load(); cl != nil {
		return cl
	}
	end := time.Now().Add(HoldWait)
	for time.Now().Before(end) {
		time.Sleep(100 * time.Millisecond)
		if cl := t.client.Load(); cl != nil {
			return cl
		}
	}
	return nil
}

// Dial membuka koneksi ke addr lewat sesi SSH yang sedang aktif (atau yang segera aktif lagi).
func (t *Tunnel) Dial(addr string) (net.Conn, error) {
	cl := t.waitClient()
	if cl == nil {
		return nil, errNotConnected
	}
	return dialLimit(DialTimeout, func() (net.Conn, error) { return cl.Dial("tcp", addr) })
}

// socks menangani satu permintaan SOCKS5 CONNECT tanpa autentikasi.
func (t *Tunnel) socks(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	target, err := handshake(c)
	if err != nil {
		return
	}
	r, err := t.Dial(target)
	if errors.Is(err, errNotConnected) {
		reply(c, 1)
		return
	}
	if err != nil {
		reply(c, 5)
		return
	}
	defer r.Close()
	reply(c, 0)
	c.SetDeadline(time.Time{})
	done := make(chan struct{}, 2)
	// Satu arah selesai = kirim penanda "selesai menulis" ke ujung sana, bukan menutup
	// kedua arah, supaya balasan yang masih di jalan (klien sudah selesai mengirim) tetap sampai.
	pipe := func(dst, src net.Conn) {
		io.Copy(dst, src)
		if w, ok := dst.(interface{ CloseWrite() error }); ok {
			w.CloseWrite()
		}
		done <- struct{}{}
	}
	go pipe(r, c)
	go pipe(c, r)
	<-done
	// Beri arah sebaliknya waktu untuk selesai (sama dengan forwardN di package redirect).
	select {
	case <-done:
	case <-time.After(time.Minute):
	}
}

func reply(w io.Writer, code byte) {
	w.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
}

func handshake(c io.ReadWriter) (string, error) {
	b := make([]byte, 262)
	read := func(n int) ([]byte, error) {
		_, err := io.ReadFull(c, b[:n])
		return b[:n], err
	}
	h, err := read(2)
	if err != nil || h[0] != 5 {
		return "", errors.New("bukan SOCKS5")
	}
	if _, err = read(int(h[1])); err != nil {
		return "", err
	}
	if _, err = c.Write([]byte{5, 0}); err != nil {
		return "", err
	}
	if h, err = read(4); err != nil || h[1] != 1 {
		reply(c, 7)
		return "", errors.New("hanya CONNECT")
	}
	var host string
	switch h[3] {
	case 1, 4:
		n := net.IPv4len
		if h[3] == 4 {
			n = net.IPv6len
		}
		ip, err := read(n)
		if err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case 3:
		l, err := read(1)
		if err != nil {
			return "", err
		}
		name, err := read(int(l[0]))
		if err != nil {
			return "", err
		}
		host = string(name)
	default:
		return "", errors.New("tipe alamat tidak dikenal")
	}
	p, err := read(2)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(p)))), nil
}
