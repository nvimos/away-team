// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
//
// Package makefile discovers Makefile variable names for admission
// (brief D14/D21): primarily via `make -pq` — never a bare `-p`, which
// would also build the default target — parsed from the variable dump
// with origin info, with a regex-over-file fallback used only when
// make itself fails. Rejection of a user variable requires make to
// report it undefined AND (on the fallback path) absent from the file
// text; on the make path the dump is authoritative.
//
// Exit-code facts relied on (GNU make, verified against 4.4.1):
//   - `make -pq` prints the full database, builds nothing, and exits
//     1 when the default goal is out of date (the usual case),
//     0 when up to date, 2 on error (a partial dump may still print).
//     Discovery therefore accepts exit 0 or 1 with a parseable dump
//     and treats exit >= 2 (or a spawn failure, or an unparseable dump)
//     as make failure -> regex fallback.
//   - Target and status-line checks read the rule database of
//     `make -pqRr <nonexistent>` (never -n or -q on a real target: both
//     still run `+` recipe lines and $(MAKE) lines). No database (a
//     parse error) is an error, quoting stderr.
//
// Discovery still evaluates $(shell ...) lines at parse time, exactly
// like any make invocation: callers must run it inside the probe
// tripwire (W2) and must not point it at an untrusted tree bare.
// The default runner strips MAKEFLAGS/MFLAGS/MAKELEVEL/MAKE_TERMOUT/
// MAKE_TERMERR (an inherited -n would corrupt results), keeps the
// rest of the environment (env-only variables such as JOBS are
// legitimately discoverable), and forces LC_ALL=C/LANGUAGE=C so dump
// origin words ("environment", "makefile (from ...)") are stable.
//
// Known limitations (documented, pinned by tests):
//   - Multi-line variable values in the dump: only the first line's
//     name is reliably captured; the value is truncated there.
//   - The regex fallback scans the Makefile set in the job folder
//     only. It does not follow `include` directives (make -pq does),
//     and does not see target-specific assignments ("tgt: VAR=v").
//     That is the fallback path only; make success needs neither.
package makefile

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"away/internal/toolpaths"
)

// defaultMake resolves an empty makeExe through the shared tool
// resolver (TASK-332: PATH, then built-in known locations; the config
// tier lands with TASK-333), falling back to the bare name so the
// spawn failure reports exactly as before when nothing hits.
func defaultMake(makeExe string) string {
	if makeExe != "" {
		return makeExe
	}
	if p := toolpaths.Lookup("make", nil, nil); p != "" {
		return p
	}
	return "make"
}

// Discovery sources.
const (
	SourceMake  = "make"
	SourceRegex = "regex"
)

// Variable origins (normalized from the dump's origin comments).
const (
	OriginFile        = "file"
	OriginEnvironment = "environment"
	OriginCommandLine = "command line"
	OriginOverride    = "override"
	OriginDefault     = "default"
	OriginAutomatic   = "automatic"
	OriginInternal    = "internal" // bare "# makefile" entries (MAKEFLAGS...)
	OriginUnknown     = ""
)

// VarInfo is one discovered variable.
type VarInfo struct {
	Name   string // Makefile spelling
	Value  string // dump value (first line only; see limitations)
	Origin string // one of the Origin* constants
	Source string // e.g. "Makefile:3", "environment", raw origin text
}

// Discovery is the result of Discover.
type Discovery struct {
	Vars     []VarInfo // every discovered variable, sorted by name
	Source   string    // SourceMake or SourceRegex
	MakeExit int       // exit code of the make invocation (-1 if spawn failed); 0 for pure regex calls
	Stderr   string    // make's stderr (capped), for the user-facing error text
	MakeErr  error     // why make failed, when Source == SourceRegex (nil on the make path)
}

// internalNames are never user-matchable even when the dump classifies
// them as file/environment (they describe this make run, not knobs).
var internalNames = map[string]bool{
	"MAKEFLAGS": true, "MFLAGS": true, "MAKELEVEL": true,
	"GNUMAKEFLAGS": true, "MAKE_COMMAND": true, "MAKEFILE_LIST": true,
	"CURDIR": true, "MAKE": true, "MAKE_TERMOUT": true, "MAKE_TERMERR": true,
}

// Matchable reports whether v is a user variable away may accept:
// defined in a Makefile, on the command line, via override, or in the
// environment — excluding dot-names, automatics, defaults and
// make-internal names.
func (v VarInfo) Matchable() bool {
	if strings.HasPrefix(v.Name, ".") || internalNames[v.Name] {
		return false
	}
	switch v.Origin {
	case OriginFile, OriginEnvironment, OriginCommandLine, OriginOverride:
		return true
	}
	return false
}

// MatchableVars returns the user-matchable subset of d.Vars.
func (d Discovery) MatchableVars() []VarInfo {
	var out []VarInfo
	for _, v := range d.Vars {
		if v.Matchable() {
			out = append(out, v)
		}
	}
	return out
}

// SortedNames returns the sorted matchable names (for error text).
func (d Discovery) SortedNames() []string {
	seen := map[string]bool{}
	var names []string
	for _, v := range d.MatchableVars() {
		if !seen[v.Name] {
			seen[v.Name] = true
			names = append(names, v.Name)
		}
	}
	sort.Strings(names)
	return names
}

