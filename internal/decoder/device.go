package decoder

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The decoder prints librtlsdr's devices in its own order, so its list is the
// only reliable source of the index that belongs to a serial number. Its own
// serial matching is not used: it also accepts parts of a serial and reads a
// numeric one, such as 00000001, as an index.

// listDevices is a --device-index value that can match no dongle.
const listDevices = "?"

var (
	devicePattern = regexp.MustCompile(`^\s*(\d+):\s+.*, SN: (.*?)(?: \(currently selected\))?\s*$`)
	usedPattern   = regexp.MustCompile(`^\s*Using device (\d+)\b`)
)

// deviceError is a problem with the selected dongle, shown to the user.
type deviceError struct{ message string }

func (e *deviceError) Error() string { return e.message }

// deviceList maps index to serial number.
type deviceList map[int]string

func (d deviceList) add(line string) {
	if m := devicePattern.FindStringSubmatch(line); m != nil {
		if i, err := strconv.Atoi(m[1]); err == nil {
			d[i] = strings.TrimSpace(m[2])
		}
	}
}

func usedDevice(line string) (int, bool) {
	m := usedPattern.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	i, err := strconv.Atoi(m[1])
	return i, err == nil
}

// index returns the only device with exactly this serial number.
func (d deviceList) index(serial string) (int, error) {
	found := -1
	for i, s := range d {
		if s != serial {
			continue
		}
		if found >= 0 {
			return 0, &deviceError{fmt.Sprintf("several dongles have the serial %q", serial)}
		}
		found = i
	}
	if found < 0 {
		return 0, &deviceError{fmt.Sprintf("dongle with serial %q not found", serial)}
	}
	return found, nil
}

// findDevice asks the decoder for its device list without selecting one.
func (p *Process) findDevice(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	// The decoder fails for want of a matching device, so only its output counts.
	out, err := p.command(ctx, "--quiet", "--device-index", listDevices).CombinedOutput()
	devices := deviceList{}
	for _, line := range strings.Split(string(out), "\n") {
		devices.add(line)
	}
	if len(devices) == 0 && err != nil {
		p.opts.Logger.Debug("list devices", "error", err, "output", maskSerials(string(out)))
	}
	return devices.index(p.opts.Serial)
}
