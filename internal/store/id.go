// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"away/internal/job"
	"away/internal/pathutil"
)

// Job identity (spec §4.1, tightened): the first 2 base-36 chars of
// SHA-256 over foldedDir + "\n" + target + "\n" + sortedVars, where
// foldedDir is pathutil.Fold(pathutil.Normalize(dir)) and sortedVars
// is "KEY=value" lines sorted by key (byte order) joined with "\n"
// (empty map -> empty string). On collision the base-36 prefix grows
// by 1 char (3, 4, ...) until unique; the persisted id carries its
// actual length. Recomputing the same identity always yields the
// same id, which is what makes re-add idempotent.

const idBaseLen = 2

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// base36FromHex converts a hash in hex to lower-case base-36 digits.
func base36FromHex(hexStr string) (string, error) {
	n, ok := new(big.Int).SetString(hexStr, 16)
	if !ok {
		return "", fmt.Errorf("store: invalid hash %q", hexStr)
	}
	return n.Text(36), nil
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

// InDir reports whether j's folder is real, a path pathutil.Resolve
// returned (the caller resolves once, not once per job). A record with
// ShownDir holds the real folder already; an older one is resolved here.
func InDir(j job.Job, real string) bool {
	if pathutil.EqualFold(j.Dir, real) {
		return true
	}
	return j.ShownDir == "" && pathutil.EqualFold(pathutil.Resolve(j.Dir), real)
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

// ComputeID returns the base (2 alphanumeric char) id for an identity.
func ComputeID(dir, target string, vars map[string]string) (string, error) {
	folded, err := foldDir(dir)
	if err != nil {
		return "", fmt.Errorf("store: compute id: %w", err)
	}
	h := sha256Hex(canonicalInput(folded, target, vars))
	b36, err := base36FromHex(h)
	if err != nil {
		return "", fmt.Errorf("store: compute id: %w", err)
	}
	if len(b36) < idBaseLen {
		return "", fmt.Errorf("store: hash too short (%d base-36 chars)", len(b36))
	}
	return b36[:idBaseLen], nil
}

// UniqueID returns the collision-extended id for an identity against
// existing jobs (2 alphanumeric chars, +1 per collision step).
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
	real := pathutil.Resolve(dir)
	// Same identity keeps its id (idempotent re-add), including a
	// legacy 6-hex id stored before the short-id format.
	for _, j := range existing {
		if j.Target != target || canonicalVars(j.Vars) != canonicalVars(vars) {
			continue
		}
		if InDir(j, real) {
			return j.ID, nil
		}
	}
	hexStr := hashHex(input)
	b36, err := base36FromHex(hexStr)
	if err != nil {
		return "", err
	}
	if len(b36) < idBaseLen {
		return "", fmt.Errorf("store: hash too short (%d base-36 chars)", len(b36))
	}
	byID := make(map[string]job.Job, len(existing))
	for _, j := range existing {
		if _, dup := byID[j.ID]; !dup {
			byID[j.ID] = j
		}
	}
	for n := idBaseLen; n <= len(b36); n++ {
		cand := b36[:n]
		if _, taken := byID[cand]; !taken {
			return cand, nil
		}
	}
	return "", fmt.Errorf("store: id space exhausted for target %q", target)
}
