# UI guide

[Русский](ui.ru.md)

## Receptionist screen

Open `/admin`. If authorization is enabled, enter the receptionist token.
Use **«+ Подключить планшет»** (Connect a tablet), enter a name and click
**«Создать ссылку»**. Scan the QR code with the tablet camera or open the link
once on the tablet. Use the application's network address for a physical
tablet. Both the QR code and the link contain a secret. Share them only with staff.

The browser generates the QR code locally. If generation fails, the link
remains available. The server issues the key only at enrollment and stores its
SHA-256 digest in PostgreSQL. Reopen the dialog to copy the link before
reloading the page, changing the receptionist key or starting another enrollment.

Choose a tablet in **«Показать планшеты»** (Show tablets), or show all cards.
Registration survives server restarts. Each card shows three separate signals.

| Display | Meaning |
| --- | --- |
| «В сети» (Online) and last contact | The tablet successfully polled RatingDon less than eight seconds ago. After a server restart, wait for the next poll. |
| Playlist and playback setting | The assignment comes from RatingDon and the playback setting comes from DonPoster. Check the image on the physical tablet even when playback is enabled. |
| Latest rating request | The card shows the pending invitation, form acknowledgement, expiry or final score. A new request replaces the previous one on the card. |

Click **«Запросить оценку»** (Request a rating) when the tablet is online and
has no active request. The server generates the request ID and expiration time.
The countdown uses server time. If the receptionist page loses contact with
RatingDon, it shows **«Связь не подтверждена»** (Connection unconfirmed).
The button becomes available again once connected to an online, idle tablet.

Playback settings and the technical device ID are under **«Настройки планшета»**
in each card. Refresh the catalog under **«Настройки показа и список плейлистов»**
below the cards.

## DonPoster content workflow

The three buttons at the top guide users through slides, playlists and screens.
In **«Слайды»**, create a slide and use **«Загрузить фото или видео»** to fill it
with an image or video up to 200 MiB. Media is cropped to fill the slide. An empty
slide name is filled from the uploaded filename. Save the slide. Text, overlays
and positioning remain available in advanced settings.

In **«Плейлисты»**, select slides, arrange them and set their duration. This
duration also applies to videos. Transitions and the URL are in an expandable
section. Save the playlist and enable playback on its card.

In **«Экраны»**, choose a playlist for each tablet and click **«Сохранить показ»**.
Alternatively, click **«Выбрать экраны»** on a playlist card, then
**«Назначить на этот экран»** on the target tablet. Playlist cards list explicit
assignments only. Enroll new devices through RatingDon.

## Guest screen

Open `/tablet?device_id=reception-1`.
To provision a token, open
`/tablet?device_id=reception-1#token=TABLET_KEY`.
The fragment is removed from the address. The token is stored in local browser
storage so it survives tab and browser restarts. Clearing site data, private
browsing, or a browser policy can require provisioning again. If persistent
storage is unavailable, the application falls back to tab session storage.
Keep the enrollment link in a secure place. The server cannot recover the key.

While idle, the tablet shows the slideshow or a local standby screen.
The standby screen stays visible until the player document signals startup.
If startup fails, the tablet retries with increasing delays during successful
RatingDon polls. This signal does not confirm the first frame. If the player
loads but slides are missing, check the playlist and media files in DonPoster.

An invitation displays a rating form with scores from 1 to 5.
A successful submission shows a thank-you message for two seconds and returns
to the idle screen. Unanswered requests close at their deadline.
Temporary submission failures preserve the selected score for retry until expiry.

For local verification, open the receptionist and tablet pages in separate tabs.
A physical tablet requires network access to the Go application, its own token,
and HTTPS. The default Compose configuration publishes only on loopback.

## Frontend changes

The main files in `internal/httpapi/web` are grouped by screen.

- `admin.html`, `admin.css`, `admin.js` implement the receptionist interface.
- `tablet.html`, `tablet.js`, `tablet-display.js` handle the guest screen, fullscreen and screen wake lock.
- `app.css` and `app.js` provide shared styles and API utilities.

Files are embedded in the binary. After changes, restart `go run ./cmd/feedback`
or rebuild the Docker image. The main interface uses local assets.
The external player may have its own CDN dependencies.

The application UI is currently in Russian. The labels quoted here match
what users see on screen.

## Fullscreen and screen sleep

Tap **«На весь экран»** (Fullscreen) on the tablet to make the entire application
fullscreen. The slideshow, form, and thank-you screen remain on that same page.
Normal rating transitions do not exit fullscreen. If fullscreen is exited,
the control becomes available again. The application also requests a screen wake
lock when supported, and attempts to reacquire it when the page becomes visible.

Browsers require a user gesture to enter fullscreen and allow users to exit it. For unattended tablets, use the operating
system's kiosk or single-app mode. Setup depends on the tablet OS and browser.
Wake lock requires a secure context (HTTPS or a browser-trusted local origin),
is not supported by all devices, and may be denied by device settings.

## Choose a slideshow per tablet

Expand **«Настройки планшета»** in the device card, select a playlist under
**«Что показывать на планшете»** and click **«Сохранить показ»**. Each tablet has
its own assignment in PostgreSQL. **«Плейлист по умолчанию»** restores the player
configured by `SLIDESHOW_URL`. An offline tablet receives the selection when it
reconnects. An open rating form finishes before playback switches.

Selection requires a compatible `/slideshow/<slug>` source exposing
`/api/slideshows`. The catalog refreshes approximately every 30 seconds and
when the page detects an assignment change. Click **«Обновить список плейлистов»**
in the settings below the cards to see changes immediately.

| Message | Action |
| --- | --- |
| Плейлист не найден | Choose another playlist or restore the default. If the default is missing, check `SLIDESHOW_URL`. |
| Плейлист пуст | Add slides in DonPoster and save the playlist. |
| Показ на паузе | Open «Плейлисты» in DonPoster and click «Запустить». |
| Каталог DonPoster недоступен | Retry the catalog refresh. Selection is temporarily disabled. Ratings remain available if RatingDon and the tablet are connected. |
| Источник не сообщает, включён ли показ | Check playback in the source application and on the tablet. Older sources may supply only a name and a slug. |

If a selected playlist disappears from the catalog before you save it,
choose another one. The page blocks saving a missing selection.
