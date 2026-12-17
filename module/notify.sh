#!/system/bin/sh
# Pemakaian: notify.sh connected|failed|stopped [detail]
case "$1" in
  connected) T="Tersambung" ; B="Trafik lewat ${2:-server}" ;;
  failed)    T="Gagal tersambung" ; B="${2:-Mencoba ulang}. Internet tertahan sampai tersambung." ;;
  stopped)   T="Dimatikan" ; B="Internet kembali normal" ;;
  *) exit 0 ;;
esac
cmd notification post -S bigtext -t "Kang Suntik: $T" ks_status "$B" >/dev/null 2>&1 || true
