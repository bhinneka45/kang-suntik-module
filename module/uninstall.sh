# Hentikan daemon dan pengawasnya (ksctl stop juga melepas aturan jaringan), lalu hapus data.
[ -f "${0%/*}/ksctl" ] && sh "${0%/*}/ksctl" stop >/dev/null 2>&1
sh "${0%/*}/fw.sh" down
rm -rf /data/adb/kang-suntik
