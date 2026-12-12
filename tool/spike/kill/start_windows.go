// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)

package kill

import (
	"fmt"
	"os/exec"
	"syscall"
)

// createSuspended is CREATE_SUSPENDED (processthreadsapi.h). Defining it here
// keeps the spike on the standard library; syscall does not export it.
const createSuspended = 0x00000004

// StartInJob starts name with args suspended, assigns it to j, and only then
// resumes it. Assigning a suspended process is the production-safe order: a
// process that is already running can spawn a child in the microseconds before
// AssignProcessToJobObject lands, and that child would escape the job. The
// spike proves this path against a real make.exe.
func StartInJob(j *Job, dir string, env []string, name string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createSuspended,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}

	pid := cmd.Process.Pid
	if err := j.AssignPID(pid); err != nil {
		// Do not leak the suspended child when assignment is refused.
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	if err := resumeProcess(pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	return cmd, nil
}

// resumeProcess resumes a CREATE_SUSPENDED process. Go's os/exec closes the
// primary thread handle, so ResumeThread is unavailable; NtResumeProcess takes
// the process handle instead.
func resumeProcess(pid int) error {
	h, err := syscall.OpenProcess(processSuspendResume|processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess(pid=%d) to resume: %w", pid, err)
	}
	defer syscall.CloseHandle(h)

	r, _, _ := procNtResumeProcess.Call(uintptr(h))
	if r != 0 {
		return fmt.Errorf("NtResumeProcess(pid=%d): NTSTATUS 0x%x", pid, r)
	}
	return nil
}
