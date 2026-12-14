package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// fakeMakePath prepends the dir holding the runner package's fakemake, built
// as "make", to PATH, so admission's target check and
// remaining-seeding run all run against it. Behaviour is driven per test
// through environment variables (see the fakemake header).
func fakeMakePath(t *testing.T) {
	t.Helper()
	bin := buildFake(t, "make", "away/internal/runner/testdata/fakemake")
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeBin builds (or reuses a cached) fakemake stand-in. The build happens
// once per package run; the result is cached on disk so subsequent runs
// (and other packages) reuse it when the source is unchanged. make clean
// removes the cache. FAKEMAKE_BIN overrides everything.
var fakeBin struct {
	sync.Once
	path string
	err  error
}

func buildFake(t *testing.T, name, pkg string) string {
	t.Helper()
	fakeBin.Do(func() {
		fakeBin.path, fakeBin.err = cachedFakemake(name, pkg, fakemakeSrcDir(name, pkg))
	})
	if fakeBin.err != nil {
		t.Fatalf("build fakemake: %v", fakeBin.err)
	}
	return fakeBin.path
}

// fakemakeSrcDir resolves the source directory for a fakemake package.
func fakemakeSrcDir(name, pkg string) string {
	if name == "make" {
		return filepath.Join("..", "runner", "testdata", "fakemake")
	}
	return filepath.Join("testdata", "fakemake")
}

// cachedFakemake returns a path to a fakemake binary, building only when the
// cache is missing or stale. Keeps at most 4 cached versions.
func cachedFakemake(name, pkg, srcDir string) (string, error) {
	if v := os.Getenv("FAKEMAKE_BIN"); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v, nil
		}
	}
	root := filepath.Join(os.TempDir(), "nvimos-fakemake-cache")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	hash, err := hashDir(srcDir)
	if err != nil {
		return "", err
	}
	key := name + "-" + hash
	dir := filepath.Join(root, key)
	bin := filepath.Join(dir, name)
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if _, err := os.Stat(bin); err == nil {
		// touch for LRU
		now := time.Now()
		_ = os.Chtimes(dir, now, now)
		pruneFakemakeCache(root, 4)
		return bin, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out, err := exec.Command("go", "build", "-o", bin, pkg).CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("%v\n%s", err, out)
	}
	pruneFakemakeCache(root, 4)
	return bin, nil
}

func hashDir(dir string) (string, error) {
	h := 0
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		h = h*31 + int(info.Size())
		h = h*31 + int(info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h), nil
}

func pruneFakemakeCache(root string, keep int) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	type item struct {
		name string
		time time.Time
	}
	var items []item
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{e.Name(), info.ModTime()})
	}
	if len(items) <= keep {
		return
	}
	// sort oldest first
	// simple sort
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].time.Before(items[i].time) {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	for i := 0; i < len(items)-keep; i++ {
		_ = os.RemoveAll(filepath.Join(root, items[i].name))
	}
}

func TestMain(m *testing.M) {
	code := m.Run()
	os.Exit(code)
}

// admitFixture chdirs into a fresh folder (away always runs in the job
// folder) and returns the store pointing at a temp state dir.
func admitFixture(t *testing.T) *store.Store {
	t.Helper()
	fakeMakePath(t)
	chdir(t, t.TempDir())
	return &store.Store{Dir: t.TempDir()}
}

// chdir changes the process working directory for the test (go 1.23 has no
// t.Chdir) and restores it at cleanup.
func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// setFakeEnv configures the fakemake for the whole admission sequence.
func setFakeEnv(t *testing.T, kv ...string) {
	t.Helper()
	for i := 0; i < len(kv); i += 2 {
		t.Setenv(kv[i], kv[i+1])
	}
}

// unsetFakeEnv removes a fakemake env var (t.Setenv cannot unset).
func unsetFakeEnv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			os.Setenv(key, old)
		}
	})
}

func writeMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeRemainingMakefile writes a Makefile whose literal, variable-free
// `remaining` rule satisfies the D37 step 2 scan (the seeding run itself is
// stubbed per test).
func writeRemainingMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n\nremaining:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeResumeMakefile writes a Makefile satisfying the resume contract:
// literal, variable-free `away-resume` and `away-remaining` rules.
func writeResumeMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n\naway-resume:\n\t@echo hi\n\naway-remaining:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// insertJob writes a job record straight into the store (used to stage
// pre-existing away-resume jobs for the duplicate guard).
func insertJob(t *testing.T, st *store.Store, j job.Job) {
	t.Helper()
	if _, _, err := st.Add(j); err != nil {
		t.Fatal(err)
	}
}

func runMain(cfg Config, args ...string) (int, bytes.Buffer, bytes.Buffer) {
	var out, errw bytes.Buffer
	cfg.Args = args
	cfg.Stdout, cfg.Stderr = &out, &errw
	code := Main(cfg)
	return code, out, errw
}

// stubRemaining replaces the remaining-seeding runner for one test
// (restored after).
func stubRemaining(t *testing.T, fn func(ctx context.Context, opts runner.Options) (runner.RunResult, error)) {
	t.Helper()
	old := remainingRun
	remainingRun = fn
	t.Cleanup(func() { remainingRun = old })
}

