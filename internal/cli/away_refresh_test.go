package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAwayRefreshOnlyAwayProposals pins TASK-385: away-refresh ignores
// non-away proposals and never re-adds an away proposal whose box is
// already in away-tasks.md (ticked or unticked).
func TestAwayRefreshOnlyAwayProposals(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh on PATH: %v", err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "tool", "away-refresh.sh")
	work := t.TempDir()
	changes := filepath.Join(work, "openspec", "changes")
	writeFile := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(filepath.Join(changes, "away-new", "proposal.md"), "Status: Approved\n")
	writeFile(filepath.Join(changes, "away-listed", "proposal.md"), "Status: Approved\n")
	writeFile(filepath.Join(changes, "away-ticked", "proposal.md"), "Status: Approved\n")
	writeFile(filepath.Join(changes, "ops-foreign", "proposal.md"), "Status: Approved\n")
	tasks := filepath.Join(work, "away-tasks.md")
	original := strings.Join([]string{
		"# tasks",
		"- [ ] Existing open (openspec: away-listed, 1/2).",
		"- [x] Existing ticked (openspec: away-ticked, 2/2).",
		"",
	}, "\n")
	writeFile(tasks, original)

	cmd := exec.Command("sh", script, filepath.ToSlash(changes), filepath.ToSlash(tasks))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("away-refresh: %v\n%s", err, out)
	}
	data, err := os.ReadFile(tasks)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, "Implement away-new (openspec:") {
		t.Fatalf("away-new was not appended:\n%s", got)
	}
	if strings.Contains(got, "Implement ops-foreign") || strings.Contains(got, "ops-foreign/proposal.md") {
		t.Fatalf("non-away proposal was appended:\n%s", got)
	}
	for _, name := range []string{"away-listed", "away-ticked"} {
		if strings.Contains(got, "Implement "+name+" ") {
			t.Fatalf("already-listed proposal %s was appended again:\n%s", name, got)
		}
	}
	if strings.Count(got, "Implement away-new ") != 1 {
		t.Fatalf("away-new added %d times:\n%s", strings.Count(got, "Implement away-new "), got)
	}
	if !strings.HasPrefix(got, original) {
		t.Fatalf("existing tasks changed:\n%s", got)
	}
}
