// Away Team harness — e2e runner (brief §6.1 "verify from the user's seat").
// Author: Mistral Vibe (vibe default), 2026-12-12.
//
// Drives the built away.exe end to end against the dummy Makefile fixture in
// a temp folder: add -> probe (re-add) -> tick-all (fake idle via
// AWAY_FAKE_IDLE=1) -> status -> cancel. Run with plain `go run .` from
// tool/harness. Every away/tick invocation runs with LOCALAPPDATA pointed
// at <tmp>/state, so the store never touches the owner's real state folder
// (H1); the add step asserts the store landed under the temp root.
//
// Exit codes: 0 = all steps passed; 1 = a step failed, or AWAY_EXE was set
// but invalid, or HARNESS_REQUIRE_BINARY=1 and no binary exists. SKIP with
// exit 0 happens only when AWAY_EXE is unset and no binary was found and
// HARNESS_REQUIRE_BINARY is not 1.
//
// Contract assumptions (declared, not yet verifiable while away.exe is
// unbuilt): `away add [--max-run d] <target>` prints the accepted job id;
// `away list --json` emits job objects (array or {jobs:[...]}) with "id" and
// "state"; `away tick-all` honours AWAY_FAKE_IDLE=1 by skipping the real
// idle start gate (it is long-lived per D3, so the runner stops it);
// `away cancel <id-prefix>` accepts a queued job.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// e2eBudget keeps the whole run under the 60 s suite target.
	e2eBudget = 55 * time.Second
	// tickWait is how long the tick step polls for the job to finish.
	tickWait = 25 * time.Second
)

var idRe = regexp.MustCompile(`\b([0-9a-fA-F]{6,})\b`)

// e2eState is the LOCALAPPDATA override every away invocation gets: the
// store must land under the temp root, never in the owner's real
// %LOCALAPPDATA%\away (brief §8 "no test writes to the user's real state
// folder"). Set by main before any step runs.
var e2eState string

