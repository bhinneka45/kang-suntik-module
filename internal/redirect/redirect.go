//go:build linux

// Package redirect menerima koneksi TCP dan DNS yang dibelokkan iptables,
// lalu meneruskannya lewat fungsi Dial (yaitu tunnel SSH).
package redirect

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

type Dial func(addr string) (net.Conn, error)

// qinfo mengambil nama dan jenis (A, AAAA, ...) dari pertanyaan DNS.
func qinfo(q []byte) string {
	i, name := 12, ""
	for i < len(q) && q[i] != 0 {
		l := int(q[i])
		if i+1+l > len(q) {
			return "?"
		}
		name += string(q[i+1:i+1+l]) + "."
		i += 1 + l
	}
	if i+3 > len(q) {
		return "?"
	}
	t := int(q[i+1])<<8 | int(q[i+2])
	tn := map[int]string{1: "A", 28: "AAAA", 5: "CNAME", 65: "HTTPS", 15: "MX", 16: "TXT"}[t]
	if tn == "" {
		tn = strconv.Itoa(t)
	}
	return tn + " " + strings.TrimSuffix(name, ".")
}

const (
	soOriginalDst = 80
	dnsTimeout    = 5 * time.Second
	maxDNSQueries = 64
	// maxTCP membatasi koneksi TCP bersamaan yang dilayani; sisanya ditutup segera supaya
	// satu aplikasi (atau klien hotspot) yang membuka ribuan koneksi tidak menghabiskan daemon.
	maxTCP = 768
)

// listenUDPReuse membuka soket UDP dengan SO_REUSEADDR agar soket 127.0.0.1 dan 0.0.0.0 boleh
// memakai port yang sama.
func listenUDPReuse(addr string) (net.PacketConn, error) {
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		}); err != nil {
			return err
		}
		return serr
	}}
	return lc.ListenPacket(context.Background(), "udp4", addr)
}

// Serve membuka semua pendengar; berhenti saat ctx dibatalkan.
// v6 (::1) hanya dipakai untuk DNS dan boleh gagal.
//
// share=true membuka pendengar di semua alamat IPv4 (bukan hanya 127.0.0.1) supaya klien
// hotspot yang dibelokkan iptables (REDIRECT ke alamat antarmuka) bisa terjangkau;
// fw.sh membatasi port itu hanya untuk antarmuka hotspot.
func Serve(ctx context.Context, tcpAddr string, dnsPort int, upstream string, dial Dial, share bool) error {
	var closers []io.Closer
	closeAll := func() {
		for _, c := range closers {
			c.Close()
		}
	}
	hosts := []string{"127.0.0.1", "::1"}
	if share {
		hosts = []string{"0.0.0.0", "::1"}
		if _, p, err := net.SplitHostPort(tcpAddr); err == nil {
			tcpAddr = net.JoinHostPort("0.0.0.0", p)
		}
	}
	tl, err := net.Listen("tcp4", tcpAddr)
	if err != nil {
		return err
	}
	closers = append(closers, tl)
	slots := make(chan struct{}, maxTCP)
	go acceptLimited(tl, slots, func(c net.Conn) { transparent(c, dial) }, func() {
		tcpFail.Add(1)
		note(&lastTCP, "batas koneksi", errors.New("terlalu banyak koneksi bersamaan"))
	})

	sem := make(chan struct{}, maxDNSQueries)
	dc := newDNSClient(upstream, dial)
	port := strconv.Itoa(dnsPort)
	for i, host := range hosts {
		addr := net.JoinHostPort(host, port)
		if share && i == 0 {
			// Balasan UDP dari soket "semua alamat" memakai alamat HP sebagai sumber, bukan 127.0.0.1
			// yang dicatat conntrack untuk DNS HP sendiri, sehingga balasannya dibuang. Soket khusus
			// 127.0.0.1 (SO_REUSEADDR berdampingan dengan soket semua alamat) menjawab dari 127.0.0.1.
			lo, err := listenUDPReuse(net.JoinHostPort("127.0.0.1", port))
			if err != nil {
				closeAll()
				return err
			}
			closers = append(closers, lo)
			go serveUDP(lo, dc, sem)
		}
		var u net.PacketConn
		var err error
		if share && i == 0 {
			u, err = listenUDPReuse(addr)
		} else {
			u, err = net.ListenPacket("udp", addr)
		}
		if err != nil {
			if i > 0 {
				continue
			}
			closeAll()
			return err
		}
		closers = append(closers, u)
		go serveUDP(u, dc, sem)
		t, err := net.Listen("tcp", addr)
		if err != nil {
			if i > 0 {
				continue
			}
			closeAll()
			return err
		}
		closers = append(closers, t)
		go accept(t, func(c net.Conn) { forwardN(c, upstream, dial) })
	}
	context.AfterFunc(ctx, closeAll)
	return nil
}

func accept(l net.Listener, handle func(net.Conn)) {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(time.Second) // mis. kehabisan file descriptor
			continue
		}
		go handle(c)
	}
}

// acceptLimited seperti accept, tetapi hanya melayani sebanyak kapasitas slots secara bersamaan;
// koneksi di atas batas ditutup dan full dipanggil.
func acceptLimited(l net.Listener, slots chan struct{}, handle func(net.Conn), full func()) {
	accept(l, func(c net.Conn) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			handle(c)
		default:
			c.Close()
			full()
		}
	})
}

