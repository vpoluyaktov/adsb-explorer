# adsb-explorer architecture

Web app showing live aircraft received by a local RTL-SDR dongle. Hobby project.

## Processes

1. **Decoder** (`adsb-decoder.service`): `dump1090-mutability` (later also `readsb`) owns the dongle and writes `aircraft.json` once per second.
2. **App** (`adsb-explorer.service`): one Go binary, web UI embedded. Reads that file only. Never touches the USB device.

No Cloud Run, GKE or Terraform: the hardware is local. GitHub Actions only tests and builds.

## Phases

1. (done) ingest, auth, WebSocket, basic map, systemd units, CI, tests, README.
2. (done) rotated icons, trails, range rings, details panel, sortable table, emergency squawks (7500/7600/7700).
2b. **(current)** UI rewrite in Vue 3: colorful, iPhone and desktop.
3. adsbdb + Planespotters lookups with cache; SQLite history.
4. Optional Claude API features (key from env var). Answers only from received/looked-up data, guesses labeled.
5. Pi builds, Nginx Proxy Manager guide, final README.

Build only the current phase.

## Toolchain and layout

Module `adsb-explorer`, `go 1.26`, `CGO_ENABLED=0`, targets linux/amd64, arm64, armv7.

```
cmd/adsb-explorer/     main: flags, wiring, graceful shutdown        (backend)
internal/config/       JSON config                                  (backend)
internal/aircraft/     model, aircraft.json parsing                 (backend)
internal/feed/         poller + snapshot fan-out                    (backend)
internal/auth/         admin user, sessions, rate limit             (backend)
internal/server/       routes, WebSocket, security headers          (backend)
web/                   embed.go (`package web`, `var FS embed.FS`)  (frontend)
web/static/            index.html login.html app.js login.js style.css vendor/leaflet/
*_test.go, testdata/   tests                                        (QA)
deploy/ .github/ Makefile config.example.json .gitignore            (DevOps)
README.md                                                           (DevOps)
```

`web.FS` is rooted so that files are at `static/...`.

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

- One user `admin`, role `admin`. `data_dir/auth.json` (0600) holds username, role and bcrypt hash.
- If it is absent at startup: generate a 20-character password with `crypto/rand`, write it to `data_dir/initial-password.txt` (0600), log the file path, never the password. `data_dir` is 0700.
- `-reset-password` flag: generate a new one the same way and exit.
- Sessions: random 32-byte token in memory, 7-day expiry. Restart logs out. Cookie `adsb_session`: HttpOnly, SameSite=Strict, Path=/, Secure when the request is TLS or `X-Forwarded-Proto: https`.
- Rate limit: after 5 failed logins within 15 minutes, `429` for 15 minutes. Keyed globally (one user; client IP headers behind a proxy are spoofable).
- Open WebSockets close when their session is logged out or expires.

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

## Phase 2

### Ingest and API

- A single aircraft entry that cannot be decoded (wrong type in any field) is skipped; the rest of the frame is used. The frame fails only if the top level is invalid. `Frame.Skipped` counts them, and the feed logs when the count changes between zero and non-zero.
- Each aircraft gets `"emergency"` when squawk is `7500` (`"hijack"`), `7600` (`"radio_failure"`) or `7700` (`"general"`); omitted otherwise.
- The feed keeps a trail per `hex`, in memory: a point is added when the position changes, points older than 10 minutes are dropped, at most 600 per aircraft. A trail disappears once its newest point is older than 10 minutes, so a short signal gap does not erase it. Trails are cleared by restart.
- `GET /api/trails` (auth required) returns the current trails. `t` is Unix seconds of the position (`now - seen_pos`), `alt` is feet, omitted when unknown, 0 when on the ground.

```json
{"trails": {"abc123": [{"t": 1767268800, "lat": 10.6, "lon": 20.6, "alt": 3850}]}}
```

`trails` is always an object. Snapshots do not carry trails: the client loads them on every (re)connect and extends them from snapshots with the same rules.

### Web UI

- Aircraft icon: inline SVG built with DOM APIs, rotated to `track`; a neutral dot-style icon when `track` is unknown. Rotation is set through `element.style` (allowed by the CSP, `style` attributes in markup are not).
- Trails for all aircraft, the selected one emphasized.
- Range rings at 25, 50, 100 and 150 nautical miles around `location`, labelled, plus a marker for the location. None without `location`.
- Clicking a marker or table row selects the aircraft and opens a details panel: callsign, hex, squawk, altitude, ground speed, track, vertical rate, position, distance and bearing from `location`, signal, messages, last seen. Unknown values show as a dash. Escape or a close button closes it. If the aircraft disappears, the panel says signal lost.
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

- Colorful and polished, light and dark following the system. Aircraft icons and trail segments are colored by altitude, with a legend; emergencies are red and unmistakable.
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

## Privacy

Recorded test fixtures have positions shifted by a constant offset that is not recorded anywhere. Synthetic fixtures (emergency squawks, readsb dialect) are named `synthetic_*`. The running app shows only received data.
