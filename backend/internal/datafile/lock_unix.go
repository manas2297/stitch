//go:build !windows

package datafile

import (
	"os"
	"syscall"
)

// lockFile waits for an exclusive lock on f. The OS drops it if the process dies.
func lockFile(f *os.File) error {
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != syscall.EINTR {
			return err
		}
	}
}

func unlockFile(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
