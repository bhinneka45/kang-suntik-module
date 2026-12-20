[ "$ARCH" = "arm64" ] || abort "! Hanya mendukung arm64"
DATA=${KS_DATA:-/data/adb/kang-suntik}
LIVE=${KS_LIVE:-/data/adb/modules/kang_suntik}
mkdir -p "$DATA"
chmod 700 "$DATA"
[ -f "$DATA/config.json" ] || cp "$MODPATH/config.example.json" "$DATA/config.json"
chmod 600 "$DATA/config.json"
for f in ksd ksctl fw.sh notify.sh dns.sh supervise.sh; do set_perm "$MODPATH/$f" 0 0 0755; done

# Update tanpa reboot: bila modul lama sudah terpasang, file baru langsung
# disalin ke folder aktif lalu daemon dijalankan ulang jika sedang hidup.
# (Pada reboot KernelSU menimpa folder itu dengan file yang sama.)
if [ -f "$LIVE/ksctl" ]; then
  RUN=0
  sh "$LIVE/ksctl" status 2>/dev/null | head -n 1 | grep -q jalan && RUN=1
  [ "$RUN" = 1 ] && { ui_print "- Menghentikan versi lama"; sh "$LIVE/ksctl" stop >/dev/null 2>&1; }
  # Log versi lama disimpan sebagai ksd.log.1 (menimpa cadangan sebelumnya) dan log baru dimulai kosong.
  if [ -s "$DATA/ksd.log" ]; then
    cp "$DATA/ksd.log" "$DATA/ksd.log.1" 2>/dev/null && : > "$DATA/ksd.log"
  fi
  ui_print "- Menyalin file ke modul aktif"
  OK=1
  for f in ksd ksctl fw.sh notify.sh dns.sh supervise.sh service.sh uninstall.sh module.prop; do
    # Salin ke nama sementara lalu ganti nama, agar ksd yang terbuka tidak bentrok.
    cp "$MODPATH/$f" "$LIVE/$f.new" && mv -f "$LIVE/$f.new" "$LIVE/$f" || OK=0
  done
  for f in ksd ksctl fw.sh notify.sh dns.sh supervise.sh service.sh; do chmod 755 "$LIVE/$f"; done
  rm -rf "$LIVE/webroot.new"
  cp -r "$MODPATH/webroot" "$LIVE/webroot.new" && rm -rf "$LIVE/webroot" && mv "$LIVE/webroot.new" "$LIVE/webroot" || OK=0
  if [ "$OK" != 1 ]; then
    ui_print "! Penyalinan gagal; selesaikan dengan reboot"
  elif [ "$RUN" = 1 ]; then
    ui_print "- Menjalankan versi baru"
    sh "$LIVE/ksctl" start >/dev/null 2>&1 || ui_print "! Gagal jalan; lihat log. Internet dipulihkan (ksctl stop)"
  fi
  [ "$OK" = 1 ] && ui_print "- Selesai tanpa reboot"
fi
