// Package logrot membatasi ukuran file log tanpa timer atau proses tambahan:
// pemeriksaan hanya terjadi saat ada baris log yang ditulis.
package logrot

import (
	"io"
	"os"
	"sync"
)

// Writer meneruskan tulisan ke W dan memeriksa ukuran file di Path pada tulisan pertama
// lalu tiap Every byte tertulis (bawaan Max/16), bukan tiap baris, supaya hemat syscall.
// File itu juga tujuan W (stderr daemon dialihkan shell dengan >>), jadi file
// tidak diganti nama: isinya disalin ke Path+".1" lalu dikosongkan, dan mode
// append membuat tulisan berikutnya mulai dari awal file.
type Writer struct {
	Path  string
	Max   int64
	Every int64 // 0 = Max/16
	W     io.Writer

	mu    sync.Mutex
	since int64
	ready bool
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	every := w.Every
	if every <= 0 {
		every = w.Max / 16
	}
	if !w.ready || w.since >= every {
		Rotate(w.Path, w.Max)
		w.ready, w.since = true, 0
	}
	w.since += int64(len(p))
	w.mu.Unlock()
	return w.W.Write(p)
}

// Rotate menyalin file yang lebih besar dari max byte ke path+".1" (menimpa
// cadangan lama), lalu mengosongkan file aslinya. File yang tidak ada atau
// belum melewati batas dibiarkan.
func Rotate(path string, max int64) {
	st, err := os.Stat(path)
	if err != nil || st.Size() <= max {
		return
	}
	if b, err := os.ReadFile(path); err == nil {
		tmp := path + ".1.tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			os.Rename(tmp, path+".1")
		}
	}
	os.Truncate(path, 0)
}
