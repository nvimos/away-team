package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeMake builds the fakemake stand-in once per test binary.
func fakeMake(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "fakemake")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "./testdata/fakemake")
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build fakemake: %v\n%s", err, out)
	}
	return bin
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

// TestRunWaitDelay proves the ErrWaitDelay path preserves the leader's
// true exit code (F6): the parent exits 3 immediately while a spawned
// child inherits the output pipe and holds it past WaitDelay. The old
// code returned ExitCode -1 from this path.
func TestRunWaitDelay(t *testing.T) {
	bin := fakeMake(t)
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(),
			"FAKE_LINES=remaining work = no count=0",
			"FAKE_SPAWN=1", "FAKE_HOLD_PIPE=1", "FAKE_CHILD_SLEEP=3",
			"FAKE_EXIT=3")}
	start := time.Now()
	res, err := Run(context.Background(), o)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run: %v (ErrWaitDelay with a reaped leader is a completed run)", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("exit = %d, want 3 from ProcessState on the ErrWaitDelay path", res.ExitCode)
	}
	if res.Remaining != "no" || res.Count == nil || *res.Count != 0 {
		t.Fatalf("remaining/count = %q/%v, want no/0", res.Remaining, res.Count)
	}
	if res.Killed {
		t.Fatal("Killed = true, want false (nobody killed this run)")
	}
	if elapsed > 6*time.Second {
		t.Fatalf("run took %v; WaitDelay should bound the held pipe", elapsed)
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
