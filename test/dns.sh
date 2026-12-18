#!/bin/sh
# dns.sh dengan dumpsys tiruan.
set -e
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
cat > "$T/dumpsys" <<'X'
#!/bin/sh
echo 'NetworkAgentInfo{ LinkProperties{InterfaceName: v4-rmnet_data1 LinkAddresses: [ 192.0.0.4/32 ] DnsAddresses: [ /10.5.6.7,/10.5.6.8 ] Domains: null MTU: 1500 }'
echo 'LinkProperties{InterfaceName: rmnet_data1 DnsAddresses: [ /2001:db8::1,/10.5.6.7 ] ValidatedPrivateDnsAddresses: [ /2001:db8::1 ] }'
echo 'LinkProperties{InterfaceName: lo DnsAddresses: [ /127.0.0.1 ] }'
X
chmod +x "$T/dumpsys"
OUT=$(PATH="$T:$PATH" sh module/dns.sh)
WANT="10.5.6.7
10.5.6.8
2001:db8::1"
[ "$OUT" = "$WANT" ] || { echo "GAGAL dns.sh: $OUT"; exit 1; }
echo "LULUS pembaca DNS operator"
