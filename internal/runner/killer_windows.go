//go:build windows

package runner

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// treeKiller kills an entire process tree rooted at pid. Keeping it behind
// an interface (D30) lets tests inject a fake on any OS and lets the
// Windows Job Object implementation replace taskkill later (§9).
type treeKiller interface {
	Kill(pid int) error
}

// taskkillKiller implements treeKiller with `taskkill /T /F /PID <pid>`
// (away-spec.md §9 fallback). The Job Object primary (§9, W0 spike) slots in
// behind the same interface.
type taskkillKiller struct{}

func (taskkillKiller) Kill(pid int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill", "/T", "/F", "/PID", fmt.Sprint(pid))
	cmd.Env = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("runner: taskkill /T /F /PID %d: %w", pid, err)
	}
	return nil
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = taskkillKiller{}

// setSysProcAttr applies OS-specific process attributes. On Windows the Job
// Object (or taskkill /T) handles the tree; no group setup is needed.
func setSysProcAttr(cmd *exec.Cmd) {}
