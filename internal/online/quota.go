package online

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	// FileName holds the requests used today, in the data directory.
	FileName = "online.json"

	blockSeconds = 86400
	// reserve is how many requests are recorded ahead, so that the disk is not
	// written for each one and a crash never forgets any.
	reserve = 10
)

type record struct {
	// Block is the day, counted from the Unix epoch.
	Block int64 `json:"block"`
	Used  int   `json:"used"`
}

func block(t time.Time) int64 { return t.Unix() / blockSeconds }

// loadRecord returns the count to continue with. A file that cannot be read
// must not give a fresh quota, so the day then counts as used up.
func loadRecord(path string, now time.Time, limit int) (record, error) {
	fresh := record{Block: block(now)}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fresh, nil
	}
	var r record
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	if err != nil || r.Block <= 0 || r.Used < 0 {
		return record{Block: fresh.Block, Used: limit}, errors.Join(errors.New("cannot read the request count"), err)
	}
	// A clock that went back must not reset the count either.
	if r.Block < fresh.Block {
		return fresh, nil
	}
	// Written while the clock was far ahead: keep the count, but do not wait
	// for that day to come.
	if r.Block > fresh.Block+1 {
		r.Block = fresh.Block
	}
	return r, nil
}

func saveRecord(path string, r record) (err error) {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".online-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			if rerr := os.Remove(tmp.Name()); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
				err = errors.Join(err, rerr)
			}
		}
	}()
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Chmod(0o600), tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
