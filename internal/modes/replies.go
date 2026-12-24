package modes

import (
	"fmt"
	"strings"
)

var capabilities = [8]string{
	"Basic transponder", "Reserved", "Reserved", "Reserved",
	"Modern transponder, on the ground", "Modern transponder, airborne",
	"Modern transponder, airborne or on the ground", "Has an alert or special status",
}

var flightStatus = [8]string{
	"Airborne", "On the ground", "Airborne, alert", "On the ground, alert",
	"Alert and ident pressed", "Ident pressed", "Reserved", "Not assigned",
}

const unused = "Not used"

// replyInformation is what an air-to-air reply says about the sender.
var replyInformation = [16]string{
	"No working collision avoidance system", "Reserved",
	"Has collision avoidance, but its manoeuvre advice is switched off",
	"Collision avoidance can advise climbing or descending",
	"Collision avoidance can advise climbing, descending or turning", "Reserved", "Reserved", "Reserved",
	"Top speed not given", "Top speed up to 75 kt", "Top speed 75 to 150 kt", "Top speed 150 to 300 kt",
	"Top speed 300 to 600 kt", "Top speed 600 to 1200 kt", "Top speed over 1200 kt", "Reserved",
}

func squawkMeaning(code string) string {
	switch {
	case squawkEmergency(code) == "hijack":
		return "Emergency code: unlawful interference"
	case squawkEmergency(code) == "radio_failure":
		return "Emergency code: radio failure"
	case squawkEmergency(code) != "":
		return "Emergency code: general emergency"
	case code == "1200":
		return "Visual flight, no code assigned"
	}
	return "Code given by air traffic control"
}

func (d *decoder) altitudeField(first int) (text string) {
	feet, ok := altitude13(d.bits(first, first+12))
	text = "Altitude not available"
	if ok {
		text = fmt.Sprintf("%d ft", feet)
	}
	d.number("Altitude", first, first+12, text)
	if !ok {
		return ""
	}
	return text
}

func join(parts ...string) string {
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func (d *decoder) airToAir() {
	d.number("Format", 1, 5, "Reply used between aircraft to avoid collisions")
	where := "airborne"
	if d.bits(6, 6) == 1 {
		where = "on the ground"
	}
	d.flag("Vertical status", 6, "The aircraft is airborne", "The aircraft is on the ground")
	if d.m.DF == 0 {
		d.flag("Cross-link", 7, "Cannot pass data on to other aircraft this way", "Can pass data on to other aircraft")
		d.number("Spare", 8, 8, unused)
	} else {
		d.number("Spare", 7, 8, unused)
	}
	sensitivity := "No collision avoidance setting reported"
	if v := d.bits(9, 11); v > 0 {
		sensitivity = fmt.Sprintf("Collision warnings at sensitivity %d of 7", v)
	}
	d.number("Sensitivity", 9, 11, sensitivity)
	d.number("Spare", 12, 13, unused)
	d.number("Reply information", 14, 17, replyInformation[d.bits(14, 17)])
	d.number("Spare", 18, 19, unused)
	altitude := d.altitudeField(20)
	if d.m.DF == 16 {
		d.hexadecimal("Collision data", 33, 88, "Not decoded")
	}
	d.address()
	d.m.Text = "Air-to-air reply, " + join(altitude, where)
}

func (d *decoder) surveillance() {
	name := "Reply to ground radar with altitude"
	if d.m.DF == 5 || d.m.DF == 21 {
		name = "Reply to ground radar with the squawk code"
	}
	d.number("Format", 1, 5, name)
	status := flightStatus[d.bits(6, 8)]
	d.number("Flight status", 6, 8, status)
	request := "No data waiting to be sent"
	if d.bits(9, 13) != 0 {
		request = "Has data waiting for the radar to collect"
	}
	d.number("Downlink request", 9, 13, request)
	utility := "No extra link information"
	if d.bits(14, 19) != 0 {
		utility = "Technical link information for the radar"
	}
	d.number("Utility message", 14, 19, utility)
	if d.m.DF == 4 || d.m.DF == 20 {
		altitude := d.altitudeField(20)
		d.m.Text = "Altitude " + altitude
		if altitude == "" {
			d.m.Text = "Altitude not available"
		}
	} else {
		code := squawk(d.bits(20, 32))
		d.m.Emergency = squawkEmergency(code)
		d.field("Squawk", 20, 32, code, squawkMeaning(code))
		d.m.Text = "Squawk " + code
		if d.m.Emergency != "" {
			d.m.Text = "Emergency squawk " + code
		}
	}
	if len(d.data) == 14 {
		d.hexadecimal("Comm-B data", 33, 88, "Extra data the radar asked for, not decoded")
		d.m.Text += ", with undecoded extra data"
	}
	d.address()
}

func (d *decoder) allCall() {
	d.number("Format", 1, 5, "Answer to a radar asking who is there")
	d.number("Capability", 6, 8, capabilities[d.bits(6, 8)])
	d.m.ICAO = fmt.Sprintf("%06x", d.bits(9, 32))
	d.field("Address", 9, 32, strings.ToUpper(d.m.ICAO), "Unique number of the aircraft")
	d.hexadecimal("Checksum", 33, 56, "Detects errors; may include the radar's number")
	d.m.Text = "Here I am, " + strings.ToUpper(d.m.ICAO)
}
