#!/system/bin/sh
# Pemakaian: fw.sh up <gid-daemon> | fw.sh down | fw.sh guard   (KS_SHARE=1: klien hotspot ikut ditunnel)
# guard: hanya memasang pelindung port daemon (mode hotspot), sebelum daemon dijalankan.
# TCP dan DNS dibelokkan ke daemon (KS_DNS_DIRECT=1: DNS dibiarkan langsung); UDP lain dan IPv6 ditolak agar tidak bocor.
TCP_PORT=12345
DNS_PORT=1053
# UID yang tidak disentuh: 1001 = radio (IMS/telepon).
SKIP_UIDS=${KS_SKIP_UIDS:-1001}
# Yang dipaksa: root (termasuk DNS milik sistem) dan aplikasi.
UIDS="0 10000-2147483647"
# TCP-nya saja untuk 1000 (system) dan 1073 (network_stack): pengecekan
# "internet jalan?" milik Android harus lewat tunnel agar jaringan dianggap valid.
TCP_UIDS="0 1000 1073 10000-2147483647"
PRIVATE4="0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/4 255.255.255.255/32"
PRIVATE6="::1/128 fe80::/10 fc00::/7 ff00::/8"
# Hotspot (KS_SHARE=1): klien yang masuk lewat antarmuka tethering ikut ditunnel. wlan0 sengaja
# tidak ada: itu antarmuka Wi-Fi HP sendiri. Nama bisa diganti lewat KS_SHARE_IFS.
SHARE_IFS=${KS_SHARE_IFS:-"wlan1 wlan2 ap0 swlan0 softap0 rndis0 rndis1 ncm0 bt-pan eth1 usb0"}

ip4() { iptables -w 5 "$@"; }
ip6() { ip6tables -w 5 "$@"; }

unhook() { # $1=perintah $2=tabel $3=chain
  while $1 -t "$2" -D OUTPUT -j "$3" 2>/dev/null; do :; done
  $1 -t "$2" -F "$3" 2>/dev/null
  $1 -t "$2" -X "$3" 2>/dev/null
}

unhook_in() { # $1=perintah $2=tabel $3=chain induk $4=chain kita
  while $1 -t "$2" -D "$3" -j "$4" 2>/dev/null; do :; done
  $1 -t "$2" -F "$4" 2>/dev/null
  $1 -t "$2" -X "$4" 2>/dev/null
}

down() {
  unhook_in ip4 nat PREROUTING KS_SHARE
  unhook_in ip4 filter FORWARD KS_FWD
  unhook_in ip4 filter INPUT KS_IN
  unhook_in ip6 filter FORWARD KS_FWD
  unhook ip4 nat KS_NAT
  unhook ip4 filter KS_OUT
  unhook ip6 nat KS_NAT
  unhook ip6 filter KS_OUT
  return 0
}

exempt() { # $1=perintah $2=tabel $3=chain $4=gid
  $1 -t "$2" -A "$3" -m owner --gid-owner "$4" -j RETURN || return 1
  for u in $SKIP_UIDS; do
    $1 -t "$2" -A "$3" -m owner --uid-owner "$u" -j RETURN || return 1
  done
}

up4() {
  ip4 -t nat -N KS_NAT && exempt ip4 nat KS_NAT "$1" || return 1
  # DNS lebih dulu: server DNS operator sering beralamat privat.
  if [ "$KS_DNS_DIRECT" = 1 ]; then
    # Mode langsung: DNS sistem ke server operator tidak disentuh.
    ip4 -t nat -A KS_NAT -p udp --dport 53 -j RETURN || return 1
    ip4 -t nat -A KS_NAT -p tcp --dport 53 -j RETURN || return 1
  else
    ip4 -t nat -A KS_NAT -p udp --dport 53 -j REDIRECT --to-ports $DNS_PORT || return 1
    ip4 -t nat -A KS_NAT -p tcp --dport 53 -j REDIRECT --to-ports $DNS_PORT || return 1
  fi
  for n in $PRIVATE4; do ip4 -t nat -A KS_NAT -d "$n" -j RETURN || return 1; done
  for u in $TCP_UIDS; do
    ip4 -t nat -A KS_NAT -p tcp -m owner --uid-owner "$u" -j REDIRECT --to-ports $TCP_PORT || return 1
  done

  ip4 -N KS_OUT && ip4 -A KS_OUT -d 127.0.0.0/8 -j RETURN && exempt ip4 filter KS_OUT "$1" || return 1
  for n in $PRIVATE4; do ip4 -A KS_OUT -d "$n" -j RETURN || return 1; done
  if [ "$KS_DNS_DIRECT" = 1 ]; then
    ip4 -A KS_OUT -p udp --dport 53 -j RETURN && ip4 -A KS_OUT -p tcp --dport 53 -j RETURN || return 1
  fi
  for u in $TCP_UIDS; do
    # Koneksi TCP lama (dibuat sebelum aktif) diputus agar tersambung ulang lewat tunnel.
    ip4 -A KS_OUT -p tcp -m conntrack --ctdir ORIGINAL -m owner --uid-owner "$u" -j REJECT --reject-with tcp-reset || return 1
  done
  for u in $UIDS; do
    ip4 -A KS_OUT -p udp -m conntrack --ctdir ORIGINAL -m owner --uid-owner "$u" -j REJECT || return 1
  done
  ip4 -t nat -I OUTPUT -j KS_NAT && ip4 -I OUTPUT -j KS_OUT
}

