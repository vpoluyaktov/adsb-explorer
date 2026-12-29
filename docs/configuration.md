# Configuration and upkeep

This page is about the Docker installation. For the systemd services see [systemd.md](systemd.md).

Edit `.env` in the folder of `compose.yaml`, then apply the change with:

```sh
docker compose up -d
```

An empty value means the default. An invalid value stops the app; the log names the setting. Never publish your `.env`: it can contain your location and keys.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `ADSB_EXPLORER_VERSION` | `latest` | Version of the published image, such as `1.0.0`; `edge` is the newest development build. Not used when you build from source |
| `SDR_DEVICE` | empty | Serial number of the dongle, as shown by `rtl_test`. Empty uses the first one found. If the dongle with this number is missing, no other one is used |
| `SDR_GAIN` | empty | Gain of the dongle in dB, from 0 to 50. Empty is the maximum. See [Gain](#gain) |
| `LOCATION_LAT`, `LOCATION_LON` | empty | [Receiver location](#receiver-location). Set both or neither |
| `PORT` | `8095` | Port on the computer. `127.0.0.1:8095` accepts connections only from the same computer, for example behind a local proxy |
| `TZ` | `UTC` | Time zone for the history, for example `Europe/Berlin` |
| `HISTORY_DAYS` | `30` | Days to keep flights and their tracks; `0` keeps them all. Lowering it deletes older flights |
| `STATS_DAYS` | `365` | Days to keep daily statistics; `0` keeps them all. Lowering it deletes older days |
| `LOOKUPS` | `true` | Look up aircraft and routes online. See [privacy.md](privacy.md) |
| `WEATHER_ENABLED` | `true` | Air pressure on the Radar screen |
| `ALLOWED_ORIGINS` | empty | Extra origins allowed to open the WebSocket, comma-separated, for unusual proxy setups |
| `DATA_DIR` | `./data` | Folder for history and accounts. It must belong to user id 10001 |

Docker opens published ports past host firewalls such as `ufw`. Use `127.0.0.1:` in `PORT` if other computers must not reach the app directly.

### Online aircraft

What these services see is in [privacy.md](privacy.md#online-aircraft).

| `.env` / `config.json` | Default | Meaning |
|---|---|---|
| `ONLINE` / `online` | `true` | `false` removes the switch, and nothing is sent to adsb.lol or OpenSky |
| `ONLINE_API_KEY` / `online_api_key` | empty | Your adsb.lol key |
| `OPENSKY_CLIENT_ID`, `OPENSKY_CLIENT_SECRET` / `opensky_client_id`, `opensky_client_secret` | empty | Both set: OpenSky instead of adsb.lol. [Needs OpenSky's permission](privacy.md#opensky-terms) |
| `ONLINE_DAILY_LIMIT` / `online_daily_limit` | 500, with a key 1000, with OpenSky 4000 | Requests a day (OpenSky: credits) |
| `ONLINE_RADIUS_NM` / `online_radius_nm` | 100 | 10 to 200 nautical miles |

## Receiver location

Set `LOCATION_LAT` and `LOCATION_LON` in decimal degrees. South and west are negative.

Without a location, the map fits to the first aircraft that report positions, and there are no range rings, distances, bearings, Radar maps or online aircraft. Everyone who signs in can see the exact location.

## Radar maps

The maps on the **Radar** screen show airspace classes, special use areas, center boundaries, airports and runways, fixes, navaids and airways of the USA, from the Federal Aviation Administration, Aeronautical Information Services. **Not for navigation.** They are not included and are never downloaded automatically. Set your location, then:

```sh
docker compose run --rm adsb-explorer -fetch-maps
```

The download takes a minute or a few and saves about 2 MB in `airspace/faa.json.gz` in the data folder. A running app uses the new file without a restart, and then works offline. If a download fails, the earlier file stays.

The FAA publishes new data every 56 days, so run the command again about that often. The screen shows the age of the maps and marks it amber when they are older.

The download is always of the whole country, so your position is not sent to the FAA. The app cuts out the area within 150 nm of the receiver itself.

## Gain

The dongle uses its maximum gain by default. Near an airport or a transmitter that can be too much: strong signals then drown the others. Compare `strong_signals` and `messages` under `last15min` before and after a change:

```sh
docker compose exec -T adsb-explorer cat /run/adsb-decoder/stats.json | python3 -m json.tool
```

Start with `SDR_GAIN=40` and keep the value that gives the most messages at similar times of day. `0` is the lowest gain, not an automatic one; there is no automatic gain. The dongle uses the nearest step its tuner has; the log shows it as `Gain reported by device`.

## Everyday commands

If you changed `DATA_DIR`, use that folder instead of `data`.

```sh
docker compose logs -f           # app and decoder messages
docker compose ps                # running and healthy?
docker compose restart           # restart; sign-ins are kept
docker compose down              # stop and remove the container; data stays
```

Stopping or restarting can take up to 90 seconds on a slow disk, because the app saves the history first. Let it finish.

"Healthy" only means that the web page answers. It stays healthy when the dongle is missing or released.

### Update

Back up first, then:

```sh
docker compose pull && docker compose up -d
```

If you build from source: `git pull && docker compose up -d --build`. Going back a version is described in the [Raspberry Pi guide](raspberry-pi.md#going-back-a-version).

### Back up

Stop the app so that the copy is complete:

```sh
docker compose stop
sudo cp -a data "data-backup-$(date +%F)"
docker compose start
```

The copy contains accounts and your reception history. Keep it out of any public folder. To restore, stop the app, put the copy in the place of `data`, and start again. To move to another computer, see [Moving from another computer](raspberry-pi.md#moving-from-another-computer).

### Reset the admin password

```sh
docker compose run --rm adsb-explorer -reset-password
docker compose restart
sudo cat data/initial-password.txt
```

## History data

History is in `history.db`, an SQLite file in the data folder. It holds:

- **Flights,** kept for 30 days (`HISTORY_DAYS`): each aircraft received, with times, callsign, altitudes, distances, any emergency squawk, and its track. After more than 30 minutes of silence, a new flight starts. An aircraft with fewer than 3 messages is not recorded.
- **Daily statistics,** kept for 365 days (`STATS_DAYS`): the number of different aircraft and the farthest contact of each day, in the time zone `TZ`.
- **The all-time farthest contact,** kept for good.

A contact counts as farthest only if its position is recent and within 300 nautical miles, because larger distances are almost always decoding errors.

The app writes once a minute and when it stops, so a crash or power cut loses about the last minute. Expect the file to grow by roughly 1 to 2 MB per day until old flights start to be deleted. Below 200 MB of free disk space, recording pauses, and it resumes by itself when there is space again. If the file cannot be opened or written, the reason is in the log and the live map keeps working. Aircraft received while the app is stopped are not counted.

A garbled reading does not count towards a flight's lowest or highest altitude. To correct flights recorded by versions from before this rule, pass their ids (the `id` in `/api/flights`) to `-repair-altitudes`; it copies the database first:

```sh
docker compose stop
docker compose run --rm adsb-explorer -repair-altitudes 12,34
docker compose start
```
