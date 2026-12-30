# Update the commit and release docs for plain git

## Context

`AGENTS.md` ("Docs and VCS") says the repo is jj and to use it for commits.
`docs/releasing.md` has jj commands too. jj was removed from Kira's setup in
December 2026, and this repo is now a plain git clone. The global instructions say
to use git in every repo, so agents get two conflicting rules.

## Acceptance criteria

- [x] `AGENTS.md` gives plain git commit instructions and doesn't mention jj
  - Receipt: AGENTS.md "Docs and VCS" says plain git
- [x] Every step in `docs/releasing.md` works in a plain git clone
  - Receipt: docs/releasing.md steps 3 and 5 use git commands; read through, not run as a release

## Plan

## Log
