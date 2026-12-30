# Update the commit and release docs for plain git

## Context

`AGENTS.md` ("Docs and VCS") says the repo is jj and to commit with `commitp`.
`docs/releasing.md` uses `commitp` in the tap update step. Both tools were
removed from Kira's setup in December 2026 (configs commits 7a82282 and
8b70866), and this repo is now a plain git clone. The global instructions say
to use git in every repo, so agents get two conflicting rules.

## Acceptance criteria

- [ ] `AGENTS.md` gives plain git commit instructions and doesn't mention jj or `commitp`
- [ ] Every step in `docs/releasing.md` works in a plain git clone

## Plan

## Log
