# away

Runs `make` targets while the computer is idle: schedule a target, walk away, read the result.
Windows 11 first. The behaviour is specified in [away-spec.md](away-spec.md).

```
make install            # build and copy away to ~/.local/bin
away add <target>       # schedule a target in the current folder
away list               # what is scheduled, running, failed
away -h                 # everything else
```
