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
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type Dial func(addr string) (net.Conn, error)

// Hitungan sejak daemon mulai, untuk melihat apa yang benar-benar sampai.
var (
	tcpIn, tcpOK, tcpFail atomic.Int64
	dnsIn, dnsOK, dnsFail atomic.Int64
	lastMu                sync.Mutex
	lastTCP, lastDNS      string
)

var (
	activeTCP atomic.Int64
	silent    []string // koneksi tersambung tapi tidak ada balasan, terbaru terakhir
)

// dnsLog menyimpan pertanyaan DNS terakhir beserta lama jawabannya (jam dengan milidetik).
var (
	dnsLogMu sync.Mutex
	dnsLog   []string
)

func dnsNote(line string) {
	dnsLogMu.Lock()
	dnsLog = append(dnsLog, line)
	if len(dnsLog) > 24 {
		dnsLog = dnsLog[len(dnsLog)-24:]
	}
	dnsLogMu.Unlock()
}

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

// tcpLog menyimpan koneksi TCP terakhir: tujuan, lama menyambung, byte dan lama hidup.
var (
	tcpLogMu sync.Mutex
	tcpLog   []string
)

func tcpNote(line string) {
	tcpLogMu.Lock()
	tcpLog = append(tcpLog, line)
	if len(tcpLog) > 30 {
		tcpLog = tcpLog[len(tcpLog)-30:]
	}
	tcpLogMu.Unlock()
}

type portStat struct{ conns, dialOK, noReply, up, down int64 }

var (
	portMu sync.Mutex
	ports  = map[string]*portStat{}
)

func portOf(addr string) string {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return "?"
	}
	return p
}

func note(dst *string, what string, err error) {
	lastMu.Lock()
	*dst = time.Now().Format("15:04:05") + " " + what + ": " + err.Error()
	lastMu.Unlock()
}

// Stats merangkum hitungan TCP dan DNS yang diterima daemon.
func Stats() string {
	lastMu.Lock()
	defer lastMu.Unlock()
	or := func(s string) string {
		if s == "" {
			return "-"
		}
		return s
	}
	s := ""
	portMu.Lock()
	keys := make([]string, 0, len(ports))
	for k := range ports {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := ports[k]
		s += fmt.Sprintf("  port %s: %d koneksi, tersambung %d, tanpa balasan sama sekali %d, kirim %d B, terima %d B\n", k, p.conns, p.dialOK, p.noReply, p.up, p.down)
	}
	portMu.Unlock()
	portMu.Lock()
	for _, l := range silent {
		s += "  tanpa balasan: " + l + "\n"
	}
	portMu.Unlock()
	tcpLogMu.Lock()
	for _, l := range tcpLog {
		s += "  tcp: " + l + "\n"
	}
	tcpLogMu.Unlock()
	dnsLogMu.Lock()
	for _, l := range dnsLog {
		s += "  dns: " + l + "\n"
	}
	dnsLogMu.Unlock()
	s += fmt.Sprintf("  koneksi TCP aktif sekarang: %d\n", activeTCP.Load())
	return s + fmt.Sprintf("TCP dibelokkan ke daemon: %d (berhasil %d, gagal %d)\nTCP gagal terakhir: %s\nDNS diterima: %d (berhasil %d, gagal %d)\nDNS gagal terakhir: %s\n",
		tcpIn.Load(), tcpOK.Load(), tcpFail.Load(), or(lastTCP),
		dnsIn.Load(), dnsOK.Load(), dnsFail.Load(), or(lastDNS))
}

const (
	soOriginalDst = 80
	dnsTimeout    = 8 * time.Second
	maxDNSQueries = 64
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
	go accept(tl, func(c net.Conn) { transparent(c, dial) })

	sem := make(chan struct{}, maxDNSQueries)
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
			go serveUDP(lo, upstream, dial, sem)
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
		go serveUDP(u, upstream, dial, sem)
		t, err := net.Listen("tcp", addr)
		if err != nil {
			if i > 0 {
				continue
			}
			closeAll()
			return err
		}
		closers = append(closers, t)
		go accept(t, func(c net.Conn) { forward(c, upstream, dial) })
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

func forward(c net.Conn, addr string, dial Dial) { forwardN(c, addr, dial) }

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

func serveUDP(u net.PacketConn, upstream string, dial Dial, sem chan struct{}) {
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
			a, err := query(q, upstream, dial)
			if err != nil {
				dnsFail.Add(1)
				note(&lastDNS, upstream, err)
				dnsNote(fmt.Sprintf("%s %s GAGAL %v (%.2f dtk)", t0.Format("15:04:05.000"), qinfo(q), err, time.Since(t0).Seconds()))
				return
			}
			dnsOK.Add(1)
			dnsNote(fmt.Sprintf("%s %s dari %s dijawab %.2f dtk", t0.Format("15:04:05.000"), qinfo(q), from, time.Since(t0).Seconds()))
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
