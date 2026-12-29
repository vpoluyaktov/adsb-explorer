# Using ADS-B Explorer

Hobby project. **Not for navigation or safety use.** Everything shown can be late, incomplete or wrong.

There are four views: **2D**, **3D**, **Radar** and **Raw**. Switch with the **View** button at the bottom right of the map; the button next to it opens **Settings** for the current view. The page remembers your choices and where you left each map, on that device.

## Map and list

- **Icons** point in the direction of travel. An aircraft that has not reported a track gets a neutral dot.
- **Colors** tell aircraft apart and mean nothing else. An aircraft's icon, trail, list entry and details share one color. Red is only for emergencies. With many aircraft, colors can repeat, and a color may change when you reload the page.
- **Names:** an aircraft is named by its callsign, else by its registration if that is known, else by its hex address.
- **Trails** show where each aircraft has been in the last 10 minutes. A trail disappears when its aircraft is lost. If the aircraft comes back within 10 minutes, the old trail returns and is joined to the new part. Trails also come back after a restart of the app.
- **Signal gaps:** where no positions were received for more than about 5 seconds, the trail is drawn as a smooth curve, or as a straight line if no curve fits. That part is an estimate, not a received path.
- **Direction:** at the edge of reception it is often not received. The aircraft then points the way its trail moves (the details say "calculated"), and where there is no telling, it shows as a dot.
- **Labels** show name and altitude. Click or tap one to select the aircraft. Where labels would overlap, some are hidden; the selected aircraft and emergencies always keep theirs. With a mouse in 2D, point at an aircraft to see a hidden label.
- **Received or online:** the label of an aircraft that your antenna receives starts with a dot. [Online aircraft](#online-aircraft) have none.
- **Range rings** at 5, 10, 25, 50, 100 and 150 nautical miles, a marker for the receiver, distances and bearings appear once the [receiver location](configuration.md#receiver-location) is set.
- **Zoom:** with a location, the map zooms to fit the farthest aircraft ever received, until you move it. The round button above **View**, which shows once you have moved the map, turns that back on. Zoom with the wheel, a trackpad, a pinch, a double click or the + and - keys.
- **Street map:** **Street map** in Settings shows or hides it, in 2D and 3D. When hidden, you see a plain green grid, and the browser requests nothing from OpenStreetMap.
- **Details:** select an aircraft on the map or in the list. On a computer they open in the side panel, where one aircraft is always selected. On a phone they open in the sheet at the bottom, and the close button returns to the list. On a phone, Radar and [replay](#replay) have no list: nothing is selected until you tap an aircraft, and closing the details gives the map its room back. A dash means that the value has not been received.
- **Lookups:** the details also show registration, type, owner and route when the online database adsbdb has them. This is not received data and can be wrong or out of date. The route is looked up by callsign, so it is the least certain. See [privacy.md](privacy.md).
- **List:** on a computer, click a column heading to sort, and again to reverse. On a phone, the list is under the 2D and 3D maps: drag or tap the handle of the sheet to resize it, and use the buttons above the cards to sort. It starts sorted by distance, or by callsign if no location is set.
- **Emergency squawks** 7500 (hijack), 7600 (radio failure) and 7700 (general emergency) turn the aircraft red, pin it to the top of the list and show a banner. This is only the code that was received. It can be set by mistake, so it does not confirm an emergency.

## Proximity warnings

Two aircraft that are close to each other get an orange ring, a line between them with distance and height difference, and a small notice; on Radar a red `CA` instead of the ring. It is on by default, for less than 3 nm and 1000 ft. Change or turn it off under **Proximity warnings** in Settings.

Close is not the same as dangerous: aircraft are often this close on purpose, for example on approach, and the receiver does not hear everything.

## 3D view

- Drag, pinch or scroll to move and zoom, and rotate or tilt the view.
- Each aircraft has a line down to the ground. If its altitude is unknown, it is shown at ground level.
- **Curtain** hangs a see-through wall from a trail down to the ground, so that climbs and descents are easier to see. Choose **Off**, **Selected** or **All**. It is off at first.
- Trails and curtains fade toward their oldest part, which shows the direction of flight.
- **Heights are exaggerated,** 3 times by default, so that they are visible. The height slider goes from 1 to 10 times.
- The sky is only a backdrop, blue in light mode and dark in dark mode; it does not show the weather. The ground is flat and at sea level, with no terrain. Altitudes are pressure altitudes, not exact heights above the ground.

3D needs WebGL 2 in the browser. If it is not available, the app returns to 2D and says so.

## Radar screen

Imitates the display of a US approach controller. **Not for navigation.** **Legend** in Settings explains every symbol, color and number on it.

- Each target has a data block: a dot if your antenna receives it, the name, then altitude in hundreds of feet and speed in tens of knots, alternating with the aircraft type.
- **Range** from 5 to 150 nm, **Layers** for the map lines, an altitude **Filter**, and a **Direction line** that shows where an aircraft will be in 1 or 2 minutes if nothing changes.
- The maps cover the USA and have to be [downloaded once](configuration.md#radar-maps). Without them, targets, rings and compass still work.
- The block at the top left shows the time in UTC, and the air pressure (altimeter setting, inHg) at the primary airport: the largest major airport within 60 nm, class B before class C. A report older than 2 hours is not shown. Dashed lines extend that airport's runways by 15 nm; they don't say which direction is in use.

## Raw screen

Shows the 1090 MHz messages as they arrive, with their meaning in plain words. Select a message to see all its bits explained. You can pause the list, filter it by kind, or show only the selected aircraft.

The colors and small gaps show the parts of a message: the type, the aircraft address, the content and the check digits. A copied message is the plain hex.

A panel below the list always shows one message. It follows the newest one that fits the filters, at most once a second, until you choose a message in the list; **Show latest** (or Escape) goes back. **Previous** and **Next** (or the left and right arrow keys while you are in the panel) step to the older and newer message of the same aircraft, within the chosen kind. While you have a message chosen, the list stands still. **Pause** freezes the panel too.

The panel draws the content of a message in bits as well, each field in its own color, with what every field means below.

On a phone, the panel takes the place of the bottom sheet, with **‹** and **›** for Previous and Next; swipe the row of kinds sideways. Held sideways, the list is on the left and the panel on the right.

These are the messages the decoder accepted, not everything that was received. Raw messages are never stored.

## Online aircraft

**Online aircraft** in Settings adds aircraft that your antenna does not hear, from adsb.lol or OpenSky. It is off at first and needs the receiver location. Their labels have no dot, their trails are thinner and their curtains fainter than those of received aircraft, on Radar their symbols and text are thinner, and the list marks them "online". The slider **Online area** limits how far from the receiver they are shown.

They never count in your history, statistics or warnings. When your antenna hears one, it becomes a normal aircraft; it keeps its color, and its trail gets thicker from there on. What the services see is in [privacy.md](privacy.md#online-aircraft).

## History

On a computer it is at the bottom of the side panel; on a phone, tap the aircraft count in the top bar.

- **Summary** shows the farthest aircraft ever received, today's figures, and a chart of the last 30 days with data. Distances need the receiver location.
- **Flights** lists every flight received. Search by callsign, registration or hex, and filter by date, altitude, distance or emergency. Select a flight to see its track on the map; **Back to live** returns. **Replay this day**, under Summary, [replays](#replay) the chosen day.

Times in the history are in the receiver's time zone.

## Replay

Plays stored flights again, as if live, on 2D, 3D and Radar. Open it with the **Live** label in the top bar, or with **Replay this day** in the history. The label keeps its look; while a replay plays it says **Replay**, and pressing it returns to live. Everyone with an account can use it.

- **Choose** a day that has flights, and the times from and to, in the receiver's time zone. **Last hour**, **Today**, **Yesterday** and **Whole day** fill them in. It plays at most up to the newest stored data.
- **The bar** at the bottom shows the date and time being played: play and pause (also the space bar), back and forward 1 minute, a slider with a picture of how busy the range was (the arrow keys move it), the speed (1, 5, 20, 60 or 300 times), the calendar button to choose again, and **Back to live**. Reloading the page returns to live too.
- **No list on a phone:** a replay shows no list of aircraft there, so that the map gets the room. Tap an aircraft for its details and close them again. Nothing is selected by itself. On a computer the side panel stays.
- **Skip quiet times** jumps over stretches of more than a minute without any aircraft. It is on at first.
- **Gaps:** where nothing was received for more than a minute, the aircraft disappears until the next received position.
- **What is missing:** only aircraft your antenna received are replayed. Squawk, signal and message count are not stored. Ground speed and vertical rate are calculated from the positions and marked so. An emergency is stored per flight, so the aircraft is red for the whole flight.
- Online aircraft and proximity warnings are off during a replay. An emergency happening now still shows, marked **Live now**.
- **Raw** has no replay; going there pauses it.

On low screens, such as small phones held sideways, the details of a tapped aircraft take the place of the replay bar until closed.

## Release the dongle

Only one program can use the dongle at a time. To use it with something else, such as `rtl_test` or SDR software, an admin chooses **Release dongle** at the top of the page and confirms. The web app keeps running and shows that the decoder is stopped. **Start decoder** takes the dongle back; close the other program first. If the dongle is still in use, the decoder tries again every 10 seconds.

With Docker, it stays released when the container or the computer restarts, until someone chooses **Start decoder**.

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

**Forgotten admin password:** reset it as shown for [Docker](configuration.md#reset-the-admin-password) or for [systemd](systemd.md#reset-the-password). The reset gives `admin` a new password in `initial-password.txt`, enables it, makes it an admin again and signs it out. Other users are not touched. `initial-password.txt` is not updated when you later choose your own password.

Accounts are in `users.json` and hashes of the sign-in tokens in `sessions.json`, both in the data folder. A version from before there were several users kept its one account in `auth.json`; it is taken over with the same password, and the file stays as it is.

## Add it to a phone's home screen

On an iPhone: open the app's address in Safari, tap the Share button, then **Add to Home Screen**, then **Add**. You may have to log in again when you first open it from the icon. It still needs to reach the server, so away from your network it works only through a VPN or proxy.

## Troubleshooting

Start with the log: `docker compose logs --tail 50`.

**The decoder does not start or keeps restarting.** It tries again every 10 seconds, so plugging the dongle back in is enough.

- No device found: check that `lsusb` lists it (often `0bda:2838` or `0bda:2832`).
- Device busy: another program has it, such as `rtl_test` or another dump1090, or the TV driver is loaded (`lsmod | grep dvb_usb_rtl28xxu`). See [step 2 of the installation](../README.md#step-by-step).
- Permission denied: check the udev rules from the same step, then replug the dongle.

**Everything runs but there are few or no aircraft.** This is usually the signal:

- Move the antenna first. 1090 MHz is close to line of sight, so a window helps, and outdoors or higher up is better. Keep the antenna vertical and the cable short.
- Look at `last1min` in the decoder's [statistics](configuration.md#gain). If `messages` stays at 0, suspect the antenna, the cable or the gain.
- If `strong_signals` is a large share of `messages`, or you are near an airport or a transmitter, try a [lower gain](configuration.md#gain).
- If `samples_dropped` grows, use a different USB port and avoid hubs.

**Aircraft are in the list but not on the map.** Not every aircraft sends a position, and decoding one takes several messages. A weak signal makes this more common.

**The map background is empty or a green grid.** A green grid means that the street map is hidden; turn it on. Otherwise, the map needs internet access in the browser. Aircraft still show without it.
