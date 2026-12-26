# Raspberry Pi: from an empty card to a running app

> **Not tested on a real Raspberry Pi yet.** The app runs with Docker on a PC, and the image is built for the Pi's processor, but nobody has followed these steps on a Pi. If one of them is wrong, please open an issue.

Written for a Raspberry Pi 4 with **Raspberry Pi OS Lite (64-bit)**. You type every command below on the Pi, over SSH, unless a step says otherwise.

## What you need

- Raspberry Pi 4 with its power supply, and a memory card of 16 GB or more
- An RTL-SDR dongle. The FlightAware Pro Stick Plus is a good choice: it is made for 1090 MHz. The **RTL-SDR Blog V4 does not**, see [Hardware](../README.md#what-you-need)
- A 1090 MHz antenna, best near a window, outdoors or high up
- Another computer with a card reader, on the same network

## 1. Write the memory card

On the other computer:

1. Install [Raspberry Pi Imager](https://www.raspberrypi.com/software/) and start it.
2. Choose your device, **Raspberry Pi 4**.
3. Choose the operating system **Raspberry Pi OS Lite (64-bit)**. It is in the group with the other Raspberry Pi OS versions, not the first entry. Don't take a 32-bit version.
4. Choose the memory card. Everything on it will be erased.
5. In the customisation, set:
   - a hostname, for example `flights`
   - a username and a password
   - your Wi-Fi, unless you use a network cable
   - your time zone
   - **SSH: enabled**
6. Write the card, put it into the Pi, connect the network cable if you use one, and switch the Pi on. The first start takes a few minutes.

Then open a terminal on the other computer and connect, with your username and hostname:

```sh
ssh <username>@flights.local
```

If the name is not found, use the Pi's IP address, which your router shows.

## 2. Update the system

```sh
sudo apt update
sudo apt full-upgrade -y
uname -m
```

The last command must print `aarch64`. If it prints something else, the system is not 64-bit: go back to step 1.

## 3. Prepare the dongle

Leave the dongle unplugged for now. Linux would use it as a TV receiver, and only its administrator may open it. These two files change both:

```sh
echo 'blacklist dvb_usb_rtl28xxu' | sudo tee /etc/modprobe.d/blacklist-rtlsdr.conf

sudo tee /etc/udev/rules.d/60-rtlsdr.rules <<'RULES'
SUBSYSTEM=="usb", ATTRS{idVendor}=="0bda", ATTRS{idProduct}=="2832", MODE="0660", GROUP="plugdev"
SUBSYSTEM=="usb", ATTRS{idVendor}=="0bda", ATTRS{idProduct}=="2838", MODE="0660", GROUP="plugdev"
RULES

sudo reboot
```

Plug in the dongle with its antenna, wait a minute, and connect again with `ssh`. Check three things:

```sh
lsusb | grep -i 0bda
lsmod | grep dvb_usb_rtl28xxu
getent group plugdev
```

- The first must show one line with `0bda:2832` or `0bda:2838`.
- The second must show nothing.
- The third must show the number `46`. The app relies on it.

## 4. Install Docker

```sh
curl -fsSL https://get.docker.com -o get-docker.sh
sudo sh get-docker.sh
sudo usermod -aG docker "$USER"
exit
```

This is Docker's own quick installer. Docker recommends it for tests and development; the longer way with `apt` is in [Docker's instructions for Debian](https://docs.docker.com/engine/install/debian/), which also apply to the 64-bit Raspberry Pi OS. The third command lets you use Docker without `sudo`. It also gives your user full control of the Pi.

Connect again with `ssh`, then check:

```sh
docker compose version
docker run --rm hello-world
```

## 5. Get the app

```sh
mkdir ~/adsb-explorer
cd ~/adsb-explorer
curl -fsSL -o compose.yaml https://raw.githubusercontent.com/vpoluyaktov/adsb-explorer/main/deploy/compose.yaml
curl -fsSL -o .env https://raw.githubusercontent.com/vpoluyaktov/adsb-explorer/main/.env.example
chmod 600 .env
mkdir data
sudo chown 10001:10001 data
```

Run all later `docker compose` commands in this folder too: `cd ~/adsb-explorer`.

## 6. Settings

```sh
nano .env
```

Fill in at least these. Save with Ctrl+O and Enter, leave with Ctrl+X.

| Setting | What to enter |
|---|---|
| `LOCATION_LAT`, `LOCATION_LON` | Where the antenna is, in decimal degrees; south and west are negative. Most map websites show both when you right-click a place. Needed for distances, range rings, the Radar maps and online aircraft |
| `TZ` | Your time zone, for example `Europe/Berlin`. `timedatectl` shows the one you set in step 1 |

All settings are explained in [configuration.md](configuration.md). Everyone who signs in can see the exact location.

## 7. Start

```sh
docker compose up -d
docker compose ps
```

The first start downloads the image. After about half a minute, `docker compose ps` should say `healthy`. Show the first password:

```sh
sudo cat data/initial-password.txt
```

In a browser on your network, open `http://flights.local:8095` (your hostname, or the Pi's IP address) and log in as `admin` with that password. Then change it: account button at the top, **Change password**.

## 8. Maps for the Radar screen (USA only)

```sh
docker compose run --rm adsb-explorer -fetch-maps
```

This downloads the FAA's airspace maps, about 2 MB, once. Repeat it about every 56 days, when the FAA publishes new ones. The other screens don't need it.

## 9. Check that it works

- The top of the page says that it is live, and counts aircraft.
- The **Raw** view shows messages arriving.
- The log names the tuner and has no error:

  ```sh
  docker compose logs --tail 50
  ```

- The decoder's own figures show messages and no lost samples:

  ```sh
  docker compose exec -T adsb-explorer cat /run/adsb-decoder/stats.json | python3 -m json.tool
  ```

  Scroll up to the part `last1min`: `messages` should be above 0 and `samples_dropped` should be 0.

- Restart the Pi with `sudo reboot`. The app must come back by itself.

| What you see | What to do |
|---|---|
| Log: `No supported RTLSDR devices found` or permission errors | Repeat the checks in step 3, unplug the dongle and plug it back in |
| Log: `usb_claim_interface error` or `Device or resource busy` | Something else uses the dongle, or the TV driver is still loaded: see step 3 |
| Log: `data folder /data is not writable` | `sudo chown -R 10001:10001 data`, then `docker compose up -d` |
| Healthy, but no aircraft | "Healthy" only means that the web page answers. Move the antenna first, then try the gain below |
| `samples_dropped` keeps growing | Use another USB port and no hub, and check the power supply |

## Gain near an airport

Without a setting, the dongle uses its maximum gain. The Pro Stick Plus also has an amplifier built in. Close to an airport or a transmitter that can be too much, and strong signals drown the others.

Start with `SDR_GAIN` empty. Signs of too much gain:

- Aircraft that are very near are missing or drop out, while distant ones show.
- In `stats.json` (step 9), `strong_signals` is a large share of `messages`. Look at both under `last15min`, after the app has run for at least 15 minutes. As a rule of thumb, more than about 5 to 10 percent is too much.

Then:

1. Write down `messages` from `last15min`.
2. Set `SDR_GAIN=40` in `.env`, run `docker compose up -d`, and wait another 15 minutes.
3. Compare. Try 36 or 30 next, and keep the value with the most messages. Compare at similar times of day, because traffic changes.

The value is a plain number from 0 to 50, such as `40.2`. The tuner uses the nearest step it has, and the log shows it: `Gain reported by device`. `0` is the lowest gain, not an automatic one. Empty means maximum again.

A lower gain does not help if the built-in amplifier itself is overloaded. A 1090 MHz filter between antenna and dongle can help then.

## Updating

Copy the data first. An update can change the database so that older versions can no longer open it.

```sh
cd ~/adsb-explorer
docker compose stop
sudo cp -a data "data-backup-$(date +%F)"
docker compose pull
docker compose up -d
```

New settings appear in `.env.example`, and now and then `compose.yaml` changes; the release notes say so. Then download `compose.yaml` again as in step 5. Don't download `.env` again: it would replace your settings.

To free the space of old images, run `docker image prune`. It removes unused images without a name, also those of other apps.

## Going back a version

1. In `.env`, set the version you had, for example `ADSB_EXPLORER_VERSION=1.0.0`. The versions are listed under Packages on the project's GitHub page.
2. Run `docker compose up -d`.
3. If the log then says `history disabled`, the database is too new for that version. Go back to the copy you made before the update; what was recorded since then stays in `data-newer`:

   ```sh
   docker compose stop
   sudo mv data data-newer
   sudo cp -a data-backup-<date> data
   docker compose up -d
   ```

To follow new versions again, empty `ADSB_EXPLORER_VERSION`.

## Fewer writes to the memory card

The app already spares the card: the decoder writes its file every second to memory, not to the card; the history is saved once a minute; and Docker's logs for the app are limited to 30 MB.

You can go further:

- **Put the data on a USB drive or SSD.** This helps most. Mount the drive permanently, create a folder on it, run `sudo chown 10001:10001` on that folder, and set `DATA_DIR` in `.env` to its full path. The drive needs a Linux file system such as ext4: on FAT or exFAT the ownership cannot be set. If the drive is missing at boot, Docker may start with an empty folder instead.
- **Run the whole Pi from an SSD.** The Raspberry Pi 4 can start from USB. Write the system to the SSD in step 1 instead of the card.
- **Keep the system log in memory.** It is then gone after every restart:

  ```sh
  sudo mkdir -p /etc/systemd/journald.conf.d
  printf '[Journal]\nStorage=volatile\n' | sudo tee /etc/systemd/journald.conf.d/volatile.conf
  sudo systemctl restart systemd-journald
  ```

Before you unplug the Pi, run `sudo shutdown -h now`. A power cut loses about the last minute of history and can damage the card.

## Moving from another computer

This takes history, accounts and settings to the Pi. The old computer must be stopped first: only then is the copy complete, and nothing is recorded in two places.

First do steps 1 to 6 on the Pi, **but don't start the app yet**. `data` on the Pi must still be empty. The Pi's version must be the same as the old one or newer.

**On the old computer**

1. Stop the app.

   With Docker, in its folder:

   ```sh
   docker compose down
   ```

   With systemd:

   ```sh
   sudo systemctl disable --now adsb-explorer adsb-decoder
   ```

2. Pack the data folder. With Docker it is `DATA_DIR` from `.env`, or `data` if that is not set. With systemd it is `/var/lib/adsb-explorer`:

   ```sh
   sudo tar -C <data folder> -czf adsb-move.tgz .
   sudo chown "$USER" adsb-move.tgz
   chmod 600 adsb-move.tgz
   scp adsb-move.tgz <username>@flights.local:
   ```

   The file contains accounts and your reception history. Don't leave it on shared drives.

**On the Pi**

3. Unpack it with the right owner:

   ```sh
   cd ~/adsb-explorer
   sudo tar -C data -xzf ~/adsb-move.tgz
   sudo chown -R 10001:10001 data
   ```

4. Copy the settings by hand into the Pi's `.env`. From an old `.env`, take all but these:
   - `DATA_DIR`: leave it as it is on the Pi.
   - `SDR_DEVICE`: only if the same dongle moves with you. Otherwise leave it empty.
   - `SDR_GAIN`: find it again, because it depends on antenna and place.
   - `LOCATION_LAT`, `LOCATION_LON`: change them if the antenna moves. Distances already recorded don't change.

   From a `config.json`, the names differ; both are in [configuration.md](configuration.md).

5. Plug the dongle into the Pi and start:

   ```sh
   docker compose up -d
   ```

6. Sign in with your old name and password. Check that aircraft appear and that **History** shows the old flights. If the page says that the decoder is stopped, the dongle was released on the old computer, and that moved along: choose **Start decoder**.

7. When everything works, delete the packed file on both computers:

   ```sh
   rm ~/adsb-move.tgz
   ```

**To go back,** stop the Pi with `docker compose down`, plug the dongle back in, and start the old app: `docker compose up -d`, or `sudo systemctl enable --now adsb-decoder adsb-explorer`. It continues with the data from before the move.
