#!/bin/sh
set -eu
cd -- "$(dirname -- "$0")/.."
bind_ip=$(sed -n 's/^BIND_IP=//p' deployment.env)
attempt=0
while [ "$attempt" -lt 90 ]; do
  if ip -4 -o addr show | awk '{print $4}' | cut -d/ -f1 | grep -Fxq "$bind_ip"; then
    if docker info > /dev/null 2>&1; then exit 0; fi
  fi
  attempt=$((attempt + 1))
  sleep 1
done
echo 'Preview network or Docker is not ready.' >&2
exit 1
