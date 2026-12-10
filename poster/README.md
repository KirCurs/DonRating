# DonPoster

A Go slideshow service being extracted from the existing Python transmitter.
It provides a Go administration UI and an HTTP API backed by PostgreSQL.
RatingDon is responsible for device enrollment and guest ratings.

## Database ownership

Both services can use one PostgreSQL server. Give each service a separate
database and a separate login role. DonPoster owns `pages`, `slideshows` and its
schema migrations in the `donposter` database. RatingDon owns its device and
rating data in its own database. Services communicate through their HTTP APIs.

This keeps schema changes and releases independent. A shared PostgreSQL instance
still has shared availability and maintenance requirements.

## Run

Requires Go 1.25.3 or later and PostgreSQL 16 or later. Database access uses pgx,
the same driver used by RatingDon.

Create the service role and database using a PostgreSQL administrator account.
The role created by `createuser` uses its default non-superuser privileges.

```sh
createuser --pwprompt donposter
createdb --owner=donposter donposter
```

Keep the connection string in your environment. Use the actual host, port,
password and TLS settings of your PostgreSQL deployment. This example connects
to a local PostgreSQL instance.

```sh
export DATABASE_URL='postgresql://donposter:YOUR_PASSWORD@127.0.0.1:5432/donposter?sslmode=disable'
go run ./cmd/migrate
go run ./cmd/poster -addr 127.0.0.1:8091
```

Migrations run explicitly, independently of HTTP startup. The initial migration
creates typed columns, identity IDs and JSONB arrays. Applying it again is safe.
The second migration adds record versions for concurrent administration edits.
The HTTP process uses PostgreSQL exclusively.
The default listener accepts connections from this computer only. Stop with Ctrl+C.

## Administration

The preview is accessible from the internal network.

