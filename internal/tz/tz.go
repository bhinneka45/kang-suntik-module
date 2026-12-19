// Paket tz menyamakan jam log dengan jam sistem HP. Android tidak punya
// /etc/localtime, jadi program Go bawaannya memakai UTC.
package tz

import (
	"os/exec"
	"strings"
	"time"
	_ "time/tzdata" // data zona waktu ikut di biner, tidak bergantung pada HP
)

// Name membaca zona waktu yang dipilih di pengaturan Android.
func Name() string {
	b, _ := exec.Command("getprop", "persist.sys.timezone").Output()
	return strings.TrimSpace(string(b))
}

// Apply menjadikan zona itu sebagai zona lokal (name kosong = baca dari sistem).
// Mengembalikan nama zona yang dipakai.
func Apply(name string) (string, error) {
	if name == "" {
		name = Name()
	}
	if name == "" {
		return "UTC", nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return "UTC", err
	}
	time.Local = loc
	return name, nil
}
