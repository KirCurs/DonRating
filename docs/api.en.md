# HTTP API

[Русский](api.ru.md)

The default local base URL is `http://127.0.0.1:8080`.
The examples use `$BASE_URL` for this address. RatingDon POST and PUT bodies
must contain one JSON object of at most 4096 bytes. Unknown fields and extra
JSON values are rejected. Send `Content-Type: application/json`.

## Authorization

Protected routes accept `Authorization: Bearer <token>`.
Receptionists use `ADMIN_TOKEN`. Tablets use their own token from
`DEVICE_TOKENS_JSON` or the secret issued at enrollment. A tablet token cannot
access another device. If a configured token is unset, access is restricted to
loopback requests with a local Host. Enrolled tablets always require their
secret. When an Origin header is present, its host must match the request Host.
UI pages are public. The API checks authorization separately.

## Endpoints

| Method and path | Access | Successful response |
| --- | --- | --- |
| `GET /health` | Public | 200, plain text `ok` |
| `GET /ready` | Public | 200, `{"ready":true}`. Returns 503 if the database check fails |
| `GET /version` | Public | 200, plain text version |
| `POST /api/admin/devices` | Receptionist | 201, device ID, name, and enrollment URL |
| `POST /requests` | Receptionist | 201, created request |
| `POST /request` | Receptionist | Alias of `/requests` |
| `GET /requests/{id}` | Receptionist | 200, request |
| `GET /api/admin/state` | Receptionist | 200, devices and latest requests |
| `GET /api/admin/slideshows` | Receptionist | 200, playlist catalog |
| `PUT /api/admin/devices/{device_id}/slideshow` | Receptionist | 200, tablet ID and saved assignment |
| `GET /api/tablets/{device_id}/state` | Tablet | 200, active request or `null` within the state object |
| `POST /api/tablets/{device_id}/ack` | Tablet | 200, `{"ok":true}` |
| `POST /api/tablets/{device_id}/answer` | Tablet | 200, answered request |
| `POST /rating` | Receptionist | 200, answered request (compatibility endpoint) |
| `GET /rating/{request_id}` | Receptionist | 200, `{"request_id":"…","score":5}` |

## Request object

```json
{
  "id": "b7726c54-3561-490e-86b2-4d7e8c97a100",
  "device_id": "reception-1",
  "status": "answered",
  "created_at": "2026-11-16T10:00:00Z",
  "expires_at": "2026-11-16T10:00:30Z",
  "answered_at": "2026-11-16T10:00:05Z",
  "score": 5
}
```

`answered_at` and `score` are omitted until an answer is accepted.
Timestamps use RFC 3339. Status values are `pending`, `displayed`, `answered`,
and `expired`. The server generates a UUID for each request.

## Request sequence

First, the tablet calls its `/state` endpoint to establish presence.
Keeping the tablet page open performs this automatically.
Export `ADMIN_TOKEN` and `TABLET_TOKEN` before running the examples.
Use the selected tablet's token in `TABLET_TOKEN`.

```sh
export BASE_URL='http://127.0.0.1:8080'
curl -sS "$BASE_URL/api/tablets/reception-1/state" \
  -H "Authorization: Bearer $TABLET_TOKEN"

curl -sS -X POST "$BASE_URL/requests" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"device_id":"reception-1"}'
```

Copy the returned `id` into `REQUEST_ID`. Requests expire after 30 seconds by
default. A request can be created within eight seconds of the latest successful
tablet state poll. Keep the tablet tab open for manual checks.

```sh
export REQUEST_ID='UUID_FROM_RESPONSE'
curl -sS -X POST "$BASE_URL/api/tablets/reception-1/ack" \
  -H "Authorization: Bearer $TABLET_TOKEN" \
  -H 'Content-Type: application/json' \
  -d "{\"id\":\"$REQUEST_ID\"}"

curl -sS -X POST "$BASE_URL/api/tablets/reception-1/answer" \
  -H "Authorization: Bearer $TABLET_TOKEN" \
  -H 'Content-Type: application/json' \
  -d "{\"request_id\":\"$REQUEST_ID\",\"score\":5}"
```

Retrying the same score returns 200 with the stored answer, even after its
original deadline. A different score for an answered request returns 409.
An attempt to answer an unanswered request after expiry returns 410.

## Screen state

Both responses include `server_now` in RFC 3339 format. For a countdown, use
the difference between `expires_at` and `server_now`. Between polls, subtract
elapsed time using the browser's monotonic clock.

`GET /api/tablets/{device_id}/state` also returns `device_id`, `request` (active
request or `null`), `slideshow_configured`, `slideshow_slug` and `slideshow_url`.
An explicit assignment uses a URL such as `/slideshow/?show=reception`.
The default playlist has an empty slug and uses `/slideshow/`. The URL is
empty when no source is configured.

