# DonPoster and RatingDon preview

Run the commands from `poster/`. The `don-go-preview` Compose project runs
two Go services and PostgreSQL 17.12. Each service owns a separate database
and a non-superuser login. The preview leaves the Python transmitter and its
tablet addresses unchanged. A new database starts empty. An imported snapshot
reflects the source at the time of the copy.

## Addresses and access

| Interface | Default on the Docker host | Port setting | Credential in `deployment.env` |
| --- | --- | --- | --- |
| DonPoster | [Playlist administration](http://127.0.0.1:8093/admin) | `POSTER_PORT` | `POSTER_ADMIN_PASSWORD` |
| RatingDon | [Reception and enrollment](http://127.0.0.1:8094/admin) | `RATING_PORT` | `RATING_ADMIN_TOKEN` |

`BIND_IP` defaults to `127.0.0.1`. PostgreSQL has no published host port.
Both web services use HTTP inside Compose. For tablet access, use a trusted
HTTPS reverse proxy and restrict the reachable routes and networks. Binding
to a LAN IP exposes both web ports to clients that can reach that interface.
DonPoster playback and media endpoints allow reads without an admin session.

Set `ADMIN_COOKIE_SECURE=true` in `deployment.env` only when operators open
DonPoster over HTTPS. This sets the Secure flag on the session cookie.
The reverse proxy handles TLS. Keep the default `false` for local HTTP tests.

## Build and start

On first start, use Docker Compose v2 and OpenSSL. Both Dockerfiles build
with Go 1.27.5. Build before starting the stack because `poster-migrate`
uses the local DonPoster image with `pull_policy: never`.

```sh
sh scripts/generate-env.sh
docker compose --env-file deployment.env -f compose.preview.yaml build
docker compose --env-file deployment.env -f compose.preview.yaml up -d --wait
docker compose --env-file deployment.env -f compose.preview.yaml ps -a
```

The generator preserves an existing `deployment.env`. Keep this private file
across upgrades. The database entrypoint creates the two login roles and
databases only when `postgres-data` is empty. Rotate existing PostgreSQL
role passwords together with the corresponding settings.

To restore a snapshot, start only PostgreSQL after the build with
`docker compose --env-file deployment.env -f compose.preview.yaml up -d --wait postgres`.
Restore the databases and media before starting the full stack.

### Alternative build from Linux binaries

With Go 1.27.5 installed locally, generate `deployment.env` as above and
place a trusted PEM CA bundle in `bin/ca-certificates.crt`. The build script
defaults to `TARGET_ARCH=amd64`. Match the binaries to the image platform.
The following commands use the default image tags.

```sh
sh scripts/build-binaries.sh
docker build -f deploy/Dockerfile.prebuilt -t donposter:preview .
docker build -f deploy/Dockerfile.rating-prebuilt -t ratingdon:go-preview ..
docker compose --env-file deployment.env -f compose.preview.yaml up --no-build -d --wait
```

## Upgrades and migrations

Back up an existing preview first. Schedule a maintenance window for
RatingDon migration 6. Creating `rating_requests_device_history` blocks
writes to `rating_requests` until the index build completes. Duration depends
on table size and load. Rebuild both images before the Compose upgrade.

Each application waits for its own migration job to exit successfully.

- **DonPoster** runs `poster-migrate`. The command embeds `migrations/*.up.sql`,
  validates the version sequence and automatically applies all pending files
  in one transaction. Its `schema_migrations(version, applied_at)` journal
  contains versions 1 and 2, for content tables and edit versions respectively.
  The native equivalent is `go run ./cmd/migrate` with DonPoster's `DATABASE_URL`.
- **RatingDon** runs `rating-migrate` with `migrate/migrate:v4.20.1` and the
  repository's `../migrations` mounted read-only. Version 5 stores assignments.
  Version 6 indexes request history. Its `schema_migrations` table should
  contain one row with `version=6` and `dirty=false`.

Check both histories after startup.

```sh
docker compose --env-file deployment.env -f compose.preview.yaml exec -T postgres \
  psql -U donposter -d donposter -c 'SELECT version, applied_at FROM schema_migrations ORDER BY version'
docker compose --env-file deployment.env -f compose.preview.yaml exec -T postgres \
  psql -U ratingdon -d ratingdon -c 'SELECT version, dirty FROM schema_migrations'
```

If either job fails, inspect `docker compose --env-file deployment.env -f compose.preview.yaml logs poster-migrate rating-migrate`.
Resolve the failed step before resuming the rollout. Verify both services'
`/ready` endpoints and reload open tablet pages once to pick up new scripts.

## Assign a playlist

1. In DonPoster, add a slide under **Слайды** and create a playlist under
   **Плейлисты**. For the default playlist, set **Адрес плейлиста** to match
   `SLIDESHOW_SLUG` (default `slideshow`). Save and click **Запустить**.
2. Enroll a new tablet in RatingDon using **Подключить планшет**. Open the
   admin page at the address the tablet can reach before generating the QR
   code. Keep the link private because it contains the device key.
3. In DonPoster, click **Выбрать экраны** on the playlist card. **Экраны**
   shows the selected playlist and **Сейчас назначено** on each tablet.
   Click **Назначить на этот экран** for each target. Opening the view or
   filtering the list leaves all devices unchanged. **Сбросить выбор** or
   leaving the section clears the selection and keeps saved assignments.
4. To change one tablet directly, open **Экраны** in DonPoster or
   **Настройки планшета** in RatingDon. Choose a playlist and click **Сохранить показ** on that
   card. **Плейлист по умолчанию** restores the `SLIDESHOW_URL` default.

DonPoster refreshes devices every five seconds. **Обновить** reloads both
devices and playlists. RatingDon stores the assignments. Offline tablets apply
changes on reconnect. **В сети** means recent contact with RatingDon. Verify
actual playback, a guest rating and the return to slides on a test tablet.

## RatingDon integration and recovery

Compose sets `RATINGDON_URL=http://rating:8080` and supplies `RATING_ADMIN_TOKEN`
as DonPoster's `RATINGDON_ADMIN_TOKEN`. Set both explicitly for a native run.
DonPoster uses this credential server-side to list devices and assign
playlists. Writes require a DonPoster session, a CSRF token and a valid
origin. Content editing and DonPoster readiness remain independent of RatingDon.

The tablet opens RatingDon. Its read-only proxy serves the player, content and
media from DonPoster on the tablet's origin. The default `SLIDESHOW_URL` is
`http://poster:8091/slideshow/<SLIDESHOW_SLUG>`. The proxy strips device
credentials and admin cookies before forwarding requests.

- RatingDon waits for the embedded player to acknowledge startup. Failed
  loads retry while idle, with delays increasing from 2 to 30 seconds.
  A stalled navigation gets at least 25 seconds to finish.
- DonPoster checks for changes three seconds after each poll. A network
  interruption leaves loaded slides in place. A failed image or video retries
  after 3 to 30 seconds while its slide remains mounted. Uncached files still
  require connectivity.
- A guest invitation pauses playback and delays playlist changes until the
  guest answers or the invitation expires (30 seconds in the preview).
  Video plays muted and inline. RatingDon controls fullscreen. Configure
  kiosk restrictions on the tablet.

## Media

Uploads stream to `/data/uploads` in `poster-data`, up to 200 MiB per file.
A second concurrent upload receives HTTP 429. Retry after the first finishes.
DonPoster has a 384 MiB container limit and a 96 MiB Go memory target.

Use **Загрузить фото или видео** for a full-slide background. An element
added via **+ Фото / видео** starts at 60% width and height. **На весь слайд**
converts it to the background and keeps the remaining overlays. Save the
slide. The image or video fills the frame and may be cropped. A slide can
appear in several playlists without reuploading the file.

## Legacy media

After [importing a SQLite snapshot](../README.md#import-a-python-snapshot),
run the media importer against the destination Go database and a separate
copy of the source files. This example writes to the native uploads directory.
For Compose, transfer the resulting `uploads` directory to `poster-data`.

```sh
DATABASE_URL='YOUR_GO_DATABASE_URL' go run ./cmd/import-media \
  -source /path/to/media-copy -destination data/uploads \
  -origin http://original-transmitter:5000
```

Missing or conflicting files abort the database transaction. A retry reuses
identical copies and preserves unchanged page versions.

## Backup and restore

Run the manual backup as the user operating Docker.

```sh
sh scripts/backup-preview.sh
```

Keep the backup private. It includes two PostgreSQL custom dumps, a media
archive and `deployment.env`. The script dumps both databases before copying
media and checks that the dump catalogs can be read. Test restoration separately.

Restore into empty databases as their service owners with
`pg_restore --no-owner --no-acl`. Extract `media.tar` into a fresh `poster-data`
volume so `/data/uploads` is writable by UID/GID `10001:10001`. Verify row
counts, media checksums and readiness before switching any working tablet.

## Restart after reboot

`deploy/don-go-preview.service` is a systemd template for system Docker and
`/opt/donrating/poster`. Generate the environment and build the images before
enabling the unit. Adjust paths, runtime user and socket for the target host.
