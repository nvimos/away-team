// Tests for `away list --id <id>` (TASK-347): restrict every list form
// to one job, selected by exact id or unique prefix.
package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestListIDVerboseShowsOnlyOneJob(t *testing.T) {
	t.Parallel()
	st, full, bare := seedListV(t)
	writeListVLog(t, st.Dir, full.ID)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list", "-v", "--id", full.ID)
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	if !strings.Contains(got, "id: "+full.ID) || strings.Contains(got, "id: "+bare.ID) {
		t.Fatalf("listing should contain only %s:\n%s", full.ID, got)
	}
	for _, want := range []string{"created:", "last run:", "remaining: 7"} {
		if !strings.Contains(got, want) {
			t.Errorf("verbose output missing %q:\n%s", want, got)
		}
	}
}

func TestListIDPlainAndPrefix(t *testing.T) {
	t.Parallel()
	st, full, bare := seedListV(t)
	// A short prefix is either unique (only full is listed) or ambiguous
	// (error naming the ambiguity); never a silent multi-job listing.
	prefix := full.ID[:1]
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list", "--id", prefix)
	switch code {
	case ExitOK:
		if !strings.Contains(out.String(), "id: "+full.ID) || strings.Contains(out.String(), "id: "+bare.ID) {
			t.Fatalf("prefix %q should list only %s:\n%s", prefix, full.ID, out.String())
		}
	case ExitRejected:
		if !strings.Contains(errw.String(), "ambiguous id prefix") {
			t.Fatalf("prefix %q rejected with unexpected error %q", prefix, errw.String())
		}
	default:
		t.Fatalf("prefix %q exit = %d (stderr %s)", prefix, code, errw.String())
	}
	code, out, errw = runMain(Config{StateDir: st.Dir}, "list", "--id", full.ID)
	if code != ExitOK {
		t.Fatalf("plain exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "id: "+full.ID) || strings.Contains(out.String(), "id: "+bare.ID) {
		t.Fatalf("plain listing should contain only %s:\n%s", full.ID, out.String())
	}
	if strings.Contains(out.String(), "created:") {
		t.Errorf("plain list must not include verbose lines:\n%s", out.String())
	}
}

func TestListIDJSONAndTable(t *testing.T) {
	t.Parallel()
	st, full, bare := seedListV(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list", "--json", "--id", full.ID)
	if code != ExitOK {
		t.Fatalf("json exit = %d (stderr %s)", code, errw.String())
	}
	var got []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("bad json: %v\n%s", err, out.String())
	}
	if len(got) != 1 || got[0].ID != full.ID {
		t.Fatalf("json ids = %v, want only %s", got, full.ID)
	}
	code, out, errw = runMain(Config{StateDir: st.Dir}, "list", "-t", "--id", full.ID)
	if code != ExitOK {
		t.Fatalf("table exit = %d (stderr %s)", code, errw.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], full.ID) || strings.Contains(lines[1], bare.ID) {
		t.Fatalf("table should have header + only %s:\n%s", full.ID, out.String())
	}
}

func TestListIDUnknownIsError(t *testing.T) {
	t.Parallel()
	st, _, _ := seedListV(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "list", "--id", "zzzz")
	if code != ExitRejected {
		t.Fatalf("unknown id exit = %d, want %d", code, ExitRejected)
	}
	if !strings.Contains(errw.String(), "no job with id") {
		t.Errorf("stderr = %q, want no-job error", errw.String())
	}
	code, _, errw = runMain(Config{StateDir: st.Dir}, "list", "--id", "")
	if code != ExitUsage {
		t.Fatalf("empty id exit = %d, want %d (stderr %q)", code, ExitUsage, errw.String())
	}
}

func TestListIDHelpAndCompletion(t *testing.T) {
	t.Parallel()
	st, _, _ := seedListV(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list", "--help")
	if code != ExitOK || !strings.Contains(out.String(), "--id <id>") {
		t.Errorf("list help missing --id:\n%s", out.String())
	}
	code, out, _ = runMain(Config{StateDir: st.Dir}, "__complete", "list", "")
	if code != ExitOK || !strings.Contains(out.String(), "--id\n") {
		t.Errorf("list completion missing --id:\n%s", out.String())
	}
}
