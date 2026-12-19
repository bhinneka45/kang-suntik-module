package tz

import (
	"testing"
	"time"
)

func TestApply(t *testing.T) {
	old := time.Local
	defer func() { time.Local = old }()
	name, err := Apply("Asia/Jakarta")
	if err != nil || name != "Asia/Jakarta" {
		t.Fatal(name, err)
	}
	if h := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC).In(time.Local).Hour(); h != 7 {
		t.Fatalf("jam %d, seharusnya 7 (WIB)", h)
	}
	if _, err := Apply("Bukan/Zona"); err == nil {
		t.Fatal("zona salah seharusnya gagal")
	}
}
