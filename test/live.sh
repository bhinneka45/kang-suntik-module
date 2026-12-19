#!/bin/sh
# ksctl ping dan logtail (log langsung) dengan data tiruan.
set -e
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export KS_DATA=$T/data
mkdir -p "$KS_DATA"
cp -r module "$T/mod"
K="sh $T/mod/ksctl"
fail() { echo "GAGAL $1"; exit 1; }

# --- ping ---
OUT=$($K ping show)
echo "$OUT" | grep -q '^on=0$' || fail "bawaan ping harus mati"
echo "$OUT" | grep -q '^target=http://www.google.com/generate_204$' || fail "tujuan bawaan"
$K ping set https://cp.cloudflare.com/generate_204 60 >/dev/null
$K ping on >/dev/null
OUT=$($K ping show)
for w in "on=1" "target=https://cp.cloudflare.com/generate_204" "interval=60"; do
  echo "$OUT" | grep -q -F "$w" || fail "ping tidak memuat $w"
done
$K ping set http://www.google.com/generate_204 1 >/dev/null || fail "interval 1 detik harus diterima"
$K ping show | grep -q '^interval=1$' || fail "interval 1"
$K ping set https://cp.cloudflare.com/generate_204 60 >/dev/null
$K ping off >/dev/null
$K ping show | grep -q '^on=0$' || fail "ping off"
$K ping show | grep -q '^interval=60$' || fail "pengaturan hilang setelah off"
for bad in 'ftp://x 30' 'http://x;reboot 30' 'http://x/a b 30' 'http://x abc' 'http://x 0' 'http://x 99999'; do
  # shellcheck disable=SC2086
  $K ping set $bad >/dev/null 2>&1 && fail "seharusnya ditolak: $bad"
done
printf '{"t":1,"ok":true,"ms":42}' > "$KS_DATA/ping.last"
$K ping show | grep -q '^last={"t":1,"ok":true,"ms":42}$' || fail "ping.last tidak ditampilkan"

# --- hotspot ---
OUT=$($K share show); echo "$OUT" | grep -q '^hotspot: mati$' || fail "bawaan hotspot harus mati: $OUT"
$K share on >/dev/null 2>&1; [ -f "$KS_DATA/share" ] || fail "share on tidak membuat flag"
$K share show | grep -q '^hotspot: aktif$' || fail "share show aktif"
$K status | grep -q '^hotspot: aktif$' || fail "status memuat hotspot"
$K share off >/dev/null 2>&1; [ ! -f "$KS_DATA/share" ] || fail "share off"
$K share bukan >/dev/null 2>&1 && fail "argumen share asing harus ditolak"

# --- logtail ---
printf 'aaa\nbbb\n' > "$KS_DATA/ksd.log"
OUT=$($K logtail -1); [ "$(echo "$OUT" | head -n 1)" = 8 ] && echo "$OUT" | grep -q bbb || fail "logtail awal: $OUT"
OUT=$($K logtail 4); [ "$(echo "$OUT" | head -n 1)" = 8 ] && [ "$(echo "$OUT" | tail -n +2)" = bbb ] || fail "logtail sebagian: $OUT"
OUT=$($K logtail 8); [ "$OUT" = 8 ] || fail "logtail tanpa log baru: $OUT"
printf 'ccc\n' >> "$KS_DATA/ksd.log"
OUT=$($K logtail 8); [ "$(echo "$OUT" | tail -n +2)" = ccc ] || fail "logtail tambahan: $OUT"
printf 'z\n' > "$KS_DATA/ksd.log"
OUT=$($K logtail 12); [ "$(echo "$OUT" | head -n 1)" = 2 ] && echo "$OUT" | grep -q z || fail "log terpotong harus dibaca dari awal: $OUT"
rm "$KS_DATA/ksd.log"
OUT=$($K logtail -1); [ "$OUT" = 0 ] || fail "log belum ada: $OUT"

# --- pekerjaan latar belakang ---
OUT=$($K job read 0); [ "$(echo "$OUT" | head -n 1)" = idle ] || fail "job awal harus idle: $OUT"
$K job start bukan-job >/dev/null 2>&1 && fail "nama job asing harus ditolak"
T0=$(date +%s)
[ "$($K job start jobtest)" = started ] || fail "job start"
[ $(( $(date +%s) - T0 )) -le 1 ] || fail "job start harus langsung kembali"
OUT=$($K job read 0); [ "$(echo "$OUT" | head -n 1)" = running ] || fail "job harus running: $OUT"
$K job start jobtest >/dev/null 2>&1 && fail "job kedua harus ditolak saat masih jalan"
sleep 3
OUT=$($K job read 0)
[ "$(echo "$OUT" | head -n 1)" = done ] && echo "$OUT" | grep -q "baris a" && echo "$OUT" | grep -q "baris b" || fail "job selesai: $OUT"
SZ=$(echo "$OUT" | sed -n 2p)
OUT=$($K job read "$SZ"); [ "$(echo "$OUT" | tr '\n' ' ')" = "done $SZ " ] || fail "job read dari akhir: $OUT"
echo "LULUS ping dan log langsung"