// Lookup finds a variable by exact spelling first, else by a unique
// case-insensitive match. Ambiguous fold matches return ok=false.
func (d Discovery) Lookup(name string) (VarInfo, bool) {
	var foldHit *VarInfo
	for i := range d.Vars {
		v := d.Vars[i]
		if !v.Matchable() {
			continue
		}
		if v.Name == name {
			return v, true
		}
		if strings.EqualFold(v.Name, name) {
			if foldHit != nil {
				return VarInfo{}, false
			}
			hit := v
			foldHit = &hit
		}
	}
	if foldHit != nil {
		return *foldHit, true
	}
	return VarInfo{}, false
}

// Runner executes make (or a fake in tests). Implementations report a
// non-nil err ONLY for spawn failures; a process that ran and exited
// nonzero returns err == nil with its exit code.
type Runner interface {
	Run(ctx context.Context, dir, exe string, args ...string) (stdout, stderr string, exitCode int, err error)
}

// execRunner is the real Runner.
type execRunner struct{}

func (execRunner) Run(ctx context.Context, dir, exe string, args ...string) (string, string, int, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Env = discoveryEnv()
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState != nil {
			// Process ran and exited (possibly nonzero/signaled).
			return outBuf.String(), errBuf.String(), cmd.ProcessState.ExitCode(), nil
		}
		return outBuf.String(), errBuf.String(), -1, err
	}
	return outBuf.String(), errBuf.String(), 0, nil
}

// discoveryEnv strips inherited make-control variables and pins the
// locale so dump origin words stay English.
func discoveryEnv() []string {
	strip := map[string]bool{
		"MAKEFLAGS": true, "MFLAGS": true, "MAKELEVEL": true,
		"MAKE_TERMOUT": true, "MAKE_TERMERR": true,
		"LC_ALL": true, "LANGUAGE": true,
	}
	out := make([]string, 0, 64)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !strip[k] {
			out = append(out, kv)
		}
	}
	return append(out, "LC_ALL=C", "LANGUAGE=C")
}

// Discover runs `make -pq` in dir via the real runner, falling back
// to the regex file scan only when make fails. An empty makeExe is
// resolved by the tool resolver (TASK-332). Caller duties: tripwire
// (see package notes) and a live context.
func Discover(ctx context.Context, dir, makeExe string) (Discovery, error) {
	return DiscoverWithRunner(ctx, dir, makeExe, execRunner{})
}

// DiscoverWithRunner is Discover with an injected Runner (tests).
func DiscoverWithRunner(ctx context.Context, dir, makeExe string, r Runner) (Discovery, error) {
	if dir == "" {
		return Discovery{}, fmt.Errorf("makefile: empty directory")
	}
	if r == nil {
		r = execRunner{}
	}
	makeExe = defaultMake(makeExe)
	stdout, stderr, code, rerr := r.Run(ctx, dir, makeExe, "-pq")
	disc := Discovery{MakeExit: code, Stderr: truncate(stderr, 4096)}
	if ctx.Err() != nil {
		return Discovery{}, fmt.Errorf("makefile: discovery interrupted: %w", ctx.Err())
	}
	var makeErr error
	if rerr != nil {
		makeErr = fmt.Errorf("make -pq failed to run: %w", rerr)
		disc.MakeExit = -1
	} else if code != 0 && code != 1 {
		makeErr = fmt.Errorf("make -pq exited %d", code)
	}
	if makeErr == nil {
		vars, perr := ParseDump(stdout)
		if perr != nil {
			makeErr = fmt.Errorf("make -pq output unparseable: %v", perr)
		} else {
			sortVars(vars)
			disc.Vars = vars
			disc.Source = SourceMake
			return disc, nil
		}
	}
	// Make failed: regex fallback over the Makefile set.
	disc.MakeErr = makeErr
	scan, ferr := ScanFiles(dir)
	if ferr != nil {
		return Discovery{}, fmt.Errorf("makefile: %v; file scan fallback failed: %v", makeErr, ferr)
	}
	scan.MakeErr = makeErr
	scan.MakeExit = disc.MakeExit
	scan.Stderr = disc.Stderr
	return scan, nil
}

func sortVars(vars []VarInfo) {
	sort.SliceStable(vars, func(i, j int) bool {
		if vars[i].Name != vars[j].Name {
			return vars[i].Name < vars[j].Name
		}
		return vars[i].Origin < vars[j].Origin
	})
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return s[:max] + "...(truncated)"
	}
	return s
}

