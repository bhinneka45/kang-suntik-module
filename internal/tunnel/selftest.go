package tunnel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/bhinneka45/kang-suntik-module/internal/transport"
)

// SelfTest menjalankan tiap tahap koneksi satu per satu dan menuliskan
// hasilnya, supaya terlihat tahap mana yang gagal. Mengembalikan true jika
// semua tahap lolos. Sandi tidak pernah ditulis.
func (t *Tunnel) SelfTest(ctx context.Context, w io.Writer) bool {
	good := true
	step := func(name string, err error, info string) bool {
		if err != nil {
			fmt.Fprintf(w, "GAGAL %s: %v\n", name, err)
			good = false
			return false
		}
		if info != "" {
			info = " (" + info + ")"
		}
		fmt.Fprintf(w, "OK    %s%s\n", name, info)
		return true
	}

	cfg := t.Cfg
	target, mode := cfg.Addr, "langsung ke server"
	if cfg.Proxy != "" {
		target, mode = cfg.Proxy, "lewat remote proxy"
	}
	fmt.Fprintf(w, "Mode: %s, payload: %v\n", mode, cfg.Payload != "")

	host, port, _ := net.SplitHostPort(target)
	dest := target
	if net.ParseIP(host) == nil {
		var ips []string
		var via string
		var err error
		if t.Lookup != nil {
			ips, via, err = t.Lookup(ctx, host)
		} else {
			ips, err = net.DefaultResolver.LookupHost(ctx, host)
			via = "sistem"
		}
		if !step("1. cari alamat tujuan lewat DNS ("+via+")", err, strings.Join(ips, ",")) {
			fmt.Fprintln(w, "      Saran: isi remote proxy/server dengan alamat IP.")
			return false
		}
		dest = net.JoinHostPort(ips[0], port)
	} else {
		step("1. alamat tujuan sudah berupa IP, DNS tidak perlu", nil, "")
	}

	c, err := net.DialTimeout("tcp", dest, 10*time.Second)
	if err == nil {
		c.Close()
	}
	if !step("2. terhubung ke tujuan", err, "") {
		return false
	}

	conn, err := transport.Dial(ctx, cfg.Addr, cfg.Proxy, cfg.Payload, t.Lookup)
	if !step("3. payload terkirim dan banner SSH diterima", err, "") {
		return false
	}
	cl, err := t.handshake(conn)
	if !step("4. login SSH", err, "") {
		return false
	}
	// t.Dial memakai sesi yang tersimpan di sini.
	t.client.Store(cl)
	defer func() { t.client.Store(nil); cl.Close() }()
	fmt.Fprintf(w, "      server: %s\n", cl.ServerVersion())

	step("5. DNS lewat tunnel ke "+cfg.RemoteDNS, t.dnsProbe(cfg.RemoteDNS), "")
	line, err := t.httpProbe("example.com:80")
	step("6. HTTP lewat tunnel ke example.com", err, line)
	return good
}

func (t *Tunnel) dnsProbe(server string) error {
	c, err := t.Dial(server)
	if err != nil {
		return err
	}
	defer c.Close()
	// Kanal SSH tidak mendukung deadline, jadi ditutup dengan timer.
	tm := time.AfterFunc(8*time.Second, func() { c.Close() })
	defer tm.Stop()
	q := []byte{0x12, 0x34, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0,
		7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1}
	if _, err := c.Write(append([]byte{byte(len(q) >> 8), byte(len(q))}, q...)); err != nil {
		return err
	}
	var l [2]byte
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return fmt.Errorf("tidak ada balasan: %w", err)
	}
	a := make([]byte, int(l[0])<<8|int(l[1]))
	if _, err := io.ReadFull(c, a); err != nil {
		return err
	}
	if len(a) < 12 || a[0] != 0x12 || a[1] != 0x34 || a[2]&0x80 == 0 {
		return errors.New("balasan bukan jawaban DNS")
	}
	if rc := a[3] & 0x0F; rc != 0 {
		return fmt.Errorf("kode DNS %d", rc)
	}
	return nil
}

func (t *Tunnel) httpProbe(addr string) (string, error) {
	c, err := t.Dial(addr)
	if err != nil {
		return "", err
	}
	defer c.Close()
	tm := time.AfterFunc(10*time.Second, func() { c.Close() })
	defer tm.Stop()
	if _, err := io.WriteString(c, "GET / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n"); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("tidak ada balasan: %w", err)
	}
	return strings.TrimSpace(line), nil
}
