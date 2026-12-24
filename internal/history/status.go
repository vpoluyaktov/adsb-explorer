package history

import (
	"path/filepath"
	"syscall"
)

// status is why recording is not working, if it is not.
type status struct {
	dayErr   error
	flushErr error
	lowSpace bool
}

func (st status) recording() bool { return st.dayErr == nil && st.flushErr == nil && !st.lowSpace }

// Recording reports whether history is being written.
func (s *Store) Recording() bool {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	return s.status.recording()
}

// setStatus applies change and logs once when an outage starts or ends.
func (s *Store) setStatus(change func(*status)) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	was := s.status.recording()
	change(&s.status)
	switch is := s.status.recording(); {
	case was && !is && s.status.lowSpace:
		s.opts.Logger.Error("history recording paused: low disk space", "minimum_bytes", MinFreeSpace)
	case was && !is:
		s.opts.Logger.Error("history not recorded", "error", firstError(s.status.flushErr, s.status.dayErr))
	case !was && is:
		s.opts.Logger.Info("history recording again")
	}
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// haveSpace checks the free disk space. An unknown amount counts as enough,
// since a full disk still shows up as a write error.
func (s *Store) haveSpace() bool {
	free, err := s.opts.FreeSpace()
	low := err == nil && free < MinFreeSpace
	s.setStatus(func(st *status) { st.lowSpace = low })
	return !low
}

func freeSpace(path string) func() (uint64, error) {
	dir := filepath.Dir(path)
	return func() (uint64, error) {
		var st syscall.Statfs_t
		if err := syscall.Statfs(dir, &st); err != nil {
			return 0, err
		}
		return st.Bavail * uint64(st.Bsize), nil //nolint:unconvert // Bsize is 32-bit on arm
	}
}
