//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package service

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryLockVideoSubmission(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrVideoSubmissionBusy
	}
	if err != nil {
		return errVideoSubmissionUnavailable
	}
	return nil
}
