package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"away/internal/terminate"
)

func fakeMake(t *testing.T) string {
	t.Helper()
	return buildFake(t, "fakemake", "./testdata/fakemake")
}

// fakeBin builds (or reuses a cached) fakemake stand-in.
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

func fakemakeSrcDir(name, pkg string) string {
	return filepath.Join("testdata", "fakemake")
}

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

func iptr(n int) *int { return &n }

func TestRun(t *testing.T) {
	bin := fakeMake(t)
	base := func(extra []string) Options {
		// Full environment plus overrides: a Windows child without
		// SystemRoot hangs at startup, and PATH must reach the child.
		return Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), extra...)}
	}

	tests := []struct {
		name     string
		opts     Options
		wantRem  string
		wantCnt  *int
		wantExit int
	}{
		{
			name: "yes with count",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=remaining work = yes count=3"}
				return o
			}(),
			wantRem:  "yes",
			wantCnt:  iptr(3),
			wantExit: 0,
		},
		{
			name:     "countless line",
			opts:     base(nil),
			wantRem:  "unknown",
			wantCnt:  nil,
			wantExit: 0,
		},
		{
			name: "last matching line wins",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=no count=1|REMAINING WORK = YES Count=42"}
				return o
			}(),
			wantRem:  "yes",
			wantCnt:  iptr(42),
			wantExit: 0,
		},
		{
			name: "case and whitespace tolerant",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=  Remaining WORK  =  No count=7  "}
				return o
			}(),
			wantRem:  "no",
			wantCnt:  iptr(7),
			wantExit: 0,
		},
		{
			name: "bracket count form accepted",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=remaining work = maybe|remaining work = yes [count=9]"}
				return o
			}(),
			wantRem:  "yes",
			wantCnt:  iptr(9),
			wantExit: 0,
		},
		{
			name: "comma count form accepted",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=remaining work = no, count=5"}
				return o
			}(),
			wantRem:  "no",
			wantCnt:  iptr(5),
			wantExit: 0,
		},
		{
			name: "spaces around count equals accepted",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=Remaining Work = YES count = 6"}
				return o
			}(),
			wantRem:  "yes",
			wantCnt:  iptr(6),
			wantExit: 0,
		},
		{
			name: "nonzero exit still parses",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=remaining work = no count=0", "FAKE_EXIT=2"}
				return o
			}(),
			wantRem:  "no",
			wantCnt:  iptr(0),
			wantExit: 2,
		},
		{
			name: "stderr captured with stdout",
			opts: func() Options {
				o := base(nil)
				o.Env = []string{"FAKE_LINES=remaining work = yes", "FAKE_STDERR=make: warning"}
				return o
			}(),
			wantRem:  "yes",
			wantCnt:  nil,
			wantExit: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Run(context.Background(), tc.opts)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if res.ExitCode != tc.wantExit {
				t.Errorf("exit = %d, want %d", res.ExitCode, tc.wantExit)
			}
			if res.Remaining != tc.wantRem {
				t.Errorf("remaining = %q, want %q", res.Remaining, tc.wantRem)
			}
			if (res.Count == nil) != (tc.wantCnt == nil) ||
				(res.Count != nil && *res.Count != *tc.wantCnt) {
				t.Errorf("count = %v, want %v", res.Count, tc.wantCnt)
			}
			if res.Killed {
				t.Errorf("Killed = true, want false")
			}
			if res.KilledBy != "" {
				t.Errorf("KilledBy = %q, want empty", res.KilledBy)
			}
		})
	}

	t.Run("probe appends DRY=1 to args", func(t *testing.T) {
		o := base(nil)
		o.Probe = true
		o.Env = append(os.Environ(), "FAKE_SHOWARGS=1")
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(res.Tail) == 0 || !strings.HasSuffix(res.Tail[0], "all DRY=1") {
			t.Errorf("args line = %v, want suffix `all DRY=1`", res.Tail)
		}
	})

	t.Run("make env stripped (D7)", func(t *testing.T) {
		o := base([]string{"MFLAGS=-j8", "FAKE_SHOWENV=1"})
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(res.Tail) == 0 || res.Tail[0] != "MAKEFLAGS " {
			t.Errorf("MAKEFLAGS = %q, want empty (stripped)", res.Tail)
		}
	})

	t.Run("tail keeps last 10 lines", func(t *testing.T) {
		var lines []string
		for i := 1; i <= 15; i++ {
			lines = append(lines, "line"+strconv.Itoa(i))
		}
		o := base(nil)
		o.Env = []string{"FAKE_LINES=" + strings.Join(lines, "|")}
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(res.Tail) != 10 {
			t.Fatalf("tail len = %d, want 10", len(res.Tail))
		}
		if res.Tail[0] != "line6" || res.Tail[9] != "line15" {
			t.Errorf("tail = %v", res.Tail)
		}
	})
}

