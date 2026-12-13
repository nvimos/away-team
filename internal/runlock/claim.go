package runlock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Claim is the single-flight marker a background `away run` parent
// creates (exclusively, while holding the folder lock) before it spawns
// the detached child, so the check-then-release window between the
// parent's probe and the child's own lock acquisition cannot be taken
// by a second background run or a racing supervisor tick. The child
// carries the claim token in AWAY_RUN_CLAIM, retries the folder lock
// until the parent releases it, and removes the claim once it holds
// the lock. Every claim read or removal happens while holding the
// folder lock, which makes the checks atomic against the child
// removing the claim under the same lock.
const StaleAfter = 30 * time.Second

// ErrClaimed means a fresh claim already exists for the folder.
var ErrClaimed = errors.New("runlock: a background run is starting in this folder")

// Claim is the on-disk single-flight marker, one JSON object.
type Claim struct {
	PID     int       `json:"pid"`
	Token   string    `json:"token"`
	Started time.Time `json:"started"`
}

// Path returns the claim file path for lockName in the state dir.
func Path(stateDir, lockName string) string {
	return filepath.Join(stateDir, lockName+".claim")
}

// NewClaim builds the claim a spawning parent writes.
func NewClaim(token string) Claim {
	return Claim{PID: os.Getpid(), Token: token, Started: time.Now()}
}

// Stale reports whether the claim is old enough to reap. A zero or
// unreadable claim (corrupt Load result) counts as stale: under the
// folder lock a claim is always completely written, so corruption
// means a dead or foreign writer.
func (c *Claim) Stale(now time.Time) bool {
	if c == nil || c.Started.IsZero() {
		return true
	}
	return now.Sub(c.Started) > StaleAfter
}

// Create writes c exclusively; ErrClaimed when a claim file exists.
func Create(stateDir, lockName string, c Claim) error {
	f, err := os.OpenFile(Path(stateDir, lockName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, os.ErrExist) {
		return ErrClaimed
	}
	if err != nil {
		return fmt.Errorf("runlock: create claim: %w", err)
	}
	b, err := json.Marshal(c)
	if err == nil {
		_, err = f.Write(append(b, '\n'))
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(Path(stateDir, lockName))
		return fmt.Errorf("runlock: write claim: %w", err)
	}
	return nil
}

// Load reads the claim for lockName. Absent: (nil, nil). Corrupt: a
// zero Claim and the parse error, which Stale treats as reapable.
func Load(stateDir, lockName string) (*Claim, error) {
	b, err := os.ReadFile(Path(stateDir, lockName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("runlock: read claim: %w", err)
	}
	var c Claim
	if err := json.Unmarshal(b, &c); err != nil {
		return &Claim{}, fmt.Errorf("runlock: parse claim: %w", err)
	}
	return &c, nil
}

// Remove deletes the claim file; an absent claim is not an error.
func Remove(stateDir, lockName string) error {
	if err := os.Remove(Path(stateDir, lockName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("runlock: remove claim: %w", err)
	}
	return nil
}

// RemoveToken deletes the claim only when its token matches; it is
// how the child clears its own claim without deleting a successor's.
func RemoveToken(stateDir, lockName, token string) {
	if token == "" {
		return
	}
	c, err := Load(stateDir, lockName)
	if err != nil || c == nil || c.Token != token {
		return
	}
	_ = Remove(stateDir, lockName)
}
