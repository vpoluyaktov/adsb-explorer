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
| 2 | Rotated icons, trails, range rings, details, sortable table, emergency squawks | current |
| 3 | Aircraft and photo lookups, history | not yet built |
| 4 | Optional Claude API features | not yet built |
| 5 | Raspberry Pi builds, Nginx Proxy Manager guide | not yet built |

CI already cross-compiles for arm64 and armv7, but nothing has been tested on a Pi.

## Using the map

- **Icons** point in the direction of travel. An aircraft that has not reported a track gets a neutral dot.
- **Trails** show where each aircraft has been in the last 10 minutes. They are kept in memory only, so restarting the service clears them.
- **Range rings** at 25, 50, 100 and 150 nautical miles, and a marker for the receiver, appear once you [add your location](#add-your-location). So do distances and bearings.
- **Details:** click an aircraft on the map or in the table. Escape or the close button closes the panel. A dash means the value has not been received.
- **Table:** click a column heading to sort, and again to reverse. It starts sorted by distance, or by callsign if no location is set.
- **Emergency squawks** 7500 (hijack), 7600 (radio failure) and 7700 (general emergency) turn the aircraft red, pin it to the top of the table and show a banner. This is only the code that was received. It can be set by mistake, so it does not confirm an emergency.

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

## Install

Needs Go at the version in `go.mod` or newer.

```sh
make build
sudo ./deploy/install.sh
```

The script creates the `adsb-explorer` system user, installs the binary to `/usr/local/bin`, writes `/etc/adsb-explorer/config.json` if there is none, then enables and starts both services.

To upgrade, update the source and run the same commands again:

```sh
make build && sudo ./deploy/install.sh
```

Your config and password are kept. Both services restart, which logs everyone out and clears the trails. Reload the page in your browser afterwards.

Open `http://<host>:8095` and log in as `admin`. The password is generated on first start:

```sh
sudo cat /var/lib/adsb-explorer/initial-password.txt
```

### Reset the password

```sh
sudo -u adsb-explorer /usr/local/bin/adsb-explorer -config /etc/adsb-explorer/config.json -reset-password
sudo systemctl restart adsb-explorer
sudo cat /var/lib/adsb-explorer/initial-password.txt
```

Run it as the `adsb-explorer` user as shown. Run as root, it would create files that the service cannot read. The restart logs everyone out.

## Security

**The app serves plain HTTP.** Anyone who can watch traffic on your network can read the password when you log in, and the session cookie after that. Use it only on a LAN you trust, don't reuse a password from elsewhere, and don't forward the port to the internet. For access from outside, use a VPN or an HTTPS reverse proxy.

To accept connections only from the same machine, for example behind a local proxy, set `listen` to `127.0.0.1:8095`.

The configured location is sent to every logged-in browser. Map tiles come from OpenStreetMap, so its servers see your IP address and the area you are viewing.

## Configuration

Edit `/etc/adsb-explorer/config.json`, then run `sudo systemctl restart adsb-explorer`. Unknown fields and invalid values stop the app from starting; the reason is in the log.

| Field | Default | Meaning |
|---|---|---|
| `listen` | `0.0.0.0:8095` | Address and port |
| `aircraft_json` | `/run/adsb-decoder/aircraft.json` | Decoder output file |
| `data_dir` | `data` (the installer sets `/var/lib/adsb-explorer`) | Password hash and state |
| `location` | not set | Receiver position: centers the map, and enables range rings, distances and bearings |
| `allowed_origins` | `[]` | Extra origins allowed to open the WebSocket, for unusual proxy setups |

### Add your location

Add a `location` field with decimal degrees. South and west are negative:

```json
{
  "listen": "0.0.0.0:8095",
  "aircraft_json": "/run/adsb-decoder/aircraft.json",
  "data_dir": "/var/lib/adsb-explorer",
  "location": {"lat": 10.5, "lon": 20.5},
  "allowed_origins": []
}
```

Without it, the map fits to the first aircraft that report positions, and there are no range rings, distances or bearings. `config.json` in the repository root is ignored by git; keep your real coordinates out of commits.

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

  Then run `sudo systemctl restart adsb-decoder` and compare the message counts.
- If samples are being dropped (`samples_dropped`), use a different USB port and avoid hubs.
- To test the dongle on its own, run `sudo systemctl stop adsb-decoder`, then `rtl_test`, then start the service again.

**Aircraft are in the list but not on the map.** Not every aircraft sends a position, and decoding one takes several messages. A weak signal makes this more common.

**The map background is empty.** Tiles need internet access in the browser. Aircraft still show without it.

## Development

```sh
make build     # bin/adsb-explorer
make run       # run with ./config.json, or defaults if it is missing
make check     # gofmt, vet, golangci-lint, Go and web tests
make test-web  # only the web UI tests
make cross     # linux amd64, arm64 and armv7 binaries in bin/
```

`make lint` needs golangci-lint v2; CI uses v2.15.0. `make test-web` needs Node 20.19 or newer and no npm packages; Node is not needed to build or run the app. For local settings, copy `config.example.json` to `config.json`. State then goes to `./data`, including `initial-password.txt`.

## Uninstall

```sh
sudo systemctl disable --now adsb-explorer adsb-decoder
```

Then remove the two unit files from `/etc/systemd/system`, `/usr/local/bin/adsb-explorer`, `/etc/adsb-explorer` and `/var/lib/adsb-explorer`, and delete the user with `sudo userdel adsb-explorer`.
