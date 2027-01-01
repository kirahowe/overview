# Stop TestStateMachine failing on a click that does not move the cursor

## Context

`TestStateMachine` in `internal/tui/state_test.go` fails now and then,
and `scripts/check` fails with it. It failed on 2026-12-30 during the
packaging work in `063f8d9`, which changed no Go code. This finds it on
`main` in about 20 seconds:

```
go test ./internal/tui -run 'TestStateMachine$' -rapid.checks=5000 -rapid.nofailfile -count=1
```

That run failed after 2451 cases. Two shapes have been seen, both from
the check at `state_test.go:209`, which expects a click on a row to
select it:

- `click on agents/s0 left the cursor on s0`
- `click on project:/w/alpha left the cursor on s0`

In the first, the shrunk steps are: a refresh with one working session
and `/w/alpha` pinned, `j`, `?` (help), a search typed after that, a
refresh with two sessions in `/w/alpha` (one with no state, one ended)
and nothing pinned, then a click at x=1, y=27 in a 120x30 window.

The second also came up at the 100 cases of an ordinary run, with far
fewer steps: four sessions, the key `x`, a search typed after it, then a
click at x=0, y=0. Start with that one. The property failed two of the
three `scripts/check` runs made that evening.

Both saved cases are in the local ref `refs/parked/property-seeds`; the
short one ends in `212045-49139.fail`. To replay them, which fails
straight away:

```
git restore --source=refs/parked/property-seeds -- internal/tui/testdata/rapid/TestStateMachine
go test ./internal/tui -run 'TestStateMachine$'
```

Remove the restored files before running anything else, since rapid
replays it on every run.

Nobody has worked out yet whether the click handling or the test's
model of it is wrong. AGENTS.md asks for that before either changes.

## Acceptance criteria

- [x] The Log says whether the click handling or the property was wrong, and why
  - Receipt: The 2026-12-30 entry in this Log
- [x] The command in Context passes at 50000 cases
  - Receipt: go test ./internal/tui -run 'TestStateMachine$' -rapid.checks=50000 -rapid.nofailfile -count=1: ok, 193.7s
- [x] A named regression test covers both clicks: on a row in the agents panel and on a project heading
  - Receipt: TestClickOnTheResumePickerLeavesTheListAlone in internal/tui/model_test.go clicks project:/w/alpha and agents/s1, under the picker and with it closed
- [x] `scripts/check` passes
  - Receipt: scripts/check: ok (staticcheck skipped, not installed)

## Plan

## Log

2026-12-30: The property was wrong and the click handling was right. In
both saved cases an overlay was open when the search action ran, so its
`/` only closed the overlay and the letters of the query ran as commands.
A capital R in the query opened the resume picker, which is drawn over
the list, and a click there rightly does not reach the row underneath.
The test's model of a click knew about the add-project picker
(`before.pick.open`) but not this one (`before.taskPick.open`), so it
expected the hidden row to be selected. The model now covers both
pickers, for clicks and the wheel. `s` and `R` are also in the key pool,
so ordinary runs open these pickers without needing a lucky query.

2027-01-01: closed by Kira. The saved cases and `refs/parked/property-seeds`
were deleted with it.
