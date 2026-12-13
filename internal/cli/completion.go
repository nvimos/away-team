// Shell completion (openspec change `away-completion`, approved
// 2026-12-13): `away completion [bash|zsh|pwsh] [-i] [-y]`.
//
// Detection is environment first (BASH_VERSION, ZSH_VERSION, PSModulePath),
// parent-process ancestry second. When detection fails the command prints a
// usage error naming the argument; it never prompts (headless contexts have
// no person to ask).
//
// Without -i the command only prints the generated completion code, which
// starts with a comment naming the away version that generated it. With -i
// it installs into ~/.profile.d/ (preferring ~/.bash_profile.d/ when that
// exists), asking before creating the folder, before creating the file and
// before replacing an existing file; -y answers yes, and -y without -i is a
// usage error. bash and zsh share completion-away-team.sh (both shell hooks
// are behind a shell check, so installing one does not remove the other);
// pwsh gets completion-away-team.ps1 (Register-ArgumentCompleter). Profiles
// are never edited; the load line for the file actually written is printed.
//
// Job-id completion is served by the hidden `away __complete` subcommand,
// which reads jobs.json strictly read-only: no directory creation, no
// jobs.lock, no quarantine write, no migration. An absent or unreadable
// store silently yields no id completions, and the read is a single
// os.ReadFile of one small JSON file (<50 ms).
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"away/internal/args"
)

const completionUsage = "away completion [bash|zsh|pwsh] [-i] [-y]"

// completeNames are the shells `away completion` accepts.
var completeNames = map[string]bool{"bash": true, "zsh": true, "pwsh": true}

// completionFlags lists the flags each subcommand offers, in completion
// order. The table is the source for flag completion in `away __complete`
// and must stay in sync with the specs in the other files of this package.
var completionFlags = map[string][]string{
	"add":        {"--ui", "--timeout"},
	"list":       {"--verbose", "--json"},
	"cancel":     {"-i", "-t"},
	"remove":     {"--rejected", "--cancelled", "--active", "--running", "--scheduled", "--all"},
	"prune":      {"--older-than", "--dry-run"},
	"completion": {"-i", "-y"},
}

// listStates are the filter words `away list` accepts (section 3; the
// running/scheduled split is D42's display-layer split).
var listStates = []string{
	"running", "scheduled", "active", "done", "rejected", "cancelled",
	"failed", "stalled", "blocked",
}