// originalDst membaca tujuan asli sebelum dibelokkan REDIRECT (IPv4).
func originalDst(c *net.TCPConn) (string, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return "", err
	}
	var addr string
	var serr error
	err = raw.Control(func(fd uintptr) {
		// Ukuran struct ini cukup untuk menampung sockaddr_in.
		m, e := syscall.GetsockoptIPv6Mreq(int(fd), syscall.IPPROTO_IP, soOriginalDst)
		if e != nil {
			serr = e
			return
		}
		b := m.Multiaddr
		addr = net.JoinHostPort(net.IPv4(b[4], b[5], b[6], b[7]).String(),
			strconv.Itoa(int(binary.BigEndian.Uint16(b[2:4]))))
	})
	return addr, errors.Join(err, serr)
}

func transparent(c net.Conn, dial Dial) {
	tcpIn.Add(1)
	dst, err := originalDst(c.(*net.TCPConn))
	// Tujuan = diri sendiri berarti bukan koneksi belokan; tolak agar tidak berputar.
	if err == nil && dst == c.LocalAddr().String() {
		err = errors.New("tujuan sama dengan alamat daemon")
	}
	if err != nil {
		tcpFail.Add(1)
		note(&lastTCP, "tujuan asli", err)
		c.Close()
		return
	}
	ok := false
	t0 := time.Now()
	var dialMs int64 = -1
	activeTCP.Add(1)
	defer activeTCP.Add(-1)
	up, down := forwardN(c, dst, func(a string) (net.Conn, error) {
		d0 := time.Now()
		r, err := dial(a)
		dialMs = time.Since(d0).Milliseconds()
		if err != nil {
			tcpFail.Add(1)
			note(&lastTCP, a, err)
		} else {
			tcpOK.Add(1)
			ok = true
		}
		return r, err
	})
	tcpNote(fmt.Sprintf("%s %s sambung %d ms, kirim %d B, terima %d B, lama %.1f dtk%s", t0.Format("15:04:05.000"), dst, dialMs, up, down, time.Since(t0).Seconds(), map[bool]string{true: "", false: " GAGAL"}[ok]))
	portMu.Lock()
	ps := ports[portOf(dst)]
	if ps == nil {
		ps = &portStat{}
		ports[portOf(dst)] = ps
	}
	ps.conns++
	if ok {
		ps.dialOK++
		if down == 0 {
			ps.noReply++
			silent = append(silent, fmt.Sprintf("%s %s kirim %d B, lama %.0f dtk", time.Now().Format("15:04:05"), dst, up, time.Since(t0).Seconds()))
			if len(silent) > 8 {
				silent = silent[1:]
			}
		}
	}
	ps.up += up
	ps.down += down
	portMu.Unlock()
}

// forwardN meneruskan data dan mengembalikan byte ke server (up) dan dari server (down).
func forwardN(c net.Conn, addr string, dial Dial) (up, down int64) {
	defer c.Close()
	r, err := dial(addr)
	if err != nil {
		return
	}
	defer r.Close()
	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		n, _ := io.Copy(dst, src)
		if dst == r {
			atomic.AddInt64(&up, n)
		} else {
			atomic.AddInt64(&down, n)
		}
		if w, ok := dst.(interface{ CloseWrite() error }); ok {
			w.CloseWrite()
			done <- struct{}{}
			return
		}
		done <- struct{}{}
	}
	go pipe(r, c)
	go pipe(c, r)
	<-done
	// Beri arah sebaliknya waktu untuk selesai setelah satu arah ditutup.
	select {
	case <-done:
	case <-time.After(time.Minute):
	}
	return atomic.LoadInt64(&up), atomic.LoadInt64(&down)
}

func serveUDP(u net.PacketConn, dc *dnsClient, sem chan struct{}) {
	buf := make([]byte, 4096)
	for {
		n, from, err := u.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || n < 12 {
			continue
		}
		dnsIn.Add(1)
		select {
		case sem <- struct{}{}:
		default:
			dnsFail.Add(1)
			note(&lastDNS, "antrean", errors.New("terlalu ramai"))
			continue // klien akan mengulang
		}
		q := append([]byte(nil), buf[:n]...)
		t0 := time.Now()
		go func() {
			defer func() { <-sem }()
			a, src, err := dc.Query(q)
			if err != nil {
				dnsFail.Add(1)
				note(&lastDNS, dc.ups[0], err)
				dnsNote(fmt.Sprintf("%s %s GAGAL %v (%.2f dtk)", t0.Format("15:04:05.000"), qinfo(q), err, time.Since(t0).Seconds()))
				return
			}
			dnsOK.Add(1)
			if src != "" {
				src = " (" + src + ")"
			}
			dnsNote(fmt.Sprintf("%s %s dari %s dijawab %.2f dtk%s", t0.Format("15:04:05.000"), qinfo(q), from, time.Since(t0).Seconds(), src))
			u.WriteTo(a, from)
		}()
	}
}

// query mengirim satu pertanyaan DNS lewat TCP (SSH tidak membawa UDP).
func query(q []byte, upstream string, dial Dial) ([]byte, error) {
	c, err := dial(upstream)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	// Kanal SSH tidak mendukung deadline, jadi ditutup dengan timer.
	t := time.AfterFunc(dnsTimeout, func() { c.Close() })
	defer t.Stop()
	msg := binary.BigEndian.AppendUint16(nil, uint16(len(q)))
	if _, err := c.Write(append(msg, q...)); err != nil {
		return nil, err
	}
	var l [2]byte
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return nil, err
	}
	a := make([]byte, binary.BigEndian.Uint16(l[:]))
	_, err = io.ReadFull(c, a)
	return a, err
}
