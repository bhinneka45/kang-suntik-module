# Kang Suntik

Modul KernelSU: tunnel SSH dengan payload dan remote proxy, tanpa aplikasi.

## Tahapan
- [x] 1. Mesin koneksi (payload, proxy, SSH, SOCKS5 lokal, sambung ulang)
- [x] 2. Seluruh trafik HP lewat tunnel (iptables, DNS, anti-bocor)
- [x] 3. WebUI KernelSU dan notifikasi
- [ ] 4. Hotspot, ping otomatis, uji baterai

## Pakai
1. Unduh artifact `kang-suntik-module` dari tab Actions, pasang di KernelSU, reboot.
2. Isi `/data/adb/kang-suntik/config.json`.
3. `su -c "/data/adb/modules/kang_suntik/ksctl start"` (juga: `stop`, `status`, `log`).

Tombol **Salin laporan lengkap** di WebUI (atau `ksctl report`) menyusun status, config tersamar, diagnosa terakhir, dan log untuk dibagikan.

Kontrol juga lewat WebUI: KernelSU > Modul > Kang Suntik > buka. Notifikasi muncul saat status berubah (tersambung, gagal, dimatikan).

## Perilaku jaringan
- TCP aplikasi dan DNS lewat tunnel. UDP lain (termasuk QUIC, telepon/game berbasis UDP) dan IPv6 ditolak.
- Kalau tunnel putus, internet ikut putus sampai tersambung lagi. `ksctl stop` atau reboot (setelah stop) memulihkan.
- Tidak lewat tunnel: jaringan lokal, ping, layanan sistem selain DNS, radio/IMS.
- Hotspot belum lewat tunnel (tahap 4).

Pencarian alamat proxy/server memakai DNS operator yang sedang aktif lebih dulu, lalu `dns` di config, lalu cache terakhir yang berhasil. Mengisi proxy dengan alamat IP menghindari DNS sama sekali.

Jangan simpan akun SSH di repo ini.
