//go:build !windows

package pathutil

// finalPath: Normalize yields Windows paths only, there is nothing to open.
func finalPath(string) (string, bool) { return "", false }
