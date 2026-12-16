package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAwayRemainingSkipsBlockedAndLaterMilestones pins TASK-383: make
// away-remaining skips blocked boxes and boxes whose backlog milestone
// due date is after the active milestone, using a temp away-tasks.md.
func TestAwayRemainingSkipsBlockedAndLaterMilestones(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh on PATH: %v", err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "tool", "away-remaining.sh")
	meta := t.TempDir()
	writeFile := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(filepath.Join(meta, "backlog", "milestones", "m-0 - release26.md"),
		"---\nid: m-0\ndue_date: \"2026-12-28\"\n---\n")
	writeFile(filepath.Join(meta, "backlog", "milestones", "m-3 - q1-2027.md"),
		"---\nid: m-3\ndue_date: \"2027-03-31\"\n---\n")
	writeFile(filepath.Join(meta, "backlog", "tasks", "task-378 - active.md"),
		"---\nid: TASK-378\nmilestone_id: m-0\n---\n")
	writeFile(filepath.Join(meta, "backlog", "tasks", "task-344 - later.md"),
		"---\nid: TASK-344\nmilestone_id: m-3\n---\n")

	tasks := filepath.Join(t.TempDir(), "away-tasks.md")
	run := func(content string) string {
		t.Helper()
		writeFile(tasks, content)
		cmd := exec.Command("sh", script,
			filepath.ToSlash(tasks),
			filepath.ToSlash(meta),
			"m-0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("away-remaining: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	got := run(strings.Join([]string{
		"- [ ] active task TASK-378",
		"- [ ] blocked task TASK-380 (blocked: question)",
		"- [ ] later milestone task TASK-344 (Q1 2027)",
		"- [x] ticked task TASK-377",
	}, "\n") + "\n")
	if want := "remaining work = yes [count=1]"; got != want {
		t.Fatalf("mixed tasks = %q, want %q", got, want)
	}

	got = run("- [ ] later milestone task TASK-344 (Q1 2027)\n")
	if want := "remaining work = no [count=0]"; got != want {
		t.Fatalf("only TASK-344 = %q, want %q", got, want)
	}

	got = run("- [ ] blocked task TASK-380 (blocked: question)\n")
	if want := "remaining work = no [count=0]"; got != want {
		t.Fatalf("only blocked = %q, want %q", got, want)
	}
}
