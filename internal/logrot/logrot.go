// Package logrot membatasi ukuran file log tanpa timer atau proses tambahan:
// pemeriksaan hanya terjadi saat ada baris log yang ditulis.
package logrot

import (
	"io"
	"os"
)

// Writer meneruskan tulisan ke W setelah memeriksa ukuran file di Path.
// File itu juga tujuan W (stderr daemon dialihkan shell dengan >>), jadi file
// tidak diganti nama: isinya disalin ke Path+".1" lalu dikosongkan, dan mode
// append membuat tulisan berikutnya mulai dari awal file.
type Writer struct {
	Path string
	Max  int64
	W    io.Writer
}

func (w *Writer) Write(p []byte) (int, error) {
	Rotate(w.Path, w.Max)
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
