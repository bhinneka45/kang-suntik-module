package pinger

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	s := Parse("on=1\ntarget=http://a.test/x\ninterval=0\n")
	if !s.On || s.Target != "http://a.test/x" || s.Interval != DefaultInterval {
		t.Fatalf("%+v", s)
	}
	d := Parse("")
	if d.On || d.Target != DefaultTarget || d.Interval != DefaultInterval {
		t.Fatalf("%+v", d)
	}
}

func srv(t *testing.T) (*httptest.Server, func(string) (net.Conn, error)) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	t.Cleanup(s.Close)
	addr := strings.TrimPrefix(s.URL, "http://")
	return s, func(string) (net.Conn, error) { return net.Dial("tcp", addr) } // abaikan nama, sambung ke server uji
}

func TestOnce(t *testing.T) {
	_, dial := srv(t)
	d, code, err := Once(context.Background(), "http://www.google.com/generate_204", dial)
	if err != nil || code != 204 || d <= 0 {
		t.Fatal(d, code, err)
	}
	if _, _, err := Once(context.Background(), "ftp://x", dial); err == nil {
		t.Fatal("skema salah seharusnya ditolak")
	}
}

func TestRunNyalaMati(t *testing.T) {
	_, dial := srv(t)
	var mu sync.Mutex
	set := Settings{On: true, Target: "http://x.test/", Interval: 20 * time.Millisecond}
	var got []Result
	reload := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		Run(ctx, func() Settings { mu.Lock(); defer mu.Unlock(); return set }, dial,
			func(r Result) { mu.Lock(); got = append(got, r); mu.Unlock() }, func(string, ...any) {}, reload)
		close(done)
	}()
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	n := len(got)
	set.On = false
	mu.Unlock()
	reload <- struct{}{}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	n2 := len(got)
	ok := n >= 3 && got[n-1].OK && got[n-1].OKN == n && len(got[n-1].Hist) == n
	mu.Unlock()
	if !ok {
		t.Fatalf("hasil: %d", n)
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	n3 := len(got)
	mu.Unlock()
	if n3 != n2 {
		t.Fatalf("ping berlanjut setelah dimatikan: %d -> %d", n2, n3)
	}
	cancel()
	<-done
}

func TestGagal(t *testing.T) {
	dial := func(string) (net.Conn, error) { return nil, net.ErrClosed }
	var r Result
	ctx, cancel := context.WithCancel(context.Background())
	go Run(ctx, func() Settings { return Settings{On: true, Target: "http://x.test/", Interval: time.Hour} },
		dial, func(x Result) { r = x; cancel() }, func(string, ...any) {}, nil)
	<-ctx.Done()
	time.Sleep(50 * time.Millisecond)
	if r.OK || r.Err == "" || r.MS != -1 {
		t.Fatalf("%+v", r)
	}
}

func TestCatatSemuaMulaiLimaDetik(t *testing.T) {
	for iv, want := range map[time.Duration]bool{time.Second: false, 4900 * time.Millisecond: false, 5 * time.Second: true, 15 * time.Second: true} {
		if catatSemua(iv) != want {
			t.Errorf("interval %v: catatSemua=%v, seharusnya %v", iv, !want, want)
		}
	}
}

func TestPingRapatMencatatSatuBarisCatatan(t *testing.T) {
	_, dial := srv(t)
	var mu sync.Mutex
	var lines []string
	reload := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Run(ctx, func() Settings { return Settings{On: true, Target: "http://x.test/", Interval: 20 * time.Millisecond} }, dial,
		func(Result) {}, func(f string, a ...any) { mu.Lock(); lines = append(lines, fmt.Sprintf(f, a...)); mu.Unlock() }, reload)
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	n := 0
	for _, l := range lines {
		if strings.Contains(l, "ping rapat") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("catatan ping rapat harus tepat 1 baris, dapat %d: %q", n, lines)
	}
}
