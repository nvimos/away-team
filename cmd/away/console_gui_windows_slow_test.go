//go:build windows && slow

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGUIBinaryStdio builds the real Windows GUI-subsystem binary
// (-H=windowsgui) and runs it through the standard handle contexts:
// nil stdio (NUL), good stdout pipe, file redirects, NUL redirect, and a
// stdin pipe. The GUI build is only testable through the built exe; go test
// itself builds a console binary. Slow-tagged because linking the binary
// takes a few seconds and the fast suite has a 15 s package timeout.
func TestGUIBinaryStdio(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "away.exe")
	build := exec.Command("go", "build", "-ldflags", "-H=windowsgui", "-o", bin, "away/cmd/away")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build GUI away binary: %v\n%s", err, out)
	}
	localApp := filepath.Join(t.TempDir(), "localappdata")
	env := append(os.Environ(), "LOCALAPPDATA="+localApp)

	// Nil stdio: Go gives the child NUL handles (FILE_TYPE_CHAR); EnsureStdio
	// must treat them as usable and never attach, so the command finishes.
	t.Run("nil stdio exits without attaching", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-hh")
		cmd.Env = env
		if err := cmd.Run(); err != nil {
			t.Fatalf("nil stdio run: %v", err)
		}
		if ctx.Err() != nil {
			t.Fatal("run with nil stdio timed out (hung on console/stdio)")
		}
	})

	// Piped stdout captures the help text.
	t.Run("stdout pipe", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-hh")
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("pipe stdout: %v", err)
		}
		if !strings.Contains(string(out), "away — run make targets") || !strings.Contains(string(out), "Task Scheduler") {
			t.Fatalf("help output not captured from pipe:\n%s", out)
		}
	})

	// Redirected stdout and stderr to files.
	t.Run("file redirects", func(t *testing.T) {
		dir := t.TempDir()
		outPath := filepath.Join(dir, "out.txt")
		errPath := filepath.Join(dir, "err.txt")
		outF, err := os.Create(outPath)
		if err != nil {
			t.Fatal(err)
		}
		errF, err := os.Create(errPath)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-hh")
		cmd.Env = env
		cmd.Stdout, cmd.Stderr = outF, errF
		if err := cmd.Run(); err != nil {
			t.Fatalf("run with file redirects: %v", err)
		}
		_ = outF.Close()
		_ = errF.Close()
		out, _ := os.ReadFile(outPath)
		if !strings.Contains(string(out), "away — run make targets") {
			t.Fatalf("redirected stdout file missing help:\n%s", out)
		}
		e, _ := os.ReadFile(errPath)
		if len(e) != 0 {
			t.Fatalf("redirected stderr file not empty: %q", e)
		}
	})

	// Redirected stderr on an error path: exit code 2 and the message in the
	// stderr file, stdout NUL.
	t.Run("stderr file on error", func(t *testing.T) {
		errPath := filepath.Join(t.TempDir(), "err.txt")
		errF, err := os.Create(errPath)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-h", "--wat")
		cmd.Env = env
		cmd.Stderr = errF
		err = cmd.Run()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 2 {
			t.Fatalf("err = %v, want exit 2", err)
		}
		_ = errF.Close()
		e, _ := os.ReadFile(errPath)
		if !strings.Contains(string(e), "unknown option") {
			t.Fatalf("stderr file missing error: %q", e)
		}
	})

	// stdout redirected to NUL: no crash, no hang, exit 0.
	t.Run("stdout NUL", func(t *testing.T) {
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer devNull.Close()
		cmd := exec.Command(bin, "-hh")
		cmd.Env = env
		cmd.Stdout = devNull
		if err := cmd.Run(); err != nil {
			t.Fatalf("run with stdout NUL: %v", err)
		}
	})

	// Stdin from a pipe: the GUI binary must keep the inherited pipe handle
	// rather than replace it with CONIN$, so the non-TTY gate refuses fast.
	t.Run("stdin pipe", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "completion", "bash", "-i")
		cmd.Env = env
		cmd.Stdin = strings.NewReader("y\n")
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() == 0 {
			t.Fatalf("err = %v, want nonzero non-TTY refusal (out %q, err %q)", err, out.String(), errb.String())
		}
		if !strings.Contains(errb.String(), "stdin is not a terminal") {
			t.Fatalf("stderr %q, want non-TTY refusal", errb.String())
		}
	})

	// Stdin from NUL: no hang.
	t.Run("stdin NUL", func(t *testing.T) {
		devNull, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer devNull.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "-hh")
		cmd.Env = env
		cmd.Stdin = devNull
		if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), "away — run make targets") {
			t.Fatalf("stdin NUL: err %v out %q", err, out)
		}
	})
}