func TestRunCap(t *testing.T) {
	bin := fakeMake(t)

	t.Run("cap kills the tree", func(t *testing.T) {
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_SLEEP=30", "FAKE_SPAWN=1"),
			Cap: 400 * time.Millisecond}
		start := time.Now()
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !res.Killed || res.KilledBy != KilledByCap {
			t.Errorf("Killed/KilledBy = %v/%q, want true/cap", res.Killed, res.KilledBy)
		}
		// Windows taskkill /F reports exit code 1, POSIX kill -1; both mean
		// "away ended it", so only nonzero-ness is asserted here.
		if res.ExitCode == 0 {
			t.Errorf("exit = 0, want nonzero for a killed run")
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("run took %v, tree kill did not unblock Wait", d)
		}
		if res.Remaining != "unknown" {
			t.Errorf("remaining = %q, want unknown (no status line printed)", res.Remaining)
		}
	})

	// The child heartbeat ticks every 50ms while it lives; after a cap
	// kill the file must stop growing. A surviving grandchild fails this.
	t.Run("cap kills spawned child (heartbeat stops)", func(t *testing.T) {
		hb := filepath.Join(t.TempDir(), "hb.txt")
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_SLEEP=30", "FAKE_SPAWN=1", "FAKE_HEARTBEAT="+hb),
			Cap: 600 * time.Millisecond}
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !res.Killed || res.KilledBy != KilledByCap {
			t.Fatalf("Killed/KilledBy = %v/%q, want true/cap", res.Killed, res.KilledBy)
		}
		childSize := func() int64 {
			fi, err := os.Stat(hb)
			if err != nil {
				t.Fatalf("heartbeat file: %v (child never ticked?)", err)
			}
			return fi.Size()
		}
		// Let any tick from a child still dying at Run's return land,
		// then require silence: a survivor ticks every 50ms.
		time.Sleep(400 * time.Millisecond)
		before := childSize()
		if before == 0 {
			t.Fatal("heartbeat empty: spawned child never ran")
		}
		time.Sleep(700 * time.Millisecond)
		if after := childSize(); after != before {
			t.Fatalf("grandchild survived the cap kill: heartbeat grew %d -> %d bytes", before, after)
		}
	})

	t.Run("no cap runs to completion", func(t *testing.T) {
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_SLEEP=1")}
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Killed {
			t.Errorf("Killed = true, want false")
		}
		if res.ExitCode != 0 {
			t.Errorf("exit = %d, want 0", res.ExitCode)
		}
	})

	t.Run("caller cancel kills", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_SLEEP=30")}
		go func() {
			time.Sleep(200 * time.Millisecond)
			cancel()
		}()
		res, err := Run(ctx, o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !res.Killed || res.KilledBy != KilledByCancel {
			t.Errorf("Killed/KilledBy = %v/%q, want true/cancel", res.Killed, res.KilledBy)
		}
	})

	t.Run("missing make binary errors", func(t *testing.T) {
		o := Options{Dir: ".", MakeBin: filepath.Join(t.TempDir(), "no-such-make-xyz"), Target: "all"}
		_, err := Run(context.Background(), o)
		if err == nil {
			t.Fatal("Run: want error for missing binary")
		}
	})
}

func TestJobRunnerAdapter(t *testing.T) {
	bin := fakeMake(t)
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_LINES=remaining work = yes count=4")}
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Remaining != "yes" || res.Count == nil || *res.Count != 4 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestStatusLineRegexDirect(t *testing.T) {
	cases := []struct {
		line  string
		match bool
		rem   string
		count *int
	}{
		{"remaining work = yes", true, "yes", nil},
		{"remaining work = no", true, "no", nil},
		{"remaining work = yes count=3", true, "yes", iptr(3)},
		{"remaining work = yes [count=9]", true, "yes", iptr(9)},
		{"remaining work = no, count=4", true, "no", iptr(4)},
		{"remaining work = yes count = 12", true, "yes", iptr(12)},
		{"REMAINING WORK = NO [COUNT=2]", true, "no", iptr(2)},
		{"  REMAINING WORK = NO  ", true, "no", nil},
		{"remaining work= yes count=12", true, "yes", iptr(12)},
		{"remaining work =", false, "", nil},
		{"remaining work = maybe", false, "", nil},
		{"x remaining work = yes", false, "", nil},
		{"remaining work = yes extra", false, "", nil},
	}
	for _, c := range cases {
		m := statusLineRe.FindStringSubmatch(c.line)
		if (m != nil) != c.match {
			t.Errorf("%q: match = %v, want %v", c.line, m != nil, c.match)
			continue
		}
		if !c.match {
			continue
		}
		if strings.ToLower(m[1]) != c.rem {
			t.Errorf("%q: rem = %q, want %q", c.line, m[1], c.rem)
		}
		var got *int
		if m[2] != "" {
			n, _ := strconv.Atoi(m[2])
			got = &n
		}
		if (got == nil) != (c.count == nil) || (got != nil && *got != *c.count) {
			t.Errorf("%q: count = %v, want %v", c.line, got, c.count)
		}
	}
}

// TestRunBoundedCapture proves a verbose run cannot grow retained output
// without bound (F7): 8000 flood lines after an early status line still
// parse the status (tracked while streaming) and tail the flood's end.
func TestRunBoundedCapture(t *testing.T) {
	bin := fakeMake(t)
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(),
			"FAKE_LINES=remaining work = yes count=2",
			"FAKE_FLOOD=8000")}
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Remaining != "yes" || res.Count == nil || *res.Count != 2 {
		t.Fatalf("remaining/count = %q/%v, want yes/2 (status scrolled out of ring but tracked)", res.Remaining, res.Count)
	}
	if len(res.Tail) != 10 || !strings.HasPrefix(res.Tail[9], "flood line 8000") {
		t.Fatalf("tail = %v, want last flood line", res.Tail)
	}
}

