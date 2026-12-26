#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# make smoke: the panel image starts and answers, the agent image prints its
# version.   smoke.sh PANEL_IMAGE AGENT_IMAGE
set -eu
[ $# -eq 2 ] || { echo "usage: smoke.sh PANEL_IMAGE AGENT_IMAGE" >&2; exit 2; }
wait=${RCD_SMOKE_WAIT:-60}
name=rcdsmoke-$$
trap 'docker rm -f -v "$name" >/dev/null 2>&1 || true' EXIT
trap 'exit 130' INT TERM

docker run --rm --network none "$2" version
docker run -d --name "$name" --read-only -p 127.0.0.1::8080 "$1" >/dev/null
addr=$(docker port "$name" 8080/tcp | head -n 1)
i=0
while [ "$i" -lt "$wait" ]; do
  # Without a session the API answers 401: the panel is up.
  code=$(curl -s -m 2 -o /dev/null -w '%{http_code}' -H 'X-RCD-Request: 1' "http://$addr/api/v1/auth/session" || true)
  if [ "$code" = 401 ]; then echo "smoke: the panel answers"; exit 0; fi
  i=$((i + 1))
  sleep 1
done
docker logs "$name" 2>&1 | grep -v -i password | tail -n 20 >&2
echo "smoke: the panel does not answer" >&2
exit 1
