#!/system/bin/sh
# Mencetak alamat server DNS jaringan yang sedang aktif, satu per baris.
dumpsys connectivity 2>/dev/null \
  | grep -o 'DnsAddresses: \[[^]]*\]' \
  | sed 's/DnsAddresses: \[//;s/\]//' \
  | tr ', ' '\n\n' | tr -d '/' \
  | grep -v -e '^$' -e '^127\.' -e '^::1$' \
  | sort -u | head -n 6
