#!/bin/sh
# Menyalakan sshd uji lalu menjalankan ksd. Dipanggil oleh netns.py (root).
set -e
D=$(mktemp -d)
mkdir -p /run/sshd
ssh-keygen -q -t ed25519 -N '' -f "$D/key"
/usr/sbin/sshd -f /dev/null -h "$D/key" -p 2222 -o ListenAddress=127.0.0.1 \
  -o UsePAM=yes -o PasswordAuthentication=yes -o PidFile="$D/sshd.pid" -E "$D/sshd.log"
cat > "$D/config.json" <<JSON
{"server":"127.0.0.1:2222@kstest:kstest-pw","payload":"","remote_dns":"203.0.113.53:53"}
JSON
exec "$1" -config "$D/config.json" -known "$D/known" -gid 23333 -transparent -stats /tmp/ks_stats_e2e
