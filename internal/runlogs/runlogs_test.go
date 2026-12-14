package runlogs

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fixedClock returns a Now seam advancing one millisecond per call, so
// every file name is distinct unless a test pins it.
func fixedClock(start time.Time) func() time.Time {
	t := start
	return func() time.Time {
		cur := t
		t = t.Add(time.Millisecond)
		return cur
	}
}

var testStart = time.Date(2026, 12, 13, 11, 48, 8, 455e6, time.UTC)

func testHeader() Header {
	return Header{
		Job:    "98abb4",
		Target: "build",
		Vars:   map[string]string{"wet": "1"},
		Dir:    `C:\proj`,
		Argv:   []string{"make", "build", "wet=1"},
		PID:    4242,
		Away:   "v1.0.0-dev",
		Make:   `C:\tools\make.exe`,
		Sh:     `C:\tools\sh.exe`,
	}
}

// TestGolden freezes the on-disk format: two "#" JSON lines around the
// raw body, with the exact field order of Header and Outcome.
func TestGolden(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if rel != filepath.ToSlash(filepath.Join("logs", "98abb4", "20261213T114808.455Z.log")) {
		t.Fatalf("rel path: %q", rel)
	}
	if _, err := w.Write([]byte("hello make\ncompiling\r\nx")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := w.Finish(Outcome{
		End:        "20261213T114838.455Z",
		DurationMs: 30000,
		Exit:       2,
		KilledBy:   "",
		Remaining:  "yes",
		Error:      "make exited 2",
	}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := "# away run log v1\n" +
		`# {"job":"98abb4","target":"build","vars":{"wet":"1"},"dir":"C:\\proj","argv":["make","build","wet=1"],"start":"20261213T114808.455Z","pid":4242,"away":"v1.0.0-dev","make":"C:/tools/make.exe","sh":"C:/tools/sh.exe"}` + "\n" +
		"--- output ---\n" +
		"hello make\ncompiling\r\nx\n" + // newline added before the marker
		"--- end ---\n" +
		`# {"end":"20261213T114838.455Z","duration_ms":30000,"exit":2,"remaining":"yes","error":"make exited 2","bytes_cut":0}` + "\n"
	if string(data) != want {
		t.Fatalf("golden mismatch\n got: %q\nwant: %q", string(data), want)
	}
}

// TestHeaderHugePathStaysSmall pins TASK-331: Start no longer copies
// the parent PATH into the header, so even a huge inherited PATH
// leaves the header line under 1 KiB, carrying the resolved tools.
func TestHeaderHugePathStaysSmall(t *testing.T) {
	t.Setenv("PATH", strings.Repeat(`C:\a\very\long\directory\name;`, 500))
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := w.Finish(Outcome{End: "20261213T114808.455Z", Exit: 0, Remaining: "no"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	header := strings.SplitN(string(data), "\n", 3)[1]
	if len(header) >= 1024 {
		t.Fatalf("header line is %d bytes with a huge PATH env:\n%s", len(header), header)
	}
	if strings.Contains(header, `"path"`) {
		t.Fatalf("header still records the parent PATH:\n%s", header)
	}
	if !strings.Contains(header, `"make":"C:/tools/make.exe"`) || !strings.Contains(header, `"sh":"C:/tools/sh.exe"`) {
		t.Fatalf("header missing resolved tools:\n%s", header)
	}
}

// TestHeaderOmitsUnresolvedTools: empty provenance stays absent
// (omitempty) — Start never backfills from the environment.
func TestHeaderOmitsUnresolvedTools(t *testing.T) {
	t.Setenv("PATH", strings.Repeat(`C:\a\very\long\directory\name;`, 500))
	state := t.TempDir()
	h := testHeader()
	h.Make, h.Sh = "", ""
	w, rel, err := Start(state, h, StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := w.Finish(Outcome{End: "20261213T114808.455Z", Exit: 0, Remaining: "no"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	header := strings.SplitN(string(data), "\n", 3)[1]
	for _, banned := range []string{`"path":`, `"make":`, `"sh":`} {
		if strings.Contains(header, banned) {
			t.Fatalf("header carries %s despite empty provenance and huge PATH:\n%s", banned, header)
		}
	}
}

// TestOldFormatLogStillStreams pins backward compatibility: a log
// written with the old "path" field resolves via the logs path and
// streams byte-for-byte unchanged (nothing parses the field back).
func TestOldFormatLogStillStreams(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	rel := "logs/98abb4/20261213T114808.455Z.log"
	abs := filepath.Join(state, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	old := "# away run log v1\n" +
		`# {"job":"98abb4","target":"build","vars":{"wet":"1"},"dir":"C:\\proj","argv":["make","build","wet=1"],"start":"20261213T114808.455Z","pid":4242,"away":"v1.0.0-dev","path":"C:\\bin;C:\\make"}` + "\n" +
		"--- output ---\n" +
		"hello from an old log\n" +
		"--- end ---\n" +
		`# {"end":"20261213T114838.455Z","duration_ms":30000,"exit":0,"remaining":"no","bytes_cut":0}` + "\n"
	if err := os.WriteFile(abs, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Resolve(state, rel)
	if err != nil {
		t.Fatalf("resolve old log: %v", err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var streamed bytes.Buffer
	if _, err := io.Copy(&streamed, f); err != nil {
		t.Fatalf("stream old log: %v", err)
	}
	if streamed.String() != old {
		t.Fatalf("old log changed in streaming:\n got: %q\nwant: %q", streamed.String(), old)
	}
	if !strings.Contains(streamed.String(), `"path":"C:\\bin;C:\\make"`) {
		t.Fatalf("old path field lost:\n%s", streamed.String())
	}
}

// TestGoldenKilledBy pins the killed_by field (battery stops record their
// real cause) and the zero-value shape of an unstarted run.
func TestGoldenKilledBy(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := w.Finish(Outcome{End: "20261213T114818.455Z", DurationMs: 10000, Exit: -1, KilledBy: "battery", Remaining: "unknown", Error: "spawn: gone"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	lines := strings.Split(string(data), "\n")
	footer := lines[len(lines)-2]
	want := `# {"end":"20261213T114818.455Z","duration_ms":10000,"exit":-1,"killed_by":"battery","remaining":"unknown","error":"spawn: gone","bytes_cut":0}`
	if footer != want {
		t.Fatalf("footer: got  %s\n       want %s", footer, want)
	}
}

// TestCut proves the cap: body stops at MaxBytes, a cut line follows, and
// the last TailBytes of the discarded overflow are kept so the end of a
// noisy run is never lost.
func TestCut(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	opts := StartOpts{Now: func() time.Time { return testStart }, MaxBytes: 16, TailBytes: 8}
	w, rel, err := Start(state, testHeader(), opts)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	// 16 bytes fit exactly; the rest is discarded but tailed.
	if _, err := w.Write([]byte("0123456789ABCDEF")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("GHIJKLMNOPQRSTUVWXYZ")); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(Outcome{End: "20261213T114809.455Z", DurationMs: 1, Exit: 0, Remaining: "no"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	s := string(data)
	if !strings.Contains(s, "0123456789ABCDEF") {
		t.Fatal("first MaxBytes lost")
	}
	// 20 bytes over the cap, 8 of them kept: 12 are gone.
	if !strings.Contains(s, "0123456789ABCDEF\n# cut: 12 bytes discarded; the last 8 bytes follow\n") {
		t.Fatalf("cut line missing:\n%s", s)
	}
	if !strings.Contains(s, "STUVWXYZ\n--- end ---") {
		t.Fatalf("tail of the overflow lost:\n%s", s)
	}
	if !strings.Contains(s, `"bytes_cut":12`) {
		t.Fatalf("bytes_cut wrong:\n%s", s)
	}
}

// TestCutNothingLost: an overflow that fits in the tail is not a cut.
func TestCutNothingLost(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	opts := StartOpts{Now: func() time.Time { return testStart }, MaxBytes: 16, TailBytes: 8}
	w, rel, err := Start(state, testHeader(), opts)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := w.Write([]byte("0123456789ABCDEFGHIJ")); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(Outcome{End: "20261213T114809.455Z"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	s := string(data)
	if !strings.Contains(s, "0123456789ABCDEFGHIJ\n--- end ---") || strings.Contains(s, "# cut") ||
		!strings.Contains(s, `"bytes_cut":0`) {
		t.Fatalf("nothing was lost, file:\n%s", s)
	}
}

// TestCollision injects a frozen clock: the second file in the same
// millisecond gets the -2 suffix.
func TestCollision(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	now := func() time.Time { return testStart }
	w1, rel1, err := Start(state, testHeader(), StartOpts{Now: now})
	if err != nil {
		t.Fatalf("start 1: %v", err)
	}
	w2, rel2, err := Start(state, testHeader(), StartOpts{Now: now})
	if err != nil {
		t.Fatalf("start 2: %v", err)
	}
	_ = w1.Finish(Outcome{})
	_ = w2.Finish(Outcome{})
	if rel1 != filepath.ToSlash(filepath.Join("logs", "98abb4", "20261213T114808.455Z.log")) {
		t.Fatalf("rel1: %q", rel1)
	}
	if rel2 != filepath.ToSlash(filepath.Join("logs", "98abb4", "20261213T114808.455Z-02.log")) {
		t.Fatalf("rel2: %q", rel2)
	}
}

// TestRetention deletes the oldest by name past the cap, never the file
// just created.
func TestRetention(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	dir := filepath.Join(state, "logs", "98abb4")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"20261213T000001.000Z.log",
		"20261213T000002.000Z.log",
		"20261213T000003.000Z.log",
		"foreign.txt", // never touched
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keep := "20261213T000004.000Z.log"
	if err := os.WriteFile(filepath.Join(dir, keep), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := enforceRetention(dir, 3, keep); err != nil {
		t.Fatalf("retention: %v", err)
	}
	for _, gone := range []string{"20261213T000001.000Z.log"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s should be deleted", gone)
		}
	}
	for _, kept := range []string{"20261213T000002.000Z.log", "20261213T000003.000Z.log", keep, "foreign.txt"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("%s should survive: %v", kept, err)
		}
	}
}

// TestRetentionNeverNewest proves the just-created file survives even when
// it sorts oldest (a collision suffix can sort before an older-looking
// name); the next-oldest file pays the cap instead.
func TestRetentionNeverNewest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	names := []string{"20261213T000001.000Z.log", "20261213T000002.000Z.log"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keep := "20261212T000000.000Z.log" // sorts oldest but is the live file
	if err := os.WriteFile(filepath.Join(dir, keep), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := enforceRetention(dir, 2, keep); err != nil {
		t.Fatalf("retention: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "20261213T000001.000Z.log")); !os.IsNotExist(err) {
		t.Fatal("next-oldest file should pay the cap")
	}
	for _, n := range []string{"20261213T000002.000Z.log", keep} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("%s should survive: %v", n, err)
		}
	}
}

// TestPrune keeps the N newest of every job dir (including removed jobs),
// leaves foreign files and non-regular entries alone, and reports one line
// per job that lost files.
func TestPrune(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	mk := func(job string, names ...string) {
		t.Helper()
		dir := filepath.Join(state, "logs", job)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("aaaaaaa",
		"20261213T000001.000Z.log", "20261213T000002.000Z.log", "20261213T000003.000Z.log",
		"notes.txt", "20261213T000004.000Z.bak")
	mk("bbbbbbb", "20261213T000001.000Z.log")
	mk("ccccccc", "20261213T000001.000Z.log", "20261213T000002.000Z.log")
	// A stray file (not a dir) one level under logs/ is left alone.
	if err := os.WriteFile(filepath.Join(state, "logs", "stray"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := Prune(state, 2)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(report) != 1 || report[0].JobID != "aaaaaaa" || report[0].Removed != 1 {
		t.Fatalf("report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(state, "logs", "aaaaaaa", "20261213T000001.000Z.log")); !os.IsNotExist(err) {
		t.Fatal("oldest of aaaaaaa should be gone")
	}
	for _, n := range []string{"20261213T000002.000Z.log", "20261213T000003.000Z.log", "notes.txt", "20261213T000004.000Z.bak"} {
		if _, err := os.Stat(filepath.Join(state, "logs", "aaaaaaa", n)); err != nil {
			t.Fatalf("%s should survive: %v", n, err)
		}
	}
	if _, err := os.Stat(filepath.Join(state, "logs", "bbbbbbb", "20261213T000001.000Z.log")); err != nil {
		t.Fatalf("bbbbbbb single file should survive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "logs", "ccccccc", "20261213T000002.000Z.log")); err != nil {
		t.Fatalf("ccccccc newest should survive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "logs", "stray")); err != nil {
		t.Fatalf("stray file should survive: %v", err)
	}
}

// TestPruneKeepZero deletes everything matching the pattern.
func TestPruneKeepZero(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	dir := filepath.Join(state, "logs", "ddddddd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "20261213T000001.000Z.log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := Prune(state, 0)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(report) != 1 || report[0].Removed != 1 {
		t.Fatalf("report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(dir, "20261213T000001.000Z.log")); !os.IsNotExist(err) {
		t.Fatal("keep=0 should delete the log")
	}
}

// TestPruneAbsentState is a no-op on a fresh state dir and creates nothing.
func TestPruneAbsentState(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	report, err := Prune(state, 5)
	if err != nil || report != nil {
		t.Fatalf("prune: %v %+v", err, report)
	}
	if _, err := os.Stat(filepath.Join(state, "logs")); !os.IsNotExist(err) {
		t.Fatal("prune must not create logs/")
	}
}

// TestResolveRejectsOutside proves the stored path cannot escape
// <state>/logs.
func TestResolveRejectsOutside(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	for _, rel := range []string{
		"jobs.json", "../jobs.json", "logs/../../etc/passwd", "logs/../away.log",
		// Inside logs/ but not a logs/<job>/<stamp>.log run log path.
		"logs", "logs/98abb4", "logs/20261213T114808.455Z.log",
		"logs/98abb4/notes.txt", "logs/98abb4/sub/20261213T114808.455Z.log",
	} {
		if _, err := Resolve(state, rel); err == nil {
			t.Fatalf("%q accepted", rel)
		}
	}
	if _, err := Resolve(state, ""); err == nil {
		t.Fatal("empty accepted")
	}
	p, err := Resolve(state, "logs/98abb4/20261213T114808.455Z.log")
	if err != nil {
		t.Fatalf("valid rel rejected: %v", err)
	}
	want := filepath.Join(state, "logs", "98abb4", "20261213T114808.455Z.log")
	if p != want && !strings.EqualFold(p, want) {
		t.Fatalf("got %q want %q", p, want)
	}
}

// TestWriteNeverFails proves a logging error cannot fail a run: after the
// backing file is removed, Write still reports success and Finish reports
// (but does not panic on) the deferred error.
func TestWriteNeverFails(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	_ = rel
	if err := w.f.Close(); err != nil { // simulate the file dying
		t.Fatal(err)
	}
	w.startErr = nil
	if n, err := w.Write([]byte("body")); err != nil || n != 4 {
		t.Fatalf("write after close: n=%d err=%v", n, err)
	}
	if err := w.Finish(Outcome{}); err == nil {
		t.Fatal("Finish should report the deferred write error")
	}
}

// TestVarsOrderIsDeterministic: two logs of the same header byte-match in
// their header line (Go marshals map keys sorted), so the golden format is
// stable regardless of var insertion order.
func TestVarsOrderIsDeterministic(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	h1 := testHeader()
	h1.Vars = map[string]string{"b": "2", "a": "1"}
	w1, _, err := Start(state, h1, StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatal(err)
	}
	// The header line of a second writer must be identical.
	h2 := testHeader()
	h2.Vars = map[string]string{"a": "1", "b": "2"}
	w2, _, err := Start(state, h2, StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatal(err)
	}
	r1, _ := os.ReadFile(filepath.Join(state, "logs", "98abb4", "20261213T114808.455Z.log"))
	r2, _ := os.ReadFile(filepath.Join(state, "logs", "98abb4", "20261213T114808.455Z-02.log"))
	l1 := strings.SplitN(string(r1), "\n", 3)
	l2 := strings.SplitN(string(r2), "\n", 3)
	if len(l1) > 1 && len(l2) > 1 && l1[1] != l2[1] {
		t.Fatalf("header lines differ:\n%s\n%s", l1[1], l2[1])
	}
	_ = w1.Finish(Outcome{})
	_ = w2.Finish(Outcome{})
}

// TestCutMultiChunk drives the overflow in several post-cap writes: every
// discarded chunk must count toward bytes_cut (the cut line and the
// footer), not just the one crossing the cap.
func TestCutMultiChunk(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	opts := StartOpts{Now: func() time.Time { return testStart }, MaxBytes: 16, TailBytes: 8}
	w, rel, err := Start(state, testHeader(), opts)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := w.Write([]byte("0123456789ABCDEF")); err != nil { // fills the cap
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ { // three more chunks, all discarded
		if _, err := w.Write([]byte("QRSTUVWXYZ")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Finish(Outcome{End: "20261213T114809.455Z", DurationMs: 1, Exit: 0, Remaining: "no"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	s := string(data)
	if !strings.Contains(s, "# cut: 22 bytes discarded; the last 8 bytes follow\n") {
		t.Fatalf("cut line wrong:\n%s", s)
	}
	if !strings.Contains(s, `"bytes_cut":22`) {
		t.Fatalf("footer bytes_cut wrong:\n%s", s)
	}
	if !strings.Contains(s, "STUVWXYZ\n--- end ---") {
		t.Fatalf("tail wrong:\n%s", s)
	}
}

// TestWriteAfterFinishDropped: a late Write (the post-WaitDelay exec copy
// goroutine) must be dropped, not appended after the footer.
func TestWriteAfterFinishDropped(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := w.Write([]byte("body")); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(Outcome{End: "20261213T114809.455Z", Exit: 0, Remaining: "no"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if _, err := w.Write([]byte("LATE")); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	if strings.Contains(string(data), "LATE") {
		t.Fatalf("late write landed after the footer:\n%s", data)
	}
}

// TestPruneSkipsInUse proves an open log (a live run on Windows) is
// reported as skipped, not silently ignored and not an error.
func TestPruneSkipsInUse(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	dir := filepath.Join(state, "logs", "eeeeeee")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"20261213T000001.000Z.log", "20261213T000002.000Z.log", "20261213T000003.000Z.log"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Hold one log open the way the writer does (no FILE_SHARE_DELETE on
	// Windows): its removal fails with a sharing violation.
	held, err := os.Open(filepath.Join(dir, names[1]))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	report, err := Prune(state, 0)
	if err != nil {
		t.Fatalf("prune must not fail on an in-use file: %v", err)
	}
	switch runtime.GOOS {
	case "windows":
		if len(report) != 1 || report[0].Removed != 2 || report[0].Skipped != 1 {
			t.Fatalf("report: %+v", report)
		}
		if _, serr := os.Stat(filepath.Join(dir, names[1])); serr != nil {
			t.Fatalf("in-use log should survive: %v", serr)
		}
	default:
		// POSIX unlinks open files freely: everything is removed.
		if len(report) != 1 || report[0].Removed != 3 || report[0].Skipped != 0 {
			t.Fatalf("report: %+v", report)
		}
	}
}

// TestPruneGuards: internal API guards for the values the CLI validates.
func TestPruneGuards(t *testing.T) {
	t.Parallel()
	if _, err := Prune("", 1); err == nil {
		t.Fatal("empty state dir must error")
	}
	state := t.TempDir()
	if _, err := Prune(state, -1); err == nil {
		t.Fatal("negative keep must error")
	}
}

// TestPruneSameMillisecondKeepsNewestSuffix: within one millisecond the
// collision suffix is numeric age order (base, then -02, then -10), so
// keep=1 keeps -10 — plain string order would keep the base file.
func TestPruneSameMillisecondKeepsNewestSuffix(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	dir := filepath.Join(state, "logs", "98abb4")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"20261213T000001.000Z.log",
		"20261213T114808.455Z.log",
		"20261213T114808.455Z-02.log",
		"20261213T114808.455Z-10.log",
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report, err := Prune(state, 1)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(report) != 1 || report[0].Removed != 3 {
		t.Fatalf("report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(dir, "20261213T114808.455Z-10.log")); err != nil {
		t.Fatalf("newest same-millisecond log should survive: %v", err)
	}
	for _, gone := range names[:3] {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s should be gone", gone)
		}
	}
}

// TestResolveRejectsJunctionJobDir proves a junction planted at
// logs/<job> is not followed (Windows only: mklink /J).
func TestResolveRejectsJunctionJobDir(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("junctions are a Windows facility")
	}
	state := t.TempDir()
	logsDir := filepath.Join(state, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	real := t.TempDir()
	link := filepath.Join(logsDir, "98abb4")
	if err := exec.Command("cmd", "/c", "mklink", "/J", link, real).Run(); err != nil {
		t.Skipf("mklink /J unavailable: %v", err)
	}
	if _, err := Resolve(state, "logs/98abb4/20261213T114808.455Z.log"); err == nil {
		t.Fatal("junction job dir accepted")
	}
}

// TestFinishAttemptsFooterAfterWriteError: a deferred write failure
// must not leave the log footerless — the footer is still attempted,
// and Finish reports the earlier error.
func TestFinishAttemptsFooterAfterWriteError(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	w.startErr = errors.New("simulated disk failure")
	ferr := w.Finish(Outcome{End: "20261213T114809.455Z", Exit: 0, Remaining: "no"})
	if ferr == nil || !strings.Contains(ferr.Error(), "simulated disk failure") {
		t.Fatalf("finish error: %v", ferr)
	}
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	if !strings.Contains(string(data), "--- end ---\n# {") {
		t.Fatalf("footer missing after write error:\n%s", data)
	}
}

// TestStartRetentionFailureSurfacesAtFinish: when retention cannot
// delete the oldest log (held open by a live run on Windows), Start
// still returns a usable writer, and Finish reports the failure after
// writing the footer.
func TestStartRetentionFailureSurfacesAtFinish(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	dir := filepath.Join(state, "logs", "98abb4")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldest := "20261213T000001.000Z.log"
	for _, n := range []string{oldest, "20261213T000002.000Z.log"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	held, err := os.Open(filepath.Join(dir, oldest))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	w, rel, err := Start(state, testHeader(), StartOpts{
		Now:      func() time.Time { return testStart },
		MaxFiles: 1,
	})
	if err != nil {
		t.Fatalf("retention failure must not cost the run its log: %v", err)
	}
	ferr := w.Finish(Outcome{End: "20261213T114809.455Z", Exit: 0, Remaining: "no"})
	data, _ := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	if !strings.Contains(string(data), "--- end ---\n# {") {
		t.Fatalf("footer missing:\n%s", data)
	}
	switch runtime.GOOS {
	case "windows":
		if ferr == nil || !strings.Contains(ferr.Error(), "retention") {
			t.Fatalf("finish should report the retention failure: %v", ferr)
		}
	default:
		// POSIX unlinks the held file: retention succeeds silently.
		if ferr != nil {
			t.Fatalf("finish: %v", ferr)
		}
	}
}

// TestListJobNewestFirst pins ListJob's order and bytes: newest-first
// with the collision suffix numeric (-10 newer than -2, both newer
// than the unsuffixed file of the same millisecond), sizes from
// disk, and foreign/link entries skipped.
func TestListJobNewestFirst(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	dir := filepath.Join(state, "logs", "98abb4")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("20261213T000001.000Z.log", "x")
	write("20261213T114808.455Z.log", "xx")
	write("20261213T114808.455Z-2.log", "xxx")
	write("20261213T114808.455Z-10.log", "xxxx")
	write("notes.txt", "foreign")
	write("20261213T000002.000Z.bak", "foreign")
	// A directory named like a log is not a log file.
	if err := os.Mkdir(filepath.Join(dir, "20261213T000003.000Z.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A link named like a log is skipped (where links can be made).
	target := filepath.Join(dir, "20261213T000001.000Z.log")
	if err := os.Symlink(target, filepath.Join(dir, "20261213T000004.000Z.log")); err != nil {
		t.Logf("symlink unavailable (%v): link-skip case not covered", err)
	}
	files, err := ListJob(state, "98abb4")
	if err != nil {
		t.Fatalf("ListJob: %v", err)
	}
	want := []File{
		{Name: "20261213T114808.455Z-10.log", Size: 4},
		{Name: "20261213T114808.455Z-2.log", Size: 3},
		{Name: "20261213T114808.455Z.log", Size: 2},
		{Name: "20261213T000001.000Z.log", Size: 1},
	}
	if len(files) != len(want) {
		t.Fatalf("files: %+v, want %d entries", files, len(want))
	}
	for i, w := range want {
		if files[i].Name != w.Name || files[i].Size != w.Size {
			t.Fatalf("files[%d] = %s (%d bytes), want %s (%d bytes)", i, files[i].Name, files[i].Size, w.Name, w.Size)
		}
		if wantPath := filepath.Join(dir, w.Name); files[i].Path != wantPath {
			t.Fatalf("files[%d].Path = %q, want %q", i, files[i].Path, wantPath)
		}
	}
}

// TestListAll pins the grouped listing API: job ids sorted (orphan
// directories with no store job included), each job's files
// newest-first, loose files under logs/ and foreign-only or empty
// job dirs omitted.
func TestListAll(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	write := func(job, name, body string) {
		t.Helper()
		dir := filepath.Join(state, "logs", job)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bbbbbbb", "20261213T000001.000Z.log", "x")
	write("bbbbbbb", "20261213T000002.000Z.log", "xx")
	write("aaaaaaa", "20261213T000001.000Z.log", "xxx")
	write("orphan0", "20261213T000001.000Z.log", "xxxx") // no store job
	write("foreign", "notes.txt", "x")                   // no matching files: omitted
	if err := os.MkdirAll(filepath.Join(state, "logs", "emptydir"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A loose log-named file directly under logs/ is ignored.
	if err := os.WriteFile(filepath.Join(state, "logs", "20261213T000009.000Z.log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	groups, err := List(state)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	wantIDs := []string{"aaaaaaa", "bbbbbbb", "orphan0"}
	if len(groups) != len(wantIDs) {
		t.Fatalf("groups: %+v", groups)
	}
	for i, id := range wantIDs {
		if groups[i].JobID != id {
			t.Fatalf("groups[%d].JobID = %q, want %q (all: %+v)", i, groups[i].JobID, id, groups)
		}
	}
	if len(groups[1].Files) != 2 || groups[1].Files[0].Name != "20261213T000002.000Z.log" ||
		groups[1].Files[0].Size != 2 || groups[1].Files[1].Name != "20261213T000001.000Z.log" {
		t.Fatalf("bbbbbbb files not newest-first: %+v", groups[1].Files)
	}
}

// TestListAbsentAndGuards: an absent logs dir lists empty and
// creates nothing; the guards mirror Prune's.
func TestListAbsentAndGuards(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	groups, err := List(state)
	if err != nil || len(groups) != 0 {
		t.Fatalf("List on fresh state: %v %+v", err, groups)
	}
	files, err := ListJob(state, "98abb4")
	if err != nil || len(files) != 0 {
		t.Fatalf("ListJob on missing dir: %v %+v", err, files)
	}
	if _, err := os.Stat(filepath.Join(state, "logs")); !os.IsNotExist(err) {
		t.Fatal("listing must not create logs/")
	}
	if _, err := List(""); err == nil {
		t.Fatal("empty state dir must error")
	}
	if _, err := ListJob("", "98abb4"); err == nil {
		t.Fatal("empty state dir must error")
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "../outside", ".. ", "...", ". ", "abc.", "abc "} {
		if _, err := ListJob(state, bad); err == nil {
			t.Fatalf("job id %q must error", bad)
		}
	}
}

// TestBufferedWriteFlushAndAbortedFooter (TASK-317): body bytes under
// the 4 KiB buffer stay unwritten until Flush, Flush lands them (the
// pre-kill hook), and an aborted outcome writes the plain
// `aborted: <cause>` body line before `--- end ---` with the footer
// JSON (still the last line) carrying "aborted".
func TestBufferedWriteFlushAndAbortedFooter(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(state, filepath.FromSlash(rel))
	if _, err := w.Write([]byte("before the abort\n")); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "before the abort") {
		t.Fatalf("buffered body landed before Flush:\n%s", data)
	}
	w.Flush()
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), "before the abort\n") {
		t.Fatalf("Flush did not land buffered body:\n%s", data)
	}
	// A tail without newline, then Finish: the aborted line still
	// starts on its own line.
	if _, err := w.Write([]byte("tail-no-newline")); err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(Outcome{
		End: "20261213T114838.455Z", Exit: -1, KilledBy: "abort",
		Remaining: "unknown", Aborted: "terminate",
	}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	s := string(data)
	if !strings.Contains(s, "tail-no-newline\naborted: terminate\n--- end ---\n") {
		t.Fatalf("aborted line placement wrong:\n%s", s)
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, `# {"end":`) || !strings.Contains(last, `"killed_by":"abort"`) ||
		!strings.Contains(last, `"aborted":"terminate"`) {
		t.Fatalf("footer not last / aborted field missing:\n%s", last)
	}
}

// TestFinishAbandonedBoundsShutdown (TASK-317, D56): a pre-kill flush
// wedged on the writer mutex must not block the aborted footer or the
// process exit. The abandoned path uses a fresh handle and returns
// promptly while mu is still held.
func TestFinishAbandonedBoundsShutdown(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	w, rel, err := Start(state, testHeader(), StartOpts{Now: func() time.Time { return testStart }})
	if err != nil {
		t.Fatal(err)
	}
	// The abandoned path leaves the original handle open for the
	// exiting process; close it here so TempDir cleanup can remove it.
	defer func() { _ = w.f.Close() }()
	if _, err := w.Write([]byte("body before abort\n")); err != nil {
		t.Fatal(err)
	}

	// Hold mu exactly as a wedged flush goroutine would; the deferred
	// unlock releases it after the assertions so the test leaks nothing.
	w.mu.Lock()
	defer w.mu.Unlock()

	done := make(chan error, 1)
	go func() {
		done <- w.FinishAbandoned(Outcome{
			End: "20261213T114838.455Z", Exit: 1, KilledBy: "abort",
			Remaining: "unknown", Aborted: "terminate",
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FinishAbandoned blocked on the writer mutex")
	}

	data, err := os.ReadFile(filepath.Join(state, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.Contains(s, "\naborted: terminate\n--- end ---\n") {
		t.Fatalf("abandoned footer placement wrong:\n%s", s)
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, `# {"end":`) || !strings.Contains(last, `"aborted":"terminate"`) {
		t.Fatalf("abandoned footer not last / aborted field missing:\n%s", last)
	}
}
