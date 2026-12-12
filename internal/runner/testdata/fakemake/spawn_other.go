//go:build !windows

package main

import "os/exec"

func execCommand(exe string) *exec.Cmd {
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "FAKE_SPAWN=0", "FAKE_SLEEP=30")
	return cmd
}
