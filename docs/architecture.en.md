# Architecture

[Русский](architecture.ru.md)

The repository contains two Go services with separate builds, migrations and
PostgreSQL databases. RatingDon owns devices, playlist assignments, rating
requests and answers. DonPoster manages slides, media files and playlists.
The services communicate over HTTP.

```mermaid
flowchart LR
    A[Receptionist browser] --> H[RatingDon API]
    T[Tablet browser] --> H
    H --> S[feedback.Store]
    S --> DB[(RatingDon database)]
    T --> P[RatingDon proxy]
    H -->|Catalog| X[DonPoster]
    P -->|Player and media| X
    X --> D[(DonPoster database)]
    X --> F[Media files]
    X -->|Devices and assignments| H
```

## Packages

| Path | Responsibility |
| --- | --- |
| `cmd/feedback` | Startup, component wiring, shutdown signals |
| `internal/config` | Environment parsing and validation |
| `internal/httpapi` | Routing, authorization, JSON, HTTP errors |
| `internal/httpapi/web` | Receptionist and tablet screens, embedded with `go:embed` |
| `internal/feedback` | Models, validation, request lifecycle, storage operations |
| `internal/postgres` | pgx connection pool creation and connectivity checks |
| `internal/slideshow` | Proxy for permitted external player resources |
| `migrations` | Versioned PostgreSQL schema changes |

HTTP handlers depend on the `RatingScore` interface declared in `httpapi`.
`feedback.Store` implements it for PostgreSQL. HTTP tests use a stub.
SQL and transactions live in the store. Handlers translate application errors
into HTTP responses. There is no separate service layer in this implementation.

## Requests and answers

`rating_requests` stores the request UUID, device, status, and timestamps.
`ratings` stores a request ID and a score from 1 to 5. The tables are joined on
`ratings.request_id = rating_requests.id`. Existing legacy ratings without
corresponding requests are preserved.

```mermaid
stateDiagram-v2
    [*] --> pending: receptionist creates request
    pending --> displayed: tablet acknowledges display
    pending --> answered: answer accepted
    displayed --> answered: answer accepted
    pending --> expired: deadline reached
    displayed --> expired: deadline reached
    answered --> [*]
    expired --> [*]
```

A tablet can submit a valid `pending` request before the server receives the
form acknowledgement. The client closes the form at the server-provided
deadline even if connectivity is lost.

`GET /api/admin/state` reports overdue `pending` and `displayed` requests as
`expired` at the start of the SQL statement without changing stored history.
A tablet poll, a lookup by request ID, an acknowledgement, an answer or a new
request for that device can persist expiry. There is no background cleanup job.
An accepted answer remains `answered` after the original deadline.

## Concurrent access

Request creation uses a per-device transaction advisory lock and a partial
unique index to enforce one active request per device. Answer submission locks
the request row with `FOR UPDATE`. Inserting the rating and changing the status
to `answered` happen in one transaction.

Retrying the same answer returns the stored result, even after the original
deadline. Attempting to change an accepted score returns a conflict.
Requests belonging to another tablet are treated as not found.

Migration `000005` adds `device_slideshows` for explicit assignments.
Restoring the default removes the device's assignment. Migration `000006`
adds the `rating_requests_device_history` index on
`(device_id, created_at DESC, id DESC)`.

Admin state reads the registry and assignments separately. It fetches the latest
request for all known device IDs in one SQL statement using `unnest` and
`LATERAL` with `LIMIT 1`. The greatest `id` breaks ties on creation time.
The active request lookup during a tablet poll normally runs one `SELECT`
without an explicit transaction. For an overdue request, a conditional
`UPDATE` closes only the observed row if it is still active.

## Connectivity and slideshow

The tablet polls the API approximately one second after each completed poll.
The server updates `last_seen` after successfully reading both the active
request and the playlist assignment. A device is `online` while that timestamp
is less than eight seconds old. These timestamps are protected by a mutex and
kept in process memory. Successful tablet polls restore presence after a restart.

The playlist status on a device card comes from the DonPoster catalog. Tablet
connectivity, the playback setting in DonPoster and actual playback on the
screen can differ.

The `/slideshow/` proxy exposes supported player resources for read-only access.
It does not forward RatingDon tokens or cookies. For the player document it
requires an HTTP 200 HTML response and injects a script for communication
with the tablet page.

At `DOMContentLoaded`, the script sends `don:ready` if a player script is
present and no local script errors were detected during startup. The tablet
page checks the message origin, source window and URL. This is a local signal
that the document started. It does not verify the first frame or report
playback to the receptionist.

The standby screen stays visible until this signal arrives. If `load` fires
without confirmation, the tablet retries while idle with a delay that grows
from 2 to 30 seconds. If `load` itself stalls, the first attempt gets 25 seconds.
Retries depend on successful state polls. Once started, the player handles
content refreshes. The tablet pauses the player during a rating and resumes
it in the same iframe.

## Deployment boundaries

The pilot runs one RatingDon process. Multiple replicas would require shared
device presence tracking. Devices can be configured at startup or enrolled
through the administrator API.
Enrolled device names and token digests are stored in `device_registry`.
Configured IDs take precedence if they overlap an enrolled ID.
Receptionists share one RatingDon access token.
