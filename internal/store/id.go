// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"away/internal/job"
	"away/internal/pathutil"
)

// Job identity (spec §4.1, tightened): the first 6 hex chars of
// SHA-256 over foldedDir + "\n" + target + "\n" + sortedVars, where
// foldedDir is pathutil.Fold(pathutil.Normalize(dir)) and sortedVars
// is "KEY=value" lines sorted by key (byte order) joined with "\n"
// (empty map -> empty string). On collision the hex prefix grows by
// 2 chars (8, 10, ...) until unique; the persisted id carries its
// actual length. Recomputing the same identity always yields the
// same id, which is what makes re-add idempotent.

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (s *Store) hashHexFn() func(string) string {
	if s.HashHex != nil {
		return s.HashHex
	}
	return sha256Hex
}

func foldDir(dir string) (string, error) {
	n, err := pathutil.Normalize(dir)
	if err != nil {
		return "", err
	}
	return pathutil.Fold(n), nil
}

func canonicalVars(vars map[string]string) string {
	if len(vars) == 0 {
		return ""
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + vars[k]
	}
	return strings.Join(parts, "\n")
}

func canonicalInput(foldedDir, target string, vars map[string]string) string {
	return foldedDir + "\n" + target + "\n" + canonicalVars(vars)
}

// ComputeID returns the base (6 hex char) id for an identity.
func ComputeID(dir, target string, vars map[string]string) (string, error) {
	folded, err := foldDir(dir)
	if err != nil {
		return "", fmt.Errorf("store: compute id: %w", err)
	}
	h := sha256Hex(canonicalInput(folded, target, vars))
	return h[:6], nil
}

// UniqueID returns the collision-extended id for an identity against
// existing jobs (6 hex chars, +2 per collision step).
func UniqueID(existing []job.Job, dir, target string, vars map[string]string) (string, error) {
	return uniqueIDWithHash(sha256Hex, existing, dir, target, vars)
}

func (s *Store) uniqueID(existing []job.Job, dir, target string, vars map[string]string) (string, error) {
	return uniqueIDWithHash(s.hashHexFn(), existing, dir, target, vars)
}

func uniqueIDWithHash(hashHex func(string) string, existing []job.Job, dir, target string, vars map[string]string) (string, error) {
	folded, err := foldDir(dir)
	if err != nil {
		return "", fmt.Errorf("store: compute id: %w", err)
	}
	input := canonicalInput(folded, target, vars)
	hexStr := hashHex(input)
	if len(hexStr) < 6 {
		return "", fmt.Errorf("store: hash too short (%d hex chars)", len(hexStr))
	}
	byID := make(map[string]job.Job, len(existing))
	for _, j := range existing {
		if _, dup := byID[j.ID]; !dup {
			byID[j.ID] = j
		}
	}
	for n := 6; n <= len(hexStr); n += 2 {
		cand := hexStr[:n]
		ex, taken := byID[cand]
		if !taken {
			return cand, nil
		}
		// Taken: same identity keeps its id (idempotent re-add);
		// a different identity extends the prefix.
		exFolded, ferr := foldDir(ex.Dir)
		if ferr != nil {
			exFolded = pathutil.Fold(ex.Dir)
		}
		if canonicalInput(exFolded, ex.Target, ex.Vars) == input {
			return cand, nil
		}
	}
	return "", fmt.Errorf("store: id space exhausted for target %q", target)
}
