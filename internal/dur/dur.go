// Package dur holds the frozen duration type used for --max-run, -t,
// --older-than (brief §2, decision D21: one duration type, parsed once).
// Implementation of Parse belongs to wave A (internal/dur); the type and its
// semantics are frozen. Units: s, m, h, d, w, mo (=30 days), y (=365 days);
// combined forms allowed ("1h30m"); plain integers are an error; zero and
// negative values are errors except where documented (MaxRun 0 = no cap).
package dur

import "time"

// Duration is a parsed duration, stored as seconds. The zero value is a valid
// "unset"; for MaxRun it means "no cap". Negative values are invalid.
type Duration struct {
	Seconds int64
}

// IsZero reports whether the duration was unset.
func (d Duration) IsZero() bool { return d.Seconds == 0 }

// Std converts to time.Duration (panics on overflow-scale values; callers
// clamp MaxRun first).
func (d Duration) Std() time.Duration { return time.Duration(d.Seconds) * time.Second }
