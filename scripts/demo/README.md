# The README demo

The demo at the top of the README is a recording of overview driven by
keystrokes against a fleet that is made up. Re-record it whenever a
change alters something it shows: a key, a layout, a label.

## Re-recording

You need bb, go, tmux, asciinema (3.x, for `--headless`), agg and
ffmpeg. The `issues` CLI fills in payments-api's issues. Without it the
cockpit and the `s` picker have nothing to show.

1. Record into a directory that doesn't exist yet:

   ```
   scripts/demo/record all --dir /tmp/ovdemo-$(date +%s)
   ```

   It takes about two minutes and is fully automatic, so don't type
   anything into it. It writes `demo.cast`, `demo.gif` and `demo.mp4`
   into that directory and stops everything it started when it's done.

2. Watch `demo.mp4` all the way through. Mistakes that are easy to miss
   are a caption that no longer matches what the screen does, a session
   that finishes before its beat, and a key that landed in the wrong
   pane.

3. Replace the file on the release the README links to. The link stays
   the same:

   ```
   gh release upload v0.1.0 <dir>/demo.gif --clobber
   ```

`record render --dir <dir>` remakes the gif and mp4 from `demo.cast` in
about thirty seconds. Use it when only the look changes (the font,
colours or size), not what happens.

To iterate on a single beat, run `record up --dir <dir>`. It ends by
printing the command that attaches to the outer server
(`tmux -L ovdemo-term-<pid> attach -t demo`) so you can watch. Then run
`record play` and `record down`. The sessions play
their steps once, so each `play` needs a fresh `up`.

## How it works

`record up` builds overview into `<dir>/bin` and makes a sandbox under
`<dir>/home`: five git projects with backdated commits, a Claude config
directory (`.claude-demo`), an overview config, digests and a stand-in
orchestrator. It starts two private tmux servers. The inner one is
overview's own, under the socket `ovdemo-<pid>`. The outer one
(`ovdemo-term-<pid>`) runs a client attached to it, and its status line carries the captions. The
view gets `HOME=<dir>/home`, so projects are listed by their names.
Nothing touches the real `overview` socket, config or `~/.claude-*`.

`scripts/demo/claude` stands in for Claude Code. It draws a screen that
looks like Claude's, writes real transcripts and hook records, lists
itself in `claude agents --json` and answers review notes through the
real `overview review reply`. So the view runs the same code it runs
against real sessions. It never calls a model. `claude -p`, which is
what `D` runs, prints the digest that `record` wrote in advance.

`record play` records the outer client with asciinema at 160x46 and
runs the storyboard (`storyboard` in `record`). Each beat sets a
caption, presses keys with `tmux send-keys` and waits. agg then renders
the gif at twice the font size people read it at, so the text stays
sharp after GitHub scales it down. That makes it about 9 MB.

`record down` kills both servers, deletes their socket files and the
view's agents socket by the paths saved at `up`, and stops the
orchestrator's stand-in by its saved pid.

## Changing the story

- What each session has done and does next lives in `scenes.edn`. Its
  header comment explains the fields, and `run-step!` in `claude`
  shows each step's arguments. The number on a `:say`, `:tool` or
  `:reply` step is how many seconds the session spins before it shows.
- The keys and captions live in `storyboard` in `record`.
- What `D` writes is `digest-next` in `record`. It describes the
  storyboard, so keep the two in step.

Things that bit while making it:

- Working sessions have to outlast the whole recording. If one finishes
  early, its row goes idle partway through. Lengthen its steps rather
  than shortening the storyboard.
- The infra session waits on a signal file (`[:await "certs"]`, sent by
  `signal!`) so that it hits its permission prompt during the beat that
  points it out. Time any new mid-recording event the same way.
- The list's width only sticks once the view sees the resize beside a
  session, so `up` moves to a session before it resizes the list.
- agg needs fallback fonts for Claude's ⏺, ✻ and ⎿ glyphs. See the
  comment in `render!`.
- The terminal running `vite` is a copy of `/bin/sleep` named `vite`,
  re-signed with `codesign`, because macOS kills a copied binary that
  keeps its old signature.
