//go:build linux

package redirect

// Hitungan dan catatan terakhir untuk ksctl stats/report. Dipisah dari redirect.go agar
// logika pengalihan tidak bercampur dengan pembukuan.

import (
	"fmt"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Hitungan sejak daemon mulai, untuk melihat apa yang benar-benar sampai.
var (
	tcpIn, tcpOK, tcpFail atomic.Int64
	dnsIn, dnsOK, dnsFail atomic.Int64
	dnsCache, dnsMerged   atomic.Int64 // dijawab dari cache / digabung dengan pertanyaan kembar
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
	return s + fmt.Sprintf("TCP dibelokkan ke daemon: %d (berhasil %d, gagal %d)\nTCP gagal terakhir: %s\nDNS diterima: %d (berhasil %d, gagal %d)\nDNS gagal terakhir: %s\nDNS dari cache: %d, digabung: %d\n",
		tcpIn.Load(), tcpOK.Load(), tcpFail.Load(), or(lastTCP),
		dnsIn.Load(), dnsOK.Load(), dnsFail.Load(), or(lastDNS), dnsCache.Load(), dnsMerged.Load())
}
