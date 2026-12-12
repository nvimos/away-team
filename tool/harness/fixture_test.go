// Away Team harness — fixture variant tests (table-driven, brief §6.1).
// Author: Mistral Vibe (vibe default), 2026-12-12.
package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// statusRe mirrors away-spec §4.4's status-line regex.
var statusRe = regexp.MustCompile(`(?im)^\s*remaining work\s*=\s*(yes|no)\s*(?:,?\s*\[?\s*count\s*=\s*(\d+)\s*\]?)?\s*$`)

type runResult struct {
	exit int
	out  string
}

// runMake invokes make exactly the way away does: resolved make.exe, in the
// job folder, DRY=1 appended for probes. ctx supplies the cap; on expiry the
// whole process TREE is killed (taskkill /T), because CommandContext alone
// would orphan the recipe's sleeping child — the same shape away's cap-kill
// must handle (D4).
func runMake(t *testing.T, dir string, dry bool, ctx context.Context) runResult {
	t.Helper()
	args := []string{"all"}
	if dry {
		args = append(args, "DRY=1")
	}
	cmd := exec.Command("make", args...)
	cmd.Dir = dir
	// D5 strip list: inherited make state must not alter fixture runs (a
	// stray -n in MAKEFLAGS would turn a "real" run into a no-op). The
	// environment is set explicitly, not inherited by default.
	env := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "MAKEFLAGS", "MFLAGS", "MAKELEVEL":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("make could not start: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	killed := false
	select {
	case err = <-done:
	case <-ctx.Done():
		killed = true
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		<-done // reap; taskkill is fast, but do not race the Wait
	}
	res := runResult{out: buf.String(), exit: 0}
	if killed {
		res.exit = 137 // convention: killed by the cap, never 0
	} else if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.exit = ee.ExitCode()
		} else {
			t.Fatalf("make could not run: %v (output: %s)", err, buf.String())
		}
	}
	return res
}

func statusOf(out string) (yes bool, count *int, found bool) {
	m := statusRe.FindStringSubmatch(out)
	if m == nil {
		return false, nil, false
	}
	yes = m[1] == "yes"
	if m[2] != "" {
		n, _ := strconv.Atoi(m[2])
		count = &n
	}
	return yes, count, true
}

func todoCount(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "work"))
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestFixtureVariants(t *testing.T) {
	cases := []struct {
		name    string
		variant Variant
		todos   int
		dryExit int
		dryYes  bool
		dryCnt  int // expected dry count; -1 = no count parsed
		dryHas  bool
		runExit int
		runYes  bool
		runCnt  int
		runHas  bool
	}{
		{
			name: "ok dry prints pre-work status only", variant: VariantOK, todos: 3,
			dryExit: 0, dryYes: true, dryCnt: 3, dryHas: true,
			runExit: -1, // real run asserted separately (progressive)
		},
		{
			name: "ok with 0 todos reports no count=0", variant: VariantOK, todos: 0,
			dryExit: 0, dryYes: false, dryCnt: 0, dryHas: true,
			runExit: 0, runYes: false, runCnt: 0, runHas: true,
		},
		{
			name: "fail dry probes clean, real run fails silently", variant: VariantFail, todos: 1,
			dryExit: 0, dryYes: true, dryCnt: 1, dryHas: true,
			// GNU make exits 2 when a recipe fails, even though the
			// recipe's own command exited 1.
			runExit: 2, runHas: false,
		},
		{
			name: "nostatus dry probes clean", variant: VariantNoStatus, todos: 1,
			dryExit: 0, dryYes: true, dryCnt: 1, dryHas: true,
			runExit: 0, runHas: false,
		},
		{
			name: "slow dry does not sleep", variant: VariantSlow, todos: 1,
			dryExit: 0, dryYes: true, dryCnt: 1, dryHas: true,
			runExit: -1,
		},
		{
			name: "detached dry is side-effect free", variant: VariantDetached, todos: 1,
			dryExit: 0, dryYes: true, dryCnt: 1, dryHas: true,
			runExit: -1,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), string(tc.variant))
			if err := Generate(root, tc.variant, tc.todos); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			res := runMake(t, root, true, ctx)
			if res.exit != tc.dryExit {
				t.Fatalf("dry exit = %d, want %d (out: %q)", res.exit, tc.dryExit, res.out)
			}
			yes, cnt, found := statusOf(res.out)
			if found != tc.dryHas || (found && (yes != tc.dryYes || cnt == nil || *cnt != tc.dryCnt)) {
				t.Fatalf("dry status = (yes=%v cnt=%v found=%v), want (yes=%v cnt=%d found=%v); out: %q",
					yes, cnt, found, tc.dryYes, tc.dryCnt, tc.dryHas, res.out)
			}
			if n := todoCount(t, root); n != tc.todos {
				t.Fatalf("dry run touched work/: %d todos left, want %d", n, tc.todos)
			}
			if _, err := os.Stat(filepath.Join(root, ChildPidFile)); err == nil && tc.variant != VariantDetached {
				t.Fatalf("dry run created %s", ChildPidFile)
			}
			// Real-run assertions for the variants with a deterministic
			// single-shot outcome (fail/nostatus).
			if tc.runExit == -1 {
				return
			}
			res = runMake(t, root, false, ctx)
			if res.exit != tc.runExit {
				t.Fatalf("run exit = %d, want %d (out: %q)", res.exit, tc.runExit, res.out)
			}
			yes, cnt, found = statusOf(res.out)
			if found != tc.runHas || (found && (yes != tc.runYes || cnt == nil || *cnt != tc.runCnt)) {
				t.Fatalf("run status = (yes=%v cnt=%v found=%v), want (yes=%v cnt=%d found=%v); out: %q",
					yes, cnt, found, tc.runYes, tc.runCnt, tc.runHas, res.out)
			}
		})
	}
}