// ParseDump parses a `make -p` variable dump (the "# Variables"
// section, up to the hash-table stats trailer). It returns variables
// in dump order with normalized origins. An error is returned when no
// Variables section is present at all.
func ParseDump(out string) ([]VarInfo, error) {
	varRe := regexp.MustCompile(`^(\S+)\s*(:=|=)\s?(.*)$`)
	inVars := false
	seenVars := false
	pendingRaw := ""
	pendingHas := false
	var vars []VarInfo
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		t := strings.TrimSpace(line)
		if !inVars {
			if t == "# Variables" {
				inVars = true
				seenVars = true
			}
			continue
		}
		if strings.HasPrefix(t, "# variable set hash-table stats") ||
			strings.HasPrefix(t, "# Pattern-specific") {
			break
		}
		if strings.HasPrefix(t, "#") {
			pendingRaw = strings.TrimSpace(strings.TrimPrefix(t, "#"))
			pendingHas = true
			continue
		}
		if t == "" {
			continue
		}
		m := varRe.FindStringSubmatch(line)
		if m == nil {
			pendingHas = false
			continue
		}
		origin, source := OriginUnknown, ""
		if pendingHas {
			origin, source = classifyOrigin(pendingRaw)
		}
		vars = append(vars, VarInfo{Name: m[1], Value: m[3], Origin: origin, Source: source})
		pendingHas = false
	}
	if !seenVars {
		return nil, fmt.Errorf("makefile: no '# Variables' section in make dump")
	}
	return vars, nil
}

func classifyOrigin(raw string) (origin, source string) {
	switch {
	case strings.Contains(raw, "override"):
		return OriginOverride, extractFrom(raw)
	case strings.HasPrefix(raw, "environment"):
		return OriginEnvironment, "environment"
	case strings.HasPrefix(raw, "command line"):
		return OriginCommandLine, "command line"
	case strings.HasPrefix(raw, "automatic"):
		return OriginAutomatic, "automatic"
	case strings.HasPrefix(raw, "default"):
		return OriginDefault, "default"
	case strings.HasPrefix(raw, "makefile (from"):
		return OriginFile, extractFrom(raw)
	case raw == "makefile":
		return OriginInternal, "makefile"
	default:
		return OriginUnknown, raw
	}
}

// extractFrom turns "(from 'Makefile', line 3)" into "Makefile:3".
// Anchored on "(from" because override origins quote their keyword
// first: "'override' directive (from 'Makefile', line 6)".
func extractFrom(raw string) string {
	fromIdx := strings.Index(raw, "(from '")
	if fromIdx < 0 {
		return raw
	}
	rest := raw[fromIdx+len("(from '"):]
	q2 := strings.IndexByte(rest, '\'')
	if q2 < 0 {
		return raw
	}
	file := rest[:q2]
	tail := rest[q2+1:]
	if _, line, ok := strings.Cut(tail, ", line "); ok {
		line = strings.TrimSpace(line)
		line = strings.TrimSuffix(line, ")")
		return file + ":" + line
	}
	return file
}

// MakefileNames in GNU make precedence order.
var MakefileNames = []string{"GNUmakefile", "makefile", "Makefile"}

// FindMakefile returns the Makefile GNU make would read in dir.
func FindMakefile(dir string) (string, error) {
	for _, name := range MakefileNames {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("makefile: no Makefile (looked for %s in %s)", strings.Join(MakefileNames, ", "), dir)
}

var (
	assignRe = regexp.MustCompile(`^\s*(?:export\s+|override\s+)*([A-Za-z_][A-Za-z0-9_.\-]*)\s*(?::=|\+=|\?=|!=|=)`)
	defineRe = regexp.MustCompile(`^\s*define\s+([A-Za-z_][A-Za-z0-9_.\-]*)`)
	bareExRe = regexp.MustCompile(`^\s*export\s+([A-Za-z_][A-Za-z0-9_.\-]*)\s*$`)
)

// ScanFiles is the regex fallback: it scans every Makefile-set file
// present in dir (GNUmakefile, makefile, Makefile) for variable
// definitions. It does not follow include directives and does not see
// target-specific assignments (documented limitations). Duplicate
// exact names keep the first spelling in precedence order;
// case-variant twins are both kept for NormalizeVars to disambiguate.
func ScanFiles(dir string) (Discovery, error) {
	found := false
	seen := map[string]bool{}
	var vars []VarInfo
	for _, name := range MakefileNames {
		p := filepath.Join(dir, name)
		data, err := os.ReadFile(p) //nolint:gosec // path is dir-joined from fixed names
		if err != nil {
			continue
		}
		found = true
		for i, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSuffix(raw, "\r")
			if strings.HasPrefix(line, "\t") {
				continue // recipe line
			}
			code := line
			if idx := strings.Index(code, "#"); idx >= 0 {
				code = code[:idx]
			}
			var varName string
			if m := defineRe.FindStringSubmatch(code); m != nil {
				varName = m[1]
			} else if m := assignRe.FindStringSubmatch(code); m != nil {
				varName = m[1]
			} else if m := bareExRe.FindStringSubmatch(code); m != nil {
				varName = m[1]
			} else {
				continue
			}
			if seen[varName] {
				continue
			}
			seen[varName] = true
			vars = append(vars, VarInfo{
				Name:   varName,
				Origin: OriginFile,
				Source: fmt.Sprintf("%s:%d", name, i+1),
			})
		}
	}
	if !found {
		return Discovery{}, fmt.Errorf("makefile: no Makefile (looked for %s in %s)", strings.Join(MakefileNames, ", "), dir)
	}
	sortVars(vars)
	return Discovery{Vars: vars, Source: SourceRegex}, nil
}

