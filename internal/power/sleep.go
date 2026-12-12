// Sleep/lid warnings (away-spec.md sections 7.2 and 4.3 step 4): away
// queries SCHEME_CURRENT SUB_SLEEP STANDBYIDLE and HIBERNATEIDLE and
// SUB_BUTTONS LIDACTION through powercfg, and WARNS (never rejects, at
// `away add` and `away status`) when the machine may sleep while away
// jobs are pending. Wake-to-run is the configured mitigation
// (Task Scheduler, section 8).
//
// Parsing rules (spec section 7.1, HIBERNATEIDLE decision): the query
// output is segmented by the setting's GUID text — never by a localized
// label — and only the hexadecimal "Current AC/DC Power Setting Index"
// values are read, via the documented regexes below. LIDACTION values:
// 0 = do nothing, 1 = sleep, 2 = hibernate, 3 = shutdown. A timeout of
// 0 means "never".
package power

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"away/internal/job"
)

// Setting GUIDs (documented text anchors; labels are localized).
const (
	guidStandbyIdle = "29f6c1db-86da-48c5-9fdb-f2b67b1f44da" // SUB_SLEEP STANDBYIDLE
	guidHibernate   = "9d7815a6-7ee4-497e-8888-515a05f02364" // SUB_SLEEP HIBERNATEIDLE
	guidLidAction   = "5ca83367-6e45-459f-a27b-476b1d01c936" // SUB_BUTTONS LIDACTION
)

// SleepQueryTimeout bounds one powercfg query. Explicit per the brief.
const SleepQueryTimeout = 10 * time.Second

// ac/dc index regexes (the only parsing performed on powercfg output).
var (
	acIndexRe = regexp.MustCompile(`(?i)Current AC Power Setting Index:\s*0x([0-9a-fA-F]+)`)
	dcIndexRe = regexp.MustCompile(`(?i)Current DC Power Setting Index:\s*0x([0-9a-fA-F]+)`)
)

// SleepSettings is the parsed outcome of one powercfg query block.
// OnAC/OnDC seconds are nil when the value could not be read (warn-only:
// unreadable settings produce no warning, not a false one).
type SleepSettings struct {
	StandbyIdleAC, StandbyIdleDC *int // seconds; 0 = never
	HibernateAC, HibernateDC     *int // seconds; 0 = never
	LidAC, LidDC                 *int // 0 = do nothing
}

// ParseSleepQuery extracts SleepSettings from combined powercfg /query
// output (all three settings in one call is fine: segmentation is by
// GUID). The error is non-fatal by design: callers warn-only.
func ParseSleepQuery(output string) (SleepSettings, error) {
	var s SleepSettings
	parse := func(guid string, into **int, into2 **int) error {
		seg, ok := segmentByGUID(output, guid)
		if !ok {
			return fmt.Errorf("sleep: setting %s not found in powercfg output", guid)
		}
		*into = indexFrom(seg, acIndexRe)
		*into2 = indexFrom(seg, dcIndexRe)
		if *into == nil && *into2 == nil {
			return fmt.Errorf("sleep: no AC/DC index found for setting %s", guid)
		}
		return nil
	}
	if err := parse(guidStandbyIdle, &s.StandbyIdleAC, &s.StandbyIdleDC); err != nil {
		return s, err
	}
	if err := parse(guidHibernate, &s.HibernateAC, &s.HibernateDC); err != nil {
		return s, err
	}
	if err := parse(guidLidAction, &s.LidAC, &s.LidDC); err != nil {
		return s, err
	}
	return s, nil
}

// segmentByGUID returns the text from the line containing guid to the
// next "Power Setting GUID:" line (or the end), case-insensitive on the
// GUID itself — GUID text is locale-independent.
func segmentByGUID(output, guid string) (string, bool) {
	lower := strings.ToLower(output)
	i := strings.Index(lower, strings.ToLower(guid))
	if i < 0 {
		return "", false
	}
	rest := output[i+len(guid):]
	next := strings.Index(lower[i+len(guid):], "power setting guid:")
	if next >= 0 {
		rest = rest[:next]
	}
	return rest, true
}

// indexFrom applies one documented regex to the segment; the first
// match wins (the query's "Current ... Index" lines appear once per
// index for SCHEME_CURRENT).
func indexFrom(seg string, re *regexp.Regexp) *int {
	m := re.FindStringSubmatch(seg)
	if m == nil {
		return nil
	}
	v, err := strconv.ParseInt(m[1], 16, 64)
	if err != nil || v < 0 || v > 1<<31-1 {
		return nil
	}
	n := int(v)
	return &n
}

// activeDC reports whether the machine is running on battery, given a
// power reading (used to pick the AC vs DC index for the warnings).
func activeDC(ps job.PowerStatus, err error) bool {
	if err != nil || ps.Unknown {
		return false // can't tell: check AC values (the conservative default is handled by the caller warning on either)
	}
	return !ps.OnAC
}

// SleepWarnings turns parsed settings plus the current power reading
// into human warnings, checked on the ACTIVE power source (AC index on
// AC, DC index on battery). When the source is unknown, either index
// enabling sleep warns (warn-only, never reject, spec section 4.3
// step 4). Unreadable values count as "never" (no false warnings).
func SleepWarnings(s SleepSettings, ps job.PowerStatus, err error) []string {
	if err != nil {
		return nil // unreadable power state: no warning rather than a false one
	}
	dc := activeDC(ps, err)
	standby, hibernate, lid := s.StandbyIdleAC, s.HibernateAC, s.LidAC
	switch {
	case dc:
		standby, hibernate, lid = s.StandbyIdleDC, s.HibernateDC, s.LidDC
	case ps.Unknown:
		// Source unknown: either index enabling sleep warns.
		if !nonZero(standby) && !nonZero(hibernate) {
			standby, hibernate = s.StandbyIdleDC, s.HibernateDC
		}
	}
	var w []string
	if nonZero(standby) || nonZero(hibernate) {
		w = append(w, "machine may sleep; overnight runs need wake-to-run")
	}
	if nonZero(lid) {
		w = append(w, "closing the lid may sleep the machine; overnight runs need the lid open")
	}
	return w
}

// nonZero reports whether p is non-nil and not zero (0 = never/do nothing).
func nonZero(p *int) bool {
	return p != nil && *p != 0
}

// QuerySleep queries powercfg through PowerShell with an explicit
// timeout (SleepQueryTimeout) and returns parsed settings. On
// non-Windows hosts, or on any query/parse failure, the returned error
// is non-fatal: callers warn-only.
func QuerySleep(ctx context.Context) (SleepSettings, error) {
	return querySleep(ctx)
}

// commandContext builds the bounded context for one query.
func commandContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, SleepQueryTimeout)
}
