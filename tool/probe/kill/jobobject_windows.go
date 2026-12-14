// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
//
// Package kill is throwaway W0 probe code for away. It answers the blocking
// question: does a Windows Job Object with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
// really take a detached grandchild with it, both on TerminateJobObject and on
// the death of the process that owns the job handle? It also carries the
// taskkill /T /F fallback and the PID+creation-time verification the frozen
// brief requires (D4/D22).
//
// Nothing here merges as product code; W2 reimplements the proven mechanism.
package kill

import (
	"errors"
	"fmt"
	"strconv"
	"syscall"
	"unsafe"
)

// Windows Job Object constants (winnt.h). Spelled out here because the probe
// deliberately avoids a golang.org/x/sys dependency (go.mod is PM-owned).
const (
	jobObjectExtendedLimitInformationClass = 9
	jobObjectLimitKillOnJobClose           = 0x00002000
)

// Process access rights used by the pieces below (processthreadsapi.h).
const (
	processTerminate               = 0x0001
	processSetQuota                = 0x0100
	processSuspendResume           = 0x0800
	processQueryLimitedInformation = 0x1000
	synchronize                    = 0x00100000
)

const waitTimeout = 0x00000102

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")

	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
	procIsProcessInJob           = kernel32.NewProc("IsProcessInJob")
	procNtResumeProcess          = ntdll.NewProc("NtResumeProcess")
)

// jobObjectBasicLimitInformation mirrors JOBOBJECT_BASIC_LIMIT_INFORMATION.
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

// ioCounters mirrors IO_COUNTERS.
type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

// jobObjectExtendedLimitInformation mirrors JOBOBJECT_EXTENDED_LIMIT_INFORMATION.
type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// Job owns one Job Object handle. A job created by NewKillOnCloseJob kills all
// of its member processes when the last handle to it is closed, including when
// that closure is the kernel reaping handles at process exit.
type Job struct {
	handle syscall.Handle
}

// NewKillOnCloseJob creates a job with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE.
func NewKillOnCloseJob() (*Job, error) {
	return newJob(jobObjectLimitKillOnJobClose)
}

// newJobWithFlags is the test seam for the nested-assignment experiment, which
// needs a job that does not kill its members when it closes.
func newJobWithFlags(flags uint32) (*Job, error) {
	return newJob(flags)
}

func newJob(flags uint32) (*Job, error) {
	h, _, callErr := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		return nil, fmt.Errorf("CreateJobObjectW: %w", lastError(callErr))
	}
	j := &Job{handle: syscall.Handle(h)}

	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = flags
	r, _, callErr := procSetInformationJobObject.Call(
		uintptr(j.handle),
		jobObjectExtendedLimitInformationClass,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r == 0 {
		_ = syscall.CloseHandle(j.handle)
		return nil, fmt.Errorf("SetInformationJobObject(KILL_ON_JOB_CLOSE): %w", lastError(callErr))
	}
	return j, nil
}

// Handle exposes the raw handle for the integration tests and helpers.
func (j *Job) Handle() syscall.Handle { return j.handle }

// Terminate kills every process currently in the job with TerminateJobObject.
func (j *Job) Terminate(exitCode uint32) error {
	r, _, callErr := procTerminateJobObject.Call(uintptr(j.handle), uintptr(exitCode))
	if r == 0 {
		return fmt.Errorf("TerminateJobObject: %w", lastError(callErr))
	}
	return nil
}

// Close closes the job handle. On a KILL_ON_JOB_CLOSE job this is itself a kill
// primitive, so callers that only want to release a non-killing job must use
// newJobWithFlags(0) or terminate first.
func (j *Job) Close() error {
	if j.handle == 0 {
		return nil
	}
	err := syscall.CloseHandle(j.handle)
	j.handle = 0
	return err
}

// AssignPID opens pid with the rights AssignProcessToJobObject needs and puts
// the process in the job. On failure it reports whether the process was already
// in a job (the nested-job restriction case) and attaches the identity needed
// for the taskkill fallback.
func (j *Job) AssignPID(pid int) error {
	h, err := syscall.OpenProcess(
		processSetQuota|processTerminate|processQueryLimitedInformation,
		false,
		uint32(pid),
	)
	if err != nil {
		return fmt.Errorf("OpenProcess(pid=%d) for job assignment: %w", pid, err)
	}
	defer syscall.CloseHandle(h)

	r, _, callErr := procAssignProcessToJobObject.Call(uintptr(j.handle), uintptr(h))
	if r != 0 {
		return nil
	}

	inAnyJob, inJobErr := ProcessInAnyJob(pid)
	ae := &AssignError{
		PID:          pid,
		Errno:        lastError(callErr),
		AlreadyInJob: inAnyJob,
	}
	if inJobErr != nil {
		ae.JobQueryError = inJobErr.Error()
	}
	if id, idErr := CaptureIdentity(pid); idErr == nil {
		ae.Identity = id
		ae.IdentityKnown = true
	}
	return ae
}

// ProcessInAnyJob answers IsProcessInJob(pid, NULL, ...): is the process in
// any job at all? This is the nested-job signal and is also logged by the
// tests so a weird host (terminal/CI job) is visible in the proof.
func ProcessInAnyJob(pid int) (bool, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false, fmt.Errorf("OpenProcess(pid=%d): %w", pid, err)
	}
	defer syscall.CloseHandle(h)

	var inJob int32
	r, _, callErr := procIsProcessInJob.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&inJob)))
	if r == 0 {
		return false, fmt.Errorf("IsProcessInJob(pid=%d): %w", pid, lastError(callErr))
	}
	return inJob != 0, nil
}

// AssignError is the structured report for AssignProcessToJobObject failure.
// A nested-job refusal is ERROR_ACCESS_DENIED on a process that IsProcessInJob
// already reports as a job member.
type AssignError struct {
	PID           int
	Errno         error
	AlreadyInJob  bool
	Identity      Identity
	IdentityKnown bool
	JobQueryError string
}

func (e *AssignError) Error() string {
	msg := fmt.Sprintf("AssignProcessToJobObject(pid=%d): %v", e.PID, e.Errno)
	switch {
	case isAccessDenied(e.Errno) && e.AlreadyInJob:
		msg += "; nested-job restriction: the process is already assigned to a job and Windows refused a second assignment"
	case isAccessDenied(e.Errno):
		msg += "; access denied, but IsProcessInJob says the process is not in a job (rights/handle problem, not nesting)"
	case e.AlreadyInJob:
		msg += "; process is already in a job"
	}
	msg += "; fallback: taskkill /T /F /PID " + strconv.Itoa(e.PID)
	if e.IdentityKnown {
		msg += fmt.Sprintf(" (verify creation time %d first; PIDs are reused)", e.Identity.Created)
	} else {
		msg += " (creation time unavailable; capture it before the fallback)"
	}
	return msg
}

// Unwrap lets errors.Is(err, syscall.ERROR_ACCESS_DENIED) classify the cause.
func (e *AssignError) Unwrap() error { return e.Errno }

// IsNestedJobError reports the specific condition the brief asks us to detect:
// AssignProcessToJobObject refused a process that already lives in a job.
func IsNestedJobError(err error) bool {
	var ae *AssignError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.AlreadyInJob && isAccessDenied(ae.Errno)
}

func isAccessDenied(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}

func lastError(callErr error) error {
	if callErr == nil {
		return syscall.GetLastError()
	}
	return callErr
}
