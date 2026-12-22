package cli

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"away/internal/args"
	"away/internal/job"
	"away/internal/runlogs"
	"away/internal/terminate"
)

const psUsage = "away ps [-k]"

// runPs implements `away ps [-k]` (TASK-395): the running jobs with the
// processes of each run, parents before children; -k prints one kill
// command per process instead. It signals nothing itself.
func runPs(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("ps", withHelp(args.Spec{Shorts: map[byte]args.Arity{'k': args.NoArg}}), argv, psUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 0 {
		fmt.Fprintf(errw, "away ps: unexpected argument %q\nusage: %s\n", res.Args[0], psUsage)
		return ExitUsage
	}
	detectDeadRuns(cfg) // a run that died is no longer running
	jobs, err := loadJobMap(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away ps: %v\n", err)
		return ExitRejected
	}
	snapshot, identity := terminate.Processes, terminate.Identity
	if cfg.Processes != nil {
		snapshot, identity = cfg.Processes, func(int) int64 { return 0 }
	}
	procs, known := snapshot()
	if !known {
		// Without the list a run that away ps itself is part of cannot be
		// told apart, so -k offers nothing.
		if res.Bool("k") {
			fmt.Fprintln(errw, "away ps: cannot read the process list")
			return ExitRejected
		}
		fmt.Fprintln(errw, "away ps: cannot read the process list; only the run processes are shown")
	}
	rows := psRows(jobs, procs, known, os.Getpid(), identity)
	if res.Bool("k") {
		for _, r := range rows {
			fmt.Fprintln(out, killCommand(runtime.GOOS, r.pid))
		}
		return ExitOK
	}
	for _, line := range formatPsRows(listColorLevel(out), rows) {
		fmt.Fprintln(out, line)
	}
	return ExitOK
}

type psRow struct {
	id               string
	meta             runMeta
	pid, ppid, depth int
	name             string
}

// psRows lists the process trees of the running jobs, oldest run first.
// self and its ancestors are left out: away ps can run inside a job. A
// process appears once, also when one supervisor runs several jobs.
func psRows(jobs map[string]job.Job, procs []terminate.Process, known bool, self int, identity func(int) int64) []psRow {
	var running []job.Job
	for _, j := range jobs {
		if j.RunningSince != nil && j.RunPID > 0 {
			running = append(running, j)
		}
	}
	sort.Slice(running, func(a, b int) bool {
		if !running[a].RunningSince.Equal(*running[b].RunningSince) {
			return running[a].RunningSince.Before(*running[b].RunningSince)
		}
		return running[a].ID < running[b].ID
	})
	parent := map[int]int{}
	for _, p := range procs {
		parent[p.PID] = p.PPID
	}
	skip := map[int]bool{}
	for pid := self; pid > 0 && !skip[pid]; pid = parent[pid] {
		skip[pid] = true
	}
	var rows []psRow
	for _, j := range running {
		tree := terminate.Tree(procs, j.RunPID, identity)
		if !known {
			tree = []terminate.TreeNode{{Process: terminate.Process{PID: j.RunPID, Name: "-"}}}
		}
		meta := runMetaFor(j.ID, runlogs.File{}, jobs)
		for _, n := range tree {
			if skip[n.PID] {
				continue
			}
			skip[n.PID] = true
			rows = append(rows, psRow{id: j.ID, meta: meta, pid: n.PID, ppid: n.PPID, depth: n.Depth, name: n.Name})
		}
	}
	return rows
}

// formatPsRows aligns the rows as away runs does; the name is indented
// two spaces per level below the run process. No rows: no output.
func formatPsRows(level colorLevel, rows []psRow) []string {
	if len(rows) == 0 {
		return nil
	}
	table := [][]tableCell{{{text: "id"}, {text: "dir", right: true}, {text: "target"},
		{text: "pid", right: true}, {text: "ppid", right: true}, {text: "process"}}}
	keys := []string{""}
	for _, r := range rows {
		table = append(table, []tableCell{{text: r.id, color: true}, {text: r.meta.base, right: true}, {text: r.meta.target},
			{text: strconv.Itoa(r.pid), right: true}, {text: strconv.Itoa(r.ppid), right: true},
			{text: strings.Repeat("  ", r.depth) + r.name}})
		keys = append(keys, r.meta.dirKey)
	}
	return formatTable(level, table, keys)
}

// killCommand is the command that ends one process and, on Windows, its
// children.
func killCommand(goos string, pid int) string {
	if goos == "windows" {
		return fmt.Sprintf("taskkill /T /F /PID %d", pid)
	}
	return fmt.Sprintf("kill %d", pid)
}
