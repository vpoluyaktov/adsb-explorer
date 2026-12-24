package modes

import (
	"fmt"
	"math"
	"strings"
)

var controlFields = [8]string{
	"ADS-B from a device that is not a transponder", "ADS-B with an address that is not the aircraft's own",
	"Traffic relayed by a ground station", "Traffic relayed by a ground station", "Ground station management",
	"Traffic relayed by a ground station", "ADS-B repeated by a ground station", "Reserved",
}

func (d *decoder) extended() {
	d.icao()
	switch {
	case !adsb(d.data):
		d.hexadecimal("Data", 33, 88, "Not decoded")
		d.m.Text = "Ground station message, not decoded"
	default:
		tc := int(d.bits(33, 37))
		d.m.TC = &tc
		switch {
		case tc >= 1 && tc <= 4:
			d.identification(tc)
		case tc >= 5 && tc <= 8:
			d.surface(tc)
		case tc == 19:
			d.velocity()
		case tc <= 18 || tc >= 20 && tc <= 22:
			d.airborne(tc)
		case tc == 28:
			d.emergencyStatus()
		case tc == 29:
			d.number("Type code", 33, 37, "Autopilot settings")
			d.hexadecimal("Target state", 38, 88, "Not decoded")
			d.m.Text = "Autopilot settings, not decoded"
		case tc == 31:
			d.operational()
		default:
			d.number("Type code", 33, 37, "Reserved")
			d.hexadecimal("Data", 38, 88, "Not decoded")
			d.m.Text = fmt.Sprintf("Reserved type %d", tc)
		}
	}
	d.hexadecimal("Checksum", 89, 112, "Used to detect transmission errors")
}

// icao adds the fields before the ADS-B data.
func (d *decoder) icao() {
	own := true
	if d.m.DF == 17 {
		d.number("Format", 1, 5, "ADS-B from a transponder")
		d.number("Capability", 6, 8, capabilities[d.bits(6, 8)])
	} else {
		cf := d.bits(6, 8)
		d.number("Format", 1, 5, "Broadcast from other equipment")
		d.number("Sender type", 6, 8, controlFields[cf])
		own = cf != 1 && cf != 5
	}
	d.m.ICAO = fmt.Sprintf("%06x", d.bits(9, 32))
	meaning := "Unique number of the aircraft"
	if !own {
		// The decoder marks such addresses the same way.
		d.m.ICAO = "~" + d.m.ICAO
		meaning = "Temporary or ground station number"
	}
	d.field("Address", 9, 32, strings.ToUpper(strings.TrimPrefix(d.m.ICAO, "~")), meaning)
}

const callsignCharacters = "?ABCDEFGHIJKLMNOPQRSTUVWXYZ????? ???????????????0123456789??????"

var categories = map[int][8]string{
	4: {"", "Light aircraft", "Small aircraft", "Large aircraft", "Large aircraft with a strong wake",
		"Heavy aircraft", "Very fast and agile aircraft", "Helicopter"},
	3: {"", "Glider", "Balloon or airship", "Parachutist", "Ultralight or paraglider", "", "Drone", "Spacecraft"},
	2: {"", "Emergency vehicle", "", "Service vehicle", "Ground obstacle", "Ground obstacle", "Ground obstacle", ""},
}

func (d *decoder) identification(tc int) {
	d.number("Type code", 33, 37, "Flight name and kind of aircraft")
	category := categories[tc][d.bits(38, 40)]
	if category == "" {
		category = "Kind of aircraft not given"
	}
	d.number("Category", 38, 40, category)
	var name strings.Builder
	for i := 41; i <= 83; i += 6 {
		name.WriteByte(callsignCharacters[d.bits(i, i+5)])
	}
	callsign := strings.TrimRight(name.String(), " ")
	d.m.Text = "Callsign " + callsign
	if callsign == "" || strings.Contains(callsign, "?") {
		callsign, d.m.Text = "not available", "Callsign not available"
	}
	d.hexadecimal("Callsign", 41, 88, callsign)
}

