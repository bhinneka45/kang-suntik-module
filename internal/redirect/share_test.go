//go:build linux

package redirect

import (
	"context"
	"fmt"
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
