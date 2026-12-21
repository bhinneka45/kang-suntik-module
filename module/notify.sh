#!/system/bin/sh
# Pemakaian: notify.sh connected|failed|stopped [detail]
# Notifikasi tampil di layar kunci, jadi alamat server tidak dicantumkan; rinciannya ada di log.
case "$1" in
  connected) T="Tersambung" ; B="Trafik lewat tunnel SSH" ;;
  failed)
    # Buang "[ke alamat]" dan alamat IP dari pesan galat.
    D=$(printf '%s' "$2" | sed -e 's/ *\[ke [^]]*\]//g' -e 's/[0-9]\{1,3\}\(\.[0-9]\{1,3\}\)\{3\}\(:[0-9]\{1,5\}\)\{0,1\}/(alamat)/g')
    T="Gagal tersambung" ; B="${D:-Mencoba ulang}. Internet tertahan sampai tersambung." ;;
  stopped)   T="Dimatikan" ; B="Internet kembali normal" ;;
  *) exit 0 ;;
esac
cmd notification post -S bigtext -t "Kang Suntik: $T" ks_status "$B" >/dev/null 2>&1 || true