// probeTarget is a target name no Makefile defines. `make -pqRr
// <probeTarget>` prints the whole rule database and runs nothing:
// -n and -q both still EXECUTE recipe lines prefixed with `+` and lines
// containing $(MAKE) (GNU make manual, "Instead of Executing Recipes"),
// so the add-time checks never use them with a real target.
const probeTarget = "away--no-such-target"

// ruleInfo is one rule of the `make -p` database.
type ruleInfo struct {
	prereqs []string
	recipe  []string
}

// readRules runs `make -pqRr <probeTarget> <vars>` and returns the rules
// of the "# Files" section (entries marked "# Not a target:" are not
// rules). The exit code is not inspected: 2 (no rule for the probe) is
// the normal answer. No database means make could not read the
// Makefile and is an error quoting stderr.
func readRules(ctx context.Context, dir, makeExe string, vars []string, r Runner) (map[string]ruleInfo, string, error) {
	if dir == "" {
		return nil, "", fmt.Errorf("makefile: empty directory")
	}
	if r == nil {
		r = execRunner{}
	}
	args := append([]string{"-pqRr", probeTarget}, vars...)
	stdout, stderr, code, rerr := r.Run(ctx, dir, defaultMake(makeExe), args...)
	if ctx.Err() != nil {
		return nil, "", fmt.Errorf("makefile: rule check interrupted: %w", ctx.Err())
	}
	if rerr != nil {
		return nil, "", fmt.Errorf("makefile: make -p failed to run: %w", rerr)
	}
	rules, ok := parseRules(stdout)
	if !ok {
		return nil, "", fmt.Errorf("makefile: make -p exited %d without a rule database: %s", code, truncate(stderr, 500))
	}
	return rules, stdout, nil
}

// parseRules reads the "# Files" section of a `make -p` dump. ok is
// false when the dump has no such section.
func parseRules(dump string) (map[string]ruleInfo, bool) {
	rules := map[string]ruleInfo{}
	inFiles, notTarget := false, false
	cur := ""
	inRecipe := false
	for _, line := range strings.Split(strings.ReplaceAll(dump, "\r\n", "\n"), "\n") {
		switch {
		case line == "# Files":
			inFiles = true
			continue
		case !inFiles:
			continue
		case strings.HasPrefix(line, "# files hash-table stats"):
			return rules, true
		case line == "# Not a target:":
			notTarget = true
			continue
		case strings.HasPrefix(line, "#"):
			inRecipe = strings.HasPrefix(line, "#  recipe to execute")
			continue
		case line == "":
			cur, inRecipe, notTarget = "", false, false
			continue
		case strings.HasPrefix(line, "\t"):
			if inRecipe && cur != "" {
				ri := rules[cur]
				ri.recipe = append(ri.recipe, strings.TrimPrefix(line, "\t"))
				rules[cur] = ri
			}
			continue
		}
		name, rest, found := strings.Cut(line, ":")
		if !found || strings.ContainsAny(name, "= \t") {
			cur = ""
			continue
		}
		inRecipe = false
		if notTarget {
			cur, notTarget = "", false
			continue
		}
		cur = name
		ri := rules[name]
		ri.prereqs = append(ri.prereqs, strings.Fields(strings.ReplaceAll(rest, "|", " "))...)
		rules[name] = ri
	}
	return rules, inFiles
}

// CheckTarget reports whether target has a rule, read from the
// `make -pqRr` database (see probeTarget): no recipe runs, not even `+`
// lines. A target that only exists as a file is not a rule.
func CheckTarget(ctx context.Context, dir, makeExe, target string) (bool, error) {
	return CheckTargetWithRunner(ctx, dir, makeExe, target, execRunner{})
}

// CheckTargetWithRunner is CheckTarget with an injected Runner.
func CheckTargetWithRunner(ctx context.Context, dir, makeExe, target string, r Runner) (bool, error) {
	if target == "" || strings.HasPrefix(target, "-") || strings.ContainsAny(target, " \t\r\n") {
		return false, fmt.Errorf("makefile: invalid target name %q", target)
	}
	// away_check names the asked target; real make ignores the variable,
	// the test fakemake answers with a rule for it.
	rules, _, err := readRules(ctx, dir, makeExe, []string{"away_check=" + target}, r)
	if err != nil {
		return false, err
	}
	_, ok := rules[target]
	return ok, nil
}

// ShowsStatusLine reports whether the recipe of target shows the status
// line ("remaining work"), following prerequisites and recursive
// `$(MAKE) ... <target>` lines to the targets they name. The recipes
// come from the rule database and are never executed (see probeTarget);
// variable references in recipes are expanded from the same dump's
// "# Variables" section before the scan (TASK-356). A spawn failure is
// returned as an error.
func ShowsStatusLine(ctx context.Context, dir, makeExe, target string, vars []string, r Runner) (bool, error) {
	rules, dump, err := readRules(ctx, dir, makeExe, vars, r)
	if err != nil {
		return false, err
	}
	varDB := makeVariableMap(dump)
	seen := map[string]bool{}
	var walk func(name string, depth int) bool
	walk = func(name string, depth int) bool {
		ri, ok := rules[name]
		if !ok || seen[name] || depth > 8 {
			return false
		}
		seen[name] = true
		for _, rawLine := range ri.recipe {
			line := expandMakeVars(rawLine, varDB)
			if strings.Contains(strings.ToLower(line), "remaining work") {
				return true
			}
			for _, t := range recursiveMakeTargets(rawLine) {
				if walk(t, depth+1) {
					return true
				}
			}
		}
		for _, p := range ri.prereqs {
			if walk(p, depth+1) {
				return true
			}
		}
		return false
	}
	return walk(target, 0), nil
}

