//go:build windows

package runner

import (
	"context"
	"debug/pe"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Process-tree kill on Windows (TASK-317, OP ruling: the Job Object
// lands with terminate): the primary mechanism is a Job Object with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE — the child is created suspended,
// assigned to the job, then resumed, so even grandchildren it spawns
// in its first microseconds are members, and TerminateJobObject
// takes the whole tree at once (including reparented children
// taskkill /T would miss). taskkill /T /F verifying PID + creation
// time stays as the fallback when no job could be assigned (e.g. a
// nested-job refusal), and is never waited out on the abort path
// when a job kill is available.

// treeKiller kills an entire process tree rooted at a verified identity.
type treeKiller interface {
	Kill(procIdentity) error
}

// Job Object constants and LazyDLL entry points (stdlib syscall does
// not export them; same pattern as internal/store and
// internal/terminate). Structs mirror winnt.h.
const (
	jobObjectExtendedLimitInformationClass = 9
	jobObjectLimitKillOnJobClose           = 0x00002000
	createSuspended                        = 0x00000004
	createNoWindow                         = 0x08000000
	processTerminate                       = 0x0001
	processSetQuota                        = 0x0100
	processSuspendResume                   = 0x0800
)

var (
	kernel32Jobs                 = syscall.NewLazyDLL("kernel32.dll")
	ntdllJobs                    = syscall.NewLazyDLL("ntdll.dll")
	procCreateJobObjectW         = kernel32Jobs.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32Jobs.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32Jobs.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32Jobs.NewProc("TerminateJobObject")
	procNtResumeProcess          = ntdllJobs.NewProc("NtResumeProcess")
	procGetConsoleWindow         = kernel32Jobs.NewProc("GetConsoleWindow")
)

// processHasConsole reports whether this process is attached to a console
// (including a ConPTY console). Package var for the Windows test seam.
var processHasConsole = func() bool {
	r, _, _ := procGetConsoleWindow.Call()
	return r != 0
}

// processIsGUI reports whether this executable is linked as a GUI-subsystem
// binary (-H=windowsgui, the installed away.exe since TASK-342). Package var
// for the Windows test seam.
var processIsGUI = detectGUISubsystem

func detectGUISubsystem() bool {
	var gui bool
	guiOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		f, err := pe.Open(exe)
		if err != nil {
			return
		}
		defer f.Close()
		switch oh := f.OptionalHeader.(type) {
		case *pe.OptionalHeader32:
			gui = oh.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
		case *pe.OptionalHeader64:
			gui = oh.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
		}
	})
	return gui
}

var guiOnce sync.Once

type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// jobState is one run's Job Object (0 handle = no job: fallback).
type jobState struct {
	handle    uintptr
	suspended bool
}

// prepareJobObject creates the kill-on-close job and marks cmd for
// CREATE_SUSPENDED so assignment lands before the child runs.
// Failure returns the zero state (taskkill fallback path) and leaves
// cmd untouched.
func prepareJobObject(cmd *exec.Cmd) jobState {
	h, _, callErr := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return jobState{}
	}
	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r, _, _ := procSetInformationJobObject.Call(h,
		jobObjectExtendedLimitInformationClass,
		uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		_ = syscall.CloseHandle(syscall.Handle(h))
		_ = callErr
		return jobState{}
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createSuspended
	return jobState{handle: h, suspended: true}
}

// finishJobStart assigns the suspended child to the job and resumes
// it. It reports whether the child is in the job. On any failure the
// child is resumed without a job (taskkill fallback) or, if even
// resume fails, terminated — a suspended child is never leaked.
func finishJobStart(js *jobState, pid int) bool {
	if js == nil || js.handle == 0 {
		return false
	}
	assigned := false
	h, err := syscall.OpenProcess(
		processSetQuota|processTerminate|processQueryLimitedInformation,
		false, uint32(pid))
	if err == nil {
		r, _, _ := procAssignProcessToJobObject.Call(js.handle, uintptr(h))
		assigned = r != 0
		syscall.CloseHandle(h)
	}
	if !resumeProcess(pid) {
		// Cannot resume: kill the suspended child outright rather
		// than leak it; Wait reaps it as a failed start outcome.
		if ph, err := syscall.OpenProcess(processTerminate, false, uint32(pid)); err == nil {
			_ = syscall.TerminateProcess(ph, 1)
			syscall.CloseHandle(ph)
		}
		closeJobObject(*js)
		js.handle, js.suspended = 0, false
		return false
	}
	if !assigned {
		closeJobObject(*js)
		js.handle, js.suspended = 0, false
		return false
	}
	js.suspended = false
	return true
}

