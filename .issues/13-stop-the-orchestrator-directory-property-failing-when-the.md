# Stop the orchestrator directory property failing when the config directory is the home

## Context

`TestPropDefaultOrchestratorDirsNeverMeet` in
`internal/fleet/props_test.go` fails now and then, and `scripts/check`
fails with it. It failed on 2026-12-30 during the packaging work in
`063f8d9`, which changed no Go code. This fails in under a second:

```
go test ./internal/fleet -run 'TestPropDefaultOrchestratorDirsNeverMeet$' -rapid.checks=200000 -rapid.nofailfile -count=1
```

That run failed after 1442 cases. The generator can draw `/u` as the
config directory (parent `/`, base `u`), and `/u` is also the user's
home in the test. The orchestrator's default directory is under
`~/.local/state/overview`, so it is then inside the config directory:

```
/u/.local/state/overview/.%2Fu/orchestrator is inside /u
```

The question is whether a config directory can be the home directory
itself. If it can't, the generator should not draw it. If it can,
`DefaultOrchestratorDir` in `internal/fleet/orchestrator.go` has no
answer for it.

#10 removes the orchestrator, and this property would go with it.
The saved case is in the local ref `refs/parked/property-seeds`.

## Acceptance criteria

- [x] The Log says whether the property or DefaultOrchestratorDir was wrong, and why, or that #10 removed both
  - Receipt: The 2026-12-30 entry in this Log
- [x] The command in Context passes at 200000 cases, or the property is gone
  - Receipt: The command in Context: OK, passed 200000 tests. The old property failed the same run after 37
- [x] `scripts/check` passes
  - Receipt: scripts/check: ok (staticcheck skipped, not installed)

## Plan

## Log

2026-12-30: The property was wrong. `ResolveHome` accepts the home as a
config directory (`--home ~`), but then everything under the home is
inside the config directory, `~/.local/state/overview` included, so no
default there can be outside it. Someone with that setup needs
`--orchestrator-dir`. The property now skips its "not inside" check when
the config directory holds overview's state directory. It still draws
`/u` and still checks that such a home shares its directory with no other
and gets one name under the state directory. `DefaultOrchestratorDir` is
unchanged. #10 deletes this property along with the orchestrator.

2027-01-01: closed by Kira. The saved cases and `refs/parked/property-seeds`
were deleted with it.
