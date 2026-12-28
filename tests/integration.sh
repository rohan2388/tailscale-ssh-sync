#!/bin/bash
set -euo pipefail
a(){ docker exec -i -u alice ts-a bash -ec 'export USER=$(id -un) PATH=$HOME/.local/bin:$PATH; '"$1"; }
b(){ docker exec -i -u bob ts-b bash -ec 'export USER=$(id -un) PATH=$HOME/.local/bin:$PATH; '"$1"; }
for i in ts-a ts-b; do docker cp ./dist/tailsync "$i":/tmp/tailsync; done
a 'mkdir -p ~/.local/bin; chmod 700 ~/.local; chmod 775 ~/.local/bin'
for side in a b;do
 "$side" 'cd ~/.ssh; sha256sum id_ed25519 authorized_keys known_hosts work-$USER >/tmp/unmanaged; /tmp/tailsync install --yes; tailsync install --yes; tailsync doctor; tailsync status; tailsync ls; tailsync import --dry-run; tailsync import --yes; tailsync keys'
done
a 'test "$(stat -c %a ~/.local/bin)" = 775'
docker exec -i -u alice ts-a bash < tests/completion.sh
a 'bash -ic "command -v tailsync && complete -p tailsync"; tailsync _complete | grep ts-b; tailsync default bob@ts-b; tailsync diff; tailsync push --dry-run; chmod 500 ~/.ssh/ssh-sync-keys; cp ~/.ssh/ssh-sync-config /tmp/before; if tailsync pull --yes;then exit 1;fi; cmp /tmp/before ~/.ssh/ssh-sync-config; chmod 700 ~/.ssh/ssh-sync-keys; tailsync pull --yes; ssh -G bob-work 2>/dev/null | grep "identityfile ~/.ssh/ssh-sync-keys/work-bob"; tailsync pull --yes'
a 'tailsync sync --dry-run; test -f ~/.ssh/ssh-sync-keys/work-alice; tailsync sync --yes; test ! -e ~/.ssh/ssh-sync-keys/work-alice; id=$(tailsync backups|head -1); tailsync restore "$id" --dry-run; printf "%s\ny\n" "$id" | tailsync restore; test -f ~/.ssh/ssh-sync-keys/work-alice; printf "y\ny\n" | tailsync push'
b 'test -f ~/.ssh/ssh-sync-keys/work-alice; tailsync backups | grep _push; tailsync restore --latest --yes; test ! -e ~/.ssh/ssh-sync-keys/work-alice'
a 'tailsync sync --reverse --yes'
b 'test -f ~/.ssh/ssh-sync-keys/work-alice; ssh-keygen -q -t ed25519 -N "" -f ~/.ssh/extra; tailsync import extra --yes; test -f ~/.ssh/ssh-sync-keys/extra'
a 'tailsync sync --reverse --yes'
b 'test ! -e ~/.ssh/ssh-sync-keys/extra; tailsync backup; id=$(tailsync backups|head -1); echo broken >> ~/.local/state/tailsync/backups/$id/config; if tailsync restore "$id" --yes;then exit 1;fi; if echo y | tailsync backup prune --keep 2;then exit 1;fi; tailsync backup; tailsync backup; echo y | tailsync backup prune --keep 2; test "$(tailsync backups|wc -l)" = 2'
a 'if tailsync pull example.org --yes;then exit 1;fi; echo conflict >> ~/.ssh/ssh-sync-keys/work-bob; if tailsync pull --yes;then exit 1;fi; chmod 500 ~/.local/state/tailsync/backups; if tailsync sync --yes;then exit 1;fi; grep conflict ~/.ssh/ssh-sync-keys/work-bob; chmod 700 ~/.local/state/tailsync/backups; tailsync sync --yes'
b 'echo "    ProxyCommand false" >> ~/.ssh/ssh-sync-config'
a 'if tailsync pull --yes;then exit 1;fi'
b 'sed -i "/ProxyCommand/d" ~/.ssh/ssh-sync-config'
# Ordinary SSH on the Docker bridge, with no Tailscale CLI on PATH.
for i in ts-a ts-b;do
 docker exec "$i" bash -ec 'if pgrep -x sshd; then exit 1;fi; /usr/sbin/sshd'
done
a 'sed -i "s/^100.64.0.2 /ts-b /" ~/.ssh/known_hosts; PATH=$HOME/.local/bin:/usr/bin:/bin; tailsync status; echo n | tailsync install --yes; tailsync pull bob@ts-b --ssh --yes; tailsync push bob@ts-b --ssh --yes; sed -i "s/^ts-b /100.64.0.2 /" ~/.ssh/known_hosts'
for side in a b;do
 "$side" 'cd ~/.ssh; sha256sum -c /tmp/unmanaged; test "$(stat -c %a ssh-sync-keys)" = 700; test "$(stat -c %a ssh-sync-keys/work-bob)" = 600; test -z "$(find ~/.local/state/tailsync -name "stage-*")"; tailsync uninstall; test ! -e ~/.local/bin/tailsync; ! grep -q ">>> tailsync" ~/.bashrc; test -e ssh-sync-keys/work-bob'
done
echo PASS
