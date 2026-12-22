//go:build windows

package terminate

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// Windows named-event and process-identity primitives via LazyDLL
// calls into kernel32 (the same pattern as internal/store's
// lock_windows.go): CreateEvent/OpenEvent/SetEvent and the Toolhelp32
// snapshot are not in the stdlib syscall surface.

type eventHandle uintptr

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

var (
	procCreateEventW         = kernel32.NewProc("CreateEventW")
	procOpenEventW           = kernel32.NewProc("OpenEventW")
	procSetEvent             = kernel32.NewProc("SetEvent")
	procWaitForSingleObject  = kernel32.NewProc("WaitForSingleObject")
	procCreateToolhelp32Snap = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW      = kernel32.NewProc("Process32FirstW")
	procProcess32NextW       = kernel32.NewProc("Process32NextW")
)

const (
	eventModifyState                  = 0x0002
	waitObject0                       = 0
	waitTimeout                       = 0x00000102
	waitFailed                        = 0xFFFFFFFF
	th32csSnapProcess                 = 0x00000002
	errInvalidParameter syscall.Errno = 87
	processQueryLimited               = 0x1000
	processSynchronize                = 0x00100000
)

func createStopEvent(name string) (eventHandle, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, _, callErr := procCreateEventW.Call(0, 1, 0, uintptr(unsafe.Pointer(p)))
	if h == 0 {
		return 0, callErr
	}
	return eventHandle(h), nil
}

func closeStopEvent(h eventHandle) {
	if h != 0 {
		_ = syscall.CloseHandle(syscall.Handle(h))
	}
}

func signalEntry(e Entry) bool {
	p, err := syscall.UTF16PtrFromString(e.Event)
	if err != nil {
		return false
	}
	h, _, _ := procOpenEventW.Call(uintptr(eventModifyState), 0, uintptr(unsafe.Pointer(p)))
	if h == 0 {
		return false // gone or another session: unreachable, uncounted
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	r, _, _ := procSetEvent.Call(h)
	return r != 0
}

// waitStopEvent polls the event so cleanup can interrupt the wait.
func waitStopEvent(h eventHandle, stop <-chan struct{}) bool {
	if h == 0 {
		<-stop
		return false
	}
	for {
		select {
		case <-stop:
			return false
		default:
		}
		r, _, _ := procWaitForSingleObject.Call(uintptr(h), 50)
		switch uint32(r) {
		case waitObject0:
			return true
		case waitTimeout:
			continue
		default:
			return false
		}
	}
}

func stopSignals() []os.Signal {
	// On Windows, Notify(os.Interrupt) delivers both Ctrl-C and
	// Ctrl-Break as os.Interrupt (os/signal docs). SIGTERM is not
	// registered here: the named event is the cross-process stop
	// path on Windows, and a console SIGTERM delivery (close /
	// logoff / shutdown) is explicitly not promised for hidden
	// supervisors.
	return []os.Signal{os.Interrupt}
}

func processIdentity(pid int) int64 {
	if pid <= 0 {
		return 0
	}
	h, err := syscall.OpenProcess(processQueryLimited, false, uint32(pid))
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(h)
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0
	}
	return int64(uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime))
}

func classifyAlive(pid int, created int64) AliveState {
	if pid <= 0 {
		return Gone
	}
	h, err := syscall.OpenProcess(processQueryLimited|processSynchronize, false, uint32(pid))
	if err != nil {
		if errors.Is(err, errInvalidParameter) {
			return Gone
		}
		return AliveUnknown // exists but unverifiable (access denied)
	}
	defer syscall.CloseHandle(h)
	var c, e, k, u syscall.Filetime
	if err := syscall.GetProcessTimes(h, &c, &e, &k, &u); err != nil {
		// Openable but times unreadable: the process exists.
		ev, werr := syscall.WaitForSingleObject(h, 0)
		if werr == nil && ev == waitObject0 {
			return Gone
		}
		return AliveUnknown
	}
	if created != 0 {
		ticks := int64(uint64(c.HighDateTime)<<32 | uint64(c.LowDateTime))
		if ticks != created {
			return Reused
		}
	}
	ev, err := syscall.WaitForSingleObject(h, 0)
	if err == nil && ev == waitObject0 {
		return Gone
	}
	return Alive
}

type processEntry32W struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// ancestorsOf walks the Toolhelp32 parent chain from pid, recording
// each ancestor's pid + creation ticks (compared at every level by
// the caller, never by pid alone).
func ancestorsOf(pid int) map[int]int64 {
	out := map[int]int64{}
	parents := map[int]int{}
	procs, _ := processes()
	for _, p := range procs {
		parents[p.PID] = p.PPID
	}
	seen := map[int]bool{pid: true}
	cur := pid
	for hop := 0; hop < 128; hop++ {
		ppid, ok := parents[cur]
		if !ok || ppid <= 0 || seen[ppid] {
			break
		}
		seen[ppid] = true
		out[ppid] = processIdentity(ppid)
		cur = ppid
	}
	return out
}

// processes snapshots every process on the machine (Toolhelp32).
func processes() ([]Process, bool) {
	snap, _, _ := procCreateToolhelp32Snap.Call(uintptr(th32csSnapProcess), 0)
	if snap == 0 || snap == uintptr(^uintptr(0)) {
		return nil, false
	}
	defer syscall.CloseHandle(syscall.Handle(snap))
	var out []Process
	var ent processEntry32W
	ent.Size = uint32(unsafe.Sizeof(ent))
	r, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&ent)))
	for r != 0 {
		out = append(out, Process{PID: int(ent.ProcessID), PPID: int(ent.ParentProcessID),
			Name: syscall.UTF16ToString(ent.ExeFile[:])})
		ent.Size = uint32(unsafe.Sizeof(ent))
		r, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&ent)))
	}
	return out, true
}