// makeVariableMap parses the "# Variables" section of a make -p dump
// into a name -> value table; a missing section yields an empty map.
func makeVariableMap(dump string) map[string]string {
	parsed, err := ParseDump(dump)
	if err != nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(parsed))
	for _, v := range parsed {
		out[v.Name] = v.Value
	}
	return out
}

// expandMakeVars expands $(NAME) and ${NAME} references whose NAME is in
// vars, recursively (depth-limited, cycle-safe). Unknown references,
// make functions and automatic variables stay verbatim; $$ is preserved.
func expandMakeVars(s string, vars map[string]string) string {
	return expandMakeVarsDepth(s, vars, 0, map[string]bool{})
}

func expandMakeVarsDepth(s string, vars map[string]string, depth int, active map[string]bool) string {
	if depth > 10 || !strings.Contains(s, "$") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			b.WriteByte('$')
			break
		}
		if s[i+1] == '$' {
			b.WriteString("$$")
			i += 2
			continue
		}
		open := s[i+1]
		if open != '(' && open != '{' {
			b.WriteString(s[i : i+2])
			i += 2
			continue
		}
		closeCh := byte(')')
		if open == '{' {
			closeCh = '}'
		}
		rel := strings.IndexByte(s[i+2:], closeCh)
		if rel < 0 {
			b.WriteString(s[i:])
			break
		}
		end := i + 2 + rel
		name := s[i+2 : end]
		if v, ok := vars[name]; ok && !active[name] {
			active[name] = true
			b.WriteString(expandMakeVarsDepth(v, vars, depth+1, active))
			delete(active, name)
		} else {
			b.WriteString(s[i : end+1])
		}
		i = end + 1
	}
	return b.String()
}

// recursiveMakeTargets returns the plain target words of a recipe line
// that calls $(MAKE) (flags, VAR=value words and $(...) words dropped).
func recursiveMakeTargets(line string) []string {
	i := strings.Index(line, "$(MAKE)")
	n := len("$(MAKE)")
	if i < 0 {
		i = strings.Index(line, "${MAKE}")
	}
	if i < 0 {
		return nil
	}
	var out []string
	for _, w := range strings.Fields(line[i+n:]) {
		if strings.HasPrefix(w, "-") || strings.ContainsAny(w, "=$;&|<>\"'") {
			continue
		}
		out = append(out, w)
	}
	return out
}

// UnknownVarError is returned by NormalizeVars for a variable make
// does not define. Defined lists the matchable discovered names.
type UnknownVarError struct {
	Name    string
	Defined []string
}

func (e *UnknownVarError) Error() string {
	list := "(none defined)"
	if len(e.Defined) > 0 {
		list = strings.Join(e.Defined, ", ")
	}
	return fmt.Sprintf("unknown variable %q: not defined by Makefile; defined variables: %s", e.Name, list)
}

// AmbiguousVarError is returned when case-insensitive matching finds
// more than one discovered spelling and the user's spelling matches
// none of them exactly.
type AmbiguousVarError struct {
	Name       string
	Candidates []string
}

func (e *AmbiguousVarError) Error() string {
	return fmt.Sprintf("ambiguous variable %q: matches multiple Makefile spellings: %s", e.Name, strings.Join(e.Candidates, ", "))
}

// IsDryName reports whether name is DRY in any case (never stored).
func IsDryName(name string) bool {
	return strings.EqualFold(name, "dry")
}

// IsWetDryName reports whether name is wet or dry in any case.
func IsWetDryName(name string) bool {
	return strings.EqualFold(name, "wet") || strings.EqualFold(name, "dry")
}

