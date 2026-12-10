#!/bin/sh
set -eu
umask 077
if [ -e deployment.env ]; then
  echo 'deployment.env already exists; keeping its credentials.'
  exit 0
fi
set -C
{
  echo 'BIND_IP=127.0.0.1'
  echo 'SLIDESHOW_SLUG=slideshow'
  for setting in PG_BOOTSTRAP_PASSWORD POSTER_DB_PASSWORD RATING_DB_PASSWORD POSTER_ADMIN_PASSWORD RATING_ADMIN_TOKEN PREVIEW_TABLET_TOKEN; do
    printf '%s=' "$setting"
    openssl rand -hex 32
  done
} > deployment.env
echo 'Created deployment.env with owner-only access.'
