# adsb-explorer architecture

Web app showing live aircraft received by a local RTL-SDR dongle. Hobby project.

## Processes

1. **Decoder:** `dump1090-mutability` owns the dongle and writes `aircraft.json` once per second. For the Raw screen it also serves its messages on localhost.
2. **App:** one Go binary, web UI embedded. Reads the decoder's output; never touches the USB device itself.

With Docker Compose, the usual way, the app starts the decoder as its child in the same container ([Deployment (Docker Compose)](#deployment-docker-compose-owner-request-2026-12-23)). With systemd they are the services `adsb-decoder` and `adsb-explorer`.

No Cloud Run, GKE or Terraform: the hardware is local. GitHub Actions tests, builds and publishes the image; it deploys nothing.

## Scope

Done: live 2D and 3D maps, Radar and Raw screens, accounts, history, lookups, online aircraft, proximity warnings, Docker images for amd64, arm64 and arm/v7. Not tested on a real Raspberry Pi yet. Postponed: optional Claude API features (key from an env var; answers only from received or looked-up data, guesses labeled).

## Toolchain and layout

Module `adsb-explorer`, `go 1.26`, `CGO_ENABLED=0`, targets linux/amd64, arm64, armv7.

```
cmd/adsb-explorer/   main: flags, wiring, graceful shutdown
internal/
  aircraft/          model, aircraft.json parsing
  airspace/          FAA maps for the Radar screen
  auth/              users, roles, sessions, rate limit
  config/            config file and environment
  decoder/           starts, stops and watches the decoder
  feed/              poller, snapshots, trails
  health/            health check of the container
  history/           flights, tracks and statistics in SQLite, replay data
  lookup/            aircraft and routes from adsbdb
  modes/             Beast parser and Mode S decoder
  online/            aircraft from adsb.lol or OpenSky
  rawfeed/           raw messages from the decoder
  server/            routes, WebSockets, security headers
  weather/           air pressure for the Radar screen
web/                 embed.go and the Vue sources (`src/`), tests (`test/`), tools (`tools/`)
  src/direction.js   which way an aircraft points, for every view
  src/map3d/, radar/, raw/, replay/   the parts loaded only when opened
deploy/              Compose file for users, systemd units with installer, polkit rules
docs/                user guides, pictures
```

The built UI is in `web/dist` and embedded from there; see [Build](#build).

## Config

`-config <path>` flag (default `config.json`). The installed service uses `config.json` in the repository folder. Never committed. `config.example.json` is committed.

```json
{
  "listen": "0.0.0.0:8095",
  "aircraft_json": "/run/adsb-decoder/aircraft.json",
  "data_dir": "data",
  "location": {"lat": 0.0, "lon": 0.0},
  "allowed_origins": []
}
```

- All fields optional; the values above are the defaults, except `location`, which defaults to absent (the example file omits it and the README explains how to add it).
- Unknown fields, out-of-range coordinates and malformed JSON are startup errors. A missing config file at the default path means defaults; a missing file given explicitly with `-config` is an error.

## Ingest

Poll `aircraft_json` every second. Accept both dialects:

| Meaning | dump1090-mutability | readsb |
|---|---|---|
| altitude ft | `altitude` (number or `"ground"`) | `alt_baro` (number or `"ground"`) |
| ground speed kt | `speed` | `gs` |
| vertical rate ft/min | `vert_rate` | `baro_rate` |

Both use `hex`, `flight` (space padded), `squawk`, `lat`, `lon`, `track`, `seen`, `seen_pos`, `messages`, `rssi`, and top-level `now`.

Edge cases:
- Missing values are omitted from output, never zero-filled.
- `hex` of `000000` or empty is dropped. `~` prefixed (non-ICAO) addresses are kept.
- Aircraft with `seen` > 60 s are dropped. `lat`/`lon` are omitted if either is missing or `seen_pos` > 60 s.
- File missing, unreadable, half-written or with `now` older than 10 s: `decoder.ok` is false, the aircraft list is empty, `decoder.error` says why. The app keeps running and logs state changes once, not every second.

## Internal interfaces

```go
// internal/aircraft
func Parse(data []byte) (Frame, error) // Frame{Now time.Time; Aircraft []Aircraft}

// internal/feed
type Source interface{ Read(ctx context.Context) (aircraft.Frame, error) }
```

The feed takes a `Source` and an injectable clock, keeps the latest `Snapshot`, and fans it out to subscribers. A slow subscriber never blocks others; it just misses intermediate snapshots.

## HTTP API

Routes use Go 1.22 ServeMux patterns. Index is `GET /{$}` so API method mismatches still return 405.

| Route | Auth | Notes |
|---|---|---|
| `GET /healthz` | no | `200 {"status":"ok"}` |
| `GET /login` | no | login page |
| `POST /api/login` | no | JSON body; sets cookie |
| `POST /api/logout` | yes | clears session, `204` |
| `GET /static/...` | only `login.js`, `style.css` are public | |
| `GET /{$}` | yes | unauthenticated: `303` to `/login` |
| `GET /api/me` | yes | |
| `GET /api/snapshot` | yes | current snapshot |
| `GET /ws` | yes | WebSocket, one snapshot per text message |

Unauthenticated API and WebSocket requests get `401 {"error":"unauthorized"}`.

`POST /api/login` requires `Content-Type: application/json`:

```json
{"username": "admin", "password": "..."}
```
`200`:
```json
{"username": "admin", "role": "admin"}
```
Errors: `400 {"error":"invalid request"}`, `401 {"error":"invalid credentials"}`, `429 {"error":"too many attempts"}` with `Retry-After`.

`GET /api/me` returns the same `{"username","role"}` object.

`GET /api/snapshot` and each `/ws` message:

```json
{
  "now": "2026-01-01T12:00:00Z",
  "decoder": {"ok": true, "error": ""},
  "location": {"lat": 10.5, "lon": 20.5},
  "aircraft": [
    {"hex": "abc123", "flight": "TEST123", "squawk": "1200", "lat": 10.6, "lon": 20.6,
     "altitude": 3850, "on_ground": false, "speed": 156, "track": 195, "vert_rate": -640,
     "seen": 0.1, "seen_pos": 0.4, "messages": 927, "rssi": -18.9}
  ]
}
```

`location` is omitted when not configured. `aircraft` is always an array, sorted by `hex`. `hex` is lowercase, `flight` trimmed. `on_ground` true means `altitude` is omitted.

## Auth

See "Users and roles". Cookie `adsb_session`: HttpOnly, SameSite=Strict, Path=/, Secure when the request is TLS or `X-Forwarded-Proto: https`. Open WebSockets close when their session ends.

## Behind a reverse proxy

- WebSocket (`github.com/coder/websocket`), server ping every 30 s; client reconnects with backoff, and returns to `/login` on 401.
- Origin is accepted when its host equals `Host` or `X-Forwarded-Host`, or is listed in `allowed_origins`.
- All URLs in the UI are relative.

## Web UI (phase 1)

- Leaflet 1.9.4 vendored (no CDN) and OpenStreetMap tiles with attribution. Without internet the app still works, minus tiles.
- Markers for aircraft with positions, a plain list of all aircraft (callsign or hex, altitude, speed), aircraft count, connection and decoder status, logout.
- Center on `location` if present, else fit to the first aircraft positions.
- Login page. No inline scripts or styles: CSP is `default-src 'self'; img-src 'self' data: https://tile.openstreetmap.org; connect-src 'self'`.
- `Referrer-Policy: strict-origin-when-cross-origin` (OSM tile policy needs a Referer).
- Render received strings with `textContent`, never `innerHTML`.

## Deployment (systemd)

- `adsb-decoder.service`: `DynamicUser`, `SupplementaryGroups=plugdev`, `RuntimeDirectory=adsb-decoder`, runs `dump1090-mutability --quiet --fix --write-json /run/adsb-decoder --write-json-every 1`. No network ports. Maximum gain (the default).
- `adsb-explorer.service`: unprivileged, `StateDirectory=adsb-explorer` as `data_dir`, `Restart=on-failure`, hardening options. Runs the binary and config staged in `/var/lib/adsb-explorer-app`. A relative `data_dir` resolves under `/var/lib/adsb-explorer`.
- `adsb-explorer-stage.service`: oneshot pulled in by every start of the app. Runs as the repository owner and copies `<repo>/bin/adsb-explorer` and `<repo>/config.json` (0600) to `/var/lib/adsb-explorer-app` (owner:`adsb-explorer`, 0750). So `make build` + restart deploys, and root never opens a path the owner controls. `LoadCredential=` on the repository would let the owner read any root-only file through a symlink.
- Polkit rule `50-adsb-explorer.rules`: the installing user may start, stop and restart exactly `adsb-explorer.service` and `adsb-decoder.service` without a password; the `adsb-explorer` user may start and stop exactly `adsb-decoder.service`. No other units, verbs, `daemon-reload` or unit-file changes.
- `install.sh` (once, with sudo) writes the repository path and owner into the units and the rule. It never overwrites `config.json`; if missing, it copies the former `/etc/adsb-explorer/config.json`, else creates it from the example with `data_dir` `/var/lib/adsb-explorer`. It stops if an existing config would leave the current `auth.json` behind. On a reinstall it leaves a stopped decoder stopped.
- `reset-password.sh` runs `-reset-password` as the service user with the staged binary and config, then restarts the app.

## Deployment (Docker Compose) (owner request, 2026-12-23)

Replaces the systemd deployment after the switch; until then both exist in the repository and only one may run (one dongle, one port). The owner allows downtime of the live site for this work.

- **One service, one container** `adsb-explorer`: the Go app is the main process and runs `dump1090-mutability` as its child. No Docker socket, no systemd, no `privileged`.
- `compose.yaml` and `.env.example` sit in the repository root. `.env` is not committed. `docker compose up -d` is the whole installation, apart from the host's `dvb_usb_rtl28xxu` blacklist, which README explains.

### Settings (`.env`)

| Variable | Default | Meaning |
|---|---|---|
| `SDR_DEVICE` | empty | Serial number of the dongle; empty uses the first one found |
| `LOCATION_LAT`, `LOCATION_LON` | empty | Receiver position; both or neither |
| `PORT` | `8095` | Port on the host (Compose only; the app listens on 8095 inside) |
| `TZ` | `UTC` | Time zone for daily statistics |
| `ALLOWED_ORIGINS` | empty | Comma-separated, as `allowed_origins` |
| `HISTORY_DAYS`, `STATS_DAYS` | 30, 365 | Retention |
| `LOOKUPS` | `true` | adsbdb lookups |
| `DATA_DIR` | `./data` | Host folder for the database and login (Compose only; `/data` inside) |

The image itself sets `DECODER_MODE=process`, `AIRCRAFT_JSON=/run/adsb-decoder/aircraft.json` and `APP_DATA_DIR=/data`. Environment variables override `config.json`, which stays optional and is not mounted in the container. An empty variable counts as unset; an invalid one stops the start with a message naming the variable. No password in `.env`: the first start generates it as before (`initial-password.txt` in the data folder); reset with `docker compose run --rm adsb-explorer -reset-password`, then a restart.

### Decoder as a child process

- Config `decoder_mode` (`DECODER_MODE`): `systemd` (default, unchanged) or `process`, a second implementation of the existing `Controller` interface. API, states and UI are unchanged.
- Fixed arguments, no shell: as in `adsb-decoder.service`, plus the selected device. Output directory is a tmpfs.
- Restarts 10 s after an unexpected exit (state `starting`), also when the dongle is missing or busy. Decoder output goes to the log, repeated identical lines limited.
- **Release** stops the child (SIGTERM, SIGKILL after 5 s) and waits for its exit, so the dongle is really free. Released stays released across container restarts: a marker in the data folder.
- On SIGTERM: stop the child and flush history at the same time, then exit; no fixed limit on the flush, because a commit can take many seconds on a busy hard disk. `stop_grace_period: 90s` in `compose.yaml`, as with systemd. The child must not outlive the app, and no zombies.
- A serial that is not present is reported as such in the decoder error; never fall back silently to another dongle.

### Container

- Multi-stage build: web, Go (CGO off), then Debian 12 (bookworm) slim with its `dump1090-mutability` package; Debian 13 no longer has it. Base images pinned by version. Architectures amd64, arm64, arm/v7. Its librtlsdr (0.6.0) is older than the host's, so reception needs a live test before the switch.
- Runs as fixed non-root user and group 10001, with `group_add: ["46"]` (`plugdev`, a fixed id on Debian, Ubuntu and Raspberry Pi OS), `cap_drop: [ALL]`, `no-new-privileges`, read-only root, tmpfs for `/tmp` and decoder output.
- USB: bind mount `/dev/bus/usb` and `device_cgroup_rules: ["c 189:* rmw"]`, not a single device path, so replugging works. The rule covers all USB devices; file permissions limit it to those open to `plugdev`. libusb must find replugged devices without udev in the container; test it or document the limit.
- `DATA_DIR` must be writable by 10001. Wrong ownership gives a clear error with the command that fixes it.
- `restart: unless-stopped`; health check through a subcommand or flag of the binary against an unauthenticated `GET /healthz`, which reveals nothing beyond being up and stays healthy when the dongle is missing or released. Log size limited (`max-size`, `max-file`).
- CI publishes the image to GitHub's registry after all tests: `edge` and `sha-<commit>` from `main`, the version and `latest` from tags `v*`; never from pull requests. `deploy/compose.yaml` uses it; it must equal `compose.yaml` apart from the image, which CI checks.
- `SDR_GAIN` (environment only, like `SDR_DEVICE`): receiver gain from 0 to 50 dB, passed to the decoder, which takes the nearest step of the tuner. Empty is the maximum gain, 0 the lowest.

### Switch

Back up the data; stop and disable both systemd units; copy `/var/lib/adsb-explorer` (database, login) to `DATA_DIR` with owner 10001; start the container on the same port, so the proxy needs no change; check reception, login and history. Going back: `docker compose down`, then enable and start the two units; they still have the data from before the switch. Steps that need `sudo` are run by the owner.

## Phase 2

### Ingest and API

- A single aircraft entry that cannot be decoded (wrong type in any field) is skipped; the rest of the frame is used. The frame fails only if the top level is invalid. `Frame.Skipped` counts them, and the feed logs when the count changes between zero and non-zero.
- Each aircraft gets `"emergency"` when squawk is `7500` (`"hijack"`), `7600` (`"radio_failure"`) or `7700` (`"general"`); omitted otherwise.
- The feed keeps a trail per `hex`, in memory: a point is added when the position changes, points older than 10 minutes are dropped, at most 600 per aircraft. A trail disappears once its newest point is older than 10 minutes, so a short signal gap does not erase it. Trails are restored from the flight history after a restart.
- `GET /api/trails` (auth required) returns the current trails. `t` is Unix seconds of the position (`now - seen_pos`), `alt` is feet, omitted when unknown, 0 when on the ground.

```json
{"trails": {"abc123": [{"t": 1767268800, "lat": 10.6, "lon": 20.6, "alt": 3850}]}}
```

`trails` is always an object. Snapshots do not carry trails: the client loads them on every (re)connect and extends them from snapshots with the same rules.

### Web UI

- Aircraft icon: inline SVG built with DOM APIs, rotated to `track`; a neutral dot-style icon when `track` is unknown. Rotation is set through `element.style` (allowed by the CSP, `style` attributes in markup are not).
- Trails for all aircraft, all drawn the same; the selected one is not emphasized (owner request). Selection shows as the highlighted label and a thin, light ring around the aircraft, in 2D and 3D; it does not pulse and stays clearly weaker than the red emergency ring.
- Range rings at 25, 50, 100 and 150 nautical miles around `location`, labelled, plus a marker for the location. None without `location`.
- Clicking a marker or table row selects the aircraft and opens a details panel: callsign, hex, squawk, altitude, ground speed, track, vertical rate, position, distance and bearing from `location`, signal, messages, last seen. Unknown values show as a dash. See Automatic selection.
- Table: callsign/hex, altitude, speed, distance, squawk, seen. Click or keyboard to sort, toggling direction; unknown values always sort last; default distance ascending (callsign without `location`). The sort survives updates.
- Emergencies: red icon and row, pinned to the top of the table, and a banner naming the aircraft, squawk and meaning. The banner says it is the received squawk, which can be set in error.
- The map centers on `location`; user pan and zoom are never overridden.
- Pure logic (distance, bearing, sorting, trail maintenance, formatting) lives in `static/lib.js`, an ES module with no DOM access, tested with `node --test` from `web/`.

## Phase 2b: Vue UI

This section replaces anything above about plain-JavaScript files, the separate login page and which static files are public. Behaviour from phases 1 and 2 (data rules, map features, sorting, emergencies, reconnect, `textContent`-only rendering, no `v-html`) is unchanged.

### Build

- Vue 3 single-file components + Vite, plain JavaScript, no UI kit, router or state library. Leaflet 1.9.4 from npm (replaces the vendored copy). Versions locked in `web/package-lock.json`; install with `npm ci --ignore-scripts`.
- Sources in `web/src/`, pure logic in `web/src/lib.js` with tests in `web/test/` (`node --test`). Output in `web/dist/`, not committed except `web/dist/.gitkeep`, so Go builds and tests without Node. `web/embed.go` embeds `all:dist`; `web.FS` has files at `dist/...`.
- `make build` runs the web build first. Without a built UI the server still starts and `/` says the UI was not built.
- CSP is unchanged: no eval, no inline scripts, no `style` attributes in served HTML, no web fonts or CDNs.

### Routes

| Route | Auth |
|---|---|
| `GET /{$}` and `GET /login` | no, both serve `dist/index.html` |
| `GET /assets/...` and other files in `dist` | no (code and icons only, no data) |
| `/api/*` except login, and `/ws` | yes, `401` as before |

The app calls `GET api/me` on load and shows the login view on `401`, without a redirect. `/static/...` is removed. No directory listings. `index.html` is `no-cache`; hashed assets are cached as immutable. All asset URLs are relative (`base: './'`).

### Design

- Colorful and polished, light and dark following the system. Every aircraft has its own color (see Aircraft colors); emergencies are red and unmistakable.
- **Phone** (narrower than 800 px; iPhone Safari is the main target): full-screen map, compact top bar, bottom sheet with three stops (peek, half, full) holding the aircraft list as cards with sort chips; selecting an aircraft shows details in the sheet. Sheet drags by its handle and also works by tapping it.
- **Desktop:** map with a side panel holding the sortable table; details as a card over the map.
- `viewport-fit=cover` and `env(safe-area-inset-*)`, height in `dvh`, touch targets at least 44 px, inputs at least 16 px (no zoom on focus), pinch-zoom not disabled, no horizontal scrolling at 320 px, `prefers-reduced-motion` respected.
- Home-screen icon and web app meta tags, so it can be added to the iPhone home screen.

## Decoder control (release the dongle)

The owner can stop the decoder so other programs can use the dongle; the web app keeps running.

- `adsb-explorer.service` must not pull in the decoder (no `Wants=`/`Requires=` on it), so restarting or deploying the app never takes the dongle back. The decoder stays enabled and starts at boot.
- The app runs `systemctl --no-ask-password start|stop adsb-decoder.service` with fixed arguments (no shell), behind an interface. Polkit lets the `adsb-explorer` user do exactly `start` and `stop` on exactly `adsb-decoder.service`, nothing else.
- State comes from `systemctl is-active` (no privilege needed), cached and refreshed every few seconds and right after an action. Snapshot: `"decoder": {"ok": false, "error": "", "state": "stopped"}` with `state` one of `running`, `stopped`, `starting` (includes the retry loop when the dongle is missing or busy), `failed`, `unknown`. `error` is empty when `stopped`, and that state is not logged as a fault.
- `POST /api/decoder`, admin role, `Content-Type: application/json`, body `{"action":"start"}` or `{"action":"stop"}`. `200 {"state":"..."}`; `400 {"error":"invalid request"}`; `401`; `403 {"error":"forbidden"}`; `502 {"error":"decoder control failed"}` (details only in the log). Each action is logged with the username.
- UI (phone and desktop): a clear "Release dongle" button when running or starting (with a confirm step) and "Start decoder" when stopped or failed; while stopped, show "Decoder stopped, dongle is free" as a normal state, not an error. No button when `unknown`.

## Phase 3: lookups and history

### adsbdb (server side)

- `GET https://api.adsbdb.com/v0/aircraft/{hex}` and `/v0/callsign/{callsign}`; response shapes `{"response":{"aircraft":{...}}}` / `{"response":{"flightroute":{...}}}`, not found is `404 {"response":"unknown ..."}`. Client behind an interface; base URL injectable.
- Only on demand (user opens details). At most 1 upstream request per second, 5 s timeout, concurrent requests for the same key share one call, response size limited, `User-Agent: flight-map/1.0` (generic: no project, owner or personal data, as on every outgoing request). On 429 or errors back off; never retry in a loop.
- Cache: aircraft in SQLite for 30 days (unknown: 24 h). **Routes in memory only** (1 h; unknown 1 h): the data's terms forbid copying it into other databases. Errors are not cached beyond the backoff.
- Config `"lookups": true` (default). `false` disables adsbdb.
- `hex` must be 6 hex digits (`~` addresses are not looked up), callsign `[A-Z0-9]{2,8}`.

`GET /api/lookup/{hex}?callsign=ABC123` (auth):

```json
{"aircraft": {"status": "ok", "registration": "N00000", "type": "737 MAX 9", "icao_type": "B39M", "manufacturer": "Boeing", "owner": "Example Air", "country": "United States"},
 "route": {"status": "ok", "airline": "Example Air", "origin": {"iata": "AAA", "icao": "KAAA", "name": "Example Intl", "city": "Exampleville"}, "destination": {"iata": "BBB", "icao": "KBBB", "name": "Other Intl", "city": "Otherton"}}}
```

`status` is `ok`, `unknown`, `unavailable` (offline, error, rate limited) or `disabled`; other fields are present only with `ok`. Without `callsign`, `route.status` is `unknown`. Invalid input is `400`. Upstream failure is still `200`.

### Photos

None (owner's decision, 2026-12-23): text information only, no photo API, images or photo links.

### History

- SQLite (`modernc.org/sqlite`, pure Go) at `data_dir/history.db`, 0600, schema versioned with `user_version`. A database failure is logged and never stops live data.
- Per local calendar day: distinct aircraft (by hex) and the farthest contact of that day. The all-time farthest is kept separately; days are kept for a year (see Flight history).
- Farthest needs `location` and a position with `seen_pos` <= 10 s; beyond 300 nm is ignored as implausible. Great-circle distance in nautical miles.
- Writes only when something changes (new hex today, new daily maximum).

`GET /api/history` (auth), `days` ascending, last 30 days with data:

```json
{"farthest": {"hex": "abc123", "flight": "TEST123", "nm": 142.3, "time": "2026-01-01T12:00:00Z", "altitude": 35000},
 "today": {"day": "2026-01-01", "aircraft": 57, "farthest_nm": 98.1},
 "days": [{"day": "2026-01-01", "aircraft": 57, "farthest_nm": 98.1}]}
```

`farthest` is `null` and `farthest_nm` omitted when unknown; `today` is always present.

### UI

- Details (phone sheet and desktop card): registration, type, owner, route "AAA → BBB" with city names, labelled "route from adsbdb by callsign, may be wrong". Loading, unknown and unavailable states; never invent values. Ignore late responses for a previously selected aircraft.
- History view, reachable from the top bar without crowding it on a 375 pt iPhone: all-time farthest, today's count, and a 30-day bar chart of daily aircraft (inline SVG or CSS, readable in light and dark, tap a bar for the value).

## Trail display (owner feedback, 2026-12-23)

A trail is drawn only while its aircraft is on the map (present in the current snapshot with a position). When the aircraft is lost, its trail disappears with it. Trail data is still kept for 10 minutes by server and client: if the aircraft returns, its old trail returns too and is joined to the new part with a normal line, however long the gap was (owner decision). Selected or not, in 2D and 3D.

## Desktop panel (owner request, 2026-12-23)

On desktop the right panel has three stacked panes, each scrolling by itself: aircraft list, selected aircraft details, history (collapsible). No popup over the map. Phones have a bottom sheet instead, but not on Raw; on Radar and in a replay it shows only details (see Replay).

## Auto zoom (owner request, 2026-12-23)

With `location` set, the map zooms so the all-time farthest contact's distance fits around the location (at least 5 nm), on load and when the record grows, until the user pans or zooms. Range rings at 5, 10, 25, 50, 100 and 150 nm.

## Phase 3b: 3D view

A second map mode next to the Leaflet 2D map, which stays the default and unchanged. No new API: altitude is already in snapshots and trail points.

### Technology

- MapLibre GL JS with raster OpenStreetMap tiles, plus a three.js custom layer for aircraft, trails and vertical lines. Loaded with a dynamic `import()` only when 3D is first opened; the initial bundle must not grow noticeably.
- MapLibre's worker is served from our own assets, not from a `blob:`. It contains one `eval` used only for loading plugins; we load none and the CSP blocks it. No glyphs, sprites, styles or terrain from other hosts; ring labels are HTML markers.
- MapLibre loads tiles with `fetch`, so the CSP gets `connect-src 'self' https://tile.openstreetmap.org` and `img-src` also `blob:`. Nothing else changes. OSM attribution stays visible.
- three.js coordinates are relative to a local origin near the map center (float precision). Dispose all GPU resources and stop rendering when leaving 3D, when the page is hidden, and on logout. Handle WebGL being unavailable or its context being lost: return to 2D with a short message.

### Behaviour

- `2D | 3D` switch reachable by thumb on the phone, clear of the attribution and sheet; also on desktop. The choice is remembered on the device (`localStorage`).
- Opens around `location` with the same radius as the 2D auto zoom, tilted about 60 degrees. Rotate, tilt, pan and pinch by touch and mouse, plus a "reset view" button (north up, default tilt). Automatic framing stops once the user moves the camera.
- Aircraft: simple low-poly 3D model, readable at phone size at any zoom and larger on large map areas (owner request), the aircraft's own color with an outline or shading that reads against the map, rotated to `track`, pitched by climb angle from `vert_rate` and `speed` (clamped to 20 degrees after exaggeration; level when unknown). Emergencies red and pulsing. Unknown altitude: at ground level. `on_ground`: ground level.
- Height = altitude in feet converted to meters times an exaggeration of 1x to 10x, slider, default 3x, remembered. Altitudes are pressure altitudes above sea level; the ground is flat at sea level. The UI says "height x3".
- Vertical line from each aircraft to the ground with a small ground mark. Trails as 3D lines with enough width to see on a phone, in the aircraft's color, following the same visibility rule as 2D, the selected one drawn like the others; a trail point without altitude uses the nearest known one in that trail.
- Between snapshots, movement is interpolated toward the last received position over about one second; never extrapolated beyond it. The gliding draws only as often as it can be seen (owner request, 2026-12-26, the iPhone got hot): the next frame is due when the fastest visible own plane has moved about 1 CSS pixel, at least 200 ms after the last one (5 frames per second at most); when nothing moves by that much, only the new data is drawn, once per snapshot. Frames caused by a gesture, camera movement or tile loading are not limited. This holds on phones and desktop alike, and the 3D map draws with a pixel ratio of at most 2 everywhere. No interpolation with `prefers-reduced-motion` or after a gap longer than 5 s.
- Labels with callsign and altitude next to aircraft (HTML, `textContent`), thinned out when they overlap; selected and emergency labels always show.
- Tapping an aircraft selects it exactly as in 2D (nearest projected aircraft within a finger-sized radius). Range rings and the location marker lie on the ground.
- Pure functions, no three.js or DOM: feet to scaled meters, climb pitch, interpolation, picking, trail altitude filling, label thinning.

## Map controls (owner request, 2026-12-23)

- "Reset view" also in 2D: fits the all-time farthest radius like the initial view and resumes auto zoom. In 3D unchanged.
- A "Map" toggle, in 2D and 3D, shows or hides the street map; default shown, remembered on the device, shared by both modes. Hidden means a plain green background (dark green in dark mode) with a subtle square grid anchored to the ground, drawn locally, and **no requests to OpenStreetMap**; its attribution is then hidden. Rings, trails, aircraft and the location marker are unaffected.

## Direction of an aircraft (2026-12-29)

At the edge of reception the direction is often missing while positions still arrive: about a third of the stored flights end so. The nose must never point north just because the direction is unknown. One shared function decides for 2D, 3D, Radar and replay, own and online aircraft, in this order: the received direction; else calculated from the last positions of its trail, between points far enough apart not to be noise; else the last one received while it was in view; else unknown, shown as such and never as north. A calculated or earlier direction is marked "calculated" or left out in the details, as in a replay, and is never stored.

## Interface colors (owner's choice, 2026-12-29)

"Graphite to blue", chosen by the owner from eight mockups, replaces blue, purple, red.

- One gradient for the top bar, chosen buttons, record card and app icon: `linear-gradient(115deg, #1f2937 0%, #334155 55%, #2563eb 100%)`. Accent `#2156d1` in light mode, a lighter blue in dark mode. Backgrounds and lines are neutral cool grays (light `#f4f5f7`, raised `#eaecf0`); dark mode is graphite, not purple.
- Replay is burnt orange, `#a3400a` with white text, for its label, bar edge, slider and Back to live. It must stay clearly apart from the emergency red.
- Red means emergency or danger only. Range rings on 2D and 3D and the receiver's mark use the new blue; the mark is no longer red. Aircraft colors, the Radar scope and the black Radar surroundings do not change; buttons with the gradient follow the new one there too.
- White text on the gradient and on the surfaces lying on it has a contrast of at least 4.5:1. Colors are defined once as variables, not repeated in components.

## Aircraft colors (owner request, 2026-12-23)

- Color identifies the aircraft, not its altitude. One color per aircraft for icon, 3D model, whole trail, list and details; the altitude legend is removed. Altitude stays visible as a number and as height in 3D.
- Random-looking but stable: a fixed palette of 10 or 11 colors, starting from a hash of `hex`. When that color is taken, use the next free one. A new aircraft avoids the colors of all present aircraft and of lost ones whose trail data is kept; if that leaves none, it avoids only the present ones; if those use the whole palette, colors repeat. An aircraft keeps its color while its trail data exists, also when it is lost and returns. After a reload the color normally stays the same, but may differ after a collision.
- No yellow, gold, amber, or pale green, and nothing near the emergency red. No gray. Every palette color needs a contrast of at least 3:1 against the light OSM land color and the light green grid background. On dark grounds the white outline of icons and a casing around trails carry the contrast.
- Emergency: the aircraft is red everywhere, its trail too, for as long as the emergency lasts; then its own color returns.

## Automatic selection (owner request, 2026-12-23)

- **Desktop:** the details pane is never empty while any aircraft is present. Without a selection (page opened, or first aircraft after none), the first aircraft of the list in its current sort order is selected. When the selected aircraft leaves the snapshot, the first one in the list is selected. No close button, and Escape does not deselect. With no aircraft at all the pane says that none are being received.
- **Phone:** the sheet shows either the list or the details, so its close button stays as the way back to the list, and nothing is selected automatically while the list is showing. When the aircraft in the open details disappears, the first one in the list replaces it; if none is left, the list returns.
- An automatic selection never moves the map, the sheet or the keyboard focus, and re-sorting or a new first aircraft never replaces a present selection. A returning aircraft does not take the selection back.
- Only a live, fresh snapshot counts as disappearing. While disconnected, or with the decoder stopped or stale, the last aircraft stays with its "last received values" note.
- Crossing between the phone and desktop layouts applies the rules of the new layout.

## Clickable labels (owner request, 2026-12-23)

- 3D: tapping or clicking an aircraft's label selects it, like tapping the aircraft. The label wins over an aircraft behind it; with overlapping labels the topmost one does. A drag, pinch or wheel that starts on a label still moves the map. Labels get a little extra invisible touch margin, and a pointer cursor on desktop.
- 2D shows the same labels as 3D (owner request): callsign or hex and altitude, always visible next to each aircraft, on desktop and touch devices, in the same style and colors, thinned where they overlap, selected and emergency ones always shown, flipped to the other side at the map's edge. Selecting by click or tap and dragging from a label work as in 3D. They replace the hover tooltip; hovering an aircraft whose label is thinned out shows it. The thinning and hit test functions are shared with 3D. Labels stay attached to their aircraft while panning and zooming.

## Sky (3D, owner request, 2026-12-23)

Above the horizon the 3D view shows a sky instead of the page background: clear blue at the top, fading to a pale haze at the horizon that softens the far edge of the map. In dark mode a night sky: dark navy with a slightly lighter horizon. Same with the street map on and off. Drawn locally in our own 3D layer, no images; MapLibre's sky is not used because it ignores the camera padding. Aircraft, trails and labels stay readable against it, and no range ring label floats in the sky.

## Curtain (3D, owner request, 2026-12-23)

- The control is a three-way switch labelled Curtain: **Off | Selected | All** (owner request). Selected draws the wall only for the selected aircraft and moves with the selection; without a selection there is none. Default Off, remembered on the device; an earlier stored "on" means All.
- On desktop the switch comes first in the row "Curtain, Reset view, Map, 2D | 3D" at the bottom right, so the others stay in place when it appears; on the phone it sits above the height slider (owner request).
- Shown only in 3D: a see-through wall hangs from every visible trail down to the ground, in the aircraft's color, with thin vertical lines like curtain folds. The trail stays as the solid top edge.
- The wall follows the trail exactly: same visibility, height exaggeration and joined gaps, up to the aircraft's current drawn position. Vertical lines stand at received points, thinned so they stay apart on screen at the usual zoom. No wall where the altitude is unknown for the whole trail or on the ground.
- Walls must not hide things: map, aircraft, labels and other walls stay readable through them (about 25 % opacity, the selected one the same), seen from both sides, without flicker where walls cross. Tapping a wall does nothing.
- Must stay smooth on an iPhone with 15 aircraft at 600 points each: update buffers only when a trail or the exaggeration changes, and free them when switched off.

## Smooth trails (owner request, 2026-12-23)

- Display only: stored and served trail points stay exactly as received. One pure function turns the points of a trail into the drawn path; 2D, 3D and the curtain use the same path.
- The drawn path passes through every received point. Where points are more than about 5 s apart, the straight line is replaced by a curve that leaves in the direction flown before the gap and arrives in the direction flown after it (cubic Hermite in local nautical miles). Directions come from several received points on each side, so position jitter does not bend the curve; with too few points on a side, use the direction to the neighbors.
- **Reported heading** (owner request): a trail point may carry `track`, the direction over ground the aircraft reported when the point was received, in whole degrees 0 to 359. It is received data, so it is stored and served; it is omitted when unknown, on the ground, or not current. Where a point next to a gap has it, it gives the curve's direction there. If it contradicts the direction flown between nearby received points by more than 45 degrees, the calculated direction wins. Points without it are drawn as before.
- The decoder keeps a heading for up to 70 s without its age, so a heading counts as current only if track or ground speed changed between two frames at most 5 s apart, within 5 s of the position time, while airborne. Snapshot aircraft carry it as `current_track`; the UI copies that into live trail points and never applies its own rule.
- Stored tracks with headings use chunk format 2; format 1 stays readable. Builds before this change cannot show tracks that contain format 2 chunks.
- The curve must stay plausible: no loops or cusps, no overshoot far beyond the end points, tangent length limited by the gap's distance. Where the directions contradict each other so much that no plausible curve exists, keep the straight line. Altitude is interpolated without overshoot.
- The end at the aircraft follows its drawn position; earlier parts must not wobble as new points arrive. Compute only for changed trails; at most about 30 extra points per gap.
- Past flights are drawn with the same function.
- The curve is an estimate, not a received path. The README says so. Curtain folds stand only at received points.

## Flight history (owner request, 2026-12-23)

Every received aircraft can be found later, with filters and search, and its past track shown on the map.

### Recording

- A **flight** is one continuous reception of a hex: a silence of more than 30 min starts a new flight. Aircraft never heard with a position are recorded too, without a track. Fewer than 3 messages: not recorded.
- Stored per flight: hex, last known callsign, first and last time, lowest and highest altitude, nearest and farthest distance (same validity rules as the farthest contact) with the time of the farthest, any emergency squawk, number of track points. Never stored: adsbdb routes (data terms).
- **Lowest and highest altitude ignore single garbled readings** (owner request, 2026-12-25): a value that the aircraft could not have reached from its last accepted altitude (more than 10,000 ft/min over the time between, plus 500 ft) counts only after later readings confirm it. The decoder repeats its last altitude in every snapshot, so a repeated value alone confirms nothing; messages must have kept arriving for at least 10 s. The first reading of a flight needs confirmation too; until there is one, and if there never is, it is used as is. An unconfirmed value is dropped, not stored. Live data and track points stay as received.
- `-repair-altitudes 12,34` recalculates lowest and highest altitude of those stored flights from their stored tracks, prints old and new values, and exits. It first writes a complete copy of the database beside it (never overwriting one) and stops if that fails. Unknown ids, flights without altitudes in their track and flights still being recorded are refused, before anything changes.
- Track points (time, lat, lon, altitude, reported heading if known) as received, thinned: at least 5 s apart, except where track or altitude changes noticeably (5 degrees, 200 ft). Compact encoding; expected size about 1 to 2 MB per day.
- Written in one transaction per minute, and on shutdown, never per snapshot (hard disks, SD cards). A crash loses at most about a minute. After a restart, a flight heard less than 30 min ago continues. **Live trails survive a restart** (owner request): on start, the feed's trails are filled from the stored track points of the last 10 minutes, before the first snapshot is served; the next received point joins them. Without a usable database the app starts with empty trails as before.
- Flights and their tracks are kept for `history_days` (config, default 30), daily statistics (aircraft per day, farthest distance per day) for `stats_days` (config, default 365); owner decision. 0 keeps everything. Pruned once a day, by the time of the last reception. The all-time farthest contact is kept for good, independent of both, so it must no longer be derived only from the daily rows.
- Schema version 2 with a migration that keeps all existing data. A write failure (for example a full disk) is logged once per outage, shown in the UI's history as "not recording", never affects live data, and recording resumes by itself. Below 200 MB free space recording pauses.

### API (auth)

`GET /api/flights?q=&from=&to=&min_alt=&max_alt=&min_nm=&emergency=1&sort=time|distance|altitude&cursor=&limit=50` (limit at most 200), newest first by default:

```json
{"flights": [{"id": 812, "hex": "abc123", "flight": "TEST123", "registration": "N00000", "type": "B39M", "first": "2026-01-01T12:00:00Z", "last": "2026-01-01T12:09:30Z", "min_alt": 3900, "max_alt": 35000, "min_nm": 13.9, "max_nm": 23.7, "emergency": "", "points": 118}], "next": "opaque or empty", "recording": true}
```

- `q` matches the beginning of callsign, hex or registration, ignoring case, spaces and hyphens; no wildcards from input. `from` and `to` are RFC 3339 or `YYYY-MM-DD` in the server's time zone, `to` inclusive for dates; a flight matches when it overlaps the range. Unknown values are omitted. Invalid parameters are `400`. Registration and type come from the aircraft cache only; searching never calls adsbdb.
- `GET /api/flights/{id}` returns the same object plus `"track": [{"t": 1767268800, "lat": 10.6, "lon": 20.6, "alt": 3850}]`, same point shape as `/api/trails`, including the optional `"track": 143` per point (see Smooth trails). Unknown id `404`.
- The farthest contact in `/api/history` gets `"flight_id"` when that flight is stored.

### UI

- History gets a **Flights** list: search box, date range (today, 7 days, all, custom), and filters for altitude, distance and emergency; load more while scrolling. Phone: inside the history view. Desktop: in the history pane, which can grow for it.
- Selecting a flight shows its track on the map in 2D and 3D, with curtain and smoothing like live trails, frames it, marks start and end with times, and shows its details. A clear bar "Past flight, date and time" with **Back to live** makes the mode unmistakable; live aircraft are hidden meanwhile and return afterwards. The live connection stays open, and an emergency banner still appears.
- "All-time farthest" is a link to its flight when stored.
- **Times in the receiver's time zone** (owner request, 2026-12-25): everything about past flights and history (list, details, past flight bar, start and end marks, farthest contact, "Today" and "7 days", default custom dates) uses the server's time zone, whatever the device's zone, so that it agrees with the date filter and the daily counts. `/api/history` and `/api/flights` carry `"time_zone": "America/New_York"` (IANA name, omitted when unknown; the UI then uses the device's zone as before). When the device's clock differs from that zone, the history view says so once, for example "Times are Pacific Time". Raw and live times stay in the device's zone.

## Replay (owner request, 2026-12-27)

Plays the stored flights of a chosen day, or some hours of it, on 2D, 3D and Radar as if live. First step: aircraft of the own receiver only. Online aircraft may follow, so the answer names a source per flight. For all roles.

### API (auth)

`GET /api/replay?from=2026-01-01T12:00:00Z&to=2026-01-01T13:00:00Z`

```json
{"from": "2026-01-01T12:00:00Z", "to": "2026-01-01T13:00:00Z", "time_zone": "America/New_York",
 "flights": [{"id": 812, "hex": "abc123", "flight": "TEST123", "registration": "N00000", "type": "B39M", "emergency": "", "source": "receiver",
   "first": "2026-01-01T12:00:00Z", "last": "2026-01-01T12:09:30Z",
   "points": [[1767268800, 10.6, 20.6, 3850, 143], [1767268805, 10.61, 20.61, null, null]]}]}
```

- Both times are RFC 3339 and required, `to` after `from`, at most 2 h apart; anything else is `400`. A point is `[t, lat, lon, alt, track]`, `null` when unknown, sorted by time. Flights sorted by `first`, then `id`.
- Every flight with a stored position inside the range is there, with its points of the range and at most one further point before and one after it, so that ranges join without a hole. Flights without any position are left out. An empty range gives `"flights": []`.
- Includes what is not yet written to disk, so that the last minute is not missing. A range that lies wholly in the past may be cached privately by the browser, never by a proxy. Compressed when the browser accepts it.
- The range is `from` <= t < `to`. A flight not yet written has `"id": 0`, so within replay a flight is identified by `hex` and `first`; the same flight can have an id in a later answer.
- At most two answers are built at once, others wait; more than 150,000 points in one answer is `503`. `Cache-Control: private, max-age=3600` only when the range ended more than 30 min ago and none of its flights is still being recorded, otherwise `no-store`.
- Read only; must not hold up recording or live data. Tracks are read by flight, never by scanning all of them.

`GET /api/replay/activity?from=&to=` (at most 25 h apart) returns `{"from", "to", "step": 300, "counts": [0, 3, 5], "first": "...", "last": "...", "time_zone": "..."}`: aircraft with reception per 5 minutes, from the first and last time of the flights alone, and the oldest and newest time stored at all (omitted without data). `503` like `/api/flights` when there is no database.

`GET /api/replay/days` returns `{"days": ["2026-01-01"], "first": "...", "last": "...", "time_zone": "..."}` for the chooser: every day in the server's time zone, oldest first, on which a stored flight with a position was received; a flight across midnight counts for both. Taken from the stored flights, not from the daily statistics, which are kept longer than the tracks. `first` and `last` are left out without data.

An altitude of 0 means on the ground, as in live trails. Repeated identical positions are not stored, so a parked aircraft disappears in the replay although it was still heard; accepted.

### Playing

- One pure module turns the points and a time into what is shown; it has no clock, no DOM and no map, and is tested alone. The views get the same kind of data as live ones and need no knowledge of replay beyond a flag.
- Between two points at most 60 s apart an aircraft moves along the drawn, smoothed path. Longer silence is not bridged: it stands at the last position as long as a live one would, then it is gone until the next received point. Nothing is invented. Altitude between two points is interpolated, and shown rounded as received ones are.
- Ground speed and climb are not stored. They are calculated from the points around the time and marked "calculated" in the details; on Radar the tag shows the calculated speed. Squawk, signal and message count are absent, not zero. An emergency is known per flight only: red for its whole time, "emergency during this flight".
- Trails, curtains, fading, colors, labels with their dot, selection, details, list and order work as live, by the time of the replay. Proximity warnings and online aircraft are off, and say so where their switch is.
- Loaded in ranges ahead of the play head, dropped behind it; jumping loads the place jumped to. While a range is missing the time stands still with a loading sign; an error offers Retry and never skips silently.
- Speeds 1, 5, 20, 60 and 300 times; 20 at first, remembered per device. **Skip quiet times**, on at first: a time without any aircraft for more than 60 s of replay is jumped over with a short notice.
- At the end of the range it stops there. It never runs into the future; a range that reaches to now ends at the newest stored data.

### UI

- Entry: **Replay** in the Settings panel of 2D, 3D and Radar, and **Replay this day** in the history for the chosen day. It opens a small chooser: day (only days that have data), from and to in hours and minutes, quick choices "Last hour", "Today", "Yesterday", "Whole day". Start.
- While it runs, a bar that cannot be mistaken for live: "Replay", date and time in the receiver's time zone, play and pause, back and forward 1 minute, a time slider with the activity of the range drawn in it, the speed, the chooser, **Back to live**. The connection pill does not say "Live". One bar for desktop (bottom of the map) and phone (above the sheet, two rows, touch targets at least 44 px); it covers neither the round buttons nor the credits. Space plays and pauses, the arrow keys move the focused slider. Changing between 2D, 3D and Radar keeps time and state; Raw has no replay and pauses it.
- The live connection stays open; an emergency happening now still appears, named as live. Reloading the page returns to live. The remembered view is not changed by a replay.
- Times by the rule "Times in the receiver's time zone"; days with 23 or 25 hours are whole days.
- **Battery:** paused or standing still draws nothing. Playing draws only when something visible moved about a pixel, at most 10 times a second in 2D and 5 in 3D and on Radar, on every device. A hidden page pauses and stays paused. Nothing pulses, blinks or alternates in a replay, since that would redraw by timer; the Radar status block says `REPLAY` instead of time and pressure. Choosing an emergency that happens now leaves the replay.
- **Lookups:** in a replay only an aircraft the user picked is looked up in adsbdb, never one selected automatically, and leaving the replay looks up nothing from it. During fast play the list and the details are updated once a second.
- **Low screens** (under 360 px high): the list is hidden during a replay, and the details of a tapped aircraft take the place of the bar until they are closed.
- **Changed after the owner's test on the iPhone (2026-12-27), overrides the above where it differs:**
  - The label "Live" in the top bar is a button on 2D, 3D and Radar: it opens the chooser, and Start changes it to "Replay". Pressing "Replay" returns to live. Closing the chooser changes nothing. It works the same while the label shows a connection problem. The Replay entry in Settings is gone; Back to live and "Replay this day" stay. On Raw it is a plain label. It keeps the size and look of the former label (owner's decision); only its invisible touch area is larger, 44 px high.
  - Phone layout only: the bottom sheet with the aircraft list is not shown in a replay on 2D and 3D, nor on Radar at all, live or replay. The map takes the space. Live 2D and 3D keep it. The desktop layout keeps its side panel (list, details, history) everywhere, as before.
  - Where the phone shows no list, nothing is selected automatically. A tapped aircraft shows its details until they are closed; closing gives the space back. The history stays reachable from the aircraft count in the top bar.
  - Under 400 px of height (was 360) the details take the place of the bar until they are closed. Starting and leaving a replay clears the selection; switching between 2D, 3D and Radar keeps one the user made.
  - Open: on phones without the list, an aircraft cannot be selected by keyboard or screen reader, because the aircraft on the maps are not focusable.

## Fading tracks in 3D (owner request, 2026-12-26)

In 3D the track shows its direction by transparency: at the aircraft, line and curtain are as opaque as before; toward the oldest point they fade evenly along the track's length to about 18 percent of that. It is one fade over the whole visible track, also when it has own and online parts or gaps. The color itself does not change. The same holds for a past flight, from its start to its end. It must not cost additional redraws or rebuilds of unchanged tracks. 2D and Radar are unchanged.

## Placeholder callsigns (owner request, 2026-12-26)

Some aircraft send a callsign nobody filled in, such as `00000000`. The server treats a callsign made only of zeros as missing, in every source (own receiver, adsb.lol, OpenSky) and when reading stored flights; the field `flight` is then empty or omitted like any unknown callsign, and no route is looked up for it. The Raw screen keeps showing what was really sent.

Everywhere an aircraft is named, the page uses the callsign, else the registration if already known (from the source, a stored flight or an earlier lookup), else the hex. No additional lookups are made for names. In the Radar tag the registration is written without its dash.

## Radar screen (owner request, 2026-12-23)

A view-only imitation of the STARS display of US approach controllers, with FAA airspace maps. Third choice next to 2D and 3D: **Radar**. The owner chose true controller colors here, so the one-color-per-aircraft rule does not apply on this screen.

### Map data

- Source: the FAA's public ArcGIS service `https://services6.arcgis.com/ssFJjBXIUyZDrSYZ/arcgis/rest/services/<layer>/FeatureServer/0`, no key. Layers: `Class_Airspace`, `Special_Use_Airspace`, `Boundary_Airspace`, `US_Airport`, `Runways`, `DesignatedPoints`, `NAVAIDSystem`, `ATS_Route`.
- **Privacy:** requests never contain or reveal the receiver's position. Only the whole country is requested; the area is cut out on the server. Generic User-Agent.
- `adsb-explorer -fetch-maps` downloads all layers (`outSR=4326`, stable paging by `OBJECTID`, only needed fields, one request at a time, timeouts, retries with backoff, `error` objects in 200 answers are failures), checks each layer's count against `returnCountOnly`, and writes one compressed file `airspace/faa.json.gz` in the data directory atomically. Any failure keeps the old file. Nothing is downloaded automatically, and the running server works offline. It picks up a new file without a restart.
- Kept: class B, C, D, E surface areas (E2 to E4) and Mode C rings; special use (restricted, prohibited, MOA, warning, alert) and national security areas; center boundaries; airports with IAP or runways of at least 3000 ft; their runways as center lines with both ends; fixes; VOR/VORTAC/TACAN/NDB; airways. Each area keeps name, class/type and floor/ceiling. FAA placeholder values (such as 999999 or -9998) mean unknown and are omitted.
- As found in the data: class E surface areas are `LOCAL_TYPE` `CLASS_E2` to `CLASS_E4`, Mode C rings `TYPE_CODE` `MODE-C`, center boundaries `ARTCC_L` (the high ones nearly repeat them; no altitudes). Left out: foreign control areas, duplicates of special use areas, heliports, closed airports, DME-only navaids, NRS and CNF fixes. VOR/DME is shown as `VOR`, NDB/DME as `NDB`.
- `GET /api/airspace` (auth): everything that touches a circle of 150 nm around the receiver, shapes simplified to about 0.02 nm, gzip, `ETag`, `Cache-Control: private, no-cache`; at most about 1 MB compressed. Without a file: `200` with `"available": false`, also without a receiver location.
- With Docker: `docker compose run --rm adsb-explorer -fetch-maps`.

```json
{"available": true, "source": "Federal Aviation Administration, Aeronautical Information Services", "fetched_at": 1767268800, "mag_var": 15.2,
 "areas": [{"kind": "B", "name": "EXAMPLE CLASS B", "floor": 3000, "floor_ref": "MSL", "ceiling": 10000, "ceiling_ref": "MSL", "rings": [[[20.1, 10.2], [20.3, 10.2], [20.3, 10.4], [20.1, 10.2]]]}],
 "airports": [{"id": "KXXX", "name": "Example", "lat": 10.1, "lon": 20.1, "elev": 433, "major": true, "runways": [{"name": "16L/34R", "ends": [[20.1, 10.1], [20.1, 10.13]]}]}],
 "fixes": [{"id": "FIXAA", "lat": 10.5, "lon": 20.5}],
 "navaids": [{"id": "XXX", "type": "VORTAC", "lat": 10.4, "lon": 20.2}],
 "airways": [{"id": "V23", "low": true, "line": [[20.1, 10.1], [20.4, 10.6]]}]}
```

- `kind`: `B`, `C`, `D`, `E`, `MODE-C`, `R`, `P`, `MOA`, `W`, `A`, `NSA`, `ARTCC`. Coordinates are `[lon, lat]`, rings closed. `floor` 0 with `floor_ref` `SFC` is the surface; `STD` is a flight level in feet (FL180 is 18000), `UNL` (ceiling only) unlimited; unknown values are omitted. `mag_var` is degrees east positive, from the fix nearest to the receiver that has one; omitted if none. `major`: the airport lies in class B or C surface area or has a runway of at least 7000 ft.

### Display

- Own canvas renderer with an equidistant projection centered on the receiver, true north up. No street map, no tiles: it works offline. Pan and zoom by mouse, wheel, touch and pinch; range (radius shown) 5 to 150 nm; Reset view centers the receiver with a 40 nm range.
- Colors from DOT/FAA/TC-08/15, table 1: background `0,0,0`; map lines, range rings and compass `140,140,140`, dimmer for less important layers; tags of other aircraft green `0,255,0`; the selected aircraft white; emergencies red `255,0,0`; history trail `30,80,200`, `70,70,170`, `50,50,130`, `40,40,110`, `30,30,90`, newest first; direction line white. Monospace font.
- Compass around the edge, ticks every 5 degrees, numbers every 10, magnetic when `mag_var` is known; labelled `MAG` or `TRUE`. On phones it reaches down to just above the note line, and the numbers under the two buttons are left out.
- Targets: a position symbol (`*` with a squawk, `V` for squawk 1200, square for the selected one) and a tag on a leader line. Line 1: callsign, or the hex without one. Line 2: altitude in hundreds of feet, three digits (`112`), then ground speed in tens of knots, two digits (`25`), alternating every 4 s with the aircraft type when known. Unknown altitude `XXX`; on the ground `GND`. Aircraft with squawk 1200 show altitude and speed only, unless selected.
- Tags are placed in one of eight directions so that they do not cover each other or other targets where possible, and keep their direction as long as it works, so they do not jump. Selected and emergency tags always show.
- Emergencies: red tag with `EM` (7700), `RF` (7600), `HJ` (7500) on line 1, blinking softly; steady with reduced motion.
- History: the last five positions about 5 s apart as dots, taken from the received trail, no smoothing and no invented points. The direction line shows the position in 1 minute at the current track and speed; Off, 1 or 2 min.
- Targets move once per update like a radar, without gliding. Targets without a recent position are dimmed and then removed by the same rules as in 2D.
- Altitude filter low/high in hundreds of feet hides targets outside it, except selected, emergency and unknown altitude; an active filter is always visible on the screen.
- Layers, each with a switch: Class B/C/D (on), class E (off), special use (on), airports and runways (on), fixes (off), navaids (on), airways (off), center boundary (off), range rings (on). Floor and ceiling labels of class B/C as `100/30` in hundreds of feet when there is room. Names thinned when zoomed out. Choices are remembered on the device.
- Proximity is shown as in "Proximity" below (owner request, 2026-12-24, replacing the earlier decision against it). No terrain warnings.
- Always shown, small: `NOT FOR NAVIGATION`, the source, and the age of the map data. Older than 56 days: amber. No data: targets, rings and compass still work, with a short hint.
- Tap or click selects, the same selection as in 2D and 3D; the details panel stays. A past flight shown in Radar uses the same screen with its track.
- **Legend** (owner request, 2026-12-24): for this screen only, never floating on the scope (desktop: in the control bar; phones: a row in Settings), it opens a pop-up explaining it in plain words, most useful first: an example target with every part named, symbols, colors, emergencies, map lines and numbers, the buttons. The samples are drawn by the same code, colors and dash patterns as the scope, so they cannot differ from it. It never opens by itself.
- iPhone: canvas fills the screen above the sheet; controls as in "Phone controls"; the range is written small on the scope; the note line has the dark backing of the data blocks; touch targets at least 44 px; safe areas; no page zoom while pinching. The surrounding controls become dark on this screen. Loaded only when opened. Draw on updates and gestures, not continuously.

### Status block and approach lines (owner request, 2026-12-26)

**Primary airport.** The server marks at most one airport in `GET /api/airspace` with `"primary": true` (omitted otherwise). Candidates are `major` airports within 60 nm of the receiver; those in a class B surface area come first, then class C, then the rest; within a group the largest total runway length wins, then the smaller distance, then the id. No candidate: no primary, no approach lines, no pressure.

**Pressure.** `internal/weather` reads the altimeter setting of the primary airport from the Aviation Weather Center's public file with all current reports, `https://aviationweather.gov/data/cache/metars.cache.csv.gz` (no key, about 260 KB).

- **Privacy:** always the whole file, never a request for one station or area. User-Agent `flight-map/1.0`. The station is picked on the server.
- Fetched only when a client asks and the last attempt is at least 10 minutes old, successful or not; one fetch at a time; conditional with `If-None-Match`; timeout 20 s; at most 4 MB compressed and 32 MB unpacked. A request never waits for the fetch: it gets what is known now.
- Columns are found by header name (`station_id`, `observation_time`, `altim_in_hg`). A row without a pressure, or outside 25 to 32 inHg, is ignored; of several rows for a station the newest wins. A failed fetch keeps the last value and is logged once per change of state.
- A report older than 2 hours is not shown. Reports dated more than 10 minutes in the future are ignored. Setting `weather_enabled` (env `WEATHER_ENABLED`, default true) turns the download off.

`GET /api/weather` (auth), `Cache-Control: no-store`, always `200`:

```json
{"available": true, "station": "KXXX", "altimeter": 29.92, "observed_at": 1767268800, "source": "Aviation Weather Center"}
```

`{"available": false}` when disabled, without a primary airport, before the first report, or when the report is too old.

**Status block**, top left on the scope as on STARS, monospace, same green as the tags, never covered by tags: line 1 the UTC time `HHMM/SS`; line 2 the station and its pressure, `XXX 29.92`, without the leading K of US codes; line 3 the range `40NM`; line 4 the altitude filter `000 120`, only while one is active. An unavailable pressure is left out, never guessed. The range and filter notes elsewhere on the scope go away. The clock ticks once per second by redrawing only what is needed, and only while the page is visible. The page asks for `/api/weather` when Radar opens or becomes visible again, once more 10 s later (the first answer may be empty or old, because it does not wait for the download), and then every 5 minutes while it is visible. Hidden for past flights except the range.

**Approach lines**: for each runway of the primary airport, from both ends outward along the extended center line, 15 nm, dashed, map gray; a short tick every 1 nm and a longer one every 5 nm. They do not claim which direction is in use. Layer "Approach lines", on by default, remembered like the others. Near parallel lines may merge when zoomed out; ticks are thinned to every 5 nm above a range of 30 nm. Both have entries in the legend, which says that the time is UTC and what the pressure is for.

## Proximity (owner request, 2026-12-24)

Marks pairs of aircraft that are close to each other, in 2D, 3D, Radar and the list. Computed in the browser from the live snapshot, by one shared module without DOM access.

### Rule

- A pair is close when the horizontal distance is below the set distance **and** the altitude difference is below the set height, both now, not predicted. It ends above 1.1 times either value, so that it does not flicker.
- Only aircraft in the air, with a known altitude and a position not older than 15 s. Both positions are carried forward to the snapshot time along their own track and speed when known, because they are received at different moments.
- Never the same `hex` twice. Past flights and a stale or disconnected feed show no pairs.
- Several pairs: closest first. Compare neighbours only, so that 200 aircraft cost no noticeable time.

### Settings

- Remembered per device, for every user: **Off** or on; distance 0.5, 1, 2, 3, 5 or 10 nm (default 3); height 500, 1000 or 2000 ft (default 1000). On by default. The defaults are the usual separation of radar control; the owner's own recordings gave about 3 pairs per hour, 20 s each.
- One set of settings, **Proximity warnings**, with one line saying what the numbers mean: on the desktop a **Proximity** button beside the other map controls in 2D, 3D and Radar, on phones a row in Settings. Not in the account menu.

### Display

- Both aircraft are marked automatically, in addition to the normal selection, which stays the user's: a orange ring (it pulses three times when the pair appears, then stays steady) around each and a line between them with distance and height difference, such as `1.4 nm · 300 ft`. Steady with reduced motion. Never red (emergencies only). An emergency mark wins over it.
- 3D: the same at the true height of the aircraft, the line from one to the other.
- Radar, true to the original: `CA` in red after the callsign on both tags, blinking like emergencies, and the line; tags of a pair always show, also outside the altitude filter and for squawk 1200. The legend explains it.
- List: both rows carry a mark and the distance. Their order does not change.
- A small notice on 2D, 3D and Radar (not on Raw, where nothing about proximity is shown, also not in its list; owner request): `SWA1234 and DAL166 close: 1.4 nm, 300 ft`, with `+2` for further pairs. Tapping it selects the first aircraft and frames both. It moves nothing on the screen, and is announced politely once per pair.
- The words are "close to each other", never "conflict" or "danger": planes are often this close on purpose, for example on approach or when they see each other, and the receiver does not hear everything. Said once in the settings pop-up.

## Phone controls (owner request, 2026-12-24)

On phones (the phone layout, and any screen lower than 500 px) this replaces every control that earlier sections put on the map. The map stays as clear as possible.

**Desktop too** (owner request, 2026-12-27): the desktop has the same controls as the phone in all four views: the view button, the settings button and, once the map was moved, the center button. They replace the former button row, the sliders, the zoom buttons and the Radar control bar; everything those did is in the settings panel or done with wheel, trackpad and keyboard. The side panel with list, details and history stays. Where an earlier section describes desktop buttons on the map, this one wins. The settings panel opens above its button, never covers the whole map, closes with Escape, with a click outside or on the button again, and is fully usable by keyboard.

- Two buttons, bottom right above the sheet, in the same place on every screen: **View** and **Settings**. View shows the current one (`2D`, `3D`, `Radar`, `Raw`).
- **View** opens a vertical menu upwards from its button with the four views and an icon each, the current one marked. Choosing one closes it.
- **Settings** opens a panel in the same place with only what belongs to the current view, in vertical rows; changes apply at once and stay visible on the map behind it, so the panel stays open:
  - 2D: Street map, Proximity warnings.
  - 3D: Street map, Curtain (Off, Selected, All), Height, Proximity warnings.
  - Radar: Range, Layers, Altitude filter, Direction line, Proximity warnings, Legend.
  - Raw: no Settings button; its filters are part of its page. View takes the corner, over the message panel.
- Proximity warnings is one row with a switch; when on, distance and height follow below it. It is no longer in the account menu, on any screen size (owner: it does not belong there).
- Longer groups (Layers, Altitude filter) open inside the panel with a way back, never as a second pop-up over it.
- **Back to center**: a small round button above the two, only while the view was moved, zoomed or turned away from its start; it does what Reset view did. Nothing jumps when it appears.
- Only one menu is open at a time. Tapping outside, Escape or the button again closes it; that tap does nothing else on the map. Opening the sheet closes it too.
- An active altitude filter stays visible on the scope. The proximity notice may use the full width now that Legend is gone from there.
- Touch targets at least 44 px, safe areas, dark on Radar, state announced (`aria-expanded`, `aria-checked`), focus returns to the button.

## Remembered view (owner request, 2026-12-24)

Opening or reloading the page shows each map as it was left, on phone and desktop. Kept in `localStorage`, per device and separately for each map; nothing goes to the server.

- 2D: center and zoom. 3D: center, zoom, tilt and rotation. Radar: center as an offset from the receiver, and range.
- Saved only when the user moved the view, once a movement has ended, and also when the page is hidden or left. Automatic framing is never saved.
- A saved view counts as moved: automatic zoom stays off, and Back to center (phone) or Reset view (desktop) is offered at once. Either one returns to the normal view and deletes the saved view of that map only.
- The page opens directly in the saved view, without first showing or loading the normal one.
- Changing the 3D height keeps the camera as it is (center, zoom, tilt, rotation) once the user has moved it, also on a past flight (owner request, 2026-12-25). Aircraft may then leave the picture at the top; Back to center frames them again. While the view was not moved, automatic framing follows the new height as before.
- Looking at a past flight never changes or deletes the saved live view, also when the page is closed meanwhile.
- A missing, damaged or out-of-range value is ignored and the normal view is used. Without storage everything works as before.
- Selection, search and open panels are not remembered.

## Raw data screen (owner request, 2026-12-24)

Shows the 1090 MHz messages themselves as they arrive, with their meaning in plain words. Fourth choice next to 2D, 3D and Radar: **Raw**.

### Source

- Process mode adds `--net --net-bind-address 127.0.0.1 --net-bo-port 30005` to the decoder and turns its other ports off, inputs included. Nothing is published from the container. The app reads the Beast stream, reconnects with backoff, and follows release and start of the dongle. Other modes: optional config `raw_address` (`RAW_ADDRESS`, `host:port`); without it the screen says that raw data is not set up.
- The app stays connected to the decoder only while someone watches, plus 60 s. The map feed never depends on this stream: any failure here leaves everything else working.
- The decoder forwards only messages that passed its checks, after repairing single-bit errors. The UI says "messages the decoder accepted", not "everything received".
- A Beast parser and a Mode S decoder in `internal/modes`: pure functions, no input may panic, fuzz tests, and published reference messages as test vectors.

### Decoding

- Every message: time received, hex, downlink format (DF), address, signal level in dBFS, kind, and a short text.
- DF17/18: identification (callsign, category), surface and airborne position (altitude, even/odd, position decoded relative to the receiver where valid, otherwise omitted), velocity (speed, track, vertical rate), status and emergency (type 28), operational status (31). DF11 all-call reply, DF4/20 altitude, DF5/21 squawk, DF0/16 air-to-air. Comm-B content of DF20/21 is shown as hex and called undecoded; never guess.
- DF0/4/5/16/20/21 carry their address mixed with the checksum. Show such an address only if the feed currently knows that aircraft; otherwise omit it.
- Positions are shown only within 180 nm (airborne) or 45 nm (surface) of the receiver, where decoding from one message is unambiguous. Collision-avoidance reports and target state (type 29) are labelled as not decoded.
- GPS height (types 20 to 22) keeps its raw value and is labelled as not converted: public decoders disagree about its unit.
- Unknown or reserved types get an honest text such as `reserved type 24`. Values marked unavailable in the message are omitted.

### API

- `GET /ws/raw` (auth, same origin, session and ping rules as `/ws`), one batch every 250 ms, also when empty at least every 5 s; on connect the last 200 messages. At most 400 messages per batch; `dropped` counts the rest. A slow client loses batches and never blocks others. At most 5 watchers, otherwise `503`.

```json
{"state": "ok", "per_second": 48.5, "dropped": 0, "counts": {"position": 812, "velocity": 790, "identification": 60, "status": 70, "all_call": 300, "altitude": 410, "squawk": 90, "air_to_air": 500, "other": 3},
 "messages": [{"n": 10231, "t": 1767268800.123, "hex": "8D4840D6202CC371C32CE0576098", "df": 17, "tc": 4, "icao": "4840d6", "rssi": -12.4, "kind": "identification", "text": "Callsign KLM1023",
   "fields": [{"name": "Format", "bits": [1, 5], "value": "17", "text": "ADS-B from a transponder"}, {"name": "Address", "bits": [9, 32], "value": "4840D6"}]}]}
```

- A message has `"emergency"` for the squawks 7500 (`"hijack"`), 7600 (`"radio_failure"`), 7700 (`"general"`) and an emergency status report; omitted otherwise.
- `/ws/raw` is not compressed, like `/ws`: on a real iPhone the compressed connection kept dropping, probably because of Safari. It costs about 100 KB/s per watcher at 100 messages per second.
- `state`: `ok`, `connecting`, `released`, `off` (not set up), `error` (with `error`). `counts` cover the last 60 s. `fields` lists all bits of the message in order, 1-based and inclusive, without gaps.

### Display

- A calm list, newest at the top: time, kind as a colored chip, callsign (from the feed) or address, meaning, signal, and the hex in monospace with the parts tinted (format, address, data, checksum). On phones it is shortened, see Raw on a phone; no sideways scrolling of the page.
- Steady: what arrives is put on screen about once a second (list, rate, counts, sparkline), the first messages at once. Older rows slide down by at most two rows in 300 ms, transform only; none with reduced motion. Notices lie over the list and move nothing.
- A lost connection, or the server still `connecting`, shows only after 3 s; until then the last figures stay. `released`, `off` and `error` show at once. Reconnect waits 1 s and doubles to 30 s; it starts over only after a connection has delivered for 10 s. A hidden page keeps no timers.
- **Pause** freezes the list while counting what arrives. Scrolling down also holds the list in place and offers "N new, jump to top". Keep at most 1000 messages in the browser and draw only the visible rows.
- Filters: kind, and **Selected only** for the selected aircraft. Tapping a message selects its aircraft if known and shows its breakdown in the message panel: every field with raw value and meaning in plain words, those of the content also in bits.
- **Breakdown on desktop** (owner's choice from two mockups, 2026-12-29): a fixed panel below the list, over its full width, never an overlay. Same surface and lines as the rest of the page, no shadow, no rounded float. Its height is the same for every message, so that the list does not jump; longer content scrolls inside. The list gets shorter, the line of footnote and view button stays below the panel. The opened line is marked in the list.
  - **Always shown** (owner request): with no message chosen it shows the last received one that fits the filters, marked "Latest" and replaced at most once a second, so that it can be read and costs little. This selects no aircraft, looks nothing up, marks no line, holds no list and is not announced by screen readers. Before the first message it says that it is waiting. A click on a line, or Previous, pins that message; instead of a close button there is then **Show latest**, which goes back. While the list is paused, the panel stands still too.
  - The message is drawn as four parts side by side, each with its name: type of message, aircraft address and check digits in hex only; the **content in hex and in bits** (owner's decision after a mockup). In the bits every field is a block of its own color, in the order of the message; five colors repeat, neighbors always differ, none is the color of another part or the emergency red. Too narrow for one line, the bits break between fields, never inside one.
  - The explanations stand below, grouped by part with the part's color at their edge. Those of the content repeat the field's bits in the same color, then the value and its meaning: `10011` = 19, speed and direction. The other parts give value and meaning without bits.
  - **Previous** and **Next** step to the next older and next newer message of the same aircraft, within the chosen kind. They are disabled at the ends and for messages without a known sender. The list scrolls so that the line is visible. While a message is pinned the list stands still as when scrolled, counting new ones; Next at the newest shown message goes on into those that arrived. Show latest lets the list run again if it did before. Only messages still kept in the browser can be reached; a pinned message stays when the list drops it.
- **Raw on a phone** (owner's choice from a mockup, 2026-12-29): the same arrangement, list above and the always shown message panel below, with the same rules for latest, pinned, Previous, Next and Show latest. The bottom sheet with aircraft list, details and history is not shown on Raw; the history stays behind the aircraft count.
  - To save height: one row of kinds with their counts, swiped sideways; no sparkline, no footnote; list lines of two rows (meaning; sender and hex). Time and signal of the shown message stand in the panel.
  - Panel: kind, sender, the buttons ‹ and › (at least 44 px, named for screen readers) and Show latest; meaning; the four hex parts in one row; the content's bits below; the explanations in two columns, content first. Only the explanations and what follows scroll, with room at the end so that the view button hides nothing for good.
  - Held sideways: list on the left, panel on the right.
- **Parts of a message,** everywhere, phone too: type magenta, aircraft address blue, content in the text color, check digits orange, with a small gap between the parts so that they can be told apart without color. Copying a message gives the plain hex without gaps.
- On top: messages per second and a small bar per kind for the last minute, usable as the kind filter.
- Colors: chips use the app's palette; red only for emergencies, yellow never. Light and dark mode. Loaded only when opened; the stream closes when leaving the screen or hiding the page.
- A past flight has no raw messages; choosing Raw returns to live.
- Raw messages are never stored on disk or written to the log.

## Users and roles (owner request, 2026-12-24)

This section replaces earlier statements about a single admin user, `auth.json` and in-memory sessions.

Two roles. `viewer` sees everything, including the exact receiver location (owner's decision), and changes nothing but their own password. `admin` can also release and start the dongle and manage users. Every restriction is enforced on the server; the UI only hides what is not allowed.

### Storage

- `data_dir/users.json` (0600, atomic replace, `{"version": 1, "users": [...]}`): username, role, bcrypt hash, `must_change_password`, `disabled`, `created`, `last_login`. A file that cannot be read or is invalid stops the start; it is never overwritten.
- If it is absent, the account in `auth.json` is imported unchanged (same password, `must_change_password` false, warning-free). `auth.json` is kept untouched so the previous version can still start. Without either, `admin` is generated with a random password in `initial-password.txt` as before.
- `-reset-password`: gives `admin` a new generated password in `initial-password.txt`, enables it, makes it an admin, creates it if missing, and ends its sessions. Other users are untouched.
- `data_dir/sessions.json` (0600): SHA-256 of each token, username, expiry; never the token. Sessions survive a restart. Written on login, logout and revocation, not on use. If it is unreadable: log a warning and start with no sessions. If it cannot be written: log an error, the session still works until the restart; a revocation that cannot be stored must not leave the session valid after a restart (drop sessions whose user changed since, e.g. by a per-user random `epoch` kept in `users.json` and in the session); if neither file can be written, as on a full disk, a logged-out session can return after a restart, which is accepted.
- Every change takes the file lock `data_dir/users.lock` and reads `users.json` again first, so a running server cannot undo a `-reset-password` made meanwhile.
- If only `last_login` cannot be written, the sign-in still succeeds and the error is logged. A fresh install writes `users.json` and no `auth.json`.
- 7-day expiry, at most 10 sessions per user (the oldest ends), at most 50 users.

### Rules

- Usernames: 2 to 32 of `a-z 0-9 . _ -`, starting with a letter or digit; input is trimmed and lowercased, at login too (phones capitalize).
- New passwords chosen by a user: at least 10 characters, at most 72 bytes, different from the current one and from the username.
- One-time passwords: 20 characters, generated by the server, shown once in the response, never stored or logged. The user must change it at first sign-in.
- While `must_change_password` is set, every authenticated route except `GET /api/me`, `POST /api/password` and `POST /api/logout` answers `403 {"error":"password change required"}`, WebSockets included.
- Disabling, deleting, changing the role or resetting the password ends all sessions of that user at once. Changing one's own password ends the user's other sessions.
- An admin cannot disable, delete, demote or reset themselves here (`409 {"error":"not on your own account"}`), so one enabled admin always remains. Checks and writes happen under one lock.
- Login limit: 5 failures for one username within 15 minutes lock that username for 15 minutes, whether it exists or not. A tracked username is dropped only once it holds neither a failure from the last 15 minutes nor a lock, the same for existing and unknown names; at 100,000 tracked names, a bound that serialized password checks cannot reach in that time, untracked names get `429`. Password checks run one at a time with at most 10 waiting; more get `429` with `Retry-After: 5`. Unknown and disabled users cost the same time as wrong passwords and get the same `401`. Only the username is keyed: client addresses behind a proxy can be forged.
- Changing one's own password counts wrong current passwords toward the same limit.
- User changes are logged with acting admin, action and target, never a password.

### API

All need a session; those marked admin answer `403 {"error":"forbidden"}` to viewers. Bodies are `application/json`, else `400 {"error":"invalid request"}`.

| Route | Role | Result |
|---|---|---|
| `POST /api/login` | none | as below; `401`, `429` as before |
| `GET /api/me` | any | as below |
| `POST /api/password` | any | `204` |
| `GET /api/users` | admin | list |
| `POST /api/users` | admin | `201`, one-time password |
| `PATCH /api/users/{username}` | admin | the user |
| `POST /api/users/{username}/password` | admin | one-time password |
| `DELETE /api/users/{username}` | admin | `204` |
| `POST /api/decoder` | admin | unchanged |

`GET /api/me` and `POST /api/login`:
```json
{"username": "anna", "role": "viewer", "must_change_password": true}
```
`POST /api/password`: `{"current": "...", "new": "..."}`. Errors: `400 {"error":"password too short"}`, `"password too long"`, `"password unchanged"`, `"password is the username"`; `403 {"error":"wrong password"}` (not 401, which means signed out); `429`.

`GET /api/users`, sorted by username; `last_login` omitted if never:
```json
{"users": [{"username": "anna", "role": "viewer", "disabled": false, "must_change_password": true, "created": "2026-01-01T12:00:00Z", "last_login": "2026-01-02T08:00:00Z", "sessions": 1}]}
```
`POST /api/users`: `{"username": "anna", "role": "viewer"}`. Errors: `400` `"invalid username"` or `"invalid role"`, `409` `"username taken"` or `"too many users"`.
```json
{"user": {"username": "anna", "role": "viewer", "disabled": false, "must_change_password": true, "created": "2026-01-01T12:00:00Z", "sessions": 0}, "password": "one-time password"}
```
`POST /api/users/{username}/password` (empty object as body) returns the same shape. `PATCH` takes `role`, `disabled` or both and returns the user object; an empty change is `400`. An unknown user is `404 {"error":"no such user"}`.

### Display

- The top bar has an account button instead of Log out: a menu with name, role, Change password, Users (admin) and Log out. The dongle button is shown to admins only; viewers get matching texts when the dongle is released ("The receiver is paused by the owner").
- Users screen: list with role, status and last sign-in; add a user; per user change role, disable or enable, new password, delete (asks for confirmation, naming the user). A one-time password is shown once with a Copy button and a note that it cannot be shown again.
- After a sign-in with a one-time password only the change-password form is shown. Fields use `autocomplete` `username`, `current-password` and `new-password`; usernames without autocapitalization or autocorrection.

## Online aircraft (owner request, 2026-12-25)

An optional layer with aircraft that the own antenna does not hear, from adsb.lol (data under ODbL 1.0). A switch **Online aircraft**, off by default, remembered per device, for every user.

### Rules

- Own reception always comes first and is never changed by online data. Online aircraft never enter the snapshot, the own trails, history, statistics, farthest contact, auto zoom, automatic selection, proximity warnings, the Raw screen or the emergency banner. They are kept in memory only.
- One entry per hex. When the own receiver has a position for it, the online one is not shown. Received without a position: the online position may be drawn as an online marker, but the list shows only the own entry.
- The service is asked only while a page with the switch on is visible.

### Source (server side)

- `GET https://api.adsb.lol/v2/point/{lat}/{lon}/{radius}`, radius a whole number of nautical miles, at most 250. Client behind an interface, base URL injectable, 10 s timeout, response at most 8 MB, no redirects to other hosts. Tests never call the real service.
- **The exact receiver location is never sent**: the point is rounded to 0.5 degrees in both directions and the radius enlarged so that the wanted circle is covered. The server then drops everything outside the wanted radius around the real location. The User-Agent and other headers carry no owner, host or location details.
- Same fields and units as readsb (see Ingest): `alt_baro`, `gs`, `baro_rate`, `track`, `seen`, `seen_pos`, plus `r` (registration) and `t` (type). Dropped: no position or `seen_pos` > 60 s, on the ground, `~` addresses, impossible values, single entries that cannot be decoded.
- Quota: 500 requests a day without a key, more with one; the day is a fixed 24-hour block of the Unix epoch. At most one request at a time and one per interval for all users together: 10 s, 20 s once half of the day's quota is used, 60 s from 80 %. When it is used up: paused until the next block. The count survives a restart. `429` obeys `Retry-After`; other failures back off up to 5 minutes. State changes are logged once, never with the key or the request URL.

### Second source: OpenSky (owner request, 2026-12-26)

With `OPENSKY_CLIENT_ID` and `OPENSKY_CLIENT_SECRET` set, the aircraft come from the OpenSky Network instead of adsb.lol; without them everything stays as described above. One source per run, chosen at start and logged by name. No automatic change to adsb.lol when OpenSky fails. Exactly one of the two set: the app does not start and names the missing one. Facts from https://openskynetwork.github.io/opensky-api/rest.html:

- Token: `POST https://auth.opensky-network.org/auth/realms/opensky-network/protocol/openid-connect/token`, form fields `grant_type=client_credentials`, `client_id`, `client_secret`; answer `access_token`, `expires_in` (1800 s when absent). Reused until 30 s before it expires. On `401` for data: one new token and one retry. Secret and tokens are never logged, served or sent to another host; same timeout, size limit, redirect rule and User-Agent as the adsb.lol client. Both base URLs are injectable; tests never call the real service.
- Data: `GET https://opensky-network.org/api/states/all?lamin=&lomin=&lamax=&lomax=` with `Authorization: Bearer`. The box covers the wanted circle around **every** position of the 0.5 degree cell, so that it depends on the cell only and does not give the position away; rounded outward to 2 decimals. Near the poles or the 180 degree meridian, where one box is not possible, the feature is off with one log line.
- Cost in credits by area of the box (square degrees): up to 25: 1, up to 100: 2, up to 400: 3, above: 4. 100 nm at mid latitudes costs 1.
- Answer: `{"time": 1767268800, "states": [[...]]}`; `states` may be `null` or empty: no aircraft. Fields by index: 0 hex, 1 callsign, 3 `time_position`, 4 `last_contact`, 5 longitude, 6 latitude, 7 barometric altitude (m), 8 on ground, 9 speed (m/s), 10 track, 11 vertical rate (m/s), 13 geometric altitude (not used), 14 squawk; most can be `null`. A row that is too short or has wrong types is dropped alone. Converted to feet, knots and feet per minute, whole numbers. `seen_pos` = `time` - `time_position`, `seen` = `time` - `last_contact`, never negative. The limits for impossible values are those of adsb.lol. There is no registration or type.
- OpenSky drops a position after 15 s. So that aircraft do not flicker, the client keeps the last known one of an aircraft that is missing or without position in the newest answer, with its age counted on, until the usual rules remove it (60 s, low ones 20 s), but not when it is reported on the ground.
- Quota: 4000 credits a day, or `ONLINE_DAILY_LIMIT`. Counted in credits, in a file of its own (`online-opensky.json`), so that changing the source mixes no counts. The header `X-Rate-Limit-Remaining`, when present and a number, corrects the count in both directions. `429` obeys `X-Rate-Limit-Retry-After-Seconds`. The intervals are the same as for adsb.lol: at 1 credit a request the quota then lasts all day. `quota` in the answer is in requests (credits divided by cost, rounded down). When OpenSky's day starts is not documented, so `resets` is absent and the UI says "3912 of 4000 calls left today".
- Refused credentials (`400`, `401`, `403` from the token address, or `401` again after a new token): state `unavailable` with `"reason": "credentials"`, a clear log line, next try after 5 minutes.
- `source` in `GET /api/online`, and `online_source` in `GET /api/me`, is `adsb.lol` or `OpenSky`. The UI takes every name, credit and message from it: credit "The OpenSky Network" with a link to https://opensky-network.org in place of "adsb.lol (ODbL)" on the maps and Radar, "From OpenSky, not received by your antenna", "OpenSky does not answer", "OpenSky refused the credentials", Radar legend.
- Terms (corrected 2026-12-29): meant for research and education; a live product, service or automated system needs a written license from OpenSky, and passing the data on is not allowed. So the documentation tells readers to get permission first, and adsb.lol stays the default. A publication, web pages included, should cite the paper: Matthias Schäfer, Martin Strohmeier, Vincent Lenders, Ivan Martinovic and Matthias Wilhelm, "Bringing Up OpenSky: A Large-scale ADS-B Sensor Network for Research", IPSN 2014, pp. 83-94. The README and the Radar legend cite it.

### Settings

| `.env` / `config.json` | Default | Meaning |
|---|---|---|
| `ONLINE` / `online` | `true` | `false` removes the feature and its switch |
| `ONLINE_API_KEY` / `online_api_key` | empty | sent as `x-api-key`; never logged or served |
| `OPENSKY_CLIENT_ID`, `OPENSKY_CLIENT_SECRET` / `opensky_client_id`, `opensky_client_secret` | empty | both set: OpenSky instead of adsb.lol; never logged or served |
| `ONLINE_DAILY_LIMIT` / `online_daily_limit` | 500, with a key 1000, with OpenSky 4000 | requests a day (OpenSky: credits) |
| `ONLINE_RADIUS_NM` / `online_radius_nm` | 100 | 10 to 200 |

Without a location the feature is not available.

### API (auth, all roles)

`GET /api/online` answers from memory and starts a request to the service when the last one is older than the interval; that is what keeps it to visible pages. It waits for the first result at most 10 s, and for a request that is due or running at most 3 s, so that pages do not always show the list before the latest.

```json
{"state": "ok", "time": "2026-01-01T12:00:00Z", "refresh": 10, "source": "adsb.lol",
 "quota": {"limit": 500, "left": 412, "resets": "2026-01-02T00:00:00Z"},
 "aircraft": [{"hex": "abc124", "flight": "TEST124", "registration": "N00001", "type": "B738", "squawk": "1200",
   "lat": 10.7, "lon": 20.7, "altitude": 12000, "speed": 320, "track": 90, "vert_rate": 0, "seen": 1.2, "seen_pos": 2.0}]}
```

- `state`: `ok`; `limit` with `"resumes": "<time>"` (quota used up); `unavailable` (service fails); `off` (disabled or no location). `aircraft` is always an array, sorted by hex, and includes aircraft that the own receiver hears too: the UI removes those against each live snapshot, so nothing disappears between two answers. The last list is served until it is 60 s old, then it is empty. `refresh` is how many seconds later the page should ask again. `seen` and `seen_pos` count up to the moment of the answer.
- `quota` (owner request, 2026-12-25): the requests the server may still make in this block, shared by all users, and when the next block starts. `left` is never below 0, and 0 while the service itself says that the quota is used up. Present in every state but `off`. Answering never costs a request by itself.
- `GET /api/me` gets `"online": true` when the feature is available, so the UI knows whether to offer the switch.

`GET /api/online/trails` returns the trails of the aircraft in the last list, in the shape of `/api/trails`. The server adds a point per successful request when the position changed: `t` is the time of the position, `alt` as reported, `track` the reported direction. Points older than 3 minutes are left out, except for an aircraft that also has an own trail in memory: those go back 10 minutes, so that the page can join the two. Points older than 10 minutes are dropped, also while nobody watches. Memory only, never stored; it never causes a request to the service. The page loads them when it starts asking (switched on, visible again, after a pause) and extends them from the answers by the same rules.

### UI

- The switch is in the phone's Settings panel (2D, 3D, Radar) and beside the map controls on desktop. Below it, while it is on, one small line with the calls left: "412 of 500 calls left until 4:00 PM" (time of the device), updated with each answer. A problem takes its place: "Paused until 4:00 PM: daily limit reached", "adsb.lol does not answer". Above it, while the switch is on, a line names the source in use: "Source: OpenSky" (owner request, 2026-12-26).
- **Online area** (owner request, 2026-12-25): below the switch and the calls line, while the switch is on, a slider "Online area 100 nm", 5 to 100 nm in steps of 5, default 100, built like the Height slider and remembered per device. Only online aircraft within that distance of the receiver are shown: 2D, 3D, Radar, list, table and the count in the top bar. It acts at once while sliding. It filters in the page only: the server asks for the same area for all users, so it does not change the calls used. Own aircraft are never filtered. One that leaves the area goes like one that leaves the zone; its points stay in memory, so that a wider area shows its trail at once.
- **Look of online aircraft** (owner request, 2026-12-26, replacing the shared magenta and the Radar gray-blue): color tells aircraft apart, thickness tells the source.
  - 2D and 3D: every aircraft, own or online, gets its own color from the same palette by the same rules; the former magenta joins the palette. Icon, model, label, ring, list entry and details look the same for both, in the same size. The only differences are the trail, thin for online and thick for own parts, and the curtain, fainter for online and stronger for own parts.
  - Label of an own aircraft: a dot before the name ("● UAL123 · 21000 ft"), in 2D, 3D and on the first line of the Radar data block, on phone and desktop (owner request, 2026-12-27). Online ones have none. It appears and goes with the change of source.
  - An aircraft keeps its color when it changes between own and online, in both directions. Own aircraft are kept apart from each other first; with many aircraft colors repeat, and online ones then take the color used least.
  - Radar: all targets have the colors of own ones (green, selected white, emergencies red, the usual history blues). Own targets have slightly bolder symbols, tags, leader and direction lines; online ones are thinner.
  - Labels as own ones: callsign and altitude, clickable. Own labels are placed first and exactly as without the online layer; online ones take the room that is left, nearest to the receiver first, keep their place while they fit, and are hidden rather than overlapped. The selected one always shows. On Radar the data blocks follow the same order and the symbol always stays. The altitude filter applies. No `CA`. A 7500, 7600 or 7700 squawk is red.
- **Trails and curtains** (owner request, 2026-12-25): in 2D and 3D a thin trail in the color of the aircraft, drawn by the same rules as own trails except that it shows the last 3 minutes, curtain included (owner request, 2026-12-25: planes long out of view cluttered the map; own trails keep 10 minutes) (joined gaps, smoothing, hidden when the aircraft is gone). In 3D the Curtain setting applies to them too: Selected for the selected one, All for every one, fainter than own curtains, yet visible on the street map. On Radar only the history dots, from received positions. When an aircraft changes between own and online, its trail shows both, see the next point.
- **One trail, two sources** (owner requests, 2026-12-25 and 2026-12-26): the trail has one color over its whole length. Each part keeps the thickness, and its curtain the strength, of the source it came from: thin and faint while only known online, thick and stronger while received, thin again after the receiver lost it. It is one unbroken line, joined before smoothing. On Radar the history dots are the same for both.
  - Own points always win. Online points count only before the first own point, after the last one, or inside an own gap longer than 60 s, and never within 5 s of an own point, since the clocks of the sources differ. None lies ahead of the marker.
  - A piece between two points has the own look only when both ends are own. An own gap without online points is joined in the own look, as before.
  - Own parts last 10 minutes, also behind an aircraft now drawn as online. Online points last 3 minutes, but up to 10 while the same trail has an older own point, so that no hole opens in the middle and no online part turns into the own look.
  - An aircraft drawn from neither source shows no trail. With the switch off nothing online is drawn, so own aircraft look exactly as without the feature.
  - An aircraft keeps its own color while any own part of its trail may still be drawn; no other aircraft gets that color for that time where another is free.
  - This is display only: own trails, history, statistics and `/api/trails` stay free of online points.
- They stand where they were last reported and move with each update; no invented positions. Older than 60 s: gone. Below 1,000 ft above sea level already when the position was older than 20 s at the moment the service answered (owner request, 2026-12-25: probably landed). The server applies this to each answer of the service, by `seen_pos` as reported and never by the time passed since, so that a longer refresh interval removes nothing.
- List and table: own aircraft first as before, then a heading "Online (83)" with the others in the same sort order, each marked "online". The count in the top bar stays the own count; under the word "aircraft" a second line says "+83 online", on every phone width too (owner request, 2026-12-25). Search and sort apply to both.
- Selecting one shows the usual details with "From adsb.lol, not received by your antenna" and without signal and messages. When the own antenna starts to hear it, it becomes a normal aircraft and stays selected, and the other way round.
- While the switch is on and in every view that shows them, the map credit adds "adsb.lol (ODbL)" with a link.
- The page asks only while it is visible and the view shows aircraft, never on Raw or for a past flight. Errors never disturb live data. 200 online aircraft must stay smooth on an iPhone in 2D, 3D and Radar: share geometry, update only on new data.

## Privacy

Recorded test fixtures have positions shifted by a constant offset that is not recorded anywhere. Synthetic fixtures (emergency squawks, readsb dialect) are named `synthetic_*`. The running app shows only received data, plus online aircraft marked as such when a user switches them on; nothing is ever made up.
