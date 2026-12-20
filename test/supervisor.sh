#!/bin/sh
# Uji pengawas daemon dengan ksd tiruan: jalan ulang saat mati diam-diam, berhenti saat dihentikan,
# dan menyerah (melepas aturan jaringan) bila terus mati.
set -e
T=$(mktemp -d)
cleanup() {
  s=$?
  if [ -f "$T/data/supervisor.pid" ]; then kill "$(cat "$T/data/supervisor.pid")" 2>/dev/null; fi
  rm -rf "$T"
  exit $s
}
trap cleanup EXIT
export KS_DATA=$T/data KT=$T KS_RESTART_DELAY=1
M=$T/mod; mkdir -p "$M" "$KS_DATA"
cp module/ksctl module/supervise.sh "$M/"
cat > "$M/ksd" <<'F'
#!/bin/sh
[ "$1" = -check ] && exit 0
n=$(cat "$KT/runs" 2>/dev/null || echo 0); echo $((n+1)) > "$KT/runs"
case "$(cat "$KT/behave")" in
  die1) if [ "$n" -eq 0 ]; then sleep 2; exit 137; fi ;;
  crash) sleep 2; exit 1 ;;
esac
trap 'exit 0' TERM
while :; do sleep 1 & wait $!; done
F
printf '#!/bin/sh\necho "fw $*" >> "$KT/fwcalls"\n' > "$M/fw.sh"
printf '#!/bin/sh\necho "notify $*" >> "$KT/fwcalls"\n' > "$M/notify.sh"
chmod 755 "$M/ksd" "$M/fw.sh" "$M/notify.sh"
K="sh $M/ksctl"
fail() { echo "GAGAL $1"; tail -n 15 "$KS_DATA/ksd.log" 2>/dev/null; exit 1; }
wait_for() { i=0; while [ $i -lt "$2" ]; do eval "$1" && return 0; sleep 1; i=$((i+1)); done; return 1; }

# 1. daemon mati (137) -> dijalankan ulang
echo die1 > "$T/behave"; echo 0 > "$T/runs"
$K start >/dev/null
wait_for '[ "$(cat "$T/runs")" -ge 2 ]' 12 || fail "daemon tidak dijalankan ulang"
grep -q "dijalankan ulang" "$KS_DATA/ksd.log" || fail "log tidak mencatat jalan ulang"
$K status | head -n 1 | grep -q jalan || fail "status harus jalan setelah jalan ulang"

# 2. ksctl stop -> tidak dijalankan lagi
$K stop >/dev/null
sleep 3
r=$(cat "$T/runs")
sleep 3
[ "$(cat "$T/runs")" = "$r" ] || fail "daemon dijalankan lagi setelah stop"
[ ! -f "$KS_DATA/supervisor.pid" ] || fail "supervisor.pid tersisa"
$K status | head -n 1 | grep -q berhenti || fail "status harus berhenti setelah stop"

# 3. mati terus -> pengawas menyerah dan melepas aturan jaringan
echo crash > "$T/behave"; echo 0 > "$T/runs"; : > "$T/fwcalls"
KS_RESTART_DELAY=0 $K start >/dev/null
wait_for 'grep -q menyerah "$KS_DATA/ksd.log"' 30 || fail "pengawas tidak menyerah"
[ "$(cat "$T/runs")" = 5 ] || fail "seharusnya 5 percobaan, dapat $(cat "$T/runs")"
tail -n 3 "$T/fwcalls" | grep -q "notify failed" || fail "notifikasi gagal belum dikirim"
grep -q "fw down" "$T/fwcalls" || fail "aturan jaringan belum dilepas"
[ ! -f "$KS_DATA/supervisor.pid" ] || fail "supervisor.pid tersisa setelah menyerah"
echo "LULUS pengawas daemon"
