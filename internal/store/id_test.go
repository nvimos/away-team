// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"crypto/sha256"
	"math/big"
	"testing"

	"away/internal/job"
)

func base36Of(sum []byte) string {
	return new(big.Int).SetBytes(sum).Text(36)
}

func TestComputeIDKnownAnswer(t *testing.T) {
	// Spec §4.1 formula, computed here independently of the impl:
	// first 2 base-36 chars of SHA-256("c:\foo\nall\nA=1\nB=2").
	sum := sha256.Sum256([]byte("c:\\foo\nall\nA=1\nB=2"))
	want := base36Of(sum[:])[:2]
	got, err := ComputeID(`C:\Foo\`, "all", map[string]string{"B": "2", "A": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("ComputeID = %s, want %s", got, want)
	}
	if len(got) != 2 {
		t.Errorf("id len = %d, want 2", len(got))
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
		if len(id) != 2 {
			t.Errorf("%s id len = %d, want 2", name, len(id))
		}
		for i := 0; i < len(id); i++ {
			c := id[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z')) {
				t.Errorf("%s id %q not lower-case alphanumeric", name, id)
			}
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

func TestIDCollisionExtendsByOne(t *testing.T) {
	n, ok := new(big.Int).SetString(fakeHex, 16)
	if !ok {
		t.Fatal("bad fake hash")
	}
	b36 := n.Text(36)
	wantA, wantB := b36[:2], b36[:3]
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
	if err != nil || !added || a.ID != wantA {
		t.Fatalf("A = %+v added=%v err=%v, want id %s", a, added, err, wantA)
	}
	b, added, err := s.Add(mk("t2"))
	if err != nil || !added || b.ID != wantB {
		t.Fatalf("B = %+v added=%v err=%v, want collision-extended %s", b, added, err, wantB)
	}
	// Re-add of B's identity returns B's extended id, not added.
	b2 := mk("t2")
	b2.UI = true
	bAgain, added, err := s.Add(b2)
	if err != nil || added || bAgain.ID != wantB || !bAgain.UI {
		t.Fatalf("B re-add = %+v added=%v err=%v", bAgain, added, err)
	}
}

func TestIDSpaceExhausted(t *testing.T) {
	s := &Store{
		Dir:     t.TempDir(),
		Clock:   &fakeClock{baseTime},
		HashHex: func(string) string { return "ff" }, // base36 "73", exactly 2 chars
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
