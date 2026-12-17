// ksd adalah daemon tunnel Kang Suntik.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/bhinneka45/kang-suntik-module/internal/config"
	"github.com/bhinneka45/kang-suntik-module/internal/tunnel"
)

func main() {
	path := flag.String("config", "/data/adb/kang-suntik/config.json", "file konfigurasi")
	known := flag.String("known", "/data/adb/kang-suntik/known_host", "file sidik jari server")
	flag.Parse()

	cfg, err := config.Load(*path)
	if err != nil {
		log.Fatalf("konfigurasi: %v", err)
	}
	// Android tidak punya /etc/resolv.conf, jadi DNS ditentukan sendiri.
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, cfg.DNS)
	}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := (&tunnel.Tunnel{Cfg: cfg, KnownHost: *known}).Run(ctx); err != nil {
		log.Fatal(err)
	}
}