- [DonPoster slideshow administration](http://127.0.0.1:8093/admin)
- [RatingDon receptionist administration](http://127.0.0.1:8094/admin)

DonPoster uses `POSTER_ADMIN_PASSWORD` and RatingDon uses `RATING_ADMIN_TOKEN`
from the preview deployment's private `deployment.env` file.

Open `http://127.0.0.1:8091/admin`. On first start the application generates a
random password and saves it in `data/admin-password` with owner-only permissions.
Read that file locally to sign in. You can supply `ADMIN_PASSWORD` instead.
Passwords and generated session tokens are kept out of application logs.

```sh
cat data/admin-password
```

The administration UI supports creating, editing, duplicating and deleting pages,
background colors, images and videos, and positioned text/media elements. A 16:9
preview shows the current page. Slideshow editing supports ordered page selection,
timing, transition effects, unique addresses, playback flags and list ordering.

Edits save into the DonPoster database. Existing Python pages are independent.
The Go browser player is available at `/slideshow/<slug>`, with single-page
previews at `/page/<id>`. Playback controls update the player within three seconds.
Open the **Планшеты** section to choose the slideshow for each enrolled tablet.
Choose a show in its card and click **Применить**. **Общая подборка** resets the
RatingDon default. Assignments are shared with the RatingDon administration UI
and persist in its database. Devices may be configured while offline; they
apply the selection on reconnect. An active guest rating finishes before the
player switches.

For native execution, set `RATINGDON_URL` to the RatingDon origin (for example,
`http://127.0.0.1:8080`) and `RATINGDON_ADMIN_TOKEN` to its administrator token.
The preview Compose file supplies these settings automatically. Without them,
slideshow editing still works and the tablet section reports that integration
is not configured. Enroll new devices in RatingDon. The tablet list refreshes
every five seconds; **Обновить** also reloads the available shows.

Uploads are stored in `data/uploads`, configurable with `-uploads`. Supported
formats are JPEG, PNG, GIF, WebP, MP4 and WebM, up to 200 MiB per file. File type
is checked from the content. Uploads use generated names and are published only
after a complete write. HTTP range requests support video seeking. Deleting a
page retains its media files because other pages can reference the same file.
Back up PostgreSQL and the uploads directory together.

Administration uses HttpOnly, SameSite=Strict session cookies and CSRF tokens
on writes. Sessions expire after 12 hours and are invalidated on restart or
logout. Login attempts are rate limited. For an HTTPS reverse proxy deployment,
set `ADMIN_COOKIE_SECURE=true`. The default listener is local HTTP.

Every edit carries the version read by that administrator. A stale edit returns
409 and retains the newer database values. Refresh the section and reopen the
record to edit the latest version. Page deletion also removes its references
from slideshows in one transaction. List reordering validates all versions and
rolls back the entire reorder if any item changed.

## Import a Python snapshot

Use a consistent, independent SQLite backup at `data/poster.db`. The importer
requires a C compiler for the [SQLite driver](https://github.com/mattn/go-sqlite3).
The HTTP application itself builds with `CGO_ENABLED=0`.

```sh
go run ./cmd/import-sqlite -source data/poster.db
```

Run migrations before importing. Import requires empty destination tables and
copies pages and slideshows in one transaction. Invalid input rolls back both
collections. A repeated import into a populated database is rejected. Imported
IDs are preserved and PostgreSQL identity sequences are advanced for later edits.
Page references retain their order, duplicates and string/numeric representation.
Missing referenced pages retain the existing player behavior of being skipped.

The SQLite source is opened in read-only mode. Database files, credentials and
media are excluded from version control. Import copies page descriptions and
media URLs. Transferring the media files belongs to the player stage.

## API

| Method | Path | Response |
| --- | --- | --- |
| GET | `/health` | Process health |
| GET | `/api/time` | Current Unix time in milliseconds |
| GET | `/api/slideshows` | Ordered slideshow list |
| GET | `/api/slideshow/{id}` | Slideshow by numeric ID |
| GET | `/api/slideshow/slug/{slug}` | Slideshow by slug |
| GET | `/api/slideshow/slug/{slug}/status` | Playback flags, page count and content revision |
| GET | `/api/slideshow/slug/{slug}/content` | Ordered available pages, settings and content revision |
| GET | `/api/page/{id}` | Page with decoded elements |
| GET | `/slideshow/{slug}` | Browser player |
| GET | `/page/{id}` | Single-page preview |
| GET | `/ready` | PostgreSQL readiness |

Administration API requests require a session cookie. Mutations also require the
`X-CSRF-Token` returned by login or `GET /api/admin/session`.

| Method | Path | Operation |
| --- | --- | --- |
| POST | `/admin/login` | Sign in with a JSON password |
| POST | `/admin/logout` | Revoke the current session |
| GET | `/api/admin/session` | Current session CSRF token |
| GET, POST | `/api/admin/pages` | List or create pages |
| GET, PUT, DELETE | `/api/admin/pages/{id}` | Read, update or delete a page |
| POST | `/api/admin/pages/{id}/duplicate` | Copy a page |
| GET, POST | `/api/admin/slideshows` | List or create slideshows |
| PUT, DELETE | `/api/admin/slideshows/{id}` | Update or delete a slideshow |
| POST | `/api/admin/slideshows/{id}/play` | Set the playback flag |
| POST | `/api/admin/slideshows/{id}/stop` | Clear the playback flag |
| POST | `/api/admin/slideshows/reorder` | Atomically reorder versioned IDs |
| POST | `/api/admin/upload` | Upload multipart field `file` |
| GET | `/api/admin/tablets` | List tablets and their assigned shows through RatingDon |
| PUT | `/api/admin/tablets/{device_id}/slideshow` | Assign `{"slug":"reception"}` or reset with an empty slug |
| GET, HEAD | `/uploads/{filename}` | Read an uploaded image or video |

Legacy fields, JSON arrays, null values and slideshow ordering are preserved.
Timestamp columns are returned as text to preserve the existing API date style.
Unknown IDs and slugs return 404. Unsupported methods on these routes return 405.
The content revision is deterministic within this service and uses Go JSON
serialization. Its hash can differ from the Python implementation for the same
content. Consumers must treat it as an opaque change marker.

## Verification

```sh
go test ./...
TEST_DATABASE_URL='postgresql:///donposter_dev?host=/tmp' go test ./...
```

The first command runs local SQLite import-adapter and HTTP tests. PostgreSQL
integration tests require `TEST_DATABASE_URL` and create an isolated, randomly
named schema within that database. The test role needs schema creation rights.
Tests remove only the schema they created. They cover migration retries,
transaction rollback, repeat-import protection, API reads and identity sequences.
Administration tests cover login/logout, CSRF, stale-edit rejection, unique slugs,
transactional reference cleanup, reorder rollback, upload validation and media
range responses.

## Player and deployment

The player supports images, inline muted video, text/media elements, five
transition modes, synchronized automatic advancement and manual navigation.
Arrow keys or swipes select a page for 15 seconds before automatic playback
resumes. Content revisions and playback flags are checked every three seconds.
RatingDon invitations pause the player and video until the guest finishes or the
invitation expires. The same iframe remains mounted throughout the interaction.

The preview Compose project runs both Go services with separate databases and
users in one PostgreSQL instance. It publishes ports 8093 and 8094 on the
configured address. Database storage and media use persistent volumes.

Build, media transfer, backup, restore and autostart are described in
[English](docs/operations.en.md) and [Russian](docs/operations.ru.md).

Imported data is a point-in-time snapshot. Edits made subsequently in the Python
administration UI require a planned refresh before a production cutover. Validate
the preview on a physical tablet before changing its working address.

## Full-slide media and page selection

In a page editor, select a photo or video element and click **На весь слайд**
to use it as the background. It fills the slide without stretching; edges may
be cropped if the media and screen have different aspect ratios. Save the page
to apply the change. Use **Загрузить фон** to upload background media directly.

The slideshow editor places the library picker above the selected-page list.
The list scrolls separately, so adding a page remains accessible in large
slideshows. A page may be reused in any number of slideshows. Saving a slideshow
does not change which slideshow is assigned to a tablet.
