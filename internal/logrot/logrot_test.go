package logrot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateDibawahBatas(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ksd.log")
	os.WriteFile(p, []byte("sedikit"), 0o600)
	Rotate(p, 100)
	if b, _ := os.ReadFile(p); string(b) != "sedikit" {
		t.Fatalf("file tidak boleh berubah: %q", b)
	}
	if _, err := os.Stat(p + ".1"); err == nil {
		t.Fatal("cadangan tidak boleh dibuat")
	}
	Rotate(filepath.Join(t.TempDir(), "tidak-ada"), 1) // tidak boleh panik
}

func TestRotateMenyimpanCadangan(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ksd.log")
	old := strings.Repeat("a", 100)
	os.WriteFile(p, []byte(old), 0o600)
	Rotate(p, 50)
	if st, _ := os.Stat(p); st.Size() != 0 {
		t.Fatalf("log harus dikosongkan, ukuran %d", st.Size())
	}
	if b, _ := os.ReadFile(p + ".1"); string(b) != old {
		t.Fatalf("cadangan salah: %q", b)
	}
}

// Meniru stderr daemon: file dibuka mode append oleh pihak lain (shell), lalu
// penulis memeriksa ukuran sebelum tiap baris.
func TestWriterAppend(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ksd.log")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := &Writer{Path: p, Max: 10, Every: 1, W: f}
	w.Write([]byte("baris-pertama-panjang\n"))
	w.Write([]byte("baris-kedua\n"))
	if b, _ := os.ReadFile(p); string(b) != "baris-kedua\n" {
		t.Fatalf("log sekarang: %q", b)
	}
	if b, _ := os.ReadFile(p + ".1"); string(b) != "baris-pertama-panjang\n" {
		t.Fatalf("cadangan: %q", b)
	}
}

// Pemeriksaan hanya pada tulisan pertama dan tiap Every byte, bukan tiap baris.
func TestWriterTidakMemeriksaTiapBaris(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ksd.log")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := &Writer{Path: p, Max: 10, Every: 1000, W: f}
	w.Write([]byte("satu-dua-tiga\n")) // pemeriksaan pertama: file masih kosong
	w.Write([]byte("empat-lima-enam\n"))
	if _, err := os.Stat(p + ".1"); err == nil {
		t.Fatal("belum waktunya memeriksa, cadangan tidak boleh ada")
	}
	w.Write([]byte(strings.Repeat("x", 1000) + "\n")) // melewati Every
	w.Write([]byte("akhir\n"))
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Fatal("setelah Every byte, log harus dirotasi")
	}
}
