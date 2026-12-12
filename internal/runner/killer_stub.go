//go:build !windows && !unix

package runner

import (
	"errors"
	"os/exec"
)

// errUnsupportedPlatform is returned by the stub tree killer on platforms
// with no process-group kill (plan9, wasip1, ...). Those targets are
// compile-only for the runner core (D30 scope is Windows plus unix);
// there is no safe bare-PID kill to fall back to, so the stub refuses.
var errUnsupportedPlatform = errors.New("runner: process-tree kill unsupported on this platform")

// treeKiller kills an entire process tree rooted at pid. Keeping it behind
// an interface (D30) lets tests inject a fake on any OS.
type treeKiller interface {
	Kill(pid int) error
}

type unsupportedKiller struct{}

func (unsupportedKiller) Kill(pid int) error {
	return errUnsupportedPlatform
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = unsupportedKiller{}

// setSysProcAttr is a no-op on unsupported platforms.
func setSysProcAttr(cmd *exec.Cmd) {}