// NormalizeVars maps user variable names to their discovered Makefile
// spelling (case-insensitive match; exact-case match wins over fold
// twins). DRY in any case is stripped silently. Unknown names are
// rejected with an UnknownVarError listing the defined variables.
// Two user names mapping to one discovered spelling is an error, as
// are empty names and names containing '=' or whitespace. Values are
// passed through unchanged.
func NormalizeVars(user map[string]string, d Discovery) (map[string]string, error) {
	byExact := map[string]VarInfo{}
	byFold := map[string][]VarInfo{}
	for _, v := range d.MatchableVars() {
		byExact[v.Name] = v
		k := strings.ToLower(v.Name)
		byFold[k] = append(byFold[k], v)
	}
	keys := make([]string, 0, len(user))
	for k := range user {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := map[string]string{}
	for _, k := range keys {
		if k == "" {
			return nil, fmt.Errorf("makefile: empty variable name")
		}
		if strings.ContainsAny(k, "= \t") {
			return nil, fmt.Errorf("makefile: invalid variable name %q", k)
		}
		if IsDryName(k) {
			continue
		}
		var hit VarInfo
		if exact, ok := byExact[k]; ok {
			hit = exact
		} else if cands := byFold[strings.ToLower(k)]; len(cands) == 1 {
			hit = cands[0]
		} else if len(cands) > 1 {
			names := make([]string, 0, len(cands))
			for _, c := range cands {
				names = append(names, c.Name)
			}
			sort.Strings(names)
			return nil, &AmbiguousVarError{Name: k, Candidates: names}
		} else {
			return nil, &UnknownVarError{Name: k, Defined: d.SortedNames()}
		}
		if _, dup := out[hit.Name]; dup {
			return nil, fmt.Errorf("makefile: multiple user spellings map to variable %q", hit.Name)
		}
		out[hit.Name] = user[k]
	}
	return out, nil
}

// includeRe matches GNU make include directives (include, -include,
// sinclude) with one or more space-separated paths.
var includeRe = regexp.MustCompile(`^\s*(?:-include|sinclude|include)\s+(.+?)\s*(?:#.*)?$`)

// defineEndRe ends a define block opened by defineRe.
var defineEndRe = regexp.MustCompile(`^\s*endef\s*(?:#.*)?$`)

// directiveNames are the GNU make directive/conditional keywords: a
// line whose first word is one of these is never a rule line, even
// when it contains a colon (`ifeq (a:b,c:d)`, `define X`, `include
// sub.mk`). A literal target named exactly like a directive keyword
// would be misclassified — a text-only limitation, documented in the
// away-spec bare invocation paragraph.
var directiveNames = map[string]bool{
	"ifeq": true, "ifneq": true, "ifdef": true, "ifndef": true,
	"else": true, "endif": true, "define": true, "endef": true,
	"include": true, "-include": true, "sinclude": true,
	"export": true, "unexport": true, "override": true,
	"undefine": true, "vpath": true, "private": true,
}

// assignColonRe matches the assignment operators whose colon is part
// of the operator (`:=`, `::=`); such a colon is never a rule colon.
var assignColonRe = regexp.MustCompile(`::?=`)

// ruleNameRe is the strict shape of a schedulable literal rule-target
// name: it must start with a letter, digit, underscore or path
// separator and may continue with the punctuation make accepts in
// target names. It rejects what the other checks have not already
// caught: assignment (`=`), comment (`#`), colon, and the leading
// recipe-modifier characters (`-`, `+`, `@` as first character).
var ruleNameRe = regexp.MustCompile(`^[A-Za-z0-9_/.][A-Za-z0-9_./+@-]*$`)

// ruleColon returns the position of the rule colon in line — the
// first colon that belongs to a rule — or -1 when the line is not a
// rule-shaped line at all: a recipe line (leading tab), a comment,
// a make directive/conditional/define/include line, a make
// function-call line (`$(error ...)`, `$(info ...)`, ...), or an
// assignment whose colon belongs to `:=`/`::=` or to a value right of
// an `=` (`FOO = a:b`, `FOO ?= c:d`). This is the shared
// classification for the bare listing's target scan (ruleTargets) and
// its knobs scan (TargetKnobs), so both agree on what a rule line is.
func ruleColon(line string) int {
	if strings.HasPrefix(line, "\t") {
		return -1 // recipe line
	}
	code := line
	if idx := strings.Index(code, "#"); idx >= 0 {
		code = code[:idx]
	}
	code = strings.TrimRight(code, " \t")
	if code == "" {
		return -1
	}
	first := strings.Fields(code)[0]
	if directiveNames[first] {
		return -1 // directive, conditional, define, include, export, ...
	}
	if strings.HasPrefix(first, "$(") || strings.HasPrefix(first, "${") {
		return -1 // make function-call line: prose, never a rule
	}
	sep := strings.Index(code, ":")
	if sep < 0 {
		return -1
	}
	if loc := assignColonRe.FindStringIndex(code); loc != nil && loc[0] == sep {
		return -1 // `:=`/`::=` assignment: the first colon is the operator
	}
	if strings.Contains(code[:sep], "=") {
		return -1 // assignment with a colon in the value (`FOO = a:b`)
	}
	return sep
}

// maxIncludeDepth bounds include following; a cycle or runaway chain
// simply stops, it is a listing aid, not an admission check.
const maxIncludeDepth = 8

// makefileLines is the logical line stream of the folder's Makefile
// set: the Makefile-set files in GNU make precedence order plus every
// file reachable through include directives (relative to dir or
// absolute; depth-limited, cycle-safe; unreadable files and
// wildcard/glob includes are skipped). Recipe lines (leading tab) stay
// in the stream — TargetKnobs reads them — but include lines are
// consumed here and never yielded, and define/endef bodies are
// dropped: their lines are variable text, and a `fake:` line inside a
// define body never defines a rule.
func makefileLines(dir string) []string {
	seenFiles := map[string]bool{}
	var lines []string
	var walk func(path string, depth int)
	walk = func(path string, depth int) {
		if depth > maxIncludeDepth || seenFiles[path] {
			return
		}
		seenFiles[path] = true
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		inDefine := false
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSuffix(raw, "\r")
			if inDefine {
				if defineEndRe.MatchString(line) {
					inDefine = false
				}
				continue
			}
			if !strings.HasPrefix(line, "\t") {
				if m := includeRe.FindStringSubmatch(line); m != nil {
					for _, inc := range strings.Fields(m[1]) {
						if strings.ContainsAny(inc, "$*?[{") {
							continue // wildcard/glob includes are out of scope
						}
						if !filepath.IsAbs(inc) {
							inc = filepath.Join(dir, inc)
						}
						walk(inc, depth+1)
					}
					continue
				}
				if defineRe.MatchString(line) {
					inDefine = true
					continue
				}
			}
			lines = append(lines, line)
		}
	}
	for _, name := range MakefileNames {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			walk(p, 0)
		}
	}
	return lines
}

