# ADS-B Explorer

A live map of the aircraft your own antenna receives, in your browser: 2D, 3D, a radar screen and the raw radio messages. It runs at home on a small computer with a USB radio dongle, and needs no account anywhere.

![3D view on a computer: aircraft at their heights above the map, with trails and curtains](docs/images/desktop-3d.webp)

*All pictures show made-up demo flights around San Francisco.*

**Hobby project. Not for navigation or safety use.**

## Features

- **2D map** with trails, labels, range rings and a sortable list
- **3D view** with aircraft at their heights and see-through curtains under their trails
- **Radar screen** in the style of US approach control, with FAA airspace maps (USA)
- **Raw screen** with the 1090 MHz messages as they arrive, each explained field by field, in hex and bits
- **History:** every received flight with its track, searchable, plus daily statistics and your farthest contact
- **Replay:** play stored flights again on 2D, 3D and Radar, at up to 300 times the speed
- **Details:** registration, type, owner and route, looked up online if you allow it
- **Warnings** for emergency squawks and for aircraft close to each other
- **Online aircraft,** if you want: also show those your antenna does not hear, clearly marked
- **Made for phone and computer,** with light and dark mode, and separate users with their own passwords
- **Private:** the server never sends your exact location to an outside service. See [what other services see](docs/privacy.md)

| 2D | Radar | Raw | Replay |
|---|---|---|---|
| ![2D map with aircraft list](docs/images/desktop-2d.webp) | ![Radar screen with airspace maps](docs/images/desktop-radar.webp) | ![Raw messages with their meaning](docs/images/desktop-raw.webp) | ![Replay of stored flights on the 2D map, with the replay bar](docs/images/desktop-replay.webp) |

On a phone:

| 3D | 2D | Radar |
|---|---|---|
| ![3D view on a phone](docs/images/phone-3d.webp) | ![2D map on a phone](docs/images/phone-2d.webp) | ![Radar screen on a phone](docs/images/phone-radar.webp) |

| Raw | Details | Settings |
|---|---|---|
| ![Raw messages on a phone, the chosen one explained below the list](docs/images/phone-raw.webp) | ![Details of one aircraft](docs/images/phone-details.webp) | ![Settings of the 3D view](docs/images/phone-settings.webp) |

| Past flight | Replay | 3D, dark |
|---|---|---|
| ![A past flight from the history with its track](docs/images/phone-history.webp) | ![Replay of stored flights in the 3D view](docs/images/phone-replay.webp) | ![3D view on a phone in dark mode](docs/images/phone-3d-dark.webp) |

## Installation

### What you need

- **A computer that stays on,** near the antenna, with **64-bit Linux** on an Intel/AMD or ARM processor. Debian, Ubuntu and Raspberry Pi OS fit these steps.
- **An RTL-SDR dongle** with an RTL2832U chip and an R820T or R820T2 tuner, such as the FlightAware Pro Stick Plus or the RTL-SDR Blog V3.
- **A 1090 MHz antenna,** best near a window, outdoors or high up.
- **Docker** with the Compose plugin. Step 3 installs it.

> **The RTL-SDR Blog V4 does not work.** It needs a newer driver than the one in Debian 12, which the image uses because later Debian versions no longer have the decoder.

### Choose your way

