package paper

import (
	"errors"

	"golang.org/x/sys/unix"
)

// limitMemory is for a program that has just started. One that is already over is fine.
func limitMemory(process int, most uint64) error {
	err := unix.Prlimit(process, unix.RLIMIT_AS, &unix.Rlimit{Cur: most, Max: most}, nil)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}

	return err
}
