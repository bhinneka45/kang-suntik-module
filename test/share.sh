#!/bin/sh
# Menguji aturan hotspot di namespace jaringan sementara: terpasang, membelokkan klien, bersih saat down.
set -e
[ "$(id -u)" = 0 ] || { echo "LEWATI hotspot: perlu root"; exit 0; }
command -v unshare >/dev/null && unshare -n true 2>/dev/null || { echo "LEWATI hotspot: unshare -n tidak ada"; exit 0; }
ROOT=$(cd "$(dirname "$0")/.." && pwd)
exec unshare -n sh -c '
fail() { echo "GAGAL $*"; exit 1; }
ip link set lo up 2>/dev/null || true
FW='"$ROOT"'/module/fw.sh
KS_SHARE=1 KS_SHARE_IFS="wlan1 ap0" sh $FW up 23333 || fail "up dengan hotspot"
NAT=$(iptables -t nat -S KS_SHARE); FWD=$(iptables -S KS_FWD); IN=$(iptables -S KS_IN)
echo "$NAT" | grep -q -- "-i wlan1 -p tcp -j REDIRECT --to-ports 12345" || fail "tcp wlan1 tidak dibelokkan"
echo "$NAT" | grep -q -- "-i ap0 -p udp -m udp --dport 53 -j REDIRECT --to-ports 1053" || fail "dns ap0 tidak dibelokkan"
echo "$NAT" | grep -q -- "-i wlan0" && fail "wlan0 (Wi-Fi HP) tidak boleh dibelokkan"
echo "$FWD" | grep -q -- "-i wlan1 -p udp -j REJECT" || fail "udp klien tidak ditolak"
echo "$IN" | grep -q -- "--dports 12345,1053 -j DROP" || fail "port daemon tidak dilindungi"
iptables -t nat -S PREROUTING | grep -q "KS_SHARE" || fail "PREROUTING tidak terhubung"
iptables -S FORWARD | grep -q "KS_FWD" || fail "FORWARD tidak terhubung"
ip6tables -S KS_FWD | grep -q -- "-i wlan1 -j REJECT" || fail "ipv6 klien tidak ditolak"
# mode DNS langsung: DNS klien tidak dibelokkan
KS_DNS_DIRECT=1 KS_SHARE=1 KS_SHARE_IFS="wlan1" sh $FW up 23333 || fail "up langsung"
iptables -t nat -S KS_SHARE | grep -q -- "--dport 53" && fail "dns langsung tidak boleh dibelokkan"
# naik ulang tanpa hotspot membersihkan semuanya
sh $FW up 23333 || fail "up tanpa hotspot"
iptables -t nat -S KS_SHARE 2>/dev/null && fail "KS_SHARE tersisa"
iptables -S KS_FWD 2>/dev/null && fail "KS_FWD tersisa"
iptables -S KS_IN 2>/dev/null && fail "KS_IN tersisa"
KS_SHARE=1 sh $FW up 23333 && sh $FW down
iptables -t nat -S | grep -q KS_ && fail "sisa aturan setelah down"
iptables -S | grep -q KS_ && fail "sisa filter setelah down"
echo "LULUS hotspot"
'
