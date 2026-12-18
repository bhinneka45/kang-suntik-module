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
echo "OK    1. contoh diagnosa" > "$KS_DATA/diag.txt"
printf 'connected\nserver-uji\n' > "$KS_DATA/state"
for c in iptables getprop dumpsys; do printf '#!/bin/sh\nexit 1\n' > "$T/bin/$c"; chmod +x "$T/bin/$c"; done
# sed ketat: tanpa ekstensi GNU (seperti sed bawaan Android)
REALSED=$(command -v sed)
printf '#!/bin/sh\nexec %s --posix "$@"\n' "$REALSED" > "$T/bin/sed"; chmod +x "$T/bin/sed"
cp -r module "$T/mod"
OUT=$(PATH="$T/bin:$PATH" sh "$T/mod/ksctl" report)
echo "$OUT" | grep -q '^== DNS operator ==' || { echo "GAGAL judul DNS menempel ke config"; echo "$OUT"; exit 1; }
for want in "Kang Suntik 0." "== status ==" "baris-log-uji" "contoh diagnosa" "remote_dns" "disamarkan"; do
  echo "$OUT" | grep -q -- "$want" || { echo "GAGAL laporan tidak memuat: $want"; echo "$OUT"; exit 1; }
done
for secret in sandi-rahasia-123 rahasia.example bug.example 10.9.9.9; do
  echo "$OUT" | grep -q -- "$secret" && { echo "GAGAL laporan membocorkan: $secret"; exit 1; }
done
echo "LULUS laporan"