up6() {
  # NAT IPv6 tidak ada di semua kernel; tanpa itu DNS lewat IPv6 ikut ditolak.
  if ip6 -t nat -N KS_NAT 2>/dev/null; then
    exempt ip6 nat KS_NAT "$1" &&
      ip6 -t nat -A KS_NAT -p udp --dport 53 -j REDIRECT --to-ports $DNS_PORT &&
      ip6 -t nat -A KS_NAT -p tcp --dport 53 -j REDIRECT --to-ports $DNS_PORT &&
      ip6 -t nat -I OUTPUT -j KS_NAT || echo "DNS IPv6 tidak dibelokkan"
  fi
  ip6 -N KS_OUT && ip6 -A KS_OUT -d ::1/128 -j RETURN && exempt ip6 filter KS_OUT "$1" || return 1
  for n in $PRIVATE6; do ip6 -A KS_OUT -d "$n" -j RETURN || return 1; done
  if [ "$KS_DNS_DIRECT" = 1 ]; then
    ip6 -A KS_OUT -p udp --dport 53 -j RETURN && ip6 -A KS_OUT -p tcp --dport 53 -j RETURN || return 1
  fi
  for u in $TCP_UIDS; do
    ip6 -A KS_OUT -p tcp -m conntrack --ctdir ORIGINAL -m owner --uid-owner "$u" -j REJECT --reject-with tcp-reset || return 1
  done
  for u in $UIDS; do
    ip6 -A KS_OUT -m conntrack --ctdir ORIGINAL -m owner --uid-owner "$u" -j REJECT || return 1
  done
  ip6 -I OUTPUT -j KS_OUT
}

# Klien hotspot: TCP dan DNS ke daemon (REDIRECT ke alamat antarmuka), sisanya ditolak.
share4() {
  ip4 -t nat -N KS_SHARE || return 1
  for i in $SHARE_IFS; do
    if [ "$KS_DNS_DIRECT" != 1 ]; then
      ip4 -t nat -A KS_SHARE -i "$i" -p udp --dport 53 -j REDIRECT --to-ports $DNS_PORT || return 1
      ip4 -t nat -A KS_SHARE -i "$i" -p tcp --dport 53 -j REDIRECT --to-ports $DNS_PORT || return 1
    fi
    for n in $PRIVATE4; do ip4 -t nat -A KS_SHARE -i "$i" -d "$n" -j RETURN || return 1; done
    ip4 -t nat -A KS_SHARE -i "$i" -p tcp -j REDIRECT --to-ports $TCP_PORT || return 1
  done
  ip4 -t nat -I PREROUTING -j KS_SHARE || return 1

  ip4 -N KS_FWD || return 1
  for i in $SHARE_IFS; do
    ip4 -A KS_FWD -i "$i" -p udp -j REJECT || return 1
  done
  ip4 -I FORWARD -j KS_FWD
}

# Port daemon hanya boleh dijangkau dari lo dan antarmuka hotspot. Daemon mode hotspot mendengar
# di semua alamat, jadi pelindung ini dipasang lebih dulu (fw.sh guard, dipanggil ksctl sebelum
# daemon jalan) dan dipasang lagi tepat setelah down di "up", supaya port tidak sempat terbuka.
guard4() {
  unhook_in ip4 filter INPUT KS_IN
  ip4 -N KS_IN && ip4 -A KS_IN -i lo -j RETURN || return 1
  for i in $SHARE_IFS; do ip4 -A KS_IN -i "$i" -j RETURN || return 1; done
  ip4 -A KS_IN -p tcp -m multiport --dports $TCP_PORT,$DNS_PORT -j DROP &&
    ip4 -A KS_IN -p udp --dport $DNS_PORT -j DROP || return 1
  ip4 -I INPUT -j KS_IN
}

share6() {
  ip6 -N KS_FWD || return 1
  for i in $SHARE_IFS; do ip6 -A KS_FWD -i "$i" -j REJECT || return 1; done
  ip6 -I FORWARD -j KS_FWD
}

case "$1" in
  up)
    [ -n "$2" ] || { echo "gid belum diisi"; exit 1; }
    down
    if [ "$KS_SHARE" = 1 ]; then
      guard4 || { echo "pelindung port hotspot gagal"; down; exit 1; }
    fi
    up4 "$2" && up6 "$2" || { down; exit 1; }
    if [ "$KS_SHARE" = 1 ]; then
      share4 && share6 || { echo "aturan hotspot gagal"; down; exit 1; }
    fi ;;
  guard) guard4 || exit 1 ;;
  down) down ;;
  *) echo "pemakaian: $0 up <gid>|down|guard"; exit 1 ;;
esac