// CompatibleTargets returns the literal rule targets visible from dir:
// the Makefile-set files plus every file reachable through include
// directives (depth-limited, cycle-safe). Only plain rule lines count:
// assignments (including a colon inside a value), make
// directives/conditionals, function-call lines (`$(error ...)` et
// al.), target-specific variable assignments and define bodies never
// define a rule. Pattern rules (targets with `%`), double-suffix
// rules, dot/special targets, and names containing unexpanded
// variables are excluded — they are not directly schedulable.
// Double-colon rules (`tgt::`) and path-like names (`sub/dir`) are
// schedulable and listed. The result is sorted and deduplicated.
// Errors are fatal only when no Makefile is found at all; unreadable
// includes are skipped (GNU make would error, but this listing must
// not lie about the files it did read).
func CompatibleTargets(dir string) ([]string, error) {
	if _, err := FindMakefile(dir); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var targets []string
	for _, line := range makefileLines(dir) {
		for _, t := range ruleTargets(line) {
			if !seen[t] {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	}
	sort.Strings(targets)
	return targets, nil
}

// ruleTargets extracts the schedulable literal targets from one rule
// line, or nil when the line is not a plain rule (recipe line,
// assignment, directive, conditional, function call, define,
// target-specific variable assignment, pattern/suffix rule,
// special/dot target, or variable-bearing name).
func ruleTargets(line string) []string {
	sep := ruleColon(line)
	if sep < 0 {
		return nil
	}
	code := line
	if idx := strings.Index(code, "#"); idx >= 0 {
		code = code[:idx]
	}
	code = strings.TrimRight(code, " \t")
	lhs, rhs := code[:sep], code[sep+1:]
	// A second colon right after the rule colon: a `::=` assignment,
	// or a double-colon rule (`tgt:: dep`) whose targets are real.
	if strings.HasPrefix(rhs, ":") {
		if len(rhs) > 1 && rhs[1] == '=' {
			return nil
		}
		rhs = "" // double-colon rule: the second colon is the separator
	}
	// Target-specific variable assignment (`tgt: VAR=1`): make defines
	// no rule for tgt, so it is not schedulable.
	if assignRe.MatchString(rhs) {
		return nil
	}
	var out []string
	for _, t := range strings.Fields(lhs) {
		switch {
		case strings.ContainsAny(t, "$%"):
			continue // variable ref, pattern rule
		case strings.HasPrefix(t, "."):
			continue // dot targets: GNU special rules and suffix rules
		case !ruleNameRe.MatchString(t):
			continue // not a plausible literal rule name
		}
		out = append(out, t)
	}
	return out
}

// FileVar is one variable assignment found by scanning the Makefile
// text (bare-invocation vars column, owner 2026-12-13).
type FileVar struct {
	Name  string
	Op    string // "?=", ":=", or "="
	Value string // right-hand side, trimmed, comments stripped
}

// fileVarRe captures name, operator and value of a plain assignment.
// += and != are skipped (appends and shell runs are not knobs), as are
// define blocks.
var fileVarRe = regexp.MustCompile(`^\s*(?:export\s+|override\s+)*([A-Za-z_][A-Za-z0-9_\-]*)\s*(\?=|:=|=)\s*(.*)$`)

// FileVars scans the folder's Makefile set and returns the variable
// assignments found there, first definition wins, sorted by name. The
// scan walks the same files as CompatibleTargets (Makefile set plus
// includes; define bodies dropped). It is text-only (no make
// invocation, no conditional evaluation) so it is cheap enough for
// the bare listing; inactive conditional branches are read like
// active ones.
func FileVars(dir string) []FileVar {
	seen := map[string]bool{}
	var vars []FileVar
	for _, line := range makefileLines(dir) {
		if strings.HasPrefix(line, "\t") {
			continue // recipe line
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = line[:idx]
		}
		m := fileVarRe.FindStringSubmatch(line)
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		vars = append(vars, FileVar{Name: m[1], Op: m[2], Value: strings.TrimSpace(m[3])})
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].Name < vars[j].Name })
	return vars
}

// varRefRe finds $(NAME) and ${NAME} references in rule text. NAME may
// contain hyphens: the contract's knobs (`max-runtime`) are hyphenated.
var varRefRe = regexp.MustCompile(`\$\(([\w-]+)\)|\$\{([\w-]+)\}`)

