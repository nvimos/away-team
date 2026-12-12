# Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
#
# W0 spike Makefile: a real make target that spawns a detached child.
# The test (and the supervisor helper) pass these in the environment:
#   SPAWNER   path to the spawner.exe built by the spike
#   SLEEPER   path to the sleeper.exe built by the spike
#   PIDS_FILE file the sleeper writes its PID to
#
# The recipe is deliberately shell-neutral (a single quoted command) so native
# GNU make with cmd.exe and Git Bash make with sh both run it.

all:
	"$(SPAWNER)" -sleeper "$(SLEEPER)" -pidfile "$(PIDS_FILE)"
