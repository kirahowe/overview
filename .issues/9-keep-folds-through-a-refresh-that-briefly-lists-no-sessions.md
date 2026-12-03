# Keep folds through a refresh that briefly lists no sessions

## Context

Found in review of the grouping change. `pruneFolds` drops a fold as soon
as a successful refresh has no group of that name. A refresh that lists no
sessions, or one where a group's only transcript can't be read that time
(so its title drops out), clears the fold. Folds are cheap to redo, so
this matters only if such refreshes happen in practice. Check whether they
do before adding a guard.

## Acceptance criteria

- [ ] Find out whether `claude agents --json` or the transcript reads ever
      return a transient empty or untitled listing
- [ ] If they do, a fold survives one such refresh