// position adds the compact position fields and returns the decoded position as
// text, empty if it cannot be resolved.
func (d *decoder) position(span, limitNM float64) string {
	odd := int(d.bits(54, 54))
	d.flag("Even or odd", 54, "Even half of a position pair", "Odd half of a position pair")
	latText, lonText, out := "Latitude in short form, not worked out here", "Longitude in short form, not worked out here", ""
	latCPR, lonCPR := d.bits(55, 71), d.bits(72, 88)
	if r := d.ctx.Receiver; r != nil && d.m.TC != nil && *d.m.TC != 0 {
		lat, lon := localCPR(latCPR, lonCPR, odd, *r, span)
		if math.Abs(lat) <= 90 && distanceNM(*r, lat, lon) <= limitNM {
			latText, lonText = fmt.Sprintf("Latitude %.4f", lat), fmt.Sprintf("Longitude %.4f", lon)
			out = fmt.Sprintf("%.3f, %.3f", lat, lon)
		}
	}
	d.number("Latitude", 55, 71, latText)
	d.number("Longitude", 72, 88, lonText)
	return out
}

func (d *decoder) airborne(tc int) {
	what := "Position in the air, air pressure altitude"
	switch {
	case tc == 0:
		what = "Altitude only, no position"
	case tc >= 20:
		what = "Position in the air, GPS height"
	}
	d.number("Type code", 33, 37, what)
	d.number("Surveillance status", 38, 39,
		[4]string{"Nothing special", "Permanent alert", "Temporary alert", "Ident pressed"}[d.bits(38, 39)])
	d.flag("Antenna", 40, "Flag off; its meaning depends on the equipment version",
		"Flag on; its meaning depends on the equipment version")
	name, altitude, text := "Altitude", "", "Altitude not available"
	if tc >= 20 {
		// Decoders disagree about the unit of this height, so it stays raw.
		name = "GPS height"
		if d.bits(41, 52) != 0 {
			text = "GPS height, not converted"
		} else {
			text = "GPS height not available"
		}
	} else if feet, ok := altitude12(d.bits(41, 52)); ok {
		altitude = fmt.Sprintf("%d ft", feet)
		text = altitude
	}
	d.number(name, 41, 52, text)
	d.timeFlag()
	position := d.position(360, 180)
	switch {
	case position != "":
		d.m.Text = "Position " + join(position, altitude)
	case altitude != "" && tc == 0:
		d.m.Text = "Altitude " + altitude + ", no position"
	case altitude != "":
		d.m.Text = "Position report at " + altitude
	case tc >= 20 && d.bits(41, 52) != 0:
		d.m.Text = "Position report with GPS height, not converted"
	default:
		d.m.Text = "Position report"
	}
}

// timeFlag says whether positions are measured on exact clock ticks.
func (d *decoder) timeFlag() {
	d.flag("Time", 53, "Position time is not tied to an exact clock", "Position time is tied to an exact clock")
}

// movement decodes the ground speed of a surface position.
func movement(v uint64) string {
	steps := []struct {
		from        uint64
		speed, step float64
	}{{2, 0.125, 0.125}, {9, 1, 0.25}, {13, 2, 0.5}, {39, 15, 1}, {94, 70, 2}, {109, 100, 5}}
	switch {
	case v == 1:
		return "stopped"
	case v == 124:
		return "175 kt or more"
	case v == 0 || v > 124:
		return ""
	}
	i := len(steps) - 1
	for v < steps[i].from {
		i--
	}
	s := steps[i]
	return fmt.Sprintf("%.3g kt", s.speed+float64(v-s.from)*s.step)
}

