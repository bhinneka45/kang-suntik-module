# Kang Suntik

Modul KernelSU: tunnel SSH dengan payload dan remote proxy, tanpa aplikasi.

## Tahapan
- [x] 1. Mesin koneksi (payload, proxy, SSH, SOCKS5 lokal, sambung ulang)
- [x] 2. Seluruh trafik HP lewat tunnel (iptables, DNS, anti-bocor)
- [x] 3. WebUI KernelSU dan notifikasi
- [x] 4. Hotspot, ping otomatis, uji baterai (hotspot menunggu uji lebih lanjut di HP)

## Pakai
1. Pasang zip dari [Releases](../../releases/latest) (update berikutnya muncul langsung di KernelSU > Modul > Perbarui), tanpa reboot.
2. Isi `/data/adb/kang-suntik/config.json`.
3. `su -c "/data/adb/modules/kang_suntik/ksctl start"` (juga: `stop`, `status`, `log`).

Tombol **Salin laporan lengkap** di WebUI (atau `ksctl report`) menyusun status, config tersamar, diagnosa terakhir, dan log untuk dibagikan.

## Kalau aplikasi tidak bisa online
1. Tekan **Mulai**, tunggu status Tersambung.
2. Tekan **Uji jalur aplikasi**: menguji DNS dan HTTP lewat jalur yang sama dengan aplikasi (termasuk alamat pengecek internet Android) dan menampilkan jumlah paket yang sampai ke daemon.
3. Tekan **Salin laporan lengkap**: memuat hasil uji itu, statistik daemon, status validasi jaringan Android, pengaturan DNS pribadi, dan rute. Tempel di chat.

Kontrol juga lewat WebUI: KernelSU > Modul > Kang Suntik > buka. Notifikasi muncul saat status berubah (tersambung, gagal, dimatikan).

## Perilaku jaringan
- TCP aplikasi dan DNS lewat tunnel. UDP lain (termasuk QUIC, telepon/game berbasis UDP) dan IPv6 ditolak.
- Kalau daemon mati sendiri (mis. dibunuh sistem), pengawas menjalankannya lagi otomatis; bila terus mati lima kali berturut-turut, pengawas menyerah dan melepas aturan jaringan agar internet pulih. WebUI memberi peringatan dan tombol bila daemon mati tetapi aturan masih aktif.
- Kalau tunnel putus, internet ikut putus sampai tersambung lagi. `ksctl stop` atau reboot (setelah stop) memulihkan.
- TCP milik sistem Android (uid 1000 dan pengecek koneksi 1073) ikut lewat tunnel supaya jaringan dinilai "ada internet". UDP dan IPv6 mereka tidak disentuh.
- Tidak lewat tunnel: jaringan lokal, ping, UDP layanan sistem, radio/IMS.
- Hotspot: nyalakan "Bagikan lewat tunnel" di WebUI lalu hidupkan hotspot Android; klien ikut TCP+DNS lewat tunnel, UDP dan IPv6 mereka ditolak.

DNS lewat tunnel disimpan sesuai TTL-nya (paling lama 5 menit), pertanyaan kembar yang sedang berjalan digabung, dan bila server `remote_dns` gagal dipakai server cadangan (1.1.1.1, 8.8.8.8, atau 9.9.9.9, yang berbeda dari server utama). Laporan lengkap menyebut jumlah jawaban dari cache.

SOCKS5 lokal mati secara bawaan (tanpa sandi, jadi aplikasi apa pun di HP bisa memakainya); nyalakan dengan `"socks": true` di config bila perlu, alamatnya `listen` (hanya loopback). Peringatan config (kunci salah ketik, `listen` bukan loopback, dan sejenisnya) tampil sebagai banner di Beranda WebUI.

Pencarian alamat proxy/server memakai DNS operator yang sedang aktif lebih dulu, lalu `dns` di config, lalu cache terakhir yang berhasil. Mengisi proxy dengan alamat IP menghindari DNS sama sekali.

## Uji baterai
Di tab Alat: **Mulai uji baterai** mengambil foto keadaan (baterai, muatan, CPU dan "bangun" daemon). Setelah beberapa jam, **Lihat hasil baterai** membandingkannya dengan sekarang. Tidak ada timer atau proses tambahan, jadi pengujinya sendiri tidak memakai baterai. Cabut charger selama uji. Angka baterai milik seluruh HP; bandingkan dua uji serupa (tunnel nyala vs mati) untuk menilai modul. Lewat terminal: `ksctl battery start|show|stop`.

Jangan simpan akun SSH di repo ini.
