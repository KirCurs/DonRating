#!/bin/sh
set -eu
umask 077
cd -- "$(dirname -- "$0")/.."
docker_bin=${DOCKER_BIN:-docker}
if ! command -v "$docker_bin" > /dev/null 2>&1; then
  docker_bin="$HOME/.local/share/ratingdon-docker-runtime/usr/bin/docker"
  export DOCKER_HOST="${DOCKER_HOST:-unix:///run/user/$(id -u)/ratingdon-docker.sock}"
fi
destination=${1:-"backups/$(date -u +%Y%m%dT%H%M%SZ)"}
mkdir -p "$destination"
compose() { "$docker_bin" compose --env-file deployment.env -f compose.preview.yaml "$@"; }
compose exec -T postgres pg_dump -U donposter -d donposter --format=custom --no-owner --no-acl > "$destination/donposter.dump.partial"
mv "$destination/donposter.dump.partial" "$destination/donposter.dump"
compose exec -T postgres pg_dump -U ratingdon -d ratingdon --format=custom --no-owner --no-acl > "$destination/ratingdon.dump.partial"
mv "$destination/ratingdon.dump.partial" "$destination/ratingdon.dump"
# Media names are immutable. Copying after the database snapshot includes every
# referenced file, even when a new upload arrives while the backup runs.
compose exec -T poster tar -C /data -cf - uploads > "$destination/media.tar.partial"
mv "$destination/media.tar.partial" "$destination/media.tar"
cp deployment.env "$destination/deployment.env"
compose exec -T postgres pg_restore --list < "$destination/donposter.dump" > /dev/null
compose exec -T postgres pg_restore --list < "$destination/ratingdon.dump" > /dev/null
echo "Backup saved in $destination"