func (d *decoder) surface(int) {
	d.number("Type code", 33, 37, "Position on the ground")
	speed := movement(d.bits(38, 44))
	text := speed
	if text == "stopped" {
		text = "Stopped"
	}
	if text == "" {
		text = "Speed not available"
	}
	d.number("Speed", 38, 44, text)
	track, text := "", "Direction not available"
	if d.bits(45, 45) == 1 {
		track = fmt.Sprintf("heading %.0f°", float64(d.bits(46, 52))*360/128)
		text = "Direction is given"
	}
	d.number("Direction known", 45, 45, text)
	if track == "" {
		text = unused
	} else {
		text = "H" + track[1:]
	}
	d.number("Direction", 46, 52, text)
	d.timeFlag()
	position := d.position(90, 45)
	d.m.Text = "On the ground"
	if rest := join(position, speed, track); rest != "" {
		d.m.Text += ", " + rest
	}
}

// signed reads a sign bit and a value stored plus one, 0 meaning unavailable.
func (d *decoder) signed(sign, first, last, scale int) (int, bool) {
	v := int(d.bits(first, last))
	if v == 0 {
		return 0, false
	}
	v = (v - 1) * scale
	if d.bits(sign, sign) == 1 {
		v = -v
	}
	return v, true
}

func (d *decoder) velocity() {
	d.number("Type code", 33, 37, "A speed and direction report")
	subtype := d.bits(38, 40)
	if subtype < 1 || subtype > 4 {
		d.number("Subtype", 38, 40, "Reserved")
		d.hexadecimal("Data", 41, 88, "Not decoded")
		d.m.Text = "Speed report of a reserved kind"
		return
	}
	scale := 1
	if subtype == 2 || subtype == 4 {
		scale = 4 // supersonic
	}
	overGround := subtype <= 2
	kind := "Speed over the ground"
	if !overGround {
		kind = "Speed through the air and heading"
	}
	if scale > 1 {
		kind += ", supersonic"
	}
	d.number("Subtype", 38, 40, kind)
	d.flag("Intent change", 41, "No change of the crew's settings reported", "The crew changed a setting, such as the target altitude")
	d.flag("IFR capability", 42, "Not marked as equipped for instrument flight",
		"Marked as equipped for instrument flight")
	accuracy := [8]string{"Speed accuracy unknown", "Speed error under 10 m/s", "Speed error under 3 m/s",
		"Speed error under 1 m/s", "Speed error under 0.3 m/s", "Reserved", "Reserved", "Reserved"}
	d.number("Speed accuracy", 43, 45, accuracy[d.bits(43, 45)])

	var speed, direction string
	if overGround {
		east, eastOK := d.signed(46, 47, 56, scale)
		north, northOK := d.signed(57, 58, 67, scale)
		component := func(name string, first, last, v int, ok bool, positive, negative string) {
			text := "Not available"
			if ok {
				way := positive
				if d.bits(first, first) == 1 {
					way = negative
				}
				text = fmt.Sprintf("%d kt toward the %s", max(v, -v), way)
			}
			way := "Not used: no speed given"
			if ok {
				way = "Toward the " + positive
				if d.bits(first, first) == 1 {
					way = "Toward the " + negative
				}
			}
			d.number(name+" direction", first, first, way)
			d.number(name+" speed", first+1, last, text)
		}
		component("East-west", 46, 56, east, eastOK, "east", "west")
		component("North-south", 57, 67, north, northOK, "north", "south")
		if eastOK && northOK {
			speed = fmt.Sprintf("Ground speed %.0f kt", math.Hypot(float64(east), float64(north)))
			track := mod(math.Atan2(float64(east), float64(north))*180/math.Pi, 360)
			direction = fmt.Sprintf("track %.0f°", math.Mod(math.Round(track), 360))
		}
	} else {
		text := "Heading not available"
		if d.bits(46, 46) == 1 {
			direction = fmt.Sprintf("heading %.0f°", math.Mod(math.Round(float64(d.bits(47, 56))*360/1024), 360))
			text = "H" + direction[1:]
		}
		d.flag("Heading known", 46, "No heading given", "A heading is given")
		d.number("Heading", 47, 56, text)
		d.flag("Airspeed type", 57, "Indicated airspeed, as on the cockpit dial",
			"True airspeed, the real speed through the air")
		text = "Not available"
		if v := int(d.bits(58, 67)); v > 0 {
			speed = fmt.Sprintf("Airspeed %d kt", (v-1)*scale)
			text = speed
		}
		d.number("Airspeed", 58, 67, text)
	}

	d.flag("Climb source", 68, "Measured by satellite navigation", "Measured by air pressure")
	climb, text := "", "Not available"
	way := "Not used: no climb rate given"
	if rate, ok := d.signed(69, 70, 78, 64); ok {
		switch {
		case rate > 0:
			climb = fmt.Sprintf("climbing %d ft/min", rate)
		case rate < 0:
			climb = fmt.Sprintf("descending %d ft/min", -rate)
		default:
			climb = "level"
		}
		text = strings.ToUpper(climb[:1]) + climb[1:]
		way = "Climbing"
		if d.bits(69, 69) == 1 {
			way = "Descending"
		}
		if rate == 0 {
			way = "Level flight"
		}
	}
	d.number("Climb direction", 69, 69, way)
	d.number("Climb rate", 70, 78, text)
	d.number("Spare", 79, 80, unused)
	text, way = "Not available", "Not used: no difference given"
	if v, ok := d.signed(81, 82, 88, 25); ok {
		side := "above"
		if d.bits(81, 81) == 1 {
			side = "below"
		}
		way = "GPS height is " + side + " the pressure altitude"
		text = fmt.Sprintf("GPS height is %d ft %s the pressure altitude", max(v, -v), side)
	}
	d.number("Height difference direction", 81, 81, way)
	d.number("Height difference", 82, 88, text)

	d.m.Text = join(speed, direction, climb)
	if d.m.Text == "" {
		d.m.Text = "Speed report without values"
	} else {
		d.m.Text = strings.ToUpper(d.m.Text[:1]) + d.m.Text[1:]
	}
}

