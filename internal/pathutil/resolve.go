package pathutil

import "strings"

// Resolve returns the real folder behind p: symlinks, junctions and subst
// drives followed, so two ways to one folder compare equal. When p cannot
// be resolved (gone, offline share, a disk without final names) it is the
// normalized p, and p itself when that fails too.
//
// A drive path that turns out to be a network share stays as the user wrote
// it: make's shell (cmd.exe) cannot start in a \\server\share folder.
func Resolve(p string) string {
	n, err := Normalize(p)
	if err != nil {
		return p
	}
	real, ok := finalPath(n)
	if !ok {
		return n
	}
	real, err = Normalize(real)
	if err != nil || strings.HasPrefix(real, `\\`) && !strings.HasPrefix(n, `\\`) {
		return n
	}
	return real
}
