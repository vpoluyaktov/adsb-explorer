# Privacy, security and data sources

## Security

**The app serves plain HTTP.** Anyone who can watch traffic on your network can read passwords at sign-in, and the session cookie after that. Use it only on a LAN you trust, don't reuse a password from elsewhere, and don't forward the port to the internet. For access from outside, use a VPN or an HTTPS reverse proxy.

To accept connections only from the same machine, for example behind a local proxy, set `PORT=127.0.0.1:8095` in `.env`. Without this, Docker opens the port past host firewalls such as `ufw`.

The configured location is sent to every signed-in browser, also to [viewers](usage.md#users).

## What other services see

The app uses a few outside services. There is no telemetry, and the app does not feed what you receive to tracking sites.

| Service | Contacted by | When | What it receives |
|---|---|---|---|
| [adsbdb](https://www.adsbdb.com) | the server | someone opens the details of an aircraft and the answer is not cached; never in the background | the aircraft's hex address and callsign, and the server's public IP address |
| [OpenStreetMap](https://www.openstreetmap.org) | the viewer's browser | street map shown, in 2D or 3D | the map area being viewed, the viewer's IP address, and what browsers normally send, including the address you open the app at (such as `http://<host>:8095`) |
| [Aviation Weather Center](https://aviationweather.gov) | the server | Radar open, at most every 10 minutes | a request for the whole file of current reports, and the server's public IP address |
| [FAA](https://www.faa.gov) map service | the server | only when an admin runs `-fetch-maps` | requests for the maps of the whole country, and the server's public IP address |
| [adsb.lol](https://www.adsb.lol) or [OpenSky](https://opensky-network.org) | the server | the **Online aircraft** switch is on and the page visible | a rounded area, see [Online aircraft](#online-aircraft) |

None of them is sent your exact location, username or password. adsb.lol and OpenSky get a rounded area, see below. The aircraft you look up and the map area you view can still hint at roughly where you are.

To turn off adsbdb lookups, set `LOOKUPS=false`; for the pressure, `WEATHER_ENABLED=false`; for online aircraft, `ONLINE=false`. See [configuration.md](configuration.md). To stop requests to OpenStreetMap, turn off **Map** on each device you use.

## Data sources and terms

- **Aircraft data** (registration, type, owner) comes from adsbdb, which credits PlaneBase. It is cached in `history.db` for 30 days, or 24 hours if the aircraft is unknown.
- **Route data** in adsbdb is the work of David Taylor and Jim Mason. It may not be copied, published or put into other databases without permission, so the app keeps routes in memory only, for up to an hour.
- **Street map:** © [OpenStreetMap](https://www.openstreetmap.org/copyright) contributors.
- **Radar maps:** Federal Aviation Administration, Aeronautical Information Services. Not for navigation.
- **Air pressure:** [Aviation Weather Center](https://aviationweather.gov).
- **Online aircraft:** [adsb.lol](https://www.adsb.lol), under the [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/), or the [OpenSky Network](https://opensky-network.org), only with their permission, see [below](#opensky-instead-of-adsblol).
- **Decoder:** the Docker image contains Debian's `dump1090-mutability` package.

## Without internet

Live aircraft, trails, range rings, the list and history keep working. The map background is missing. Aircraft details that are already cached still appear; other lookups show as unavailable.

## Online aircraft

The **Online aircraft** switch adds aircraft that your antenna does not hear, from [adsb.lol](https://www.adsb.lol) (data under [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/)), or from the [OpenSky Network](#opensky-instead-of-adsblol) if you set it up (read its [terms](#opensky-terms) first). It is off until a viewer turns it on, and needs your [location](configuration.md#receiver-location). Online aircraft are never stored, and never count in your statistics, history or warnings.

**What adsb.lol sees:** the request comes from your server, so it sees your public IP address. It gets a point rounded to half a degree, a radius large enough to cover your circle, a generic User-Agent (`flight-map/1.0`) and your key if you set one. Your exact location is never sent; the server itself drops the aircraft outside your radius.

**Limits:** all viewers share one list, and the service is asked only while somebody has the switch on and the page visible: at most every 10 seconds, every 20 once half of the day's requests are used, every 60 from 80 %. When the day's requests are used up, the layer pauses until the next 24-hour period starts (00:00 UTC). The count is kept in `online.json` in the data folder.

**A key** raises your allowance at adsb.lol. Get one at <https://www.adsb.lol/mmb> and set `ONLINE_API_KEY`. Keep it secret.

### OpenSky instead of adsb.lol

adsb.lol is the default. **Read [OpenSky's terms](#opensky-terms) and get permission before you set OpenSky up.**

With OpenSky credentials the aircraft come from the [OpenSky Network](https://opensky-network.org) instead; without them nothing changes. To get them, sign in at opensky-network.org, open your account page and create an API client. Set its id and secret as `OPENSKY_CLIENT_ID` and `OPENSKY_CLIENT_SECRET` (in `config.json`: `opensky_client_id`, `opensky_client_secret`) and restart. Both or neither: with only one the app does not start. Keep the secret private. There is no switching back by itself when OpenSky fails.

- **What OpenSky sees:** your server's public IP address, your client credentials (so it knows the account), a generic User-Agent and a box in degrees that covers your circle. The box depends only on the half-degree square you are in, never on your exact location.
- **Quota:** 4000 credits a day. A request costs 1 to 4 credits depending on the size of the box; 100 nm at mid latitudes costs 1. OpenSky does not say when its day starts, so the page shows what is left as requests without a reset time; if the app counts the credits as used up, it asks again after 00:00 UTC, or when OpenSky says. The count is kept in `online-opensky.json`.
- **Limits of the data:** no registration or aircraft type. Near the poles or the 180 degree meridian the layer is off.

#### OpenSky terms

OpenSky's [General Terms of Use](https://opensky-network.org/about/terms-of-use) are strict:

- The service is meant for research and education.
- Using it in a live product, service or automated system needs a written license from OpenSky. This app with OpenSky turned on is an automated system that shows live data.
- Passing the data on is not allowed.

Read the current terms yourself and get OpenSky's permission first. This is a summary, not legal advice. A publication that uses the data, web pages included, should cite: Matthias Schäfer, Martin Strohmeier, Vincent Lenders, Ivan Martinovic and Matthias Wilhelm, "Bringing Up OpenSky: A Large-scale ADS-B Sensor Network for Research", IPSN 2014, pp. 83-94.
