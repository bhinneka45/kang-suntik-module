#!/bin/sh
# ksctl report dengan data tiruan: harus lengkap dan tidak membocorkan rahasia.
set -e
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export KS_DATA=$T/data
mkdir -p "$KS_DATA" "$T/bin"
printf '%s' '{
  "server": "rahasia.example:80@budi:sandi-rahasia-123",
  "payload": "GET / HTTP/1.1[crlf]Host: bug.example[crlf][crlf]",
  "proxy": "10.9.9.9:8080",
  "remote_dns": "1.1.1.1:53",
  "keepalive": 60
}' > "$KS_DATA/config.json"
echo "2026/12/18 baris-log-uji" > "$KS_DATA/ksd.log"
echo "2026/12/18 10:00:00 server rahasia.example:80 dipercaya; proxy 10.9.9.9:8080 dipakai" >> "$KS_DATA/ksd.log"
echo "2026/12/18 10:00:01 gagal tersambung: banner SSH tidak diterima [ke 203.0.113.9:80] (percobaan 1s)" >> "$KS_DATA/ksd.log"
echo "2026/12/18 10:30:14 sambungan terputus setelah 1h5m41s: read tcp 10.130.15.233:47592->104.17.74.206:80: read: software caused connection abort" >> "$KS_DATA/ksd.log"
echo "2026/12/18 10:30:16 gagal tersambung: dial tcp 104.17.70.206:80: connect: network is unreachable (percobaan 0s; ulang dalam 4s)" >> "$KS_DATA/ksd.log"
echo "OK    1. contoh diagnosa" > "$KS_DATA/diag.txt"
printf 'connected\nrahasia.example:80\n' > "$KS_DATA/state"
for c in iptables ip6tables getprop dumpsys settings ping ip; do printf '#!/bin/sh\nexit 1\n' > "$T/bin/$c"; chmod +x "$T/bin/$c"; done
# sed ketat: tanpa ekstensi GNU (seperti sed bawaan Android)
REALSED=$(command -v sed)
printf '#!/bin/sh\nexec %s --posix "$@"\n' "$REALSED" > "$T/bin/sed"; chmod +x "$T/bin/sed"
cp -r module "$T/mod"
OUT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" report)
echo "$OUT" | grep -q '^== DNS operator ==' || { echo "GAGAL judul DNS menempel ke config"; echo "$OUT"; exit 1; }
for want in "Kang Suntik 0." "== status ==" "baris-log-uji" "contoh diagnosa" "remote_dns" "disamarkan"; do
  echo "$OUT" | grep -q -- "$want" || { echo "GAGAL laporan tidak memuat: $want"; echo "$OUT"; exit 1; }
done
for secret in sandi-rahasia-123 rahasia.example bug.example 10.9.9.9 203.0.113.9 104.17.74.206 104.17.70.206 10.130.15.233; do
  echo "$OUT" | grep -q -- "$secret" && { echo "GAGAL laporan membocorkan: $secret"; exit 1; }
done
for want in "== statistik daemon ==" "== jaringan Android ==" "== uji jalur aplikasi terakhir ==" "(daemon tidak jalan)"; do
  echo "$OUT" | grep -q -F -- "$want" || { echo "GAGAL laporan tidak memuat: $want"; echo "$OUT"; exit 1; }
done
echo "$OUT" | grep -q -F "sambungan terputus setelah 1h5m41s" || { echo "GAGAL penyamaran merusak baris putus"; echo "$OUT"; exit 1; }
echo "$OUT" | grep -q -F "[ke (alamat)]" || { echo "GAGAL penanda [ke ...] tidak disamarkan"; echo "$OUT"; exit 1; }
echo "$OUT" | grep -q -F "gagal tersambung: banner SSH tidak diterima" || { echo "GAGAL penyamaran merusak isi log"; echo "$OUT"; exit 1; }
echo "LULUS laporan"

