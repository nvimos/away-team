package terminate

import (
	"path"
	"strconv"
	"strings"
)

// Process is one row of the process snapshot.
type Process struct {
	PID, PPID int
	Name      string
}

// Processes returns a snapshot of the running processes; false when this
// platform has no process discovery or the snapshot failed.
func Processes() ([]Process, bool) { return processes() }

// Identity is the creation time of a live pid (0 when unreadable). Values
// are comparable with each other on one machine: later processes are larger.
func Identity(pid int) int64 { return processIdentity(pid) }

// TreeNode is a process at its depth below the root of its tree.
type TreeNode struct {
	Process
	Depth int
}

// Tree returns root and its descendants, parents before children, children
// in the order of procs. A parent pid can be reused after the parent died:
// a "child" created before its parent is another process's and is left out.
// identity gives a pid's creation time, 0 when unknown (then not checked).
func Tree(procs []Process, root int, identity func(int) int64) []TreeNode {
	children := map[int][]Process{}
	var out []TreeNode
	for _, p := range procs {
		if p.PID == root {
			out = append(out, TreeNode{Process: p})
			continue
		}
		children[p.PPID] = append(children[p.PPID], p)
	}
	if out == nil {
		return nil
	}
	seen := map[int]bool{root: true}
	var walk func(pid, depth int)
	walk = func(pid, depth int) {
		born := identity(pid)
		for _, c := range children[pid] {
			if seen[c.PID] {
				continue
			}
			if b := identity(c.PID); born != 0 && b != 0 && b < born {
				continue
			}
			seen[c.PID] = true
			out = append(out, TreeNode{Process: c, Depth: depth})
			walk(c.PID, depth+1)
		}
	}
	walk(root, 1)
	return out
}

// parsePs reads `ps -o pid=,ppid=,comm=`; macOS prints comm as a path.
func parsePs(out string) []Process {
	var procs []Process
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			procs = append(procs, Process{PID: pid, PPID: ppid, Name: path.Base(strings.Join(f[2:], " "))})
		}
	}
	return procs
}
