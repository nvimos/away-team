//go:build windows && slow

package runner

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

// TestWindowsIdentityGate proves the D22 creation-time gate on the real
// taskkill fallback: a bumped creation time is refused as a mismatch
// (and the process left alone), while the captured identity kills.
// Slow real-process test: invokes the real taskkill binary.
func TestWindowsIdentityGate(t *testing.T) {
	bin := fakeMake(t)
	cmd := exec.Command(bin, "all")
	cmd.Env = append(os.Environ(), "FAKE_SLEEP=30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleeper: %v", err)
	}
	// Reap on every exit path; after a successful kill below the second
	// Wait simply errors and is ignored.
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	id, err := captureProcIdentity(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("capture identity: %v", err)
	}
	if err := verifyProcIdentity(id); err != nil {
		t.Fatalf("fresh identity did not verify: %v", err)
	}

	wrong := procIdentity{PID: id.PID, Created: id.Created + 1}
	if err := (taskkillKiller{}).Kill(wrong); !errors.Is(err, errIdentityMismatch) {
		t.Fatalf("Kill with bumped creation = %v, want errIdentityMismatch", err)
	}
	if err := verifyProcIdentity(id); err != nil {
		t.Fatalf("mismatch refusal nevertheless killed the process: %v", err)
	}

	if err := (taskkillKiller{}).Kill(id); err != nil {
		t.Fatalf("Kill with captured identity: %v", err)
	}
	_ = cmd.Wait()
	if err := verifyProcIdentity(id); !errors.Is(err, errProcessGone) {
		t.Fatalf("verify after kill = %v, want errProcessGone", err)
	}
}