# Daemon tiruan yang menjawab SIGUSR1 dengan menulis statistik, dan ksd tiruan untuk -probe.
printf '#!/bin/sh\necho "OK    1. probe-tiruan"\n' > "$T/mod/ksd"; chmod +x "$T/mod/ksd"
sh -c 'trap "echo statistik-tiruan > $KS_DATA/stats" USR1; while :; do sleep 0.2; done' ksd &
FAKE=$!; trap 'kill $FAKE 2>/dev/null; rm -rf "$T"' EXIT
echo $FAKE > "$KS_DATA/ksd.pid"
sleep 1
# Tanpa jawaban DNS dari sistem: harus gagal dengan pesan, tanpa menggantung.
AT0=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" apptest)
echo "$AT0" | grep -q "GAGAL DNS connectivitycheck.gstatic.com" || { echo "GAGAL pesan DNS sistem"; echo "$AT0"; exit 1; }
printf '#!/bin/sh\necho "PING x (203.0.113.7) 56(84) bytes of data."\n' > "$T/bin/ping"
printf '#!/bin/sh\ncat >/dev/null; echo "HTTP/1.1 204 No Content"\n' > "$T/bin/nc"
chmod +x "$T/bin/ping" "$T/bin/nc"
AT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" apptest)
for want in "probe-tiruan" "Jalur aplikasi: LULUS" "statistik-tiruan" "OK    DNS connectivitycheck.gstatic.com -> 203.0.113.7" "OK    HTTP connectivitycheck.gstatic.com -> HTTP/1.1 204"; do
  echo "$AT" | grep -q -- "$want" || { echo "GAGAL apptest tidak memuat: $want"; echo "$AT"; exit 1; }
done
[ -s "$KS_DATA/apptest.txt" ] || { echo "GAGAL apptest.txt tidak tersimpan"; exit 1; }
OUT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" report)
for want in "statistik-tiruan" "probe-tiruan"; do
  echo "$OUT" | grep -q -- "$want" || { echo "GAGAL laporan (daemon jalan) tidak memuat: $want"; echo "$OUT"; exit 1; }
done
printf '#!/bin/sh\necho "9: tun0: <POINTOPOINT,UP,LOWER_UP> mtu 1500"\n' > "$T/bin/ip"; chmod +x "$T/bin/ip"
OUT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" status)
echo "$OUT" | grep -q "VPN lain aktif" && { echo "GAGAL tun0 sisa tanpa jaringan VPN jangan diperingatkan"; exit 1; }
printf '#!/bin/sh\necho "  TransportType: CELLULAR_VPN"\n' > "$T/bin/dumpsys"; chmod +x "$T/bin/dumpsys"
OUT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" status)
echo "$OUT" | grep -q "VPN lain aktif (tun0)" || { echo "GAGAL peringatan VPN lain"; echo "$OUT"; exit 1; }
echo "LULUS apptest"

# Bagian hotspot diringkas: aturan berhitungan 0 tidak ditampilkan, aturan yang pernah cocok tetap ada.
touch "$KS_DATA/share"
cat > "$T/bin/iptables" <<'F'
#!/bin/sh
case "$*" in
  *"-S KS_SHARE"*) echo "-A KS_SHARE -i wlan1 -p tcp -j REDIRECT"; echo "-A KS_SHARE -i swlan0 -p tcp -j REDIRECT"; echo "-A KS_SHARE -i wlan1 -p udp -j REDIRECT" ;;
  *"-L KS_SHARE"*) cat <<X
Chain KS_SHARE (1 references)
    pkts      bytes target     prot opt in     out     source               destination
       0        0 REDIRECT   tcp  --  wlan1  *       0.0.0.0/0            0.0.0.0/0            redir ports 12345
      12      900 REDIRECT   tcp  --  swlan0 *       0.0.0.0/0            0.0.0.0/0            redir ports 12345
       0        0 REDIRECT   udp  --  wlan1  *       0.0.0.0/0            0.0.0.0/0            udp dpt:53 redir ports 1053
X
  ;;
  *) exit 0 ;;
esac
F
chmod +x "$T/bin/iptables"
OUT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" report)
echo "$OUT" | grep -q "swlan0 \*       0.0.0.0/0            0.0.0.0/0            redir ports 12345" || { echo "GAGAL aturan hotspot yang pernah cocok hilang"; echo "$OUT"; exit 1; }
echo "$OUT" | grep -q "wlan1  \*" && { echo "GAGAL aturan berhitungan 0 seharusnya disembunyikan"; exit 1; }
echo "$OUT" | grep -q "(2 aturan berhitungan 0 tidak ditampilkan)" || { echo "GAGAL ringkasan aturan nol"; echo "$OUT"; exit 1; }
echo "$OUT" | grep -q "antarmuka dicakup aturan hotspot: swlan0 wlan1" || { echo "GAGAL daftar antarmuka"; echo "$OUT"; exit 1; }
echo "LULUS ringkasan hotspot"
