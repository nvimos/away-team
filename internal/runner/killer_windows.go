//go:build windows

package runner

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// treeKiller kills an entire process tree rooted at a verified identity.
// Keeping it behind an interface (D30) lets tests inject a fake on any OS
// and lets the Windows Job Object implementation replace taskkill later.
//
// OPEN (later lane, not this one): spec §9 makes the Windows Job Object
// (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE / TerminateJobObject) the primary
// mechanism, with taskkill only as fallback. The W0 spike
// (tool/spike/kill) proved the Job Object; integrating it here is the
// later Job-Object lane with that handoff. Until then a dead away
// process orphans the make tree — taskkill cannot fix that — and the
// verified fallback below is the only tree kill.
type treeKiller interface {
	Kill(procIdentity) error
}

// taskkillKiller implements treeKiller with `taskkill /T /F /PID <pid>`
// (away-spec.md §9 fallback), gated on PID + creation-time verification
// (D22): the identity is re-verified immediately before taskkill runs,
// so a recycled PID is refused instead of killed. taskkill has no
// creation-time argument, so a narrow race remains between the verify
// and taskkill walking the tree; the Job Object lane removes it. Per
// the D24 principle taskkill's output is never captured or parsed —
// success is its exit status only.
type taskkillKiller struct{}

func (taskkillKiller) Kill(id procIdentity) error {
	if id.PID <= 0 {
		return errIdentityMismatch
	}
	if err := verifyProcIdentity(id); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(id.PID))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("runner: taskkill /T /F /PID %d: %w", id.PID, err)
	}
	return nil
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = taskkillKiller{}

// setSysProcAttr applies OS-specific process attributes. On Windows the
// Job Object (later lane) or taskkill /T (fallback) handles the tree;
// no group setup is needed.
func setSysProcAttr(cmd *exec.Cmd) {}
