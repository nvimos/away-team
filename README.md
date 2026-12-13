# away

Runs `make` targets while the computer is idle: schedule a target, walk away, read the result.
The behaviour is specified in [away-spec.md](away-spec.md).
Leans on the win11 _task scheduler_ for now. Running with _cron_ or _at_ will be added later.

```
make install            # build and copy away to ~/.local/bin
away add <target>       # schedule a target in the current folder
away list               # what is scheduled, running, failed
away -h                 # everything else
```