| You have | Do this |
|---|---|
| A PC or server with Linux | The steps below. The app is in daily use this way |
| A Raspberry Pi 4 or newer | The [Raspberry Pi guide](docs/raspberry-pi.md): the same steps, starting with an empty memory card. **Not tested on a real Pi yet** |
| The source code, to change it | [Build the image from source](docs/development.md#docker-from-source) |
| Ubuntu or Debian 12, without Docker | [systemd services](docs/systemd.md) |

### Step by step

Type the commands in a terminal on the computer with the dongle. `sudo` asks for your password; only the commands that start with it change the system.

**1. Check the dongle.** Plug it in, then:

```sh
lsusb | grep -i 0bda
```

You should see one line with `0bda:2832` or `0bda:2838`. If `lsusb` is missing, install it with `sudo apt install usbutils`.

**2. Free the dongle for the app.** Linux would use it as a TV receiver, and only root may open it. This writes two small files that change both:

```sh
echo 'blacklist dvb_usb_rtl28xxu' | sudo tee /etc/modprobe.d/blacklist-rtlsdr.conf
sudo tee /etc/udev/rules.d/60-rtlsdr.rules <<'RULES'
SUBSYSTEM=="usb", ATTRS{idVendor}=="0bda", ATTRS{idProduct}=="2832", MODE="0660", GROUP="plugdev"
SUBSYSTEM=="usb", ATTRS{idVendor}=="0bda", ATTRS{idProduct}=="2838", MODE="0660", GROUP="plugdev"
RULES
sudo reboot
```

After the restart, check:

```sh
lsmod | grep dvb_usb_rtl28xxu
getent group plugdev
```

The first command should show nothing. The second should show the number `46`, which the app relies on.

**3. Install Docker,** unless `docker compose version` already shows a version:

```sh
curl -fsSL https://get.docker.com -o get-docker.sh
sudo sh get-docker.sh
sudo usermod -aG docker "$USER"
```

This is Docker's quick installer, which Docker recommends for tests and development; the other ways are in [its documentation](https://docs.docker.com/engine/install/). The last command lets you use Docker without `sudo`, which also gives your user full control of the computer. Log out and in again, then check:

```sh
docker compose version
```

You should see a version number.

**4. Get the app's two files** into a new folder. Run all later commands in this folder.

```sh
mkdir ~/adsb-explorer && cd ~/adsb-explorer
curl -fsSL -o compose.yaml https://raw.githubusercontent.com/vpoluyaktov/adsb-explorer/main/deploy/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/vpoluyaktov/adsb-explorer/main/.env.example
chmod 600 .env
mkdir data
sudo chown 10001:10001 data
```

`ls -A` should now show `.env`, `compose.yaml` and `data`. The last command gives `data` to the user that the app runs as.

**5. Set location and time zone.** Open the settings:

```sh
nano .env
```

Fill in these three lines with your own values, here with an example. South and west are negative. Save with Ctrl+O and Enter, leave with Ctrl+X.

```ini
LOCATION_LAT=40.64
LOCATION_LON=-73.78
TZ=America/New_York
```

Without a location the app runs too, but has no distances, range rings, Radar maps or online aircraft. Everyone who signs in can see it.

**6. Start the app:**

```sh
docker compose up -d
docker compose ps
```

The first start downloads the image. After about half a minute, `docker compose ps` should say `healthy`. From now on, the app also starts with the computer.

**7. Find the first password:**

```sh
sudo cat data/initial-password.txt
```

You should see one line with the password.

**8. Open the page:** `http://<computer>:8095`, with the name or IP address of the computer; on the computer itself, `http://localhost:8095`. Log in as `admin`. The top of the page should say **Live**, and aircraft should appear within a minute or two if any are near.

Then choose your own password: account button at the top right, **Change password**. There you can also add [users](docs/usage.md#users) who can watch but not change anything.

**9. Optional: maps for the Radar screen** (USA only):

```sh
docker compose run --rm adsb-explorer -fetch-maps
```

It should end with `maps saved`. This downloads about 2 MB from the FAA. Repeat it about every 56 days, when new maps come out.

> The app speaks plain HTTP. Use it in your home network, and don't forward its port to the internet. From outside, use a VPN or an HTTPS proxy. More in [Security](docs/privacy.md#security).

### What this changes on your computer

| Change | Step | Needs `sudo` |
|---|---|---|
| `/etc/modprobe.d/blacklist-rtlsdr.conf`: the dongle no longer works as a TV receiver | 2 | yes |
| `/etc/udev/rules.d/60-rtlsdr.rules`: the group `plugdev` may use the dongle | 2 | yes |
| Docker, and your user in the group `docker` | 3 | yes |
| The folder `~/adsb-explorer` with settings, history and accounts | 4 | only for the owner of `data` |
| A container, its network and the image; port 8095 is open to your network, past firewalls such as `ufw` | 6 | no |

Nothing else is installed: the decoder is inside the image.

### Update, stop, back up, uninstall

Run these in `~/adsb-explorer`.

**Stop and start again.** Stopping can take up to 90 seconds, because the app saves the history first.

```sh
docker compose stop
docker compose start
```

**Back up** history, accounts and settings:

```sh
docker compose stop
sudo cp -a data "data-backup-$(date +%F)"
cp -p .env "env-backup-$(date +%F)"
docker compose start
```

**Update.** Back up first: older versions may not be able to open the history afterwards.

```sh
docker compose pull
docker compose up -d
```

Reload the page in your browser afterwards. To go back, see [Going back a version](docs/raspberry-pi.md#going-back-a-version).

**Uninstall.** The third command **deletes your history and accounts**; leave it out to keep them.

```sh
docker compose down --rmi all
cd ~
sudo rm -r ~/adsb-explorer
sudo rm /etc/modprobe.d/blacklist-rtlsdr.conf /etc/udev/rules.d/60-rtlsdr.rules
```

Docker itself stays.

### If something goes wrong

Look at the log first: `docker compose logs --tail 50`.

| What you see | What to do |
|---|---|
| Log: `No supported RTLSDR devices found` | Repeat step 1. Use another USB port, without a hub |
| Log: `usb_open error -3`, or another permission error | Check the rules from step 2, then unplug the dongle and plug it back in. `getent group plugdev` must show `46` |
| Log: `usb_claim_interface error` or `Device or resource busy` | Another program has the dongle, or the TV driver is loaded: `lsmod \| grep dvb_usb_rtl28xxu` must show nothing |
| Log: `data folder /data is not writable` | `sudo chown -R 10001:10001 data`, then `docker compose up -d` |
| `port is already allocated` or `address already in use` | Set another port in `.env`, such as `PORT=8096`, run `docker compose up -d`, and open that port |
| `healthy`, but no aircraft | "Healthy" only means that the web page answers. Look for errors in the log, then move the antenna: near a window or outdoors, upright, with a short cable. Near an airport, try a [lower gain](docs/configuration.md#gain) |
| Aircraft, but no distances or range rings | Set `LOCATION_LAT` and `LOCATION_LON` in `.env`, then `docker compose up -d` |

More in [Troubleshooting](docs/usage.md#troubleshooting).

## Settings

All settings are in `.env`. After a change, run `docker compose up -d`. The most useful ones:

| Setting | Meaning |
|---|---|
| `LOCATION_LAT`, `LOCATION_LON` | Where the antenna is, in decimal degrees |
| `TZ` | Time zone for the history, for example `Europe/Berlin` |
| `PORT` | Port of the web page, `8095` if not set |
| `SDR_GAIN` | Gain of the dongle in dB. Lower it if an airport is near |
| `HISTORY_DAYS` | How long flights are kept, 30 days if not set |
| `ONLINE`, `LOOKUPS`, `WEATHER_ENABLED` | `false` turns off one of the online services |

The full list is in [configuration.md](docs/configuration.md).

## More

- [Using the app](docs/usage.md): the four views, history, users, troubleshooting
- [Configuration and upkeep](docs/configuration.md): all settings, updates, backups, password reset
- [Raspberry Pi](docs/raspberry-pi.md): from an empty card to a running app, and moving from another computer
- [Privacy, security and data sources](docs/privacy.md)
- [Without Docker](docs/systemd.md): systemd services
- [Development](docs/development.md) and [architecture](ARCHITECTURE.md)

## Credits

- Decoder: [dump1090-mutability](https://github.com/mutability/dump1090), from Debian
- Street map: © [OpenStreetMap](https://www.openstreetmap.org/copyright) contributors
- Aircraft and routes: [adsbdb](https://www.adsbdb.com), with aircraft data from PlaneBase and routes by David Taylor and Jim Mason
- Radar maps: Federal Aviation Administration, Aeronautical Information Services
- Air pressure: [Aviation Weather Center](https://aviationweather.gov)
- Online aircraft: [adsb.lol](https://www.adsb.lol) ([ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/)) or, only with their permission, the [OpenSky Network](https://opensky-network.org)

The terms for each source, OpenSky's restrictions and the paper to cite for it are in [Data sources and terms](docs/privacy.md#data-sources-and-terms).

## License

ADS-B Explorer is under the [MIT license](LICENSE). It contains other open source software, listed with its licenses in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md). The Docker image also contains Debian packages under their own licenses; the decoder is under the GPL.

The MIT license does not cover the data. Maps, aircraft data and routes belong to the sources above and have their own terms.
