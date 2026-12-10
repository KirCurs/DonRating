# Test deployment

The preview consists of DonPoster and RatingDon with separate databases and
non-superuser login roles in one PostgreSQL instance. Python signage continues
to serve the existing tablet addresses. Preview data is a point-in-time copy.

The preview Compose project is `don-go-preview`. PostgreSQL has no published
port. DonPoster is on port 8093 and RatingDon on port 8094, bound to `BIND_IP`.
The supplied environment generator defaults to loopback. A LAN address permits
devices that can reach that interface. This deployment uses HTTP. Network-edge
exposure depends on the site's routing and firewall configuration.

## Deployed preview

The preview is accessible from the internal network.

- [DonPoster slideshow administration](http://127.0.0.1:8093/admin)
- [RatingDon receptionist administration](http://127.0.0.1:8094/admin)

DonPoster uses `POSTER_ADMIN_PASSWORD` and RatingDon uses `RATING_ADMIN_TOKEN`
from the preview deployment's private `deployment.env` file.

## Build and start

Both services are in the same repository. Run these commands from `poster/`;
RatingDon is in its parent directory.

Build directly from source with Docker Compose:

```sh
sh scripts/generate-env.sh
docker compose --env-file deployment.env -f compose.preview.yaml up --build -d --wait
```

Alternatively, build Linux binaries locally for prebuilt images:

```sh
sh scripts/generate-env.sh
sh scripts/build-binaries.sh
```

Prebuilt images use `deploy/Dockerfile.prebuilt` and
`deploy/Dockerfile.rating-prebuilt`. Put a trusted PEM CA bundle in
`bin/ca-certificates.crt` when using the prebuilt image. A conventional multistage
`Dockerfile` is also included for the DonPoster image.

```sh
docker build -f deploy/Dockerfile.prebuilt -t donposter:preview .
docker build -f deploy/Dockerfile.rating-prebuilt -t ratingdon:go-preview ..
docker compose --env-file deployment.env -f compose.preview.yaml up -d --wait
```

For a populated preview, restore the independent PostgreSQL snapshot before
starting `poster-migrate` and seed the `poster-data` volume with its corresponding
`uploads` directory. The application runs as UID 10001, which must own that
volume. Keep the SQL dump and media together during transfer.

The PostgreSQL entrypoint creates the two service databases on an empty data
volume. Changing environment passwords later also requires rotating the existing
database roles. Preserve `deployment.env` during restarts and image updates.

## Legacy media

Copy referenced files into an independent source directory, then localize their
references in the destination Go database.

```sh
DATABASE_URL='YOUR_GO_DATABASE_URL' go run ./cmd/import-media \
  -source /path/to/media-copy -destination data/uploads \
  -origin http://original-transmitter:5000
```

The command accepts only safe legacy image/video filenames, checks existing file
content and updates page references in one transaction. Missing or conflicting
files abort the database update. Copies already written remain reusable on retry.
An unchanged retry leaves page versions untouched. It operates on the explicitly
selected Go database and copied files.

## RatingDon integration

`SLIDESHOW_URL` points to `http://poster:8091/slideshow/<slug>` inside the preview
network. The tablet opens RatingDon, whose read-only proxy supplies the player,
assets, content and media on the tablet's own origin. Device credentials and
administrator cookies are stripped at the proxy boundary.

Invitations pause the player and active videos. Answering or expiry returns the
tablet to slides. The browser player checks for content/playback changes every
three seconds. A temporary network failure preserves already loaded content and
retries. Browser autoplay uses muted, inline video. Fullscreen belongs to the
outer RatingDon page. Permanent kiosk restrictions require tablet configuration.

## Restart after reboot

`deploy/don-go-preview.service` is a template for a conventional system Docker
installation with the checkout at `/opt/donrating`. Build the images and generate
`deployment.env` before enabling it. Adapt paths and Docker access to the target
host; a rootless Docker installation needs its own user and socket settings.
The deployed pilot may use a host-specific unit that differs from this template.

## Backup and restore

```sh
sh scripts/backup-preview.sh
```

Run as the user operating this Docker instance. The backup contains two custom
PostgreSQL dumps, the uploads tar archive and the owner-readable environment file.
Database snapshots are taken before media, whose names are immutable. Keep this
directory private because it includes service credentials. The script is manual.

Restore into new, empty databases with their service owners using `pg_restore
--no-owner --no-acl`, and extract media into a fresh writable volume. Check row
counts, media checksums and service readiness before selecting the restored
deployment. Switching working tablets is a separate rollout step.

## Per-tablet content

Create slideshows in DonPoster, then open the RatingDon receptionist admin.
Choose a tablet, select its slideshow and apply. “Общая подборка” restores the
`SLIDESHOW_URL` default. Selection persists in RatingDon's database, updates
on the next tablet poll and waits for an active rating form to finish.
Apply RatingDon migration 5 and refresh existing tablet pages once on upgrade.
Uploads support files up to 200 MiB, streamed directly to the media volume.
Only one upload runs at a time; an overlapping upload returns 429 and can be
retried when the first finishes. The preview reserves 384 MiB for DonPoster,
including filesystem cache, while the Go memory target remains 96 MiB.

## Tablet controls in DonPoster

Open **Планшеты** in DonPoster. Choose the slideshow in the device card and
click **Применить**. The list includes configured and enrolled RatingDon devices,
shows their online status, and refreshes every five seconds. **Общая подборка**
restores `SLIDESHOW_URL`. **Обновить** refreshes both devices and show choices.

The preview configures `RATINGDON_URL=http://rating:8080` and passes
`RATING_ADMIN_TOKEN` as DonPoster's `RATINGDON_ADMIN_TOKEN`. A native deployment
must configure both variables explicitly. The URL must be an HTTP(S) origin.
The server exposes only device listing and assignment through authenticated
DonPoster routes. The service token never goes to the browser. Writes require
a valid DonPoster session, a CSRF token and the same origin. RatingDon remains
the owner of assignments; no new DonPoster database migration is required.
DonPoster startup and readiness do not depend on RatingDon, which avoids a
circular startup dependency. If RatingDon is down, content editing remains
available and device changes show an error until the connection returns.

## Filling the slide with video

A video added through **+ Фото / видео** starts as a movable element occupying
60% of the slide. Select it and click **На весь слайд**, then save the page.
The editor promotes it to the background and removes the duplicate element,
retaining any other overlays. Background media fills the frame with `cover`;
its edges may be cropped on screens with a different aspect ratio.
The library picker is above the scrolling page order in every slideshow editor.
A page can be included in multiple slideshows without duplication or reupload.