// runCompletion implements `away completion`.
func runCompletion(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("completion", withHelp(args.Spec{
		Shorts: map[byte]args.Arity{
			'i': args.NoArg,
			'y': args.NoArg,
		},
	}), argv, completionUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	install := res.Bool("i")
	assumeYes := res.Bool("y")
	if assumeYes && !install {
		fmt.Fprintf(errw, "away completion: -y without -i is a usage error\nusage: %s\n", completionUsage)
		return ExitUsage
	}
	if len(res.Args) > 1 {
		fmt.Fprintf(errw, "away completion: too many arguments\nusage: %s\n", completionUsage)
		return ExitUsage
	}
	shell := ""
	if len(res.Args) == 1 {
		shell = res.Args[0]
		if !completeNames[shell] {
			fmt.Fprintf(errw, "away completion: unknown shell %q (want bash, zsh or pwsh)\nusage: %s\n", shell, completionUsage)
			return ExitUsage
		}
	} else {
		shell = detectShell()
		if shell == "" {
			// Decision (PM review, 2026-12-13): never prompt — print a
			// usage error naming the argument.
			fmt.Fprintf(errw, "away completion: could not detect the shell; pass it as the argument\nusage: %s\n", completionUsage)
			return ExitUsage
		}
	}

	version := cfg.Version
	if version == "" {
		version = VersionFallback
	}
	script, loadLine := generateCompletion(shell, version)

	if !install {
		fmt.Fprint(out, script)
		return ExitOK
	}
	path, ok, code := installCompletion(cfg, out, errw, shell, script, assumeYes)
	if !ok {
		return code
	}
	fmt.Fprintf(out, "Installed %s\nAdd this line to the profile of every %s shell that should use it:\n  %s\n", path, shell, loadLine)
	return ExitOK
}

// installCompletion writes the script into ~/.profile.d/ (preferring
// ~/.bash_profile.d/ when it exists), with confirmations. It returns the
// written path; ok=false means the flow was refused (exit code in code).
func installCompletion(cfg Config, out, errw io.Writer, shell, script string, assumeYes bool) (path string, ok bool, code int) {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(errw, "away completion: cannot find the home directory: %v\n", err)
		return "", false, ExitUsage
	}
	// Decision (PM review, 2026-12-13): prefer ~/.bash_profile.d/ when it
	// exists, else ~/.profile.d/.
	dir := filepath.Join(home, ".profile.d")
	if st, err := os.Stat(filepath.Join(home, ".bash_profile.d")); err == nil && st.IsDir() {
		dir = filepath.Join(home, ".bash_profile.d")
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if !askYesNo(cfg, out, errw, fmt.Sprintf("create directory %s?", dir), assumeYes) {
			fmt.Fprintln(errw, "away completion: aborted")
			return "", false, ExitRejected
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(errw, "away completion: cannot create %s: %v\n", dir, err)
			return "", false, ExitRejected
		}
	}
	name := "completion-away-team.sh"
	if shell == "pwsh" {
		name = "completion-away-team.ps1"
	}
	path = filepath.Join(dir, name)
	verb := "write"
	if _, err := os.Stat(path); err == nil {
		verb = "replace"
	}
	if !askYesNo(cfg, out, errw, fmt.Sprintf("%s %s?", verb, path), assumeYes) {
		fmt.Fprintln(errw, "away completion: aborted")
		return "", false, ExitRejected
	}
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		fmt.Fprintf(errw, "away completion: cannot write %s: %v\n", path, err)
		return "", false, ExitRejected
	}
	return path, true, ExitOK
}