`GET /api/admin/state` also returns `request_ttl_seconds`,
`slideshow_configured`, `slideshow_selection_available` and a `devices` array.
Each device includes `id`, `name`, `slideshow_slug` and the following fields.

- `last_seen` is the latest successful state poll timestamp (RFC 3339) or
  `null` if there has been none since startup. Failed database reads do not refresh it.
- `online` means the last successful poll was less than eight seconds ago.
  This does not confirm playback.
- `request` is the latest request, including a closed one, or `null`.
  Overdue unanswered requests appear as `expired`. Reading the overview
  leaves the stored status unchanged.

`slideshow_selection_available` indicates that playlist selection is configured.
The upstream catalog may still be unavailable. A `displayed` acknowledgement
applies only to the rating form.

## Errors

Handlers and authorization checks return JSON errors with a code and a message.

```json
{"error":"expired","message":"Время для ответа истекло"}
```

Messages are currently in Russian. Use the machine-readable `error` code
for programmatic handling.

| HTTP | `error` | Meaning |
| --- | --- | --- |
| 400 | `invalid_json` | Body does not match the expected JSON format |
| 400 | `unknown_device` | Unknown tablet when creating a request |
| 400 | `invalid_request`, `invalid_rating` | Invalid data or score outside 1–5 |
| 400 | `invalid_slideshow`, `unknown_slideshow` | Invalid slug or playlist missing from the catalog |
| 401 | `unauthorized` | Missing or invalid token |
| 403 | `origin_denied` | Request origin is not allowed |
| 404 | `not_found` | Request or rating not found, or request belongs to another tablet |
| 404 | `unknown_device` | Unknown tablet in a device route |
| 409 | `device_offline` | Tablet is offline |
| 409 | `active_request` | Device already has an active request |
| 409 | `already_answered` | Attempt to change an answer or act on a closed request |
| 410 | `expired` | Request deadline has passed |
| 500 | `storage_error` | Storage operation failed |
| 502 | `catalog_unavailable` | DonPoster catalog could not be retrieved |
| 503 | `selection_unavailable` | Playlist selection is unavailable |
| 503 | `not_ready` | Readiness check could not reach the database |

Router and static file errors, including 404/405, may be plain text.

The compatibility endpoint `POST /rating` accepts
`{"request_id":"…","score":5}`. It also requires an issued request and enforces
its lifecycle. An arbitrary identifier cannot create a new rating.

## Enrolling a tablet

`POST /api/admin/devices` accepts `{"name":"Reception left"}`. Names are trimmed,
required, and limited to 100 Unicode code points. The server generates the device
ID and a random 256-bit key, persists its SHA-256 digest and returns an enrollment link.

```json
{
  "id": "tablet-b7726c54-3561-490e-86b2-4d7e8c97a100",
  "name": "Reception left",
  "tablet_url": "/tablet?device_id=tablet-b7726c54-3561-490e-86b2-4d7e8c97a100#token=GENERATED_SECRET"
}
```

Open the relative URL on the application origin. The secret is disclosed only
in this creation response. Device state responses omit it.
Enrolled devices use their key even when accessing the application locally.
`GET /api/admin/state` includes both configured and enrolled devices.
Enrollment errors include 400 `invalid_device`, 409 `device_conflict`,
500 `registration_failed`, and 503 `registration_unavailable` if the storage
implementation does not support enrollment. Database failures use `storage_error`.

## Tablet slideshow assignment

Both routes use receptionist authorization. `GET /api/admin/slideshows`
returns the configured source's catalog. The example includes optional
metadata and a legacy playlist.

```json
[
  {"name":"Reception","slug":"reception","is_default":true,"is_playing":true,"page_count":4},
  {"name":"Hall","slug":"hall","is_playing":false,"page_count":0},
  {"name":"Archive","slug":"archive"}
]
```

- `name` and `slug` are the playlist title and identifier.
- `is_default: true` marks the entry matching the playlist slug in `SLIDESHOW_URL`.
- `is_playing` indicates whether DonPoster has playback enabled. `page_count`
  counts entries in `page_ids`, including repeats. RatingDon omits the list of
  slide IDs and does not check the availability of individual files.
- If the source omits these values or uses an unsupported format, the
  corresponding fields are absent. Missing values are unknown. Explicit
  `false` and `0` indicate paused playback and an empty playlist respectively.

`PUT /api/admin/devices/{device_id}/slideshow` accepts `{"slug":"reception"}`
and returns `{"device_id":"reception-1","slideshow_slug":"reception"}` (200).
The response confirms a saved assignment, even when the tablet is offline.
The server checks nonempty slugs against the catalog. Sending `{"slug":""}`
removes the assignment and restores the default without fetching the catalog.
Clients cannot supply a different source URL.
