#!/bin/sh
# Simulasi update tanpa reboot dengan folder tiruan.
set -e
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export KS_DATA=$T/data KS_LIVE=$T/live
mkdir -p "$KS_LIVE/webroot" "$T/new/webroot" "$KS_DATA"
echo "riwayat lama" > "$KS_DATA/ksd.log"; echo "cadangan lama" > "$KS_DATA/ksd.log.1"
M=module
cp -r $M/. "$T/new/"
# modul lama: ksctl tiruan yang mengaku jalan dan mencatat panggilan
printf '#!/bin/sh\n[ "$1" = status ] && { echo jalan; exit 0; }\necho "lama $1" >> "%s/calls"\n' "$T" > "$KS_LIVE/ksctl"
echo lama > "$KS_LIVE/ksd"; echo lama > "$KS_LIVE/webroot/index.html"
# ksctl baru tiruan
printf '#!/bin/sh\necho "baru $1" >> "%s/calls"\n' "$T" > "$T/new/ksctl"
echo baru > "$T/new/ksd"
ARCH=arm64 MODPATH=$T/new
set_perm() { :; }; ui_print() { echo "$*"; }; abort() { echo "$*"; exit 1; }
. "$M/customize.sh"
grep -q baru "$KS_LIVE/ksd" || { echo "GAGAL ksd tidak diganti"; exit 1; }
grep -q "Kang Suntik" "$KS_LIVE/webroot/index.html" || { echo "GAGAL webroot"; exit 1; }
[ "$(cat "$T/calls")" = "lama stop
baru start" ] || { echo "GAGAL urutan: $(cat "$T/calls")"; exit 1; }
[ "$(cat "$KS_DATA/ksd.log.1")" = "riwayat lama" ] || { echo "GAGAL log lama tidak diarsipkan"; exit 1; }
[ ! -s "$KS_DATA/ksd.log" ] || { echo "GAGAL log baru harus kosong"; exit 1; }
ls "$KS_LIVE" | grep -q '\.new' && { echo "GAGAL sisa .new"; exit 1; }
echo "LULUS update tanpa reboot"
