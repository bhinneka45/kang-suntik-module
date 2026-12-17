# Kang Suntik

Modul KernelSU: tunnel SSH dengan payload dan remote proxy, tanpa aplikasi.

## Tahapan
- [x] 1. Mesin koneksi (payload, proxy, SSH, SOCKS5 lokal, sambung ulang)
- [ ] 2. Seluruh trafik HP lewat tunnel (TUN, DNS, anti-bocor)
- [ ] 3. WebUI KernelSU dan notifikasi
- [ ] 4. Hotspot, ping otomatis, uji baterai

## Pakai (tahap 1)
1. Unduh artifact `kang-suntik-module` dari tab Actions (sudah berbentuk zip), pasang di KernelSU, reboot.
2. Isi `/data/adb/kang-suntik/config.json` (akses root).
3. `su -c /data/adb/modules/kang_suntik/ksctl start`, lalu `... ksctl log`.
4. Uji SOCKS5 di `127.0.0.1:1080`.

Jangan simpan akun SSH di repo ini.
