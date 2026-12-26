//go:build !windows && !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package service

import "os"

func tryLockVideoSubmission(*os.File) error { return errVideoSubmissionUnavailable }
