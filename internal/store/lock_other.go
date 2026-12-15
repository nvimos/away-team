//go:build !windows

// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
//
// Non-Windows fallback so the core builds/tests off-Windows (brief
// portability scope): flock for exclusion, os.Rename for atomic
// replace, signal-0 liveness (creation-time verification is
// Windows-only; created is ignored here).
package store

import (
	"os"
	"syscall"
	"time"
)

func tryLockPlat(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		if err == syscall.EWOULDBLOCK {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func unlockPlat(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

func moveFileEx(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func pidAlive(pid int, _ int64) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func selfCreatedTicks() int64 { return 0 }

// ProcessStartTime is unavailable off Windows.
func processStartTime(int) (time.Time, bool) { return time.Time{}, false }
