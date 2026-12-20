#!/bin/sh
# ksctl ping dan logtail (log langsung) dengan data tiruan.
set -e
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export KS_DATA=$T/data
mkdir -p "$KS_DATA"
cp -r module "$T/mod"
K="sh $T/mod/ksctl"
fail() { echo "GAGAL $1"; exit 1; }

# --- peringatan config di status ---
$K status | grep -q 'PERINGATAN config' && fail "tanpa berkas notice tidak boleh ada peringatan"
echo "kunci \"remote_dn\" tidak dikenal" > "$KS_DATA/notice"
$K status | grep -q 'PERINGATAN config: kunci "remote_dn" tidak dikenal' || fail "status harus memuat peringatan config"
rm -f "$KS_DATA/notice"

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

# --- uji baterai ---
P=$T/proc; B=$T/bat; mkdir -p "$P/4242" "$B"
echo ksd > "$P/4242/cmdline"
mkproc() { # $1=utime $2=stime $3=voluntary $4=nonvoluntary
  echo "4242 (ksd) S 1 1 1 0 -1 0 0 0 0 0 $1 $2 0 0 20 0 8 0 777 0 0" > "$P/4242/stat"
  printf 'VmRSS:\t   20480 kB\nvoluntary_ctxt_switches:\t%s\nnonvoluntary_ctxt_switches:\t%s\n' "$3" "$4" > "$P/4242/status"
}
echo 4242 > "$KS_DATA/ksd.pid"
export KS_PROCFS=$P KS_BATDIR=$B
echo 90 > "$B/capacity"; echo 4000000 > "$B/charge_counter"; echo Discharging > "$B/status"; echo 300 > "$B/temp"
$K battery show | grep -q "Belum ada uji baterai" || fail "battery show tanpa mulai"
mkproc 100 50 1000 500
$K battery start | grep -q "dimulai" || fail "battery start"
sleep 2
mkproc 220 80 1400 600; echo 88 > "$B/capacity"; echo 3880000 > "$B/charge_counter"
OUT=$($K battery show)
echo "$OUT" | grep -q "90% -> 88% (-2%)" || fail "battery persen: $OUT"
echo "$OUT" | grep -q "Muatan terpakai: 120 mAh" || fail "battery mAh: $OUT"
echo "$OUT" | grep -q "CPU daemon: 1,50 dtk" || fail "battery cpu: $OUT"
echo "$OUT" | grep -q "Bangun daemon.*: 500 total" || fail "battery bangun: $OUT"
echo "$OUT" | grep -q "Memori daemon: 20 MB" || fail "battery memori: $OUT"
echo Charging > "$B/status"
$K battery show | grep -q "PERHATIAN: HP sempat diisi" || fail "battery charging"
echo Discharging > "$B/status"
mkproc 10 5 10 5; sed -i 's/ 777 / 999 /' "$P/4242/stat"
$K battery show | grep -q "dimulai ulang" || fail "battery restart daemon"
$K battery stop >/dev/null; [ ! -f "$KS_DATA/battery.snap" ] || fail "battery stop"
$K battery lain >/dev/null 2>&1 && fail "argumen battery asing"
unset KS_PROCFS KS_BATDIR
rm -f "$KS_DATA/ksd.pid"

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
