// Paket pinger mengukur waktu tanggap lewat tunnel secara berkala. Ketika
// dimatikan tidak ada timer yang berjalan, jadi tidak memakai baterai.
package pinger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	DefaultTarget   = "http://www.google.com/generate_204"
	DefaultInterval = 30 * time.Second
	MinInterval     = 1 * time.Second
)

// Settings dibaca dari ping.conf (baris kunci=nilai) yang ditulis ksctl.
type Settings struct {
	On       bool
	Target   string
	Interval time.Duration
}

func Parse(data string) Settings {
	s := Settings{Target: DefaultTarget, Interval: DefaultInterval}
	for _, l := range strings.Split(data, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok {
			continue
		}
		switch k {
		case "on":
			s.On = v == "1"
		case "target":
			if v != "" {
				s.Target = v
			}
		case "interval":
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
				s.Interval = time.Duration(n) * time.Second
			}
		}
	}
	if s.Interval < MinInterval {
		s.Interval = MinInterval
	}
	return s
}

func Load(path string) Settings {
	b, _ := os.ReadFile(path)
	return Parse(string(b))
}

// Result adalah ping terakhir beserta ringkasan; ditulis ke ping.last sebagai JSON.
type Result struct {
	T      int64   `json:"t"`
	OK     bool    `json:"ok"`
	MS     int64   `json:"ms"`
	Code   int     `json:"code"`
	Target string  `json:"target"`
	OKN    int     `json:"okn"`
	Total  int     `json:"total"`
	Err    string  `json:"err,omitempty"`
	Hist   []int64 `json:"hist"` // 20 hasil terakhir; -1 = gagal
}

// FileOut menulis hasil ke file secara atomik.
func FileOut(path string) func(Result) {
	return func(r Result) {
		b, _ := json.Marshal(r)
		if os.WriteFile(path+".new", b, 0o600) == nil {
			os.Rename(path+".new", path)
		}
	}
}

// Once mengirim satu permintaan HTTP(S) lewat dial dan mengukur waktu sampai
// header balasan diterima. Alihan tidak diikuti.
func Once(ctx context.Context, target string, dial func(string) (net.Conn, error)) (time.Duration, int, error) {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return 0, 0, errors.New("alamat tujuan tidak valid")
	}
	cl := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				type res struct {
					c   net.Conn
					err error
				}
				ch := make(chan res, 1)
				go func() { c, err := dial(addr); ch <- res{c, err} }()
				select {
				case r := <-ch:
					return r.c, r.err
				case <-ctx.Done():
					go func() {
						if r := <-ch; r.c != nil {
							r.c.Close()
						}
					}()
					return nil, ctx.Err()
				}
			},
		},
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", target, nil)
	req.Header.Set("User-Agent", "ksd-ping")
	t0 := time.Now()
	resp, err := cl.Do(req)
	if err != nil {
		return 0, 0, err
	}
	d := time.Since(t0)
	resp.Body.Close()
	return d, resp.StatusCode, nil
}

// LogPenuh: dari interval ini ke atas, setiap hasil ping dicatat di log. Di bawahnya log
// dibatasi (kegagalan, saat pulih, dan tiap 30 hasil) supaya tidak membanjir.
const LogPenuh = 5 * time.Second

func catatSemua(iv time.Duration) bool { return iv >= LogPenuh }

// Run berjalan sampai ctx selesai. Saat Settings.On false ia hanya menunggu
// sinyal reload, tanpa timer. out dipanggil tiap hasil; logf untuk log.
func Run(ctx context.Context, load func() Settings, dial func(string) (net.Conn, error),
	out func(Result), logf func(string, ...any), reload <-chan struct{}) {
	s := load()
	var res Result
	prevOK := true
	var noted time.Duration
	for {
		var wait <-chan time.Time
		var tm *time.Timer
		if s.On {
			if !catatSemua(s.Interval) && noted != s.Interval {
				logf("ping rapat (%s): hanya sebagian hasil dicatat di log; kartu ping di Beranda tetap menampilkan semuanya", s.Interval)
			}
			noted = s.Interval
			if res.Target != s.Target {
				res = Result{Target: s.Target}
			}
			start := time.Now()
			d, code, err := Once(ctx, s.Target, dial)
			res.T, res.Total = time.Now().Unix(), res.Total+1
			res.Code, res.Err = code, ""
			if err != nil {
				res.OK, res.MS, res.Err = false, -1, err.Error()
				logf("ping %s gagal: %v", s.Target, err)
				prevOK = false
			} else {
				res.OK, res.MS = true, d.Milliseconds()
				res.OKN++
				// Interval rapat (di bawah LogPenuh) membanjiri log: catat saat pulih dan tiap 30 hasil saja.
				if catatSemua(s.Interval) || !prevOK || res.Total%30 == 1 {
					logf("ping %s: %d ms (HTTP %d)%s", s.Target, res.MS, code, map[bool]string{true: "", false: " (pulih)"}[prevOK])
				}
				prevOK = true
			}
			res.Hist = append(res.Hist, res.MS)
			if len(res.Hist) > 20 {
				res.Hist = res.Hist[len(res.Hist)-20:]
			}
			out(res)
			// Laju tetap: kurangi lama ping dari jeda, supaya interval 1 dtk benar-benar tiap detik.
			gap := s.Interval - time.Since(start)
			if gap < 0 {
				gap = 0
			}
			tm = time.NewTimer(gap)
			wait = tm.C
		}
		select {
		case <-ctx.Done():
			if tm != nil {
				tm.Stop()
			}
			return
		case <-reload:
			if tm != nil {
				tm.Stop()
			}
			s = load()
		case <-wait:
		}
	}
}