var emergencyStates = [8]struct{ text, emergency string }{
	{"No emergency", ""}, {"General emergency", "general"}, {"Medical emergency", "general"},
	{"Low on fuel", "general"}, {"Radio failure", "radio_failure"}, {"Unlawful interference", "hijack"},
	{"Aircraft forced down", "general"}, {"Reserved", ""},
}

func (d *decoder) emergencyStatus() {
	d.number("Type code", 33, 37, "Status of the aircraft")
	switch subtype := d.bits(38, 40); subtype {
	case 1:
		d.number("Subtype", 38, 40, "Emergency and squawk")
		state := emergencyStates[d.bits(41, 43)]
		d.number("Emergency state", 41, 43, state.text)
		code := squawk(d.bits(44, 56))
		d.field("Squawk", 44, 56, code, squawkMeaning(code))
		d.hexadecimal("Reserved", 57, 88, unused)
		d.m.Emergency = state.emergency
		if d.m.Emergency == "" {
			d.m.Emergency = squawkEmergency(code)
		}
		d.m.Text = state.text + ", squawk " + code
	default:
		text := "Reserved"
		if subtype == 2 {
			text = "Collision avoidance advice"
		}
		d.number("Subtype", 38, 40, text)
		d.hexadecimal("Data", 41, 88, "Not decoded")
		d.m.Text = text + ", not decoded"
	}
}

func (d *decoder) operational() {
	d.number("Type code", 33, 37, "What the equipment can do")
	where := map[uint64]string{0: "airborne", 1: "on the ground"}[d.bits(38, 40)]
	if where == "" {
		d.number("Subtype", 38, 40, "Reserved")
		d.hexadecimal("Data", 41, 88, "Not decoded")
		d.m.Text = "Equipment status of a reserved kind"
		return
	}
	d.number("Subtype", 38, 40, "Sent while "+where)
	d.hexadecimal("Capabilities and modes", 41, 72, "Equipment on board and its settings, not decoded")
	version := d.bits(73, 75)
	d.number("ADS-B version", 73, 75, fmt.Sprintf("Version %d of the standard", version))
	d.hexadecimal("Accuracy and integrity", 76, 88, "How far its reports can be trusted, not decoded")
	d.m.Text = fmt.Sprintf("Equipment status, ADS-B version %d, %s", version, where)
}