func resumeProcess(pid int) bool {
	h, err := syscall.OpenProcess(processSuspendResume|processQueryLimitedInformation,
		false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	r, _, _ := procNtResumeProcess.Call(uintptr(h))
	return r == 0
}

func closeJobObject(js jobState) {
	if js.handle != 0 {
		_ = syscall.CloseHandle(syscall.Handle(js.handle))
	}
}

func jobAssigned(js jobState) bool { return js.handle != 0 }

// primaryKillerReady reports whether a fast primary tree kill is in
// place for this run (an assigned Job Object, or an injected killer).
func primaryKillerReady(js jobState) bool {
	if _, injected := defaultKiller.(taskkillKiller); !injected {
		return true
	}
	return js.handle != 0
}

// killerForRun picks the tree killer for one run: the Job Object
// when the child was assigned, else the default killer. An injected
// defaultKiller (the treeKiller test seam) always wins.
func killerForRun(js jobState) treeKiller {
	if _, injected := defaultKiller.(taskkillKiller); !injected {
		return defaultKiller
	}
	if js.handle != 0 {
		return jobKiller{handle: js.handle}
	}
	return defaultKiller
}

// jobKiller terminates a whole Job Object (the assigned tree).
type jobKiller struct{ handle uintptr }

func (k jobKiller) Kill(id procIdentity) error {
	if k.handle == 0 || id.PID <= 0 {
		return errIdentityMismatch
	}
	if err := verifyProcIdentity(id); err != nil {
		return err
	}
	r, _, callErr := procTerminateJobObject.Call(k.handle, 1)
	if r == 0 {
		return fmt.Errorf("runner: TerminateJobObject: %w", callErr)
	}
	return nil
}

// taskkillKiller implements treeKiller with `taskkill /T /F /PID <pid>`
// (away-spec.md §9 fallback), gated on PID + creation-time verification
// (D22): the identity is re-verified immediately before taskkill runs,
// so a recycled PID is refused instead of killed. taskkill has no
// creation-time argument, so a narrow race remains between the verify
// and taskkill walking the tree. Per the D24 principle taskkill's
// output is never captured or parsed — success is its exit status only.
type taskkillKiller struct{}

var taskkillTimeout = 10 * time.Second

func (taskkillKiller) Kill(id procIdentity) error {
	if id.PID <= 0 {
		return errIdentityMismatch
	}
	if err := verifyProcIdentity(id); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), taskkillTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(id.PID))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("runner: taskkill /T /F /PID %d: %w", id.PID, err)
	}
	return nil
}

// closeJobOnDirectKill closes the run's Job Object (killing survivors via
// KILL_ON_JOB_CLOSE) after the leader was killed directly, and clears the
// handle so a later close is a no-op.
func closeJobOnDirectKill(js *jobState) {
	if js.handle != 0 {
		closeJobObject(*js)
		js.handle = 0
	}
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = taskkillKiller{}

// setSysProcAttr applies OS-specific process attributes. On Windows the Job
// Object (prepareJobObject) or taskkill /T (fallback) handles the tree; no
// group setup is needed. When the installed GUI-subsystem away.exe has no
// console (a scheduled tick-all, or a detached background run child), make
// and its descendants get CREATE_NO_WINDOW plus SW_HIDE so they run in a
// console that is never shown as a window; otherwise Windows would create a
// visible console for make (TASK-342). A console-subsystem build and an
// attached console keep inheriting the console as before.
func setSysProcAttr(cmd *exec.Cmd) {
	if !processIsGUI() || processHasConsole() {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	cmd.SysProcAttr.HideWindow = true
}
