package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"away/internal/job"
	"away/internal/pathutil"
	"away/internal/runlock"
	"away/internal/store"
)

// linkedFolder is a folder and a junction to it.
func linkedFolder(t *testing.T) (real, link string) {
	t.Helper()
	base := pathutil.Resolve(t.TempDir())
	real, link = filepath.Join(base, "real"), filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, real).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v: %s", err, out)
	}
	return real, link
}

func TestOneFolderByTwoLinksIsOneJob(t *testing.T) {
	t.Parallel()
	real, link := linkedFolder(t)
	st := &store.Store{Dir: t.TempDir()}
	first, added, err := st.Add(job.Job{Dir: link, Target: "build"})
	if err != nil || !added {
		t.Fatalf("add: %v, added %v", err, added)
	}
	if first.Dir != real || first.ShownDir != link {
		t.Errorf("dir %s shown %s, want %s and %s", first.Dir, first.ShownDir, real, link)
	}
	second, added, err := st.Add(job.Job{Dir: real, Target: "build"})
	if err != nil || added || second.ID != first.ID {
		t.Errorf("again by the real path: id %s added %v err %v, want %s", second.ID, added, err, first.ID)
	}
	if second.ShownDir != link {
		t.Errorf("shown dir changed to %s", second.ShownDir)
	}
	if a, b := runlock.Name(link), runlock.Name(real); a != b {
		t.Errorf("two locks for one folder: %s, %s", a, b)
	}
	jobs, _ := st.Load()
	for _, dir := range []string{real, link} {
		if n := len(jobsInDir(jobs, dir)); n != 1 {
			t.Errorf("jobs in %s: %d, want 1", dir, n)
		}
	}
	code, _, errw := mainArgs(Config{StateDir: st.Dir}, "cancel", link, "build")
	if code != ExitOK {
		t.Errorf("cancel by the link: exit %d, %s", code, errw)
	}
}

// A record from before links were resolved keeps its id when added again.
func TestOldRecordByLinkKeepsItsID(t *testing.T) {
	t.Parallel()
	real, link := linkedFolder(t)
	st := &store.Store{Dir: t.TempDir()}
	if err := st.Save([]job.Job{{ID: "old", Dir: link, Target: "build", Vars: map[string]string{}, State: job.StateActive}}); err != nil {
		t.Fatal(err)
	}
	got, added, err := st.Add(job.Job{Dir: real, Target: "build"})
	if err != nil || added || got.ID != "old" {
		t.Fatalf("id %s added %v err %v", got.ID, added, err)
	}
	if got.Dir != real || got.ShownDir != link {
		t.Errorf("dir %s shown %s", got.Dir, got.ShownDir)
	}
}
