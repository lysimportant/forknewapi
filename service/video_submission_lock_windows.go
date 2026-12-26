package service

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func tryLockVideoSubmission(file *os.File) error {
	// Lock a byte beyond the largest possible body so reads through the open
	// descriptor remain independent of the lock on Windows.
	position := &windows.Overlapped{Offset: 1 << 30}
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, position)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrVideoSubmissionBusy
	}
	if err != nil {
		return errVideoSubmissionUnavailable
	}
	return nil
}
