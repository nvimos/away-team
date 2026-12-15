// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
//
// Windows primitives via stdlib LazyDLL calls into kernel32 (the same
// Win32 LockFileEx/MoveFileEx the brief names; x/sys/windows would be
// an equivalent wrapper but go.mod is outside this lane's owned
// paths, so no new module dependency is introduced).
package store

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

var (
	procLockFileEx      = kernel32.NewProc("LockFileEx")
	procUnlockFileEx    = kernel32.NewProc("UnlockFileEx")
	procMoveFileExW     = kernel32.NewProc("MoveFileExW")
	procOpenProcess     = kernel32.NewProc("OpenProcess")
	procGetProcessTimes = kernel32.NewProc("GetProcessTimes")
	procCloseHandle     = kernel32.NewProc("CloseHandle")
)

const (
	lockExclusive                         = 0x00000002
	lockFailImmediately                   = 0x00000001
	moveFileReplaceExisting               = 0x00000001
	moveFileWriteThrough                  = 0x00000008
	processQueryLimited                   = 0x1000
	maxU32                                = 0xFFFFFFFF
	errSuccess              syscall.Errno = 0
	errAccessDenied         syscall.Errno = 5
	errLockViolation        syscall.Errno = 33
)

type overlapped struct {
	Internal     uintptr
	InternalHigh uintptr
	Offset       uint32
	OffsetHigh   uint32
	HEvent       uintptr
}

type fileTime struct {
	Low  uint32
	High uint32
}

func ticks(ft fileTime) int64 {
	return (int64(ft.High) << 32) | int64(ft.Low)
}

func tryLockPlat(f *os.File) (bool, error) {
	var ov overlapped
	_, _, errno := procLockFileEx.Call(
		f.Fd(),
		uintptr(lockExclusive|lockFailImmediately),
		0, maxU32, maxU32,
		uintptr(unsafe.Pointer(&ov)),
	)
	if errno == errSuccess {
		return true, nil
	}
	if errno == errLockViolation {
		return false, nil
	}
	return false, errno
}

func unlockPlat(f *os.File) error {
	var ov overlapped
	_, _, errno := procUnlockFileEx.Call(
		f.Fd(), 0, maxU32, maxU32,
		uintptr(unsafe.Pointer(&ov)),
	)
	if errno != errSuccess {
		return errno
	}
	return nil
}

func moveFileEx(oldPath, newPath string) error {
	oldP, err := syscall.UTF16PtrFromString(oldPath)
	if err != nil {
		return err
	}
	newP, err := syscall.UTF16PtrFromString(newPath)
	if err != nil {
		return err
	}
	_, _, errno := procMoveFileExW.Call(
		uintptr(unsafe.Pointer(oldP)),
		uintptr(unsafe.Pointer(newP)),
		uintptr(moveFileReplaceExisting|moveFileWriteThrough),
	)
	if errno != errSuccess {
		return errno
	}
	return nil
}

// pidAlive reports whether pid currently exists and (when created is
// non-zero) is the same process incarnation. Access-denied means the
// process exists (conservative: alive). Any doubt errs alive, except
// a definite creation-time mismatch (pid reuse) which reads dead.
// ProcessStartTime returns when pid started, when it can be read.
func processStartTime(pid int) (time.Time, bool) {
	if pid <= 0 {
		return time.Time{}, false
	}
	h, _, _ := procOpenProcess.Call(uintptr(processQueryLimited), 0, uintptr(uint32(pid)))
	if h == 0 {
		return time.Time{}, false
	}
	defer func() { _, _, _ = procCloseHandle.Call(h) }()
	var c, e, k, u fileTime
	r, _, _ := procGetProcessTimes.Call(h,
		uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&e)),
		uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
	if r == 0 {
		return time.Time{}, false
	}
	t := ticks(c)
	if t <= 0 {
		return time.Time{}, false
	}
	sec := t/10000000 - 11644473600
	ns := (t % 10000000) * 100
	return time.Unix(sec, ns).UTC(), true
}

func pidAlive(pid int, created int64) bool {
	if pid <= 0 {
		return false
	}
	h, _, errno := procOpenProcess.Call(
		uintptr(processQueryLimited), 0, uintptr(uint32(pid)),
	)
	if h == 0 {
		return errno == errAccessDenied
	}
	defer func() { _, _, _ = procCloseHandle.Call(h) }()
	var c, e, k, u fileTime
	r, _, _ := procGetProcessTimes.Call(h,
		uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&e)),
		uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
	if r == 0 {
		return true // exists, times unreadable: conservative
	}
	if created != 0 && ticks(c) != created {
		return false // pid reused by a different process
	}
	return true
}

func selfCreatedTicks() int64 {
	h, _, _ := procOpenProcess.Call(
		uintptr(processQueryLimited), 0, uintptr(uint32(os.Getpid())),
	)
	if h == 0 {
		return 0
	}
	defer func() { _, _, _ = procCloseHandle.Call(h) }()
	var c, e, k, u fileTime
	r, _, _ := procGetProcessTimes.Call(h,
		uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&e)),
		uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
	if r == 0 {
		return 0
	}
	return ticks(c)
}