// TargetKnobs returns the variable names relevant to target: names
// referenced ($(N)/${N}) in any of the target's rule lines or recipe
// block, plus names set by target-specific assignments on the rule
// line (e.g. "test: N=2"). The scan walks the same files as
// CompatibleTargets (Makefile set plus includes), so a target defined
// in an included file is found there. Text-only, no make invocation;
// dependencies of the target are not followed — only the target's own
// text.
func TargetKnobs(dir, target string) []string {
	inBlock := false
	seen := map[string]bool{}
	add := func(s string) {
		for _, m := range varRefRe.FindAllStringSubmatch(s, -1) {
			if m[1] != "" {
				seen[m[1]] = true
			}
			if m[2] != "" {
				seen[m[2]] = true
			}
		}
	}
	for _, line := range makefileLines(dir) {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			if inBlock {
				add(line)
			}
			continue
		}
		inBlock = false
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = line[:idx]
		}
		ci := ruleColon(line)
		if ci < 0 {
			continue
		}
		head := strings.TrimSpace(line[:ci])
		matched := false
		for _, n := range strings.Fields(head) {
			if n == target {
				matched = true
			}
		}
		if !matched {
			continue
		}
		inBlock = true
		add(line)
		// target-specific assignments: "tgt: VAR=v VAR2=v"
		for _, m := range targetSpecificRe.FindAllStringSubmatch(line, -1) {
			seen[m[1]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// TargetUsesWetDry reports whether target is gated by a wet/dry switch:
// its own rule or recipe, a prerequisite's rule (recursively), or a
// Makefile variable definition reached from either references a wet or
// dry variable (any case). Variable definitions are followed
// transitively, so `WET_FLAG = $(if $(filter 1,$(dry)),,--wet)` counts as
// a dry reference. Text-only like TargetKnobs: no make invocation and no
// conditional evaluation.
func TargetUsesWetDry(dir, target string) bool {
	lines := makefileLines(dir)
	defs := map[string]string{}
	for _, line := range lines {
		if strings.HasPrefix(line, "\t") {
			continue
		}
		code := line
		if idx := strings.Index(code, "#"); idx >= 0 {
			code = code[:idx]
		}
		m := fileVarRe.FindStringSubmatch(code)
		if m == nil {
			continue
		}
		if _, ok := defs[m[1]]; !ok {
			defs[m[1]] = strings.TrimSpace(m[3])
		}
	}

	type rule struct {
		text []string
		deps []string
	}
	rules := map[string]*rule{}
	var current []*rule
	for _, line := range lines {
		if strings.HasPrefix(line, "\t") {
			for _, r := range current {
				r.text = append(r.text, line)
			}
			continue
		}
		current = nil
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		ci := ruleColon(line)
		if ci < 0 {
			continue
		}
		code := line
		if idx := strings.Index(code, "#"); idx >= 0 {
			code = code[:idx]
		}
		var names []string
		for _, n := range strings.Fields(code[:ci]) {
			if strings.ContainsAny(n, "$%") || strings.HasPrefix(n, ".") || !ruleNameRe.MatchString(n) {
				continue
			}
			names = append(names, n)
		}
		if len(names) == 0 {
			continue
		}
		rhs := code[ci+1:]
		if strings.HasPrefix(rhs, ":") {
			rhs = rhs[1:]
		}
		if idx := strings.Index(rhs, ";"); idx >= 0 {
			rhs = rhs[:idx]
		}
		var deps []string
		for _, f := range strings.Fields(rhs) {
			if f == "|" {
				continue
			}
			if strings.ContainsAny(f, "$%=") || !ruleNameRe.MatchString(f) {
				continue
			}
			deps = append(deps, f)
		}
		for _, n := range names {
			r := rules[n]
			if r == nil {
				r = &rule{}
				rules[n] = r
			}
			r.text = append(r.text, line)
			r.deps = append(r.deps, deps...)
			current = append(current, r)
		}
	}

	seenVars := map[string]bool{}
	var pendingVars []string
	scanText := func(s string) bool {
		for _, m := range varRefRe.FindAllStringSubmatch(s, -1) {
			name := m[1]
			if name == "" {
				name = m[2]
			}
			if name == "" {
				continue
			}
			if IsWetDryName(name) {
				return true
			}
			if !seenVars[name] {
				seenVars[name] = true
				pendingVars = append(pendingVars, name)
			}
		}
		return false
	}

	seenTargets := map[string]bool{}
	pendingTargets := []string{target}
	for len(pendingTargets) > 0 || len(pendingVars) > 0 {
		if len(pendingVars) > 0 {
			name := pendingVars[0]
			pendingVars = pendingVars[1:]
			if val, ok := defs[name]; ok && scanText(val) {
				return true
			}
			continue
		}
		name := pendingTargets[0]
		pendingTargets = pendingTargets[1:]
		if seenTargets[name] {
			continue
		}
		seenTargets[name] = true
		r := rules[name]
		if r == nil {
			continue
		}
		for _, line := range r.text {
			if scanText(line) {
				return true
			}
		}
		for _, d := range r.deps {
			if !seenTargets[d] {
				pendingTargets = append(pendingTargets, d)
			}
		}
	}
	return false
}

// targetSpecificRe matches VAR=value assignments in a rule line after
// the colon (target-specific variables).
var targetSpecificRe = regexp.MustCompile(`:\s*([A-Za-z_][A-Za-z0-9_]*)\s*[:+?]?=`)
