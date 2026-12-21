//go:build linux

package redirect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// Tanpa share pendengar hanya di 127.0.0.1; dengan share di 0.0.0.0.
func TestServeShareListenAddress(t *testing.T) {
	for _, share := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		tp, dp := freePort(t), freePort(t)
		err := Serve(ctx, "127.0.0.1:"+strconv.Itoa(tp), dp, "1.1.1.1:53",
			func(string) (net.Conn, error) { return nil, net.ErrClosed }, share)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile("/proc/net/tcp")
		want := "0100007F"
		if share {
			want = "00000000"
		}
		key := fmt.Sprintf("%s:%04X", want, tp)
		if !strings.Contains(string(b), key) {
			t.Fatalf("share=%v: tidak ada pendengar %s", share, key)
		}
		cancel()
		time.Sleep(50 * time.Millisecond)
	}
}

// DNS HP sendiri (sumber = alamat HP, tujuan REDIRECT = 127.0.0.1) harus dijawab dari 127.0.0.1,
// walau pendengar utama ada di semua alamat.
func TestShareUDPReplyFromLoopback(t *testing.T) {
	var local net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
			local = ipn.IP
			break
		}
	}
	if local == nil {
		t.Skip("tidak ada alamat IPv4 non-loopback")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tp, dp := freePort(t), freePort(t)
	dial := func(string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			var l [2]byte
			if _, err := io.ReadFull(b, l[:]); err != nil {
				return
			}
			q := make([]byte, int(l[0])<<8|int(l[1]))
			io.ReadFull(b, q)
			b.Write(append(l[:], q...))
			b.Close()
		}()
		return a, nil
	}
	if err := Serve(ctx, "127.0.0.1:"+strconv.Itoa(tp), dp, "1.1.1.1:53", dial, true); err != nil {
		t.Fatal(err)
	}
	c, err := net.DialUDP("udp4", &net.UDPAddr{IP: local}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: dp})
	if err != nil {
		t.Skip(err)
	}
	defer c.Close()
	q := append(make([]byte, 12), 3, 'a', 'b', 'c', 0, 0, 1, 0, 1)
	c.Write(q)
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 512)
	n, _, err := c.ReadFromUDP(buf)
	if err != nil || n != len(q) {
		t.Fatalf("balasan tidak diterima: n=%d err=%v", n, err)
	}
}

func TestAcceptLimitedMenutupKelebihan(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	slots := make(chan struct{}, 1)
	hold := make(chan struct{})
	started := make(chan struct{}, 4)
	fullN := make(chan struct{}, 4)
	go acceptLimited(l, slots, func(c net.Conn) { started <- struct{}{}; <-hold; c.Close() }, func() { fullN <- struct{}{} })

	c1, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	<-started
	c2, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	select {
	case <-fullN:
	case <-time.After(2 * time.Second):
		t.Fatal("kelebihan koneksi tidak ditolak")
	}
	c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c2.Read(make([]byte, 1)); err == nil || !errors.Is(err, io.EOF) {
		t.Fatalf("koneksi kelebihan seharusnya ditutup (EOF), dapat %v", err)
	}
	close(hold)
	// Setelah slot kosong, koneksi baru dilayani lagi.
	deadline := time.Now().Add(2 * time.Second)
	for {
		c3, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
			c3.Close()
			return
		case <-time.After(200 * time.Millisecond):
		}
		c3.Close()
		if time.Now().After(deadline) {
			t.Fatal("slot tidak dilepas setelah koneksi selesai")
		}
	}
}
