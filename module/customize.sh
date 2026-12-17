[ "$ARCH" = "arm64" ] || abort "! Hanya mendukung arm64"
DATA=/data/adb/kang-suntik
mkdir -p "$DATA"
chmod 700 "$DATA"
[ -f "$DATA/config.json" ] || cp "$MODPATH/config.example.json" "$DATA/config.json"
chmod 600 "$DATA/config.json"
set_perm "$MODPATH/ksd" 0 0 0755
set_perm "$MODPATH/ksctl" 0 0 0755
set_perm "$MODPATH/fw.sh" 0 0 0755
set_perm "$MODPATH/notify.sh" 0 0 0755
