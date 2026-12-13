package runlock

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestClaimCreateIsExclusive(t *testing.T) {
	dir := t.TempDir()
	c := NewClaim("tok1")
	if err := Create(dir, "run-abc123", c); err != nil {
		t.Fatal(err)
	}
	if err := Create(dir, "run-abc123", NewClaim("tok2")); !errors.Is(err, ErrClaimed) {
		t.Fatalf("second create err = %v, want ErrClaimed", err)
	}
	got, err := Load(dir, "run-abc123")
	if err != nil || got == nil {
		t.Fatalf("load = %v, %v", got, err)
	}
	if got.Token != "tok1" || got.PID != c.PID || got.Started.IsZero() {
		t.Fatalf("claim roundtrip = %+v, want token tok1 pid %d", got, c.PID)
	}
}

func TestClaimStaleAndRemoveToken(t *testing.T) {
	dir := t.TempDir()
	if err := Create(dir, "run-abc123", Claim{PID: 7, Token: "tok", Started: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	cl, _ := Load(dir, "run-abc123")
	if !cl.Stale(time.Now()) {
		t.Fatal("hour-old claim not stale")
	}
	RemoveToken(dir, "run-abc123", "wrong")
	if _, err := os.Stat(Path(dir, "run-abc123")); err != nil {
		t.Fatalf("wrong-token remove deleted the claim: %v", err)
	}
	RemoveToken(dir, "run-abc123", "tok")
	if _, err := os.Stat(Path(dir, "run-abc123")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("own-token remove left claim (err %v)", err)
	}
}

func TestClaimCorruptIsStale(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir, "run-abc123"), []byte("not json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cl, err := Load(dir, "run-abc123")
	if err == nil {
		t.Fatal("corrupt claim loaded without error")
	}
	if !cl.Stale(time.Now()) {
		t.Fatal("corrupt claim not stale")
	}
	missing, err := Load(dir, "run-absent")
	if missing != nil || err != nil {
		t.Fatalf("absent claim = %v, %v; want nil, nil", missing, err)
	}
}
