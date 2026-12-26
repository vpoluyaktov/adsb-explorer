# Without Docker: systemd services

The app can also run as two systemd services on Ubuntu or Debian. Docker, described in the [README](../README.md#installation), is the simpler way and the one in daily use. **Run only one of them on a computer:** they would compete for the dongle and the port.

- `adsb-decoder` runs `dump1090-mutability`, owns the dongle and writes `/run/adsb-decoder/aircraft.json` every second.
- `adsb-explorer` is a single Go program that reads that file and serves the web page on port 8095.

Debian 13 no longer has the `dump1090-mutability` package, so this way needs Ubuntu 24.04, Debian 12, or a decoder you install yourself.

## Prepare the computer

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

## Install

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

The same file lets the web app's own `adsb-explorer` user start and stop `adsb-decoder.service`, and nothing else. The web app needs this to [release the dongle](usage.md#release-the-dongle).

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

## Release the dongle on the command line

The web app has a button for this, see [usage.md](usage.md#release-the-dongle). On the command line, no `sudo` is needed:

```sh
systemctl stop adsb-decoder    # release the dongle
systemctl start adsb-decoder   # take it back
```

The decoder stays stopped when you restart or update the app or run the installer again. It starts again when the computer boots.

## Configuration

Edit `config.json` in the repository folder, then run `systemctl restart adsb-explorer`. The installer creates the file readable only by you; each start makes a copy that the service can read. Unknown fields and invalid values stop the app from starting; the reason is in the log.

| Field | Default | Meaning |
|---|---|---|
| `listen` | `0.0.0.0:8095` | Address and port |
| `aircraft_json` | `/run/adsb-decoder/aircraft.json` | Decoder output file |
| `data_dir` | `data` (the installer sets `/var/lib/adsb-explorer`) | Accounts, sign-ins and `history.db`. The service can write only under `/var/lib/adsb-explorer`, and a relative path is taken from there |
| `location` | not set | Receiver position: centers the map, and enables range rings, distances, bearings and the farthest contact in the history |
| `lookups` | `true` | Look up aircraft and routes online with adsbdb. See [Lookups and privacy](privacy.md) |
| `weather_enabled` | `true` | Pressure on the Radar screen. See [Radar screen maps](configuration.md#radar-maps) |
| `history_days` | `30` | Days to keep flights and their tracks; `0` keeps everything. Lowering it deletes older flights |
| `stats_days` | `365` | Days to keep daily statistics; `0` keeps everything. Lowering it deletes older days |
| `allowed_origins` | `[]` | Extra origins allowed to open the WebSocket, for unusual proxy setups |
| `raw_address` | not set | `host:port` of a decoder's Beast output, for the Raw screen with a decoder service. The Docker setup has its own and ignores this |

### Location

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

The settings for online aircraft are in [configuration.md](configuration.md#online-aircraft).

### Radar maps

```sh
sudo -u adsb-explorer env -C /var/lib/adsb-explorer /var/lib/adsb-explorer-app/adsb-explorer \
  -config /var/lib/adsb-explorer-app/config.json -fetch-maps
```

See [Radar maps](configuration.md#radar-maps).

## Back up and restore the history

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

## Troubleshooting

```sh
systemctl status adsb-decoder adsb-explorer
journalctl -u adsb-decoder -n 50
journalctl -u adsb-explorer -n 50
cat /run/adsb-decoder/aircraft.json
```

The general advice is in [usage.md](usage.md#troubleshooting). Differences here:

- The decoder uses maximum gain. If `strong_signals` is a large share of `messages`, or you are near an airport or a transmitter, the receiver may be overloaded. Try a lower gain with `sudo systemctl edit adsb-decoder`:

  ```ini
  [Service]
  ExecStart=
  ExecStart=/usr/bin/dump1090-mutability --quiet --fix --gain 40 --write-json /run/adsb-decoder --write-json-every 1
  ```

  Then run `systemctl restart adsb-decoder` and compare the message counts.

## Switch to Docker

The site is down during the switch. Run this in the repository folder, whose `compose.yaml` builds the image from source; the port stays the same, so a proxy needs no change.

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


## Uninstall

```sh
sudo systemctl disable --now adsb-explorer adsb-decoder
```

Then remove the three `adsb-*.service` files from `/etc/systemd/system`, the polkit rule (see [Restart without sudo](#restart-without-sudo)), `/var/lib/adsb-explorer` (this deletes your history) and `/var/lib/adsb-explorer-app`. Older versions also left `/etc/adsb-explorer` and `/usr/local/bin/adsb-explorer`. Finally, delete the user with `sudo userdel adsb-explorer`.
