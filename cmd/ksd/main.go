// ksd adalah daemon tunnel Kang Suntik.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/bhinneka45/kang-suntik-module/internal/config"
	"github.com/bhinneka45/kang-suntik-module/internal/logrot"
	"github.com/bhinneka45/kang-suntik-module/internal/pinger"
	"github.com/bhinneka45/kang-suntik-module/internal/probe"
	"github.com/bhinneka45/kang-suntik-module/internal/redirect"
	"github.com/bhinneka45/kang-suntik-module/internal/resolve"
	"github.com/bhinneka45/kang-suntik-module/internal/tunnel"
	"github.com/bhinneka45/kang-suntik-module/internal/tz"
)

// Diisi saat build: -ldflags "-X main.version=..."
var version = "dev"

func main() {
	path := flag.String("config", "/data/adb/kang-suntik/config.json", "file konfigurasi")
	known := flag.String("known", "/data/adb/kang-suntik/known_host", "file sidik jari server")
	check := flag.Bool("check", false, "periksa konfigurasi lalu keluar")
	gid := flag.Int("gid", 0, "jalankan dengan GID ini agar dikecualikan iptables")
	transparent := flag.Bool("transparent", false, "terima trafik belokan iptables")
	share := flag.Bool("share", false, "terima juga trafik klien hotspot (dengarkan di semua alamat IPv4)")
	mod := flag.String("mod", "/data/adb/modules/kang_suntik", "folder modul")
	selftest := flag.Bool("selftest", false, "uji tiap tahap koneksi lalu keluar")
	statsFile := flag.String("stats", "", "file statistik (bawaan: di folder data)")
	probeMode := flag.Bool("probe", false, "uji jalur aplikasi (tanpa dikecualikan dari iptables) lalu keluar")
	probeDNS := flag.String("probe-dns", "8.8.8.8:53", "server DNS untuk -probe")
	probeIP := flag.String("probe-ip", "1.1.1.1", "alamat IP polos untuk -probe")
	probeTLS := flag.String("probe-tls-port", "443", "port TLS untuk -probe (kosong = lewati)")
	probeExtra := flag.Bool("probe-extra", true, "uji tambahan -probe: HTTPS, unduhan, banyak koneksi (perlu internet)")
	flag.Parse()
	// Jam log harus sama dengan jam di HP (bawaan Go di Android: UTC).
	zone, zerr := tz.Apply("")

	if *probeMode {
		o := probe.Default(*probeIP)
		o.DNS, o.TLSPort = *probeDNS, *probeTLS
		ok := probe.Run(os.Stdout, o)
		if *probeExtra && !probe.Extra(os.Stdout, o) {
			ok = false
		}
		if !ok {
			os.Exit(1)
		}
		return
	}

	// Semua baris log melewati penulis ini, jadi ukuran file log terjaga walau
	// ping otomatis mati. Daemon berjalan lama dan hanya ksctl start yang memangkas log.
	dir := filepath.Dir(*known)
	log.SetOutput(&logrot.Writer{Path: filepath.Join(dir, "ksd.log"), Max: 512 << 10, W: os.Stderr})

	cfg, err := config.Load(*path)
	if err != nil {
		log.Fatalf("konfigurasi: %v", err)
	}
	// Peringatan config juga ditulis ke berkas supaya WebUI bisa menampilkannya.
	noticeFile := filepath.Join(dir, "notice")
	if cfg.Notice != "" {
		log.Printf("PERHATIAN: %s", cfg.Notice)
		os.WriteFile(noticeFile, []byte(cfg.Notice+"\n"), 0o600)
	} else {
		os.Remove(noticeFile)
	}
	if *check {
		return
	}
	_, off := time.Now().Zone()
	log.Printf("ksd versi %s mulai (jam HP: zona %s, UTC%+03d:%02d)", version, zone, off/3600, off%3600/60)
	if zerr != nil {
		log.Printf("zona waktu tidak dikenal, memakai UTC: %v", zerr)
	}
	// Harus sebelum socket apa pun dibuat.
	if *gid > 0 {
		if err := syscall.Setgid(*gid); err != nil {
			log.Fatalf("setgid: %v", err)
		}
	}
	// Android tidak punya /etc/resolv.conf, jadi DNS ditentukan sendiri.
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, cfg.DNS)
	}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// DNS operator yang sedang aktif lebih dulu (selalu boleh lewat, juga saat
	// kuota utama habis), lalu DNS dari config; hasil terakhir disimpan sebagai cadangan.
	res := &resolve.Resolver{
		CacheFile: filepath.Join(filepath.Dir(*known), "dns_cache.json"),
		Servers: func() []string {
			c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			b, _ := exec.CommandContext(c, "sh", filepath.Join(*mod, "dns.sh")).Output()
			return append(strings.Fields(string(b)), cfg.DNS)
		},
	}
	t := &tunnel.Tunnel{Cfg: cfg, KnownHost: *known, Lookup: res.Lookup}
	// SIGUSR1 menulis statistik ke file; tanpa sinyal tidak ada kerja tambahan.
	sp := *statsFile
	if sp == "" {
		sp = filepath.Join(filepath.Dir(*known), "stats")
	}
	usr := make(chan os.Signal, 1)
	signal.Notify(usr, syscall.SIGUSR1)
	go func() {
		for range usr {
			os.WriteFile(sp, []byte(redirect.Stats()), 0o600)
		}
	}()
	if *selftest {
		if !t.SelfTest(ctx, os.Stdout) {
			os.Exit(1)
		}
		return
	}
	var last string
	t.OnState = func(state, detail string) {
		// Tulis ke file dan kirim notifikasi hanya saat status berubah.
		os.WriteFile(filepath.Join(dir, "state"), []byte(state+"\n"+detail+"\n"), 0o600)
		if state == last || state == "connecting" && last != "" {
			return
		}
		last = state
		// Run (bukan Start) agar proses notify.sh yang selesai langsung dibersihkan, bukan jadi zombie.
		go exec.Command("sh", filepath.Join(*mod, "notify.sh"), state, detail).Run()
	}
	// Ping otomatis: dinyalakan lewat ksctl ping (ping.conf + sinyal USR2).
	reload := make(chan struct{}, 1)
	usr2 := make(chan os.Signal, 1)
	signal.Notify(usr2, syscall.SIGUSR2)
	go func() {
		for range usr2 {
			select {
			case reload <- struct{}{}:
			default:
			}
		}
	}()
	pingConf := filepath.Join(dir, "ping.conf")
	go pinger.Run(ctx, func() pinger.Settings { return pinger.Load(pingConf) }, t.Dial,
		pinger.FileOut(filepath.Join(dir, "ping.last")), log.Printf, reload)
	if *transparent {
		if err := redirect.Serve(ctx, "127.0.0.1:12345", 1053, cfg.RemoteDNS, t.Dial, *share); err != nil {
			log.Fatalf("redirect: %v", err)
		}
	}
	if err := t.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
