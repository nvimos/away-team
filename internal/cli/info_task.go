package cli

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// quickTaskState asks schtasks.exe for the scheduled task state (~0.2 s)
// instead of the two PowerShell launches of Scheduler.Status (~8 s).
// state is "enabled", "disabled" or "not registered"; ok is false when
// schtasks is unavailable or its answer is unclear, so the caller falls
// back to the scheduler.
func quickTaskState() (state string, ok bool) {
	user := os.Getenv("USERNAME")
	if user == "" {
		user = os.Getenv("USER")
	}
	if user == "" {
		user = "user"
	}
	for _, name := range []string{"away-tick-" + user, "away-tick"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out, err := exec.CommandContext(ctx, "schtasks.exe", "/Query", "/TN", name, "/FO", "CSV", "/NH").Output()
		cancel()
		if err != nil {
			if _, isExit := err.(*exec.ExitError); !isExit {
				return "", false
			}
			continue
		}
		return parseSchtasksState(string(out))
	}
	return "not registered (run: away enable)", true
}

// parseSchtasksState reads the status field of one `/FO CSV /NH` row.
func parseSchtasksState(csv string) (string, bool) {
	fields := strings.Split(strings.TrimSpace(csv), `","`)
	if len(fields) < 3 {
		return "", false
	}
	switch strings.Trim(fields[len(fields)-1], `"`+" \r\n") {
	case "Ready", "Running":
		return "enabled", true
	case "Disabled":
		return "disabled", true
	}
	return "", false
}
