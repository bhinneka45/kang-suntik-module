#!/bin/sh
# Pemeriksaan keamanan skrip: alamat ping tidak bisa menjalankan perintah, notifikasi tanpa alamat server.
set -e
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
export KS_DATA=$T/data
mkdir -p "$KS_DATA" "$T/bin"
cp -r module "$T/mod"
cd "$T"

# --- ksctl ping set ---
K="sh $T/mod/ksctl"
$K ping set 'http://contoh.test/x?a=1&b=2' 30 >/dev/null || { echo "GAGAL alamat dengan & ditolak"; exit 1; }
grep -qF 'target=http://contoh.test/x?a=1&b=2' "$KS_DATA/ping.conf" || { echo "GAGAL alamat dengan & tidak tersimpan utuh"; exit 1; }
for bad in 'http://a/#x' 'http://a/;id' 'http://a/$(id)' 'http://a/`id`' 'http://a/ b' 'http://a/|x' 'http://a/>y'; do
  if $K ping set "$bad" 30 >/dev/null 2>&1; then echo "GAGAL alamat berbahaya diterima: $bad"; exit 1; fi
done
# Seperti WebUI: argumen dikutip, jadi & tidak memecah perintah. "pwned" adalah perintah pancingan.
printf '#!/bin/sh\ntouch %s/dibuat\n' "$T" > "$T/bin/pwned"; chmod +x "$T/bin/pwned"
PATH="$T/bin:$PATH" sh -c "$K ping set 'http://a/&pwned&' 30" >/dev/null
sleep 1
[ ! -e "$T/dibuat" ] || { echo "GAGAL perintah di dalam alamat ikut jalan"; exit 1; }
# Tanpa kutip (cara lama WebUI) perintah itu memang akan jalan; ini bukti kutipan perlu.
PATH="$T/bin:$PATH" sh -c "$K ping set http://a/&pwned& 30" >/dev/null 2>&1 || true
sleep 1
[ -e "$T/dibuat" ] || { echo "GAGAL pembanding tanpa kutip tidak menjalankan pancingan (tes tidak bermakna)"; exit 1; }
rm -f "$T/dibuat"
echo "LULUS alamat ping"

# --- notify.sh ---
printf '#!/bin/sh\nfor a in "$@"; do echo "$a"; done > %s/notif\n' "$T" > "$T/bin/cmd"; chmod +x "$T/bin/cmd"
PATH="$T/bin:$PATH" sh "$T/mod/notify.sh" connected "server-rahasia.example:80"
grep -q "rahasia" "$T/notif" && { echo "GAGAL notifikasi tersambung memuat alamat server"; exit 1; }
PATH="$T/bin:$PATH" sh "$T/mod/notify.sh" failed "banner SSH tidak diterima (balasan: \"HTTP/1.1 302 Found\"): EOF [ke 203.0.113.9:80]"
grep -q "203.0.113" "$T/notif" && { echo "GAGAL notifikasi gagal memuat IP"; cat "$T/notif"; exit 1; }
grep -q "HTTP/1.1 302 Found" "$T/notif" || { echo "GAGAL notifikasi gagal kehilangan isi"; cat "$T/notif"; exit 1; }
PATH="$T/bin:$PATH" sh "$T/mod/notify.sh" failed "dial tcp 198.51.100.7:443: timeout"
grep -q "198.51.100.7" "$T/notif" && { echo "GAGAL IP telanjang di notifikasi"; exit 1; }
echo "LULUS notifikasi"
