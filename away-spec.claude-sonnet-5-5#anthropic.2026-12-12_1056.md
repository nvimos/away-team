# Review of away-spec.md

Reviewer: Claude Sonnet 5.5. Verdict: sound design, but no longer what will be built.

1. **The spec ranks first but is not updated.** The brief amends it (long path, `blocked`
   state, battery 35/30, no `make -n` step, status line). Write spec v2 with these in it.
2. **§6.3 compares a count that §4.4 never produces.**
3. **§8 cannot be built with `schtasks` options**: two triggers need a task XML.
4. **§5 and §6.3 need a limit for runs that always hit the cap.**
5. **§10** still says "Batchy".

Suggestion: put `--ui` and the input hooks (§7.3, §7.4, §10) in a v1.1 section.
