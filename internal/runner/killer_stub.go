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

// procIdentity is the stub platform's identity: a bare PID, never
// verified, because this platform has no capture mechanism. The stub
// killer refuses every kill, so the PID is never acted on.
type procIdentity struct {
	PID int
}

func captureProcIdentity(pid int) (procIdentity, error) {
	return procIdentity{}, errUnsupportedPlatform
}

func verifyProcIdentity(id procIdentity) error {
	return errUnsupportedPlatform
}

// treeKiller kills an entire process tree rooted at a verified identity.
// Keeping it behind an interface (D30) lets tests inject a fake on any OS.
type treeKiller interface {
	Kill(procIdentity) error
}

type unsupportedKiller struct{}

func (unsupportedKiller) Kill(id procIdentity) error {
	return errUnsupportedPlatform
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = unsupportedKiller{}

// Job Object state is Windows-only.
type jobState struct{}

func prepareJobObject(*exec.Cmd) jobState { return jobState{} }
func finishJobStart(*jobState, int) bool  { return false }
func closeJobObject(jobState)             {}
func closeJobOnDirectKill(*jobState)      {}
func jobAssigned(jobState) bool           { return false }
func primaryKillerReady(jobState) bool    { return false }
func killerForRun(jobState) treeKiller    { return defaultKiller }

// setSysProcAttr is a no-op on unsupported platforms.
func setSysProcAttr(cmd *exec.Cmd) {}
