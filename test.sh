#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
./build.sh
for i in ts-a ts-b; do
 if docker container inspect "$i" >/dev/null 2>&1;then echo "$i already exists" >&2;exit 1;fi
done
if docker network inspect tailsync-test >/dev/null 2>&1;then echo 'tailsync-test network already exists' >&2;exit 1;fi
cleanup(){
 for i in ts-a ts-b;do
  if [[ $(docker inspect -f '{{index .Config.Labels "tailsync.integration"}}' "$i" 2>/dev/null) == yes ]];then docker rm -f "$i";fi
 done
 docker network rm tailsync-test || true
}
trap cleanup EXIT
./tests/setup.sh
bash tests/fixtures.sh
bash tests/integration.sh