func main() {
	start := time.Now()
	exe, explicit := findAway()
	if exe == "" {
		if explicit {
			// H2: a typo'd AWAY_EXE must fail loudly, not SKIP green.
			fmt.Println("FAIL: AWAY_EXE is set but does not point to a readable file: " + os.Getenv("AWAY_EXE"))
			os.Exit(1)
		}
		if os.Getenv("HARNESS_REQUIRE_BINARY") == "1" {
			fmt.Println("FAIL: HARNESS_REQUIRE_BINARY=1 but no away.exe found (looked in ., ./bin, ../bin, ./cmd/away, ../cmd/away)")
			os.Exit(1)
		}
		fmt.Println("SKIP: away.exe not built yet — looked in ., ./bin, ../bin, ./cmd/away, ../cmd/away " +
			"(or set AWAY_EXE). Build it, then re-run: go run .")
		os.Exit(0)
	}
	fmt.Printf("away.exe: %s\n", exe)

	var reg Registry
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("%s%d-e2e", TempPrefix, time.Now().UnixNano()))
	reg.TempDir(tmp)
	defer reg.Clean()

	e2eState = filepath.Join(tmp, "state")
	if err := os.MkdirAll(e2eState, 0o755); err != nil {
		fmt.Printf("FAIL: cannot create state dir: %v\n", err)
		os.Exit(1)
	}

	fail := 0
	step := func(name string, timeout time.Duration, fn func(ctx context.Context) (string, error)) {
		left := e2eBudget - time.Since(start)
		if left <= 0 {
			fmt.Printf("FAIL %s: e2e budget exhausted after %s\n", name, time.Since(start).Round(time.Millisecond))
			fail++
			return
		}
		if timeout > left {
			timeout = left
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		t0 := time.Now()
		detail, err := fn(ctx)
		d := time.Since(t0).Round(time.Millisecond)
		if err != nil {
			fmt.Printf("FAIL %-8s (%6s): %v\n%s", name, d, err, indent(detail))
			fail++
		} else {
			fmt.Printf("PASS %-8s (%6s) %s\n", name, d, detail)
		}
	}
	fixtureDir := filepath.Join(tmp, "job-ok")
	var jobID string

	step("fixture", 5*time.Second, func(ctx context.Context) (string, error) {
		if err := Generate(fixtureDir, VariantOK, 2); err != nil {
			return "", err
		}
		return fixtureDir, nil
	})

	step("add", 20*time.Second, func(ctx context.Context) (string, error) {
		out, err := away(ctx, exe, fixtureDir, nil, "add", "--max-run", "10s", "all")
		if err != nil {
			return out, err
		}
		if err := storeIsUnderTmp(); err != nil {
			return out, err
		}
		id := lastHex(out)
		if id == "" {
			return out, fmt.Errorf("no job id found in add output")
		}
		jobID = id
		return "id=" + jobID, nil
	})

	step("probe", 20*time.Second, func(ctx context.Context) (string, error) {
		// A re-add exercises admission again on an active job (state
		// kept, no duplicate record); under D37 it never runs the job
		// target, only the fixture's cheap `remaining` polling target.
		out, err := away(ctx, exe, fixtureDir, nil, "add", "--max-run", "10s", "all")
		if err != nil {
			return out, err
		}
		if lastHex(out) != jobID {
			return out, fmt.Errorf("re-add produced id %q, want %q", lastHex(out), jobID)
		}
		return "re-probed, id stable", nil
	})

	step("tick", tickWait+15*time.Second, func(ctx context.Context) (string, error) {
		return tickUntilDone(ctx, exe, fixtureDir, jobID)
	})

	step("status", 10*time.Second, func(ctx context.Context) (string, error) {
		out, err := away(ctx, exe, fixtureDir, nil, "status")
		return firstLines(out, 3), err
	})

	step("cancel", 20*time.Second, func(ctx context.Context) (string, error) {
		// A distinct queued job: a fresh fixture folder yields a different id.
		other := filepath.Join(tmp, "job-slow")
		if err := Generate(other, VariantSlow, 1); err != nil {
			return "", err
		}
		out2, err := away(ctx, exe, other, nil, "add", "--max-run", "10s", "all")
		if err != nil {
			return out2, err
		}
		otherID := lastHex(out2)
		if otherID == "" || otherID == jobID {
			return out2, fmt.Errorf("expected a distinct second job id, got %q", otherID)
		}
		out3, err := away(ctx, exe, other, nil, "cancel", otherID[:6])
		if err != nil {
			return out3, err
		}
		state, err := stateOf(ctx, exe, other, otherID)
		if err != nil {
			return "", err
		}
		if state != "cancelled" {
			return "", fmt.Errorf("job %s state = %q after cancel, want \"cancelled\"", otherID, state)
		}
		return "id=" + otherID + " -> cancelled", nil
	})

	if fail > 0 {
		fmt.Printf("\nE2E: %d step(s) FAILED, total %s\n", fail, time.Since(start).Round(time.Millisecond))
		os.Exit(1)
	}
	fmt.Printf("\nE2E: all steps passed, total %s\n", time.Since(start).Round(time.Millisecond))
}

// findAway locates the built binary: AWAY_EXE first, then the usual build
// outputs relative to the current directory. The bool reports whether
// AWAY_EXE was explicitly set: an explicitly set but invalid path is a hard
// failure upstream, not a SKIP.
func findAway() (string, bool) {
	if p := os.Getenv("AWAY_EXE"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
		return "", true
	}
	for _, p := range []string{
		"away.exe", filepath.Join("bin", "away.exe"),
		filepath.Join("..", "bin", "away.exe"),
		filepath.Join("cmd", "away", "away.exe"),
		filepath.Join("..", "cmd", "away", "away.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, false
		}
	}
	return "", false
}

