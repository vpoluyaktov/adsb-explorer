package history

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// ErrInUse means another process has the history open.
var ErrInUse = errors.New("the history is in use; stop the app first")

// lock takes a lock beside the database: shared while a Store is open,
// exclusive for a repair. Closing the file releases it.
func lock(path string, how int) (*os.File, error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open history lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = ErrInUse
		}
		return nil, errors.Join(fmt.Errorf("lock history: %w", err), f.Close())
	}
	return f, nil
}
