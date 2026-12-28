#!/bin/bash
set -euo pipefail
docker build -f tests/Dockerfile -t tailsync-test .
mkdir -p .test
if ! test -x .test/tailscale; then
 curl -fsSL https://pkgs.tailscale.com/stable/tailscale_1.106.6_amd64.tgz | tar xz -C .test --strip-components=1
fi
if ! test -x .test/headscale; then
 docker pull headscale/headscale:0.29.9
 c=$(docker create headscale/headscale:0.29.9)
 docker cp "$c":/ko-app/headscale .test/headscale
 docker rm "$c"
fi
curl -fsSL https://raw.githubusercontent.com/juanfont/headscale/v0.29.9/config-example.yaml | sed 's|http://127.0.0.1:8080|http://ts-a:8080|;s/^listen_addr: 127.0.0.1/listen_addr: 0.0.0.0/' > .test/control.yaml
docker network create tailsync-test
for i in ts-a ts-b; do
 docker run -d --init --label tailsync.integration=yes --name "$i" -h "$i" --network tailsync-test --cap-add NET_ADMIN --device /dev/net/tun tailsync-test sleep infinity
 for f in tailscale tailscaled; do docker cp .test/$f "$i":/usr/local/bin/; done
 docker exec "$i" bash -ec 'rm -f /etc/ssh/ssh_host_*; ssh-keygen -A; mkdir -p /var/{lib,run}/headscale /etc/headscale /var/lib/tailscale'
 docker exec -d "$i" tailscaled --state=/var/lib/tailscale/state
done
docker cp .test/headscale ts-a:/usr/local/bin/
sed -i 's|^  path: ""|  path: /etc/headscale/policy.json|' .test/control.yaml
docker cp tests/policy.json ts-a:/etc/headscale/policy.json
docker cp .test/control.yaml ts-a:/etc/headscale/config.yaml
docker exec -d ts-a bash -c 'headscale serve >/tmp/control.log 2>&1'
sleep 3
docker exec ts-a headscale users create tester
for i in ts-a ts-b; do
 key=$(docker exec ts-a headscale preauthkeys create --user 1)
 docker exec "$i" tailscale up --ssh --login-server=http://ts-a:8080 --auth-key="$key" --accept-dns=false --timeout=20s
done
docker exec ts-a tailscale ping --c=3 ts-b
