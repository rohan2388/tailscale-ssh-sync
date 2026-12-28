#!/bin/bash
set -euo pipefail
for i in ts-a ts-b; do
 user=alice; other=bob; peer=ts-b
 if [[ $i == ts-b ]];then user=bob;other=alice;peer=ts-a;fi
 docker exec "$i" useradd -m -s /bin/bash "$user"
 docker exec -u "$user" "$i" bash -ec 'USER=$(id -un); mkdir -m700 ~/.ssh; ssh-keygen -q -t ed25519 -N "" -f ~/.ssh/id_ed25519; ssh-keygen -q -t ed25519 -N "" -f ~/.ssh/work-$USER; printf "Host %s-work\n    HostName example.org\n    User git\n    IdentityFile %s/.ssh/work-%s\n" "$USER" "$HOME" "$USER" > ~/.ssh/config'
done
for i in ts-a ts-b;do
 user=alice; other=bob; peer=ts-b
 if [[ $i == ts-b ]];then user=bob;other=alice;peer=ts-a;fi
 docker exec "$peer" cat /home/$other/.ssh/id_ed25519.pub | docker exec -i -u "$user" "$i" bash -c 'cat > ~/.ssh/authorized_keys'
 { printf '%s ' "$(docker exec "$peer" tailscale ip -4)"; docker exec "$peer" cat /etc/ssh/ssh_host_ed25519_key.pub; } | docker exec -i -u "$user" "$i" bash -c 'cat > ~/.ssh/known_hosts'
done
