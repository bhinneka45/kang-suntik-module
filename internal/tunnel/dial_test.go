package tunnel

import (
	"errors"
	"net"
	"testing"
	"time"
)

type fakeConn struct {
	net.Conn
	closed chan struct{}
}

func (f *fakeConn) Close() error { close(f.closed); return nil }

func TestDialLimitBatasWaktu(t *testing.T) {
	release := make(chan struct{})
	fc := &fakeConn{closed: make(chan struct{})}
	t0 := time.Now()
	c, err := dialLimit(50*time.Millisecond, func() (net.Conn, error) { <-release; return fc, nil })
	if err == nil || c != nil {
		t.Fatalf("seharusnya gagal karena batas waktu, dapat %v %v", c, err)
	}
	if time.Since(t0) > 2*time.Second {
		t.Fatalf("menunggu terlalu lama: %v", time.Since(t0))
	}
	// Koneksi yang baru jadi setelah batas harus ditutup, bukan bocor.
	close(release)
	select {
	case <-fc.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("koneksi terlambat tidak ditutup")
	}
}

func TestDialLimitBerhasilDanGalat(t *testing.T) {
	fc := &fakeConn{closed: make(chan struct{})}
	c, err := dialLimit(time.Second, func() (net.Conn, error) { return fc, nil })
	if err != nil || c != net.Conn(fc) {
		t.Fatalf("dapat %v %v", c, err)
	}
	want := errors.New("ditolak")
	if _, err := dialLimit(time.Second, func() (net.Conn, error) { return nil, want }); !errors.Is(err, want) {
		t.Fatalf("galat asli harus diteruskan, dapat %v", err)
	}
}

func TestDialMenungguSebentarLaluGagalBilaPutus(t *testing.T) {
	old := HoldWait
	HoldWait = 300 * time.Millisecond
	defer func() { HoldWait = old }()
	tn := &Tunnel{}
	t0 := time.Now()
	_, err := tn.Dial("example.test:443")
	if !errors.Is(err, errNotConnected) {
		t.Fatalf("seharusnya errNotConnected, dapat %v", err)
	}
	if d := time.Since(t0); d < 250*time.Millisecond || d > 3*time.Second {
		t.Fatalf("lama menunggu tidak wajar: %v", d)
	}
}
