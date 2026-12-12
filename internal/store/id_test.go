// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"away/internal/job"
)

func TestComputeIDKnownAnswer(t *testing.T) {
	// Spec §4.1 formula, computed here independently of the impl:
	// SHA-256("c:\foo" + "\n" + "all" + "\n" + "A=1\nB=2")[:6] hex.
	sum := sha256.Sum256([]byte("c:\\foo\nall\nA=1\nB=2"))
	want := hex.EncodeToString(sum[:])[:6]
	got, err := ComputeID(`C:\Foo\`, "all", map[string]string{"B": "2", "A": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("ComputeID = %s, want %s", got, want)
	}
	// Deterministic and insensitive to dir spelling/order of vars.
	got2, err := ComputeID("/c/foo", "all", map[string]string{"A": "1", "B": "2"})
	if err != nil || got2 != want {
		t.Errorf("spelling variant = %s, %v; want %s", got2, err, want)
	}
	// Sensitive to target, dir and values.
	for name, id := range map[string]string{
		"target": mustID(t, `C:\Foo`, "other", map[string]string{"A": "1", "B": "2"}),
		"dir":    mustID(t, `C:\Bar`, "all", map[string]string{"A": "1", "B": "2"}),
		"value":  mustID(t, `C:\Foo`, "all", map[string]string{"A": "9", "B": "2"}),
	} {
		if id == want {
			t.Errorf("%s change did not change id", name)
		}
		if len(id) != 6 {
			t.Errorf("%s id len = %d, want 6", name, len(id))
		}
	}
	if _, err := ComputeID("relative", "all", nil); err == nil {
		t.Error("relative dir accepted")
	}
}

func mustID(t *testing.T, dir, target string, vars map[string]string) string {
	t.Helper()
	id, err := ComputeID(dir, target, vars)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

const fakeHex = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

func TestIDCollisionExtendsByTwo(t *testing.T) {
	s := &Store{
		Dir:     t.TempDir(),
		Clock:   &fakeClock{baseTime},
		HashHex: func(string) string { return fakeHex },
	}
	mk := func(target string) job.Job {
		j := sampleJob("")
		j.Target = target
		return j
	}
	a, added, err := s.Add(mk("t1"))
	if err != nil || !added || a.ID != "abcdef" {
		t.Fatalf("A = %+v added=%v err=%v, want id abcdef", a, added, err)
	}
	b, added, err := s.Add(mk("t2"))
	if err != nil || !added || b.ID != "abcdef01" {
		t.Fatalf("B = %+v added=%v err=%v, want collision-extended abcdef01", b, added, err)
	}
	// Re-add of B's identity returns B's extended id, not added.
	b2 := mk("t2")
	b2.UI = true
	bAgain, added, err := s.Add(b2)
	if err != nil || added || bAgain.ID != "abcdef01" || !bAgain.UI {
		t.Fatalf("B re-add = %+v added=%v err=%v", bAgain, added, err)
	}
}

func TestIDSpaceExhausted(t *testing.T) {
	s := &Store{
		Dir:     t.TempDir(),
		Clock:   &fakeClock{baseTime},
		HashHex: func(string) string { return "abcdef" }, // exactly 6 chars
	}
	j := sampleJob("")
	j.Target = "t1"
	if _, _, err := s.Add(j); err != nil {
		t.Fatal(err)
	}
	j2 := sampleJob("")
	j2.Target = "t2"
	if _, _, err := s.Add(j2); err == nil {
		t.Error("second colliding identity accepted with exhausted id space")
	}
}

func TestUniqueIDPure(t *testing.T) {
	id1, err := UniqueID(nil, `C:\w`, "all", nil)
	if err != nil {
		t.Fatal(err)
	}
	existing := []job.Job{{ID: id1, Dir: `C:\w`, Target: "all"}}
	id1again, err := UniqueID(existing, "/c/W", "all", nil)
	if err != nil || id1again != id1 {
		t.Errorf("same identity = %s, want %s (%v)", id1again, id1, err)
	}
}
