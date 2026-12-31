# Re-record the README demo without the digest

## Context

The gif on the v0.1.0 release ends by opening the digest and writing one,
which #10 removed. `scripts/demo/record` no longer has those beats, and
`record up` starts the new version, but recording needs asciinema, agg
and ffmpeg, which were not installed when #10 was done.

## Acceptance criteria

- [ ] demo.mp4 from a fresh `scripts/demo/record all` has been watched through and shows no digest
- [ ] The new gif replaces demo.gif on the v0.1.0 release

## Plan

## Log
