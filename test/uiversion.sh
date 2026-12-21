#!/bin/sh
# Versi di tampilan (UIV di index.html) harus sama dengan versi di module.prop,
# kalau tidak WebUI menampilkan peringatan "tampilan lama" padahal tidak ada yang lama.
V=$(grep '^version=' module/module.prop | cut -d= -f2)
U=$(sed -n 's/^const UIV="\([^"]*\)";.*/\1/p' module/webroot/index.html)
if [ -z "$V" ] || [ "$V" != "$U" ]; then
  echo "GAGAL versi tampilan ($U) berbeda dari module.prop ($V): ubah UIV di module/webroot/index.html"
  exit 1
fi
echo "LULUS versi tampilan $U sama dengan module.prop"