// recordingKiller is a fake treeKiller for the watcher tests: it records
// every kill attempt (its call count after Run returns is the stale-kill
// proof), optionally delays to widen the completion-vs-kill race window,
// and optionally fails to exercise the never-fabricate path (F4).
type recordingKiller struct {
	calls atomic.Int32
	delay time.Duration
	err   error
}

func (k *recordingKiller) Kill(id procIdentity) error {
	k.calls.Add(1)
	if k.delay > 0 {
		time.Sleep(k.delay)
	}
	return k.err
}

func swapKiller(t *testing.T, k treeKiller) {
	t.Helper()
	old := defaultKiller
	defaultKiller = k
	t.Cleanup(func() { defaultKiller = old })
}

// TestRunNoKillAfterCompletion is the F1 regression test: the old watcher
// stayed armed on the caller's context (uncapped) or fired from the
// deferred cancel (capped), so cancelling after a normal completion
// taskkilled a long-dead PID. Both shapes must now record zero kills.
func TestRunNoKillAfterCompletion(t *testing.T) {
	bin := fakeMake(t)
	fake := &recordingKiller{}
	swapKiller(t, fake)

	t.Run("uncapped: cancel after completion does not kill", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_LINES=remaining work = yes count=1")}
		res, err := Run(ctx, o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Killed {
			t.Fatal("Killed = true on a normal completion")
		}
		cancel() // a leaked watcher would fire right here
		time.Sleep(200 * time.Millisecond)
		if n := fake.calls.Load(); n != 0 {
			t.Fatalf("killer called %d times after completion, want 0 (stale-PID kill)", n)
		}
	})

	t.Run("capped: completion before deadline does not kill", func(t *testing.T) {
		fake.calls.Store(0)
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_LINES=remaining work = no count=0"),
			Cap: 30 * time.Second}
		res, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Killed {
			t.Fatal("Killed = true on a normal completion")
		}
		// The old code's deferred cancel fired the watcher after Run
		// had already returned its result copy.
		time.Sleep(200 * time.Millisecond)
		if n := fake.calls.Load(); n != 0 {
			t.Fatalf("killer called %d times after completion, want 0 (post-return kill)", n)
		}
	})
}

// TestRunKillFailureNotFabricated moved to race_slow_test.go (slow tag).

// orderKiller records whether the pre-kill flush already ran when the
// tree kill fired (TASK-317 flush-before-kill staging).
type orderKiller struct {
	rec       *recordingKiller
	flushSeen *atomic.Bool
	sawFlush  atomic.Bool
}

func (k *orderKiller) Kill(id procIdentity) error {
	k.sawFlush.Store(k.flushSeen.Load())
	return k.rec.Kill(id)
}

// TestPreKillFlushRunsBeforeTreeKill pins the staging: the watcher's
// PreKillFlush hook runs before the killer fires, and an abort-cause
// context reports res.Aborted.
func TestPreKillFlushRunsBeforeTreeKill(t *testing.T) {
	bin := fakeMake(t)
	flushed := &atomic.Bool{}
	// The recording killer fails on purpose: the watcher then
	// direct-kills the leader to unblock Wait (a succeeding fake
	// would leave the 30 s sleeper running — it kills nothing).
	killer := &orderKiller{rec: &recordingKiller{err: errors.New("boom")}, flushSeen: flushed}
	swapKiller(t, killer)

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env:          append(os.Environ(), "FAKE_SLEEP=30"),
		PreKillFlush: func() { flushed.Store(true) }}
	time.AfterFunc(300*time.Millisecond, func() { cancel(terminate.ErrTerminate) })
	res, err := Run(ctx, o)
	if !errors.Is(err, ErrKillFailed) {
		t.Fatalf("err = %v, want ErrKillFailed (failing recording killer)", err)
	}
	if !killer.sawFlush.Load() {
		t.Fatal("tree kill fired before the pre-kill flush hook ran")
	}
	if res.Aborted != "terminate" {
		t.Fatalf("Aborted = %q, want terminate", res.Aborted)
	}
	if !errors.Is(context.Cause(ctx), terminate.ErrTerminate) {
		t.Fatalf("cause = %v, want ErrTerminate", context.Cause(ctx))
	}
}
