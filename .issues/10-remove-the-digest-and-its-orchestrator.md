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

- [x] `overview digest`, `overview orchestrator` and the TUI's `d` page are gone, with their code and tests
  - Receipt: `overview digest` answers "unknown command"; d, D, 1 and 2 did nothing in the demo fleet; no Go file mentions the orchestrator
- [x] The launchd and systemd scripts for the orchestrator are gone, or keep only what something else still needs
  - Receipt: scripts/launchd and scripts/systemd deleted; scripts/release built all four tarballs and a formula that passes ruby -c, in a throwaway clone
- [x] README, AGENTS.md and the e2e description no longer mention the digest or the orchestrator
  - Receipt: grep -i "digest\|orchestrat" README.md AGENTS.md finds nothing
- [x] Upgrading leaves no broken agent: the release notes say how to remove an installed orchestrator agent (`scripts/launchd remove <home>`)
  - Receipt: Text under "For the release notes" in this Log, with raw commands since the scripts no longer ship
- [x] `scripts/check` and `scripts/e2e` pass
  - Receipt: scripts/check: ok (staticcheck skipped, not installed)
  - Receipt: scripts/e2e: ok, 72.7s

## Plan

## Log

- 2026-12-30: since `063f8d9` the launchd and systemd scripts also ship
  in the release tarballs. Removing them means changing the `cp` line in
  `scripts/release` and the `pkgshare.install` line in
  `packaging/overview.rb.tmpl`, or the release and the install fail.
- 2026-12-30: done in two commits, the page and then the orchestrator.
  `activity` and `publish` went too, since only the orchestrator used
  them, and so did `--every`, `--model`, `--orchestrator-dir` and the
  `orchestrator_dir` config key. The README's gif still shows the
  digest until it is recorded again, which has an issue of its own.

### For the release notes

The digest and its orchestrator are gone. If you ran the orchestrator,
stop it before you upgrade:

```
overview orchestrator stop --home <home>
```

If you have upgraded already, find it as `overview-orchestrator` in
`claude agents` and run `claude stop <id>`.

Then remove the timer that restarted it. The scripts that did this no
longer ship, so on macOS run:

```
launchctl bootout gui/$(id -u)/local.overview.orchestrator.<name>
rm ~/Library/LaunchAgents/local.overview.orchestrator.<name>.plist
```

On Linux run:

```
systemctl --user disable --now overview-orchestrator-<name>.timer
rm ~/.config/systemd/user/overview-orchestrator-<name>.{service,timer}
systemctl --user daemon-reload
```

`<name>` is `work` for `~/.claude-work`, and `.claude` for `~/.claude`.

Delete any `orchestrator_dir` line from overview's config file.
overview stops with an unknown key error while it is there. Old digests
stay in `<home>/overview/digests/` and are safe to delete.
