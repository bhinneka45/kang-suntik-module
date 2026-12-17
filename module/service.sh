#!/system/bin/sh
# Jalan otomatis setelah boot hanya jika terakhir kali dalam keadaan aktif.
MODDIR=${0%/*}
until [ "$(getprop sys.boot_completed)" = "1" ]; do sleep 5; done
[ -f /data/adb/kang-suntik/enabled ] && sh "$MODDIR/ksctl" start
