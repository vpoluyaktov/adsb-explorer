# adsb-explorer

A web map of the aircraft your own RTL-SDR dongle is receiving, updated live. Hobby project, not for navigation or safety use.

Two systemd services run on the machine with the dongle:

- `adsb-decoder` runs `dump1090-mutability`, owns the dongle and writes `/run/adsb-decoder/aircraft.json` every second.
- `adsb-explorer` is a single Go binary that reads that file and serves the web UI on port 8095.

See [ARCHITECTURE.md](ARCHITECTURE.md) for the design and API.

## Status

| Phase | Contents | State |
|---|---|---|
| 1 | Live map and aircraft list, login, systemd units, CI | done |
| 2 | Rotated icons, trails, range rings, details, sortable table, emergency squawks, phone layout, dongle release | done |
| 3 | Aircraft and route lookups, history, 3D view | done |
| 4 | Optional Claude API features | not yet built |
| 5 | Raspberry Pi builds, Nginx Proxy Manager guide | not yet built |

CI already cross-compiles for arm64 and armv7, but nothing has been tested on a Pi.

## Using the map

- **Icons** point in the direction of travel. An aircraft that has not reported a track gets a neutral dot.
- **Colors** tell aircraft apart and mean nothing else. An aircraft's icon, trail, list entry and details share one color. Red is only for emergencies. With many aircraft, colors can repeat, and a color may change when you reload the page.
- **Trails** show where each aircraft has been in the last 10 minutes. A trail disappears when its aircraft is lost. If the aircraft comes back within 10 minutes, the old trail returns and is joined to the new part. After a restart of the app, the trails of the last 10 minutes come back.
- **Signal gaps:** where no positions were received for more than about 5 seconds, the trail is drawn as a smooth curve, or as a straight line if no curve fits. That part is an estimate, not a received path.
- **Labels** next to each aircraft show its callsign, or hex address if it has none, and its altitude, in 2D and 3D. Click or tap one to select the aircraft. Where labels would overlap, some are hidden; the selected aircraft and emergencies always keep theirs. With a mouse in 2D, point at an aircraft to see a hidden label.
- **Range rings** at 5, 10, 25, 50, 100 and 150 nautical miles, and a marker for the receiver, appear once you [add your location](#add-your-location). So do distances and bearings.
- **Zoom:** with your location set, the map zooms to fit the farthest aircraft ever received. It stops doing that once you move the map; **Reset view** turns it back on.
- **Map** shows or hides the street map, in 2D and 3D. When hidden, you see a plain green grid instead, and the browser requests nothing from OpenStreetMap. Your choice is remembered on that device.
- **Details:** select an aircraft on the map or in the list. On a computer they open in the side panel, on a phone in the bottom sheet. On a computer, one aircraft is always selected; if it is lost, the first in the list takes its place. On a phone, the same happens while the details are open, and the close button returns to the list. A dash means the value has not been received.
- **Lookups:** the details also show registration, type, owner and route when the online database adsbdb has them. This is not received data and can be wrong or out of date. The route is looked up by callsign, so it is the least certain. See [Lookups and privacy](#lookups-and-privacy).
- **History:** on a computer it is at the bottom of the side panel; on a phone, tap the aircraft count in the top bar. It shows the farthest aircraft ever received, today's number of different aircraft, and a chart of the last 30 days with data. Distances need [your location](#add-your-location).
- **List:** on a computer it is a table at the top of the side panel; click a column heading to sort, and again to reverse. On a phone it is a sheet at the bottom of the screen; drag or tap its handle to resize it, and use the buttons above the cards to sort. It starts sorted by distance, or by callsign if no location is set.
- **Emergency squawks** 7500 (hijack), 7600 (radio failure) and 7700 (general emergency) turn the aircraft red, pin it to the top of the list and show a banner. This is only the code that was received. It can be set by mistake, so it does not confirm an emergency.

### 3D view

Use the **2D | 3D** switch on the map. The choice is remembered on that device.

- Drag, pinch or scroll to move and zoom, and rotate or tilt the view. **Reset view** goes back to north up and the default tilt.
- Each aircraft has a line down to the ground. If its altitude is unknown, it is shown at ground level.
- **Curtain** hangs a see-through wall from a trail down to the ground, in the aircraft's color, so that climbs and descents are easier to see. Choose **Off**, **Selected** (only the selected aircraft) or **All**. It is off at first, and your choice is remembered on that device.
- **Heights are exaggerated,** 3 times by default, so that they are visible. Change this with the height slider, from 1 to 10 times.
- The sky is only a backdrop, blue in light mode and dark in dark mode; it does not show the weather. The ground is flat and at sea level, with no terrain. Altitudes are pressure altitudes, so they are not exact heights above the ground.

3D needs WebGL 2 in the browser. If it is not available, the app returns to 2D and says so.

### Release the dongle

Only one program can use the dongle at a time. To use it with something else, such as `rtl_test` or SDR software, stop the decoder. The web app keeps running and shows that the decoder is stopped.

- **In the web app:** choose **Release dongle** and confirm. Choose **Start decoder** to take it back.
- **On the command line,** no `sudo` needed:

  ```sh
  systemctl stop adsb-decoder    # release the dongle
  systemctl start adsb-decoder   # take it back
  ```

Close the other program before you start the decoder again. If the dongle is still in use, the decoder keeps retrying every 10 seconds.

The decoder stays stopped when you restart or update the app or run the installer again. It starts again when the computer boots.

### Add it to an iPhone home screen

1. On the same network, open `http://<host>:8095` in Safari.
2. Tap the Share button, then **Add to Home Screen**, then **Add**.

You may have to log in again when you first open it from the icon. It still needs to reach the server, so away from your network it works only through a VPN or proxy.

### Radar screen maps

The **Radar** view imitates a US approach controller's display. Its maps show airspace classes, special use areas, center boundaries, airports and runways, fixes, navaids and airways, from the Federal Aviation Administration, Aeronautical Information Services. **Not for navigation.**

The maps are not included and are never downloaded automatically. Set your [location](#add-your-location) (with Docker, `LOCATION_LAT` and `LOCATION_LON` in `.env`), then download them:

```sh
# Docker Compose
docker compose run --rm adsb-explorer -fetch-maps

# systemd installation
sudo -u adsb-explorer env -C /var/lib/adsb-explorer /var/lib/adsb-explorer-app/adsb-explorer \
  -config /var/lib/adsb-explorer-app/config.json -fetch-maps
```

The download takes a minute or a few and saves about 2 MB in `airspace/faa.json.gz` in the data folder. A running app uses the new file without a restart, and then works offline. If a download fails, the earlier file stays.

The FAA publishes new data every 56 days, so run the command again about that often. The screen shows the age of the maps and marks it amber when they are older.

The download is always of the whole country, so your position is not sent to the FAA. The app cuts out the area within 150 nm of the receiver itself. Without a location there are no maps.

The status block on the scope also shows the pressure (altimeter setting, inHg) at the primary airport: the largest major airport within 60 nm, class B before class C. It comes from the public file of all current reports of the [Aviation Weather Center](https://aviationweather.gov) (about 260 KB, no key). The app always downloads the whole file, so the request names no station or area; it happens only while a page asks, at most every 10 minutes. A report older than 2 hours is not shown. Set `WEATHER_ENABLED=false` (in `config.json`, `"weather_enabled": false`) to turn the download off.

## Hardware setup

You need an RTL2832U-based dongle, a 1090 MHz antenna, and Ubuntu or Debian. Developed on Ubuntu 24.04 amd64.

1. Install the driver and decoder:

   ```sh
   sudo apt install rtl-sdr dump1090-mutability
   ```

   If the installer asks whether to start dump1090 automatically, answer no. This project uses its own unit, and only one process can use the dongle. If the packaged service is enabled, turn it off:

   ```sh
   sudo systemctl disable --now dump1090-mutability
   ```

2. Stop the kernel's DVB-T driver from claiming the dongle:

   ```sh
   echo 'blacklist dvb_usb_rtl28xxu' | sudo tee /etc/modprobe.d/blacklist-rtlsdr.conf
   sudo modprobe -r dvb_usb_rtl28xxu
   ```

3. Check USB permissions. The `librtlsdr2` package installs `/lib/udev/rules.d/60-librtlsdr2.rules`, which gives the `plugdev` group access. Unplug the dongle and plug it back in so that the rules apply.

4. Test it as a user in the `plugdev` group (`groups` shows yours). Stop with Ctrl+C:

   ```sh
   rtl_test
   ```

   It should find the device and report few or no lost samples.

## Install with Docker Compose

There are two ways to run the app: with Docker Compose, described here, or as [systemd services](#install-with-systemd). **Run only one of them on a computer.** They would compete for the dongle and the port. To move an existing installation, see [Switch from systemd to Docker](#switch-from-systemd-to-docker).

You need Docker with the Compose plugin. On the host, only steps 2 and 3 of [Hardware setup](#hardware-setup) are needed, plus the `rtl-sdr` package for its USB permission rules. The decoder, Go and Node are inside the image.

```sh
cp .env.example .env
mkdir -p data && sudo chown 10001:10001 data
docker compose up -d
```

The first start builds the image, which can take several minutes, and longer on a slow disk. Then open `http://<host>:8095` and log in as `admin`. The password is generated on first start:

```sh
sudo cat data/initial-password.txt
```

### Docker settings

Edit `.env`, then run `docker compose up -d` to apply the change. Git ignores `.env`, which can contain your location. `config.json` is not used in the container.

| Variable | Default | Meaning |
|---|---|---|
| `SDR_DEVICE` | empty | Serial number of the dongle, as shown by `rtl_test`. Empty uses the first one found |
| `LOCATION_LAT`, `LOCATION_LON` | empty | Receiver position in decimal degrees, south and west negative. Set both or neither |
| `PORT` | `8095` | Port on the host. `127.0.0.1:8095` accepts connections only from the same computer, for example behind a local proxy |
| `TZ` | `UTC` | Time zone for daily statistics, for example `Europe/Berlin` |
| `ALLOWED_ORIGINS` | empty | Extra origins allowed to open the WebSocket, comma-separated |
| `HISTORY_DAYS` | `30` | Days to keep flights; `0` keeps them all |
| `STATS_DAYS` | `365` | Days to keep daily statistics; `0` keeps them all |
| `LOOKUPS` | `true` | Look up aircraft and routes online. See [Lookups and privacy](#lookups-and-privacy) |
| `ONLINE`, `ONLINE_API_KEY`, `OPENSKY_CLIENT_ID`, `OPENSKY_CLIENT_SECRET`, `ONLINE_DAILY_LIMIT`, `ONLINE_RADIUS_NM` | | Aircraft from adsb.lol. See [Online aircraft](#online-aircraft) |
| `WEATHER_ENABLED` | `true` | Pressure on the Radar screen. See [Radar screen maps](#radar-screen-maps) |
| `DATA_DIR` | `./data` | Folder for the database and login. It must belong to user id 10001 |

Docker opens published ports past host firewalls such as `ufw`. Use `127.0.0.1:` in `PORT` if other computers must not reach the app directly.

### Everyday commands

If you changed `DATA_DIR`, use that folder instead of `data` in the commands below.

```sh
docker compose up -d --build     # after updating the source
docker compose logs -f           # app and decoder messages
docker compose ps                # running and healthy?
docker compose restart           # restart; sign-ins are kept
docker compose down              # stop and remove the container; data stays
```

Stopping or restarting can take up to 90 seconds on a slow disk, because the app saves the history first. Let it finish.

"Healthy" only means that the web app answers. It stays healthy when the dongle is missing or released.

To release the dongle, use the button in the web app. It stays released when the container or the computer restarts, until you choose **Start decoder**. `docker compose stop` also frees it, but stops the web app too.

To reset the password of `admin` (see [Users](#users)):

```sh
docker compose run --rm adsb-explorer -reset-password
docker compose restart
sudo cat data/initial-password.txt
```

To back up the history and login, stop the app so that the copy is complete:

```sh
docker compose stop
sudo cp -a data "adsb-data-backup-$(date +%F)"
docker compose start
```

The backup contains your login and reception history. Move it out of the repository folder.

### Switch from systemd to Docker

The site is down during the switch. Run this in the repository folder; the port stays the same, so a proxy needs no change.

1. Build the image while the old version is still running, and create `.env`:

   ```sh
   cp .env.example .env
   docker compose build
   ```

   In `.env`, set `DATA_DIR=/var/lib/adsb-explorer-docker`: a new folder, because `data` in the repository may already hold other files. Copy your location and other settings from `config.json` by hand. Set `TZ` to the computer's time zone (`timedatectl` shows it), so that daily statistics continue without a jump.

2. Stop the old services and keep them from starting at boot:

   ```sh
   sudo systemctl disable --now adsb-explorer adsb-decoder
   ```

3. Copy the database and login to that folder. The original stays where it is and is your backup:

   ```sh
   sudo mkdir /var/lib/adsb-explorer-docker &&
     sudo cp -a /var/lib/adsb-explorer/. /var/lib/adsb-explorer-docker/ &&
     sudo chown -R 10001:10001 /var/lib/adsb-explorer-docker
   ```

   If the folder already exists, the commands stop without changing anything.

4. Start the container:

   ```sh
   docker compose up -d
   docker compose logs -f
   ```

5. Log in with your old password. Check that aircraft appear and the history is still there.

**To go back:**

```sh
docker compose down
sudo systemctl enable --now adsb-decoder adsb-explorer
```

The old services continue with the data from before the switch. Anything recorded in Docker stays in `DATA_DIR` and is not copied back.

## Install with systemd

Building needs Go at the version in `go.mod` or newer, Node.js 20.19 or newer with npm, and internet access to download packages. Ubuntu 24.04's own `nodejs` package is too old; get a newer one from [nodejs.org](https://nodejs.org). The installed app needs neither Go nor Node.

Build as your normal user and use `sudo` only for the installer:

```sh
make build
sudo ./deploy/install.sh
```

The script creates the `adsb-explorer` system user, creates `config.json` in the repository folder if there is none, installs the systemd units and a [polkit rule](#restart-without-sudo), then enables and starts both services.

Keep the repository folder: every start uses its `bin/adsb-explorer` and `config.json`. Its path may contain only letters, digits and `. _ / @ + -`.

Older versions kept the config in `/etc/adsb-explorer/config.json`. The installer copies that file to the repository folder once, including your location, and does not use it after that.

Open `http://<host>:8095` and log in as `admin`. The password is generated on first start:

```sh
sudo cat /var/lib/adsb-explorer/initial-password.txt
```

### Update

After the first install, deploying new code needs no `sudo`:

```sh
make build && systemctl restart adsb-explorer
```

For a config change, the restart alone is enough. Sign-ins are kept over a restart. Trails of the last 10 minutes come back. Reload the page in your browser afterwards.

Run `sudo ./deploy/install.sh` again only if you move the repository folder or a file in `deploy/` changes. It keeps your config and password.

If the binary or `config.json` is missing when you restart, the app stays down until you fix that and restart again. `journalctl -u adsb-explorer-stage` says what was missing.

### Restart without sudo

The installer adds `/etc/polkit-1/rules.d/50-adsb-explorer.rules`. It lets the user who ran the installer, and nobody else, start, stop and restart `adsb-explorer.service` and `adsb-decoder.service` without a password, including over SSH. Other units and other actions, such as `enable`, `edit` and `daemon-reload`, still need `sudo`.

The same file lets the web app's own `adsb-explorer` user start and stop `adsb-decoder.service`, and nothing else. The web app needs this to [release the dongle](#release-the-dongle).

The rule also means that any program running as you can replace and restart the app. It then runs as the unprivileged `adsb-explorer` user, not as root.

To remove the rule:

```sh
sudo rm /etc/polkit-1/rules.d/50-adsb-explorer.rules
```

It takes effect at once, and restarting then needs `sudo` again and the web app can no longer start or stop the decoder. The installer puts the rule back if you run it again.

### Reset the password

```sh
./deploy/reset-password.sh
sudo cat /var/lib/adsb-explorer/initial-password.txt
```

The script asks for your `sudo` password and restarts the app. Don't run `adsb-explorer -reset-password` as root: it would create files that the service cannot read.

## Users

The first account is `admin`. It can add more under **Users** in the account menu, each with a role:

| Role | Can |
|---|---|
| `viewer` | see everything, and change their own password |
| `admin` | also release and start the dongle, and manage users |

**Viewers see the exact receiver location.** Add only people who may know where you live, or wherever the receiver is.

- A new user, or one whose password an admin replaced, gets a one-time password. It is shown once. At the first sign-in the user has to choose a password of at least 10 characters.
- Usernames are 2 to 32 of `a-z 0-9 . _ -`; capitals typed at sign-in don't matter.
- Disabling or deleting a user, changing their role or replacing their password signs them out everywhere. Admins cannot do these to their own account, so one admin always remains.
- After 5 wrong passwords within 15 minutes, that username is locked for 15 minutes.
- Sign-ins last 7 days and survive restarts, at most 10 per user. There can be 50 users.

**Forgotten admin password:** reset it with the commands for [Docker](#everyday-commands) or for [systemd](#reset-the-password), and restart the app as shown there. The reset gives `admin` a new password in `initial-password.txt`, enables it, makes it an admin again and signs it out. Other users are not touched. `initial-password.txt` is not updated when you later choose your own password.

**Upgrading** from a version with a single account keeps your password: it is copied into `users.json`. The old `auth.json` stays as it is, so going back to the previous version still works, with the password you had then and without the other users. Accounts are in `users.json` and hashes of the sign-in tokens in `sessions.json`, both in the data folder.

## Security

**The app serves plain HTTP.** Anyone who can watch traffic on your network can read passwords at sign-in, and the session cookie after that. Use it only on a LAN you trust, don't reuse a password from elsewhere, and don't forward the port to the internet. For access from outside, use a VPN or an HTTPS reverse proxy.

To accept connections only from the same machine, for example behind a local proxy, set `listen` to `127.0.0.1:8095`.

The configured location is sent to every signed-in browser, also to [viewers](#users). See [Lookups and privacy](#lookups-and-privacy) for what other services can see.

## Lookups and privacy

The app uses a few outside services. Lookups happen only when someone opens an aircraft's details, never in the background.

| Service | Contacted by | When | What it receives |
|---|---|---|---|
| [adsbdb](https://www.adsbdb.com) | the server | details opened, answer not cached | the aircraft's hex address and callsign, and the server's public IP address |
| [OpenStreetMap](https://www.openstreetmap.org) | the viewer's browser | street map shown, in 2D or 3D | the map area being viewed, the viewer's IP address, and what browsers normally send, including the address you open the app at (such as `http://<host>:8095`) |
| [Aviation Weather Center](https://aviationweather.gov) | the server | Radar open, at most every 10 minutes | a request for the whole file of current reports, and the server's public IP address |

None of them is sent your configured location, username or password. The aircraft you look up and the map area you view can still hint at roughly where you are.

For what adsb.lol or OpenSky receive, see [Online aircraft](#online-aircraft).

To turn off adsbdb lookups, set `"lookups": false` in `config.json` and restart the app. To stop requests to OpenStreetMap, turn off **Map** on each device you use.

### Credits and terms

- **Aircraft data** comes from adsbdb, which credits PlaneBase. It is cached in `history.db` for 30 days, or 24 hours if the aircraft is unknown.
- **Route data** in adsbdb is the work of David Taylor and Jim Mason. It may not be copied, published or put into other databases without permission, so the app keeps routes in memory only, for up to an hour.

### Without internet

Live aircraft, trails, range rings, the list and history keep working. The map background is missing. Aircraft details that are already cached still appear; other lookups show as unavailable.

## Online aircraft

The **Online aircraft** switch adds aircraft that your antenna does not hear, from [adsb.lol](https://www.adsb.lol) (data under [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/)), or from the [OpenSky Network](#opensky-instead-of-adsblol) if you set it up. It is off until a viewer turns it on, and needs your [location](#add-your-location). Online aircraft are never stored, and never count in your statistics, history or warnings.

**What adsb.lol sees:** the request comes from your server, so it sees your public IP address. It gets a point rounded to half a degree, a radius large enough to cover your circle, a generic User-Agent (`flight-map/1.0`) and your key if you set one. Your exact location is never sent; the server itself drops the aircraft outside your radius.

**Limits:** all viewers share one list, and the service is asked only while somebody has the switch on and the page visible: at most every 10 seconds, every 20 once half of the day's requests are used, every 60 from 80 %. When the day's requests are used up, the layer pauses until the next 24-hour period starts (00:00 UTC). The count is kept in `online.json` in the data folder.

**A key** raises your allowance at adsb.lol. Get one at <https://www.adsb.lol/mmb> and set `ONLINE_API_KEY`. Keep it secret.

### OpenSky instead of adsb.lol

With OpenSky credentials the aircraft come from the [OpenSky Network](https://opensky-network.org) instead; without them nothing changes. To get them, sign in at opensky-network.org, open your account page and create an API client. Set its id and secret as `OPENSKY_CLIENT_ID` and `OPENSKY_CLIENT_SECRET` (in `config.json`: `opensky_client_id`, `opensky_client_secret`) and restart. Both or neither: with only one the app does not start. Keep the secret private. There is no switching back by itself when OpenSky fails.

- **What OpenSky sees:** your server's public IP address, your client credentials (so it knows the account), a generic User-Agent and a box in degrees that covers your circle. The box depends only on the half-degree square you are in, never on your exact location.
- **Quota:** 4000 credits a day. A request costs 1 to 4 credits depending on the size of the box; 100 nm at mid latitudes costs 1. OpenSky does not say when its day starts, so the page shows what is left as requests without a reset time; if the app counts the credits as used up, it asks again after 00:00 UTC, or when OpenSky says. The count is kept in `online-opensky.json`.
- **Limits of the data:** no registration or aircraft type. Near the poles or the 180 degree meridian the layer is off.
- **Terms:** OpenSky is for research and non-commercial use. A publication, web pages included, should cite: Matthias Schäfer, Martin Strohmeier, Vincent Lenders, Ivan Martinovic and Matthias Wilhelm, "Bringing Up OpenSky: A Large-scale ADS-B Sensor Network for Research", IPSN 2014, pp. 83-94.

### Settings

| `.env` / `config.json` | Default | Meaning |
|---|---|---|
| `ONLINE` / `online` | `true` | `false` removes the switch, and nothing is sent to adsb.lol or OpenSky |
| `ONLINE_API_KEY` / `online_api_key` | empty | Your adsb.lol key |
| `OPENSKY_CLIENT_ID`, `OPENSKY_CLIENT_SECRET` / `opensky_client_id`, `opensky_client_secret` | empty | Both set: OpenSky instead of adsb.lol |
| `ONLINE_DAILY_LIMIT` / `online_daily_limit` | 500, with a key 1000, with OpenSky 4000 | Requests a day (OpenSky: credits) |
| `ONLINE_RADIUS_NM` / `online_radius_nm` | 100 | 10 to 200 nautical miles |

## History data

History is in `/var/lib/adsb-explorer/history.db`, an SQLite file in `data_dir`. It holds:

- **Flights,** kept for 30 days (`history_days`): each aircraft received, with times, callsign, altitudes, distances, any emergency squawk, and its track. After more than 30 minutes of silence, a new flight starts. An aircraft with fewer than 3 messages is not recorded.
- **Daily statistics,** kept for 365 days (`stats_days`): the number of different aircraft and the farthest contact of each day, in the server's time zone.
- **The all-time farthest contact,** kept for good.

A contact counts as farthest only if its position is recent and within 300 nautical miles, because larger distances are almost always decoding errors.

The app writes once a minute and when it stops, so a crash or power cut loses about the last minute. Expect the file to grow by roughly 1 to 2 MB per day until old flights start to be deleted. Below 200 MB of free disk space, recording pauses, and it resumes by itself when there is space again.

If the file cannot be opened or written, the reason is in the log and the live map keeps working.

To back it up, stop the app so that the copy is complete:

```sh
systemctl stop adsb-explorer
sudo install -m 600 -o "$USER" /var/lib/adsb-explorer/history.db ~/adsb-history-backup.db
systemctl start adsb-explorer
```

To restore it:

```sh
systemctl stop adsb-explorer
sudo install -m 600 -o adsb-explorer -g adsb-explorer ~/adsb-history-backup.db /var/lib/adsb-explorer/history.db
systemctl start adsb-explorer
```

Aircraft received while the app is stopped are not counted.

A garbled reading does not count towards a flight's lowest or highest altitude. To correct flights recorded before this, stop the app and pass their ids (the `id` in `/api/flights`) to `-repair-altitudes`; it copies the database first:

```sh
# Docker Compose
docker compose stop && docker compose run --rm adsb-explorer -repair-altitudes 12,34; docker compose start

# systemd installation
sudo systemctl stop adsb-explorer && sudo -u adsb-explorer env -C /var/lib/adsb-explorer \
  /var/lib/adsb-explorer-app/adsb-explorer -config /var/lib/adsb-explorer-app/config.json -repair-altitudes 12,34
sudo systemctl start adsb-explorer
```

## Configuration

Edit `config.json` in the repository folder, then run `systemctl restart adsb-explorer`. The installer creates the file readable only by you; each start makes a copy that the service can read. Unknown fields and invalid values stop the app from starting; the reason is in the log.

| Field | Default | Meaning |
|---|---|---|
| `listen` | `0.0.0.0:8095` | Address and port |
| `aircraft_json` | `/run/adsb-decoder/aircraft.json` | Decoder output file |
| `data_dir` | `data` (the installer sets `/var/lib/adsb-explorer`) | Accounts, sign-ins and `history.db`. The service can write only under `/var/lib/adsb-explorer`, and a relative path is taken from there |
| `location` | not set | Receiver position: centers the map, and enables range rings, distances, bearings and the farthest contact in the history |
| `lookups` | `true` | Look up aircraft and routes online with adsbdb. See [Lookups and privacy](#lookups-and-privacy) |
| `weather_enabled` | `true` | Pressure on the Radar screen. See [Radar screen maps](#radar-screen-maps) |
| `history_days` | `30` | Days to keep flights and their tracks; `0` keeps everything. Lowering it deletes older flights |
| `stats_days` | `365` | Days to keep daily statistics; `0` keeps everything. Lowering it deletes older days |
| `allowed_origins` | `[]` | Extra origins allowed to open the WebSocket, for unusual proxy setups |
| `raw_address` | not set | `host:port` of a decoder's Beast output, for the Raw screen with a decoder service. The Docker setup has its own and ignores this |

### Add your location

Add a `location` field with decimal degrees. South and west are negative:

```json
{
  "listen": "0.0.0.0:8095",
  "aircraft_json": "/run/adsb-decoder/aircraft.json",
  "data_dir": "/var/lib/adsb-explorer",
  "location": {"lat": 10.5, "lon": 20.5},
  "lookups": true,
  "allowed_origins": []
}
```

Without it, the map fits to the first aircraft that report positions, and there are no range rings, distances or bearings. Git ignores `config.json`; keep your real coordinates out of commits.

## Troubleshooting

```sh
systemctl status adsb-decoder adsb-explorer
journalctl -u adsb-decoder -n 50
journalctl -u adsb-explorer -n 50
cat /run/adsb-decoder/aircraft.json
```

**The decoder does not start or keeps restarting.** It retries every 10 seconds, so plugging the dongle back in is enough.

- No device found: check that `lsusb` lists it (often `0bda:2838` or `0bda:2832`).
- Device busy: another program has it, such as `rtl_test` or another dump1090, or the DVB-T driver is loaded (`lsmod | grep dvb_usb_rtl28xxu`).
- Permission denied: check the udev rules, then replug the dongle.

**Everything runs but there are few or no aircraft.** This is usually the signal:

- Move the antenna first. 1090 MHz is close to line of sight, so a window helps and outdoors or higher up is better. Keep the antenna vertical and the coax short.
- Look at `last1min` in `/run/adsb-decoder/stats.json`. If `messages` stays at 0, suspect the antenna, the cable or the gain.
- The decoder uses maximum gain. If `strong_signals` is a large share of `messages`, or you are near an airport or a transmitter, the receiver may be overloaded. Try a lower gain with `sudo systemctl edit adsb-decoder`:

  ```ini
  [Service]
  ExecStart=
  ExecStart=/usr/bin/dump1090-mutability --quiet --fix --gain 40 --write-json /run/adsb-decoder --write-json-every 1
  ```

  Then run `systemctl restart adsb-decoder` and compare the message counts.
- If samples are being dropped (`samples_dropped`), use a different USB port and avoid hubs.
- To test the dongle on its own, [release it](#release-the-dongle) and run `rtl_test`.

**Aircraft are in the list but not on the map.** Not every aircraft sends a position, and decoding one takes several messages. A weak signal makes this more common.

**The map background is empty or a green grid.** A green grid means the street map is hidden; turn on **Map**. Otherwise, tiles need internet access in the browser. Aircraft still show without it.

## Development

```sh
make build     # web UI, then bin/adsb-explorer
make web-build # only the web UI, into web/dist
make run       # build, then run with ./config.dev.json
make check     # gofmt, vet, golangci-lint, Go and web tests
make test-web  # only the web UI tests
make cross     # linux amd64, arm64 and armv7 binaries in bin/
```

`make lint` needs golangci-lint v2; CI uses v2.15.0. The web UI is Vue 3 and Vite, with sources in `web/src`. The Go code builds and tests without Node, but then the server only reports that the UI was not built.

`make run` uses its own config so that it does not touch the installed service. Copy `config.example.json` to `config.dev.json` first, and change the port in `listen` if the service is running. State goes to `./data`, including `initial-password.txt`.

## Uninstall

```sh
sudo systemctl disable --now adsb-explorer adsb-decoder
```

Then remove the three `adsb-*.service` files from `/etc/systemd/system`, the polkit rule (see [Restart without sudo](#restart-without-sudo)), `/var/lib/adsb-explorer` (this deletes your history) and `/var/lib/adsb-explorer-app`. Older versions also left `/etc/adsb-explorer` and `/usr/local/bin/adsb-explorer`. Finally, delete the user with `sudo userdel adsb-explorer`.
