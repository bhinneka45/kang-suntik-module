#!/system/bin/sh
# Pengawas daemon. Pemakaian: supervise.sh <ksd> <modul> <gid> <file-pid> <log> <folder-data> [-share]
# Menjalankan ksd, lalu menjalankannya lagi bila mati bukan karena dihentikan (mis. dibunuh sistem),
# sebab aturan jaringan yang memblokir tetap terpasang dan internet mati selama daemon tidak ada.
# Dihentikan dengan SIGTERM (ksctl stop). Bila daemon mati lima kali berturut-turut dalam waktu
# singkat, pengawas menyerah dan melepas aturan jaringan supaya internet pulih.
KSD=$1; MOD=$2; GID=$3; PIDF=$4; LOG=$5; DATA=$6; SHARE=$7
BASE=${KS_RESTART_DELAY:-5}
p=0; sp=0

logline() { echo "$(date "+%Y/%m/%d %H:%M:%S") $*" >> "$LOG"; }

stopall() {
  if [ "$sp" -gt 0 ]; then kill "$sp" 2>/dev/null; fi
  if [ "$p" -gt 0 ]; then
    kill "$p" 2>/dev/null; wait "$p" 2>/dev/null; c=$?
    logline "ksd berhenti (kode $c; 137=dibunuh sistem, 129=HUP, 143=dihentikan)"
  fi
  rm -f "$DATA/supervisor.pid"
  exit 0
}
trap stopall TERM INT
echo $$ > "$DATA/supervisor.pid"

n=0; first=1
while :; do
  # shellcheck disable=SC2086
  "$KSD" -mod "$MOD" -gid "$GID" -transparent $SHARE >> "$LOG" 2>&1 </dev/null &
  p=$!
  echo "$p" > "$PIDF"
  [ "$first" = 1 ] || sh "$MOD/ksctl" cgroupfix "$p" >/dev/null 2>&1
  first=0
  t0=$(date +%s)
  wait "$p"; c=$?
  p=0
  logline "ksd berhenti (kode $c; 137=dibunuh sistem, 129=HUP, 143=dihentikan)"
  case $c in 0|143) rm -f "$DATA/supervisor.pid"; exit 0 ;; esac
  if [ $(( $(date +%s) - t0 )) -lt 10 ]; then n=$((n + 1)); else n=0; fi
  if [ "$n" -ge 5 ]; then
    logline "ksd terus mati (5 kali berturut-turut dalam waktu singkat): pengawas menyerah dan melepas aturan jaringan agar internet pulih"
    sh "$MOD/fw.sh" down >> "$LOG" 2>&1
    sh "$MOD/notify.sh" failed "ksd terus mati; lihat log" >/dev/null 2>&1
    rm -f "$PIDF" "$DATA/supervisor.pid"
    exit 1
  fi
  d=$BASE; [ "$n" -gt 0 ] && d=$((BASE * n)); [ "$d" -gt 60 ] && d=60
  logline "ksd dijalankan ulang dalam $d dtk"
  sleep "$d" & sp=$!
  wait "$sp"; sp=0
done