// storeIsUnderTmp verifies the away store landed under the temp root, not
// in the owner's real %LOCALAPPDATA% (H1). The state dir must be non-empty
// after a successful add, and every file it gained must sit inside it.
func storeIsUnderTmp() error {
	if e2eState == "" {
		return fmt.Errorf("state dir not configured")
	}
	found := 0
	err := filepath.WalkDir(e2eState, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			found++
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("walking state dir %s: %w", e2eState, err)
	}
	if found == 0 {
		return fmt.Errorf("no store files under %s after add — store did not land under the temp root", e2eState)
	}
	return nil
}

// away runs one away.exe invocation in dir with extra environment. Every
// invocation gets LOCALAPPDATA pointed at the temp state dir (H1).
func away(ctx context.Context, exe, dir string, extraEnv []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), stateEnv()...), extraEnv...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	if err != nil {
		return buf.String(), fmt.Errorf("away %s: %w", strings.Join(args, " "), err)
	}
	return buf.String(), nil
}

// stateEnv returns the LOCALAPPDATA override for child away processes.
func stateEnv() []string {
	if e2eState == "" {
		return nil
	}
	return []string{"LOCALAPPDATA=" + e2eState}
}

// listJSON runs `away list --json` and decodes ids/states tolerantly.
func listJSON(ctx context.Context, exe, dir string) ([]map[string]any, error) {
	out, err := away(ctx, exe, dir, nil, "list", "--json")
	if err != nil {
		return nil, err
	}
	var arr []map[string]any
	if e := json.Unmarshal([]byte(out), &arr); e == nil {
		return arr, nil
	}
	var wrap struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if e := json.Unmarshal([]byte(out), &wrap); e == nil {
		return wrap.Jobs, nil
	}
	return nil, fmt.Errorf("unparseable list --json output: %.200s", out)
}

func stateOf(ctx context.Context, exe, dir, id string) (string, error) {
	jobs, err := listJSON(ctx, exe, dir)
	if err != nil {
		return "", err
	}
	for _, j := range jobs {
		if fmt.Sprint(j["id"]) == id {
			return fmt.Sprint(j["state"]), nil
		}
	}
	return "", fmt.Errorf("job %s not in list --json (%d records)", id, len(jobs))
}

// tickUntilDone starts the long-lived tick-all session with fake idle, waits
// for the job to reach done, then stops the session.
func tickUntilDone(ctx context.Context, exe, dir, jobID string) (string, error) {
	tick := exec.CommandContext(ctx, exe, "tick-all")
	tick.Dir = dir
	tick.Env = append(append(os.Environ(), stateEnv()...), "AWAY_FAKE_IDLE=1")
	var tickOut bytes.Buffer
	tick.Stdout, tick.Stderr = &tickOut, &tickOut
	if err := tick.Start(); err != nil {
		return tickOut.String(), fmt.Errorf("tick-all start: %w", err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = tick.Process.Kill()
			_, _ = tick.Process.Wait()
		}
	}()
	deadline := time.Now().Add(tickWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return tickOut.String(), fmt.Errorf("budget expired waiting for done: %w", ctx.Err())
		}
		state, err := stateOf(ctx, exe, dir, jobID)
		if err == nil && state == "done" {
			stopped = true
			_ = tick.Process.Kill()
			_, _ = tick.Process.Wait()
			return "job " + jobID + " -> done", nil
		}
		time.Sleep(time.Second)
	}
	return tickOut.String(), fmt.Errorf("job %s not done after %s", jobID, tickWait)
}

func lastHex(out string) string {
	m := idRe.FindAllStringSubmatch(out, -1)
	if len(m) == 0 {
		return ""
	}
	return strings.ToLower(m[len(m)-1][1])
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "...")
	}
	return strings.Join(lines, "\n")
}

func indent(s string) string {
	if s == "" {
		return ""
	}
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ") + "\n"
}
