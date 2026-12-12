//go:build unix

package runner

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

// TestUnixIdentityGate proves the unix D22 gate: on linux the captured
// /proc starttime must verify and a forged one must be refused without
// killing; the verified identity then kills the process group.
func TestUnixIdentityGate(t *testing.T) {
	bin := fakeMake(t)
	cmd := exec.Command(bin, "all")
	cmd.Env = append(os.Environ(), "FAKE_SLEEP=30")
	setSysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleeper: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	id, err := captureProcIdentity(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("capture identity: %v", err)
	}
	if runtime.GOOS == "linux" && id.StartTime == "" {
		t.Fatal("linux identity has empty StartTime, want /proc starttime")
	}
	if err := verifyProcIdentity(id); err != nil {
		t.Fatalf("fresh identity did not verify: %v", err)
	}

	if id.StartTime != "" {
		wrong := procIdentity{PID: id.PID, StartTime: id.StartTime + "x"}
		if err := (pgidKiller{}).Kill(wrong); !errors.Is(err, errIdentityMismatch) {
			t.Fatalf("Kill with forged starttime = %v, want errIdentityMismatch", err)
		}
		if err := verifyProcIdentity(id); err != nil {
			t.Fatalf("mismatch refusal nevertheless killed the process: %v", err)
		}
	}

	if err := (pgidKiller{}).Kill(id); err != nil {
		t.Fatalf("Kill with captured identity: %v", err)
	}
	_ = cmd.Wait()
	if err := verifyProcIdentity(id); !errors.Is(err, errProcessGone) {
		t.Fatalf("verify after kill = %v, want errProcessGone", err)
	}
}
