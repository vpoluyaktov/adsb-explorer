package feed

import (
	"context"
	"fmt"
	"io"
	"os"

	"adsb-explorer/internal/aircraft"
)

const maxFileSize = 16 << 20

// FileSource reads aircraft.json from disk.
type FileSource struct {
	Path string
}

// Read implements Source.
func (s FileSource) Read(ctx context.Context) (frame aircraft.Frame, err error) {
	if err := ctx.Err(); err != nil {
		return aircraft.Frame{}, err
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return aircraft.Frame{}, err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close aircraft.json: %w", cerr)
		}
	}()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return aircraft.Frame{}, err
	}
	if len(data) > maxFileSize {
		return aircraft.Frame{}, fmt.Errorf("aircraft.json exceeds %d bytes", maxFileSize)
	}
	return aircraft.Parse(data)
}