// askYesNo prints a confirmation and reads the answer from stdin. Like
// `cancel -i` (section 3.2), a non-TTY stdin refuses the interactive flow
// immediately with an error — install never guesses. -y (assumeYes) skips
// the prompt.
func askYesNo(cfg Config, out, errw io.Writer, question string, assumeYes bool) bool {
	if assumeYes {
		return true
	}
	if !stdinIsTTY(cfg.Stdin) {
		fmt.Fprintln(errw, "away completion: stdin is not a terminal (confirmation needed; use -y to assume yes)")
		return false
	}
	fmt.Fprintf(out, "%s [y/N] ", question)
	// fmt.Fscan does not over-buffer the reader (a fresh bufio.Reader
	// per question would swallow a second queued answer).
	var answer string
	if _, err := fmt.Fscan(cfg.Stdin, &answer); err != nil {
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// generateCompletion returns the completion script for shell and the load
// line to print after installing it (it names the file actually written:
// completion-away-team.sh is shared by bash and zsh; pwsh gets the .ps1).
func generateCompletion(shell, version string) (script, loadLine string) {
	if shell == "pwsh" {
		return pwshCompletionScript(version),
			`. "$HOME\.profile.d\completion-away-team.ps1"`
	}
	return bashZshCompletionScript(version),
		"source ~/.profile.d/completion-away-team.sh"
}

// bashZshCompletionScript is one shared script for bash and zsh: whichever
// shell sources it registers only its own hook, behind a shell check, so
// installing for one does not remove the other.
func bashZshCompletionScript(version string) string {
	return `# Generated by away ` + version + ` (away completion). Safe to re-generate.
# Shared bash+zsh completion for the away CLI: whichever shell sources this
# file registers only its own hook (installing one does not remove the
# other). It calls the hidden "away __complete" subcommand, which offers
# subcommands, flags, job ids and list states.

_away_team_complete() {
    local reply cur
    if [ -n "${BASH_VERSION:-}" ]; then
        cur="${COMP_WORDS[COMP_CWORD]}"
        reply=$(away __complete -- "${COMP_WORDS[@]:1}" 2>/dev/null) || return 0
        COMPREPLY=($(compgen -W "$reply" -- "$cur"))
    elif [ -n "${ZSH_VERSION:-}" ]; then
        emulate -L zsh
        local -a cand
        cur="${words[-1]}"
        cand=(${(f)"$(away __complete -- "${words[@]:1}" 2>/dev/null)"}) || return 0
        compadd -Q -- "$cand[@]"
    fi
}

if [ -n "${BASH_VERSION:-}" ]; then
    complete -F _away_team_complete away
elif [ -n "${ZSH_VERSION:-}" ]; then
    if typeset -f compdef >/dev/null 2>&1; then
        compdef _away_team_complete away
    fi
fi
`
}

// pwshCompletionScript registers a native-command argument completer for
// PowerShell (Windows PowerShell 5.1 and pwsh 7+).
func pwshCompletionScript(version string) string {
	return `# Generated by away ` + version + ` (away completion). Safe to re-generate.
# PowerShell completion for the away CLI: subcommands, flags, job ids and
# list states, served by the hidden "away __complete" subcommand.

Register-ArgumentCompleter -CommandName away -Native -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $elems = @($commandAst.CommandElements)
    $words = @()
    $consumed = $false
    for ($i = 1; $i -lt $elems.Count; $i++) {
        $s = $elems[$i].Extent.StartOffset
        $e = $elems[$i].Extent.EndOffset
        if ($e -le $cursorPosition -and $i -lt ($elems.Count - 1)) {
            $words += $elems[$i].ToString()
        } elseif ($i -eq ($elems.Count - 1) -and $e -lt $cursorPosition -and $wordToComplete -eq '') {
            # The cursor moved past the last word with a space: that word
            # is complete and the (empty) word after it is the target.
            $words += $elems[$i].ToString()
            $words += ''
            $consumed = $true
            break
        } else {
            $words += $wordToComplete
            $consumed = $true
            break
        }
    }
    if (-not $consumed) { $words += $wordToComplete }

    # Windows PowerShell drops empty-string arguments to native
    # commands; a trailing "" sentinel survives and "away __complete"
    # maps it back to an empty word.
    if ($words.Count -gt 0 -and $words[$words.Count - 1] -eq '') {
        $words[$words.Count - 1] = '""'
    }

    try {
        & away __complete -- $words 2>$null |
            Where-Object { $_ -like "$wordToComplete*" } |
            ForEach-Object { New-Object System.Management.Automation.CompletionResult($_) }
    } catch {
        return
    }
}
`
}

// runComplete implements the hidden `away __complete` subcommand used by
// the generated scripts. argv is the words typed so far after "away"; the
// last one (possibly empty) is the word being completed. Candidates print
// one per line on stdout.
func runComplete(cfg Config, out, errw io.Writer, argv []string) int {
	// The generated scripts pass `--` before the words; drop it.
	if len(argv) > 0 && argv[0] == "--" {
		argv = argv[1:]
	}
	if len(argv) == 0 {
		argv = []string{""}
	}
	// The pwsh script sends '""' as the empty-word sentinel (Windows
	// PowerShell drops empty-string native arguments); map it back.
	for i, w := range argv {
		if w == `""` {
			argv[i] = ""
		}
	}
	cur := argv[len(argv)-1]
	var cands []string
	if len(argv) == 1 {
		// Completing the first word: subcommands and global options.
		names := make([]string, 0, len(subcommands))
		for name := range subcommands {
			if !strings.HasPrefix(name, "__") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		cands = append(cands, names...)
		cands = append(cands, "-h", "--help", "-V", "--version")
	} else {
		cmd := argv[0]
		cands = append(cands, completionFlags[cmd]...)
		switch cmd {
		case "list":
			cands = append(cands, listStates...)
		case "cancel", "resume", "logs":
			cands = append(cands, jobIDs(cfg)...)
		case "completion":
			cands = append(cands, "bash", "zsh", "pwsh")
		}
	}
	for _, c := range cands {
		if strings.HasPrefix(c, cur) {
			fmt.Fprintln(out, c)
		}
	}
	return ExitOK
}

// jobIDs reads the jobs' ids for completion, strictly read-only: one
// os.ReadFile of jobs.json plus an in-memory JSON parse. It never creates
// the directory, never takes jobs.lock, never quarantines and never
// migrates the schema; any absence or error means no completions,
// silently. The read is one small file, comfortably under 50 ms.
func jobIDs(cfg Config) []string {
	dir, err := stateDir(cfg)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil {
		return nil
	}
	// Deliberately not store.Load: that would quarantine on corruption
	// (a write) and enforce the schema. Here the wrapper is skipped —
	// no migration, no refusal, just the ids that parse.
	var doc struct {
		Jobs []struct {
			ID string `json:"id"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(doc.Jobs))
	for _, j := range doc.Jobs {
		if j.ID == "" || seen[j.ID] {
			continue
		}
		seen[j.ID] = true
		ids = append(ids, j.ID)
	}
	return ids
}

// detectShell returns "bash", "zsh" or "pwsh", or "" when detection fails.
// Environment first, parent-process ancestry second (decision, PM review
// 2026-12-13). A var so tests can stub it.
var detectShell = detectShellReal

func detectShellReal() string {
	if os.Getenv("BASH_VERSION") != "" {
		return "bash"
	}
	if os.Getenv("ZSH_VERSION") != "" {
		return "zsh"
	}
	if os.Getenv("PSModulePath") != "" {
		return "pwsh"
	}
	return detectShellAncestry()
}

// detectShellAncestry walks up the parent-process chain (a few hops, so a
// launcher in between does not break detection) matching on the process
// name. "" means no shell was found.
func detectShellAncestry() string {
	pid := ""
	for hop := 0; hop < 4; hop++ {
		name, ppid := processInfo(pid)
		switch name {
		case "bash":
			return "bash"
		case "zsh":
			return "zsh"
		case "pwsh", "powershell", "pwsh.exe", "powershell.exe":
			return "pwsh"
		case "":
			return ""
		}
		if ppid == "" {
			return ""
		}
		pid = ppid
	}
	return ""
}

// processInfo returns the executable name and the parent PID of the process
// with the given id ("" means "this process's parent" on the first hop).
// ("", "") ends the chain.
func processInfo(pid string) (name, ppid string) {
	if runtime.GOOS == "windows" {
		return windowsProcessInfo(pid)
	}
	if pid == "" {
		pid = "self"
	}
	data, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		// Not Linux (or the process vanished): ps fallback, one hop.
		return psProcessInfo(pid)
	}
	s := string(data)
	// comm sits between the first '(' and the last ')' and may contain
	// spaces; field 4 (ppid) follows.
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return "", ""
	}
	fields := strings.Fields(s[i+1:])
	if len(fields) < 2 {
		return "", ""
	}
	return strings.TrimPrefix(s[strings.IndexByte(s, '(')+1:i], ""), fields[1]
}

// psProcessInfo resolves name+ppid via ps (macOS/BSD), one hop.
func psProcessInfo(pid string) (name, ppid string) {
	out, err := exec.Command("ps", "-o", "ppid=,comm=", "-p", pid).Output()
	if err != nil {
		return "", ""
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 {
		return "", ""
	}
	return filepath.Base(strings.Join(fields[1:], " ")), fields[0]
}

// windowsProcessInfo resolves name+ppid on Windows with one PowerShell
// CIM query (stdlib-only; PSModulePath answers the real shells on the fast
// env path, so the extra process only runs when detection needs ancestry).
func windowsProcessInfo(pid string) (name, ppid string) {
	var script string
	if pid == "" {
		script = "$p = Get-CimInstance Win32_Process -Filter ('ProcessId=' + $PID); $p.Name; $p.ParentProcessId"
	} else {
		script = "$p = Get-CimInstance Win32_Process -Filter ('ProcessId=" + pid + "'); $p.Name; $p.ParentProcessId"
	}
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	var stdout strings.Builder
	done := make(chan error, 1)
	go func() {
		out, err := cmd.Output()
		stdout.WriteString(string(out))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			return "", ""
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		return "", ""
	}
	lines := strings.Fields(stdout.String())
	if len(lines) < 2 {
		return "", ""
	}
	name = filepath.Base(lines[0])
	return name, lines[1]
}