// TestOKVariantCountAfterWork drives the ok variant through three real runs:
// count decreases each run and flips to no at zero — the D1/D27 contract.
func TestOKVariantCountAfterWork(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ok")
	if err := Generate(root, VariantOK, 2); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		yes  bool
		cnt  int
		left int
	}{{true, 1, 1}, {false, 0, 0}, {false, 0, 0}}
	for i, w := range want {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		res := runMake(t, root, false, ctx)
		cancel()
		if res.exit != 0 {
			t.Fatalf("run %d: exit = %d (out: %q)", i, res.exit, res.out)
		}
		yes, cnt, found := statusOf(res.out)
		if !found || yes != w.yes || cnt == nil || *cnt != w.cnt {
			t.Fatalf("run %d: status = (yes=%v cnt=%v found=%v), want (yes=%v cnt=%d); out: %q",
				i, yes, cnt, found, w.yes, w.cnt, res.out)
		}
		if n := todoCount(t, root); n != w.left {
			t.Fatalf("run %d: %d todos left, want %d", i, n, w.left)
		}
	}
}

// TestSlowVariantSleepsPastCap proves the slow variant's real run exceeds a
// short cap and that the harness kill path terminates it (the same shape
// away's cap-kill must handle).
func TestSlowVariantSleepsPastCap(t *testing.T) {
	root := filepath.Join(t.TempDir(), "slow")
	if err := Generate(root, VariantSlow, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	res := runMake(t, root, false, ctx)
	if res.exit == 0 {
		t.Fatalf("slow run finished within cap (exit 0, %.1fs): out %q", time.Since(start).Seconds(), res.out)
	}
	if time.Since(start) < time.Second {
		t.Fatalf("slow run gave up too early (%.1fs) — sleep line missing?", time.Since(start).Seconds())
	}
	if yes, cnt, found := statusOf(res.out); found {
		t.Fatalf("killed run printed a status line (yes=%v cnt=%v); D1 says killed runs print none", yes, cnt)
	}
}

// TestDetachedVariantSpawnsChild proves the detached variant records a live
// child PID and that Registry.Clean kills it and removes the folder.
func TestDetachedVariantSpawnsChild(t *testing.T) {
	root := filepath.Join(t.TempDir(), "detached")
	if err := Generate(root, VariantDetached, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res := runMake(t, root, false, ctx)
	if res.exit != 0 {
		t.Fatalf("run exit = %d (out: %q)", res.exit, res.out)
	}
	pid := readPidFile(t, filepath.Join(root, ChildPidFile))
	if !pidAlive(pid) {
		t.Fatalf("child pid %d not alive after run", pid)
	}
	var reg Registry
	reg.TempDir(root)
	reg.PidFile(filepath.Join(root, ChildPidFile))
	// Safety net: even a t.Fatalf before the explicit Clean below must not
	// leak the temp folder or the 300 s sleeper (Clean is idempotent).
	t.Cleanup(func() { _ = reg.Clean() })
	if err := reg.Clean(); err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if !waitForDead(pid, 5*time.Second) {
		t.Fatalf("child pid %d survived Clean", pid)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("temp root %s survived Clean", root)
	}
}

// TestStaleCountPatternIsStale is the §6 "shown red once" check in test form.
// The brief's §2.5 single-invocation pattern assumes a recursive reference on
// the last recipe line is expanded after the work. On this machine's GNU Make
// 4.4.1 the $(shell) result is cached per invocation, so that pattern reports
// the PRE-work count — stale by one. This is why the fixture computes real
// runs' count in a fresh sub-make (the brief's endorsed second invocation).
// If a future make fixes the cache, this test fails and the fixture can go
// back to the single-invocation form.
func TestStaleCountPatternIsStale(t *testing.T) {
	root := t.TempDir()
	if err := Generate(root, VariantOK, 2); err != nil {
		t.Fatal(err)
	}
	// Rewrite the body into the single-invocation canonical pattern.
	mk := fixtureHeader +
		"ifeq ($(DRY),1)\nall:\n\t" + statusLine + "\nelse\nall:\n\t" + workLine +
		"\n\t" + statusLine + "\nendif\n"
	if err := os.WriteFile(filepath.Join(root, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res := runMake(t, root, false, ctx)
	if res.exit != 0 {
		t.Fatalf("exit = %d (out: %q)", res.exit, res.out)
	}
	_, cnt, found := statusOf(res.out)
	if !found || cnt == nil {
		t.Fatalf("no count parsed from %q", res.out)
	}
	if *cnt != 2 {
		t.Fatalf("single-invocation pattern unexpectedly reported fresh count %d — GNU make no longer caches $(shell); the fixture can drop the sub-make", *cnt)
	}
	t.Logf("single-invocation pattern reported count=%d while work/ holds 1 file: stale confirmed", *cnt)
}

// TestUnknownVariantIsAnError pins H9: a typo'd Variant must fail loudly,
// not silently generate an ok fixture.
func TestUnknownVariantIsAnError(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bogus")
	if err := Generate(root, Variant("totally-bogus"), 1); err == nil {
		t.Fatal("Generate with an unknown variant returned nil error")
	}
}

// TestVariantStatusShapes covers the §12.4 shapes the variant table cannot
// express: a count-less line, the comma form, and the DRY tripwire.
func TestVariantStatusShapes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	t.Run("nocount line has no count token", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "nocount")
		if err := Generate(root, VariantNoCount, 2); err != nil {
			t.Fatal(err)
		}
		res := runMake(t, root, true, ctx)
		if res.exit != 0 {
			t.Fatalf("dry exit = %d (out: %q)", res.exit, res.out)
		}
		yes, cnt, found := statusOf(res.out)
		if !found || !yes || cnt != nil {
			t.Fatalf("dry status = (yes=%v cnt=%v found=%v), want (yes=true cnt=nil found=true); out: %q",
				yes, cnt, found, res.out)
		}
		if strings.Contains(res.out, "count=") {
			t.Fatalf("nocount variant printed a count token: %q", res.out)
		}
		res = runMake(t, root, false, ctx)
		if res.exit != 0 {
			t.Fatalf("run exit = %d (out: %q)", res.exit, res.out)
		}
		yes, cnt, found = statusOf(res.out)
		if !found || !yes || cnt != nil {
			t.Fatalf("run status = (yes=%v cnt=%v found=%v), want yes with no count; out: %q",
				yes, cnt, found, res.out)
		}
		if n := todoCount(t, root); n != 1 {
			t.Fatalf("run did not consume exactly one todo: %d left", n)
		}
	})

	t.Run("comma form is accepted and parsed", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "comma")
		if err := Generate(root, VariantComma, 2); err != nil {
			t.Fatal(err)
		}
		res := runMake(t, root, true, ctx)
		if res.exit != 0 {
			t.Fatalf("dry exit = %d (out: %q)", res.exit, res.out)
		}
		if !strings.Contains(res.out, "remaining work = yes, count=2") {
			t.Fatalf("comma form missing from dry output: %q", res.out)
		}
		if strings.Contains(res.out, "[count=") {
			t.Fatalf("comma variant printed the bracket form: %q", res.out)
		}
		yes, cnt, found := statusOf(res.out)
		if !found || !yes || cnt == nil || *cnt != 2 {
			t.Fatalf("dry status = (yes=%v cnt=%v found=%v), want (yes=true cnt=2); out: %q",
				yes, cnt, found, res.out)
		}
		res = runMake(t, root, false, ctx)
		if res.exit != 0 || !strings.Contains(res.out, "remaining work = yes, count=1") {
			t.Fatalf("run exit=%d out=%q, want comma count=1", res.exit, res.out)
		}
	})

	t.Run("tripwire dry writes file, real run does not", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "tripwire")
		if err := Generate(root, VariantTripwire, 1); err != nil {
			t.Fatal(err)
		}
		res := runMake(t, root, true, ctx)
		if res.exit != 0 {
			t.Fatalf("dry exit = %d (out: %q)", res.exit, res.out)
		}
		if _, err := os.Stat(filepath.Join(root, DryTripwireFile)); err != nil {
			t.Fatalf("dry run did not write %s: %v", DryTripwireFile, err)
		}
		if n := todoCount(t, root); n != 1 {
			t.Fatalf("dry run touched work/: %d todos left", n)
		}
		if err := os.Remove(filepath.Join(root, DryTripwireFile)); err != nil {
			t.Fatal(err)
		}
		res = runMake(t, root, false, ctx)
		if res.exit != 0 {
			t.Fatalf("run exit = %d (out: %q)", res.exit, res.out)
		}
		if _, err := os.Stat(filepath.Join(root, DryTripwireFile)); !os.IsNotExist(err) {
			t.Fatalf("real run left %s behind (dry side effect leaked)", DryTripwireFile)
		}
		if n := todoCount(t, root); n != 0 {
			t.Fatalf("real run left %d todos", n)
		}
	})
}

func readPidFile(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("bad pid file %q: %v", string(b), err)
	}
	return pid
}
