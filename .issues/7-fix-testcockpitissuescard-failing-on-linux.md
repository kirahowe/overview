# Fix TestCockpitIssuesCard failing on Linux

## Context

On Linux (golang:1.27 container, tmux 3.8 built from source, user shell
bash, no LANG), `TestCockpitIssuesCard` failed 2 of 3 times when run on its
own and once in a full e2e run. On macOS it passed 4 of 4 on its own. Every
other e2e test passed on Linux.

It times out waiting for "the cockpit with both issues and l offered". The
screen it last saw has both issues, and the list pane's footer reads
`o close • l issues • …`. The test's `footer()` takes the last line of
`r.screen()`, which is the list pane's capture followed by the agents
pane's. While the cockpit is zoomed the agents pane is hidden, and its last
line on Linux still read `started a session in /tmp/…`, the note from the
`c` before the zoom. So the hidden pane kept a frame from before the zoom,
where on macOS it shows the cockpit's footer.

It is not yet known whether the view stops sending the agents pane screens
while the window is zoomed and macOS passes by timing, or whether something
about the relay or tmux differs on Linux. Nothing the user sees is wrong
while the zoom hides the pane.

## Acceptance criteria

- [x] The cause of the difference between macOS and Linux is known.
  - Receipt: commit cb764b5: a race with the agents pane opening, not a platform difference
- [x] `TestCockpitIssuesCard` passes 5 of 5 on Linux run alone, and in a
      full e2e run.
  - Receipt: closing comment of GitHub issue 4: 5 of 5 alone on Linux, and in a full Linux e2e run

## Plan

## Log
