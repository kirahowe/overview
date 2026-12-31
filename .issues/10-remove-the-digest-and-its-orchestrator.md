# Remove the digest and its orchestrator

## Context

Kira doesn't use the digest any more. Other ways of keeping tabs on her
agents have replaced it, so the plan is to take it out of the app rather
than keep maintaining it.

It's a large piece of overview. The orchestrator is a background Claude
session (`orchestrator/`, `internal/fleet/orchestrator.go`) that writes
the digests, kept alive by `overview orchestrator ensure` every 15
minutes from a launchd agent (`scripts/launchd`) or a systemd unit
(`scripts/systemd`). The digest itself runs through `internal/fleet`
(`digest.go`, `digestdoc.go`), `overview digest`, the `d` page in the
TUI (`internal/tui/digest.go`), its e2e coverage and the README's
"The digest orchestrator" section.

On her old laptop the orchestrator had been failing quietly for a while
(its log repeated "Workspace not trusted" on every run), and nobody
noticed, which shows how little the digest was being read. It won't be
set up again after the Dec 2026 wipe.

Issue #5 (the digest round-trip property failing on a session named
`do`) goes away with this one.

## Acceptance criteria

- [ ] `overview digest`, `overview orchestrator` and the TUI's `d` page are gone, with their code and tests
- [ ] The launchd and systemd scripts for the orchestrator are gone, or keep only what something else still needs
- [ ] README, AGENTS.md and the e2e description no longer mention the digest or the orchestrator
- [ ] Upgrading leaves no broken agent: the release notes say how to remove an installed orchestrator agent (`scripts/launchd remove <home>`)
- [ ] `scripts/check` and `scripts/e2e` pass

## Plan

## Log

- 2026-12-30: since `063f8d9` the launchd and systemd scripts also ship
  in the release tarballs. Removing them means changing the `cp` line in
  `scripts/release` and the `pkgshare.install` line in
  `packaging/overview.rb.tmpl`, or the release and the install fail.
