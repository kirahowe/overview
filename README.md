# overview

A terminal view of every Claude Code session running under one config
directory, with a periodic digest of what the sessions did and what is
waiting on you.

![overview moving between seven Claude Code sessions, approving a permission prompt, answering a question, reviewing a change and reading the digest, all from the keyboard](https://github.com/kirahowe/overview/releases/download/v0.1.0/demo.gif)

The fleet in the demo is made up: `scripts/demo/claude` stands in for
Claude Code, and `scripts/demo/record` drives overview through it and
records the gif. [scripts/demo/README.md](scripts/demo/README.md) says
how to record it again.

```
overview --home work        # live view of ~/.claude-work
overview sessions           # print the sessions once
overview digest             # write a digest now
```

The subcommand may come before or after the flags: `overview --home work
sessions` works like `overview sessions --home work`. overview launches the
view only when you give no subcommand. A word it does not know, such as a
mistyped `sesions`, or an extra argument stops it with an error and exit
status 2.

`--home` takes a path or a short name: `work` means `~/.claude-work`. Without
the flag, the `home =` line of overview's config file decides. With neither,
overview watches Claude Code's default directory, `~/.claude`. If you also
have `~/.claude-<name>` directories, it names `~/.claude` and those on stderr,
since the sessions you want may be in another. One process looks at one config directory, and
all of its state lives in `<home>/overview/`, so personal and work
sessions never appear together.

## Install

overview runs on macOS and Linux, and needs tmux 3.8 or later and Claude
Code. With an older tmux, such as the 3.4 or 3.5 a Linux distribution may
ship, a pane that exits beside the list stays open. With Homebrew, which
installs a current tmux too:

```
brew install kirahowe/tap/overview
```

overview runs the first `tmux` on your PATH, so on Linux put Homebrew's
directory before `/usr/bin`, as `brew shellenv` does.

Or from a checkout, with Go 1.27 or later:

```
go build -o bin/overview . && ln -sf "$PWD/bin/overview" ~/.local/bin/overview
```

`overview version` prints the version you have.

Then add the hook to the config directory's `settings.json`, beside any
hooks already there. It is what lets the view show an interactive session
as blocked on a permission prompt. Titles and prompts come from the
transcripts, and a background session's blocked state from Claude Code,
so those work without it. Until a session has loaded it, the list's title
says "hook not installed".

```json
{
  "hooks": {
    "SessionStart":     [{"hooks": [{"type": "command", "command": "/opt/homebrew/bin/overview hook"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "/opt/homebrew/bin/overview hook"}]}],
    "PostToolUse":      [{"hooks": [{"type": "command", "command": "/opt/homebrew/bin/overview hook"}]}],
    "Notification":     [{"hooks": [{"type": "command", "command": "/opt/homebrew/bin/overview hook"}]}],
    "Stop":             [{"hooks": [{"type": "command", "command": "/opt/homebrew/bin/overview hook"}]}],
    "SessionEnd":       [{"hooks": [{"type": "command", "command": "/opt/homebrew/bin/overview hook"}]}]
  }
}
```

That is the path of a Homebrew install on a Mac. On Linux it is
`/home/linuxbrew/.linuxbrew/bin/overview`, the path `brew --prefix` prints
followed by `/bin/overview`. For a build from a checkout, use
`\"$HOME\"/.local/bin/overview hook` as the command. A full path
works whatever PATH a session's hooks run with.

Sessions that do not read `settings.json` have to be given the hook by their
launcher. The hook finds the config directory from the transcript path that
Claude Code hands it. overview's own digest runs start with every hook
turned off, so they never show up as sessions.

Start the view with `overview`, which watches `~/.claude`, or pass
`--home` with the path or short name of the config directory you gave the
hook. Everything but the digest works
from here. The digest needs the orchestrator below.

### The digest orchestrator

Digests come from a background session, the orchestrator. `overview
orchestrator start` starts it, and `stop` stands it down. Its schedule lives
in the session itself and is lost when the process restarts, so a timer
runs `overview orchestrator ensure` every 15 minutes to restart it when it
goes silent. On macOS that is a launchd agent, and on Linux a systemd
user timer:

```
scripts/launchd install work    # or remove, or print to see the agent first
scripts/systemd install work    # the same on Linux
```

Homebrew installs both scripts in `$(brew --prefix overview)/share/overview`.
Each runs the `overview` and `claude` that are on your PATH when you
install it, by their full paths, so it needs no PATH of its own. The
overview commands the orchestrator is given name that claude by its path
too, since the session inherits the timer's PATH. The
launchd agent logs to `~/Library/Logs/overview/`, and the systemd timer
to the journal, read with `journalctl --user -u
overview-orchestrator-work`. A user's systemd stops when they log out
unless lingering is on for them, which `install` says how to turn on.

`overview orchestrator status` says how it is doing: not running, silent,
or running but not publishing. Silent means it has not looked at the
sessions for longer than its interval. Not publishing means it looks on
time and no tick has finished for more than two intervals: each found
something to report and no digest came of it. The footer shows either in
red. `ensure` restarts a silent orchestrator that is idle. One that is not
publishing it leaves alone and logs, since a restart does not make a
digest land and each one costs a first tick.

To restart a silent one, `ensure` stops it and waits until Claude Code
lists it without a process before resuming its conversation, since
resuming a session that is still running starts a second copy beside it.
If the session does not stop, `ensure` resumes nothing and fails, and
`status` says why until a later run gets through or finds it healthy.

An orchestrator running somewhere other than its directory, as one started
before the default moved out of the config directory, is moved there by
`ensure` once it is idle. Claude Code keeps a conversation under the
directory it was held in, so the moved one starts a new conversation
rather than resuming from elsewhere. The old directory is left as it was.

Claude Code goes on listing a background session whose process has gone,
as after a restart of the machine. overview does not count that as the
orchestrator: the footer says it is off, and `ensure` resumes its
conversation.

The orchestrator writes its draft to `digest.md` in the directory it runs
in, and publishes from there. Claude Code moves a background session that
starts inside a git repository, as a directory given with
`--orchestrator-dir` may be, into a worktree of its own before its first
edit, where the orchestrator may not write and publish does not look. So
overview starts it with that isolation off, by setting
`worktree.bgIsolation` to `none` for this session alone.

## How it works

Three sources feed the view. None of them needs a model.

- `claude agents --json` says which sessions are running and whether each is
  busy, idle or waiting on a dialog.
- Each session's transcript says what it has said and done: its title, last
  prompt and last reply, and whether its last turn was refused because the
  account ran out of usage. overview reads a transcript once and then only
  the lines appended since.
- A hook records the one thing neither shows, that a session is blocked on
  a permission prompt. Each session has one small file in
  `<home>/overview/sessions/`.

A session that has not loaded the hook still appears, with its title and
prompts. A background session still shows as blocked, since
Claude Code reports that itself, and so does an interactive one with a
dialog open, such as a permission prompt or the menu Claude Code shows when
usage runs out. A session out of usage shows as blocked with Claude Code's
message about the limit as the reason. It stays blocked after you tell it
to stop and wait, until the limit resets or it says something else.
When interactive sessions are listed and none reports through the hook,
the list's title says "hook not installed".

The digest reads the transcripts changed since the last digest, extracts each
session's prompts and final replies, and asks a model to sort them into
"needs your attention", "finished" and "in progress". Each session is one
item: its name and project, and the issue in a line. An item that needs you
also has a `Do:` line that says what you are asked to do, with the command
to run when there is one, and where they help a `Why:` line and a `Since:`
line for when it started waiting. The model runs through
`claude -p` with no tools and receives only that extract, so a digest cannot
change anything. When nothing happened, no model is called. Digests are kept
in `<home>/overview/digests/`.

## The view

`overview` runs in a tmux server of its own, on the socket `overview`, and
attaches your terminal to it. `--socket <name>` or a `socket =` line in the
config file picks another name, which keeps a trial run off the server you
use. The list of sessions runs down the left side,
and the selected session itself takes the rest, live, so you can read it and
type into it without leaving the list. Run `overview` again from
any terminal and you get the same view back, with every session still running.
If the settings have changed since the view started, from a flag such as
another `--theme` or from the config file, or overview has been rebuilt, the
view restarts with them in the same pane, and the session beside it keeps
running.

The window is made of panels, and each has a rule along its top with its
title in it: the list, the agents, the session beside them and any split
of its window, and the cockpit's cards. tmux draws the rules of its panes,
and the view draws the same rule for the panels it draws itself. A rule
starts with the panel's name, bold on a block of colour, so it stands out
from the headings and lines of a long list. The panel that has the
keyboard has that block and its rule in the accent colour. For a tmux
pane that is its active pane, whose whole border tmux lights. The list
and the agents under it are two tmux panes, so each lights as any pane
does.

The list's title is the home's name, then how many sessions need you
(`!`), how many work (`●`) and how many are idle (`○`). In the list
each project has a section, headed by a rule with its name. The rule ends
with counts that always name their unit: a project that tracks its
issues counts the issues in review, which wait on you, or its open
issues when none is in review, and then its sessions and terminals, as
`2 to review · 1 session`. One that does not track them counts only its
sessions and terminals, and a pinned project with nothing in it says
`no sessions`. A count shows only for a kind the project has, so it
never reads `no` beside another. A search keeps every count and says how
many of each it shows, zero included, as `0 of 4 open issues · 1 of 2 sessions`,
and the footer counts the matches,
each session once even when it is listed twice. When the pane is narrow
the counts give way before the name: first all but the first count go,
then its unit, as `1/3`, then the count itself. The rule is an entry
the cursor reaches with `j`, `k` and a click, and on it `c` and `t`
start a session or a terminal at the project's root, `s` picks an
issue to start a session on, and `o` opens the project's cockpit, whose cards show
beside the list. The cursor lands on a rule only when you move it there
or nothing else in the project is left. A project is
the nearest parent directory with a `.jj` or `.git` in it, or the session's
own directory when there is none, and projects are in alphabetical order.
Every entry takes one line. Inside a project, sessions are listed newest
started first, and a session keeps its place as its state changes, so
rows don't move under the cursor. A session's row is named by the name
you gave it with `/rename` in the session or `claude --name`, else by the
title Claude Code gave it, or by its session name until it has either,
and shows its state and for how long: `!` blocked, `?` asking, a spinner while it works,
and `○` when idle. A session needs you when it is blocked, or when it is
idle and its last reply ends with a question. The project's terminals come
after its sessions, marked `$`, and a project you pinned is listed even
with nothing in it. A session that another app started, such as an editor
plugin's chat panel, has no terminal. It goes in a section of its own, "in other apps", dimmed and named after the app
that runs it. When the entry under the cursor goes away, the cursor moves
to the one after it in its project, or to the one before it when it was
last, and it skips the projects' rules and the headings of open groups. When nothing it was beside is
left, it goes to the first entry now in the project: the rule of a
pinned project that has emptied, or the session that started in a
pinned project that had nothing in it.

A name you give a session can also put it in a group. After `/rename
auth: token refresh` the session is in the group `auth` and its row reads
`token refresh`. The group is the text before the first `: `, and it needs
text on both sides. Names are compared exactly, so `Auth` is a different
group, and a title Claude Code generated never groups a session. In a
project, the sessions in no group come first, then each group in
alphabetical order under a heading that counts its sessions. A group's
sessions are indented under the heading, newest started first, and the
agents' pane still lists them by their full names.

`z` folds the group the cursor is in and leaves the cursor on its
heading. `z` or `enter` on the heading opens it again. A folded heading
shows `▸` instead of `▾` and says how many of its sessions are waiting on
you. Folds last until the view restarts. A search shows every match
whether its group is folded or not. `n`, or `enter` on a match, opens the
group of the session it goes to. Moving among the agents leaves folds as
they are, and marks the folded heading in place of the hidden row.

The agents are a panel of their own, under the list. They hold every
session in the list once more, in order of priority: those that need you
first, longest wait first, then the working ones, then the idle ones. A
session there acts exactly as it does in its project. Its row ends with
where the list has it: the project, or the app that runs it. A long
project path keeps its end, and goes when not even that fits. In a
narrow pane a row keeps ten cells of its name: a session drops its age,
then its review badge's words, then the badge, then its state word
before its name is cut further.

The agents' panel is a tmux pane, the foot of the list's column: as wide
as the list, with a line for each session and one for the footer, which
is the column's last line. It opens when the first session is listed and
closes with the last. When the list and the agents do not both fit, the
agents take up to two fifths of the column, and each scrolls on its own.
Since it is a pane, whatever moves tmux's focus reaches it: `j` from the
list in the panels mode, your own tmux key for the pane below (`ctrl+b`
and the down arrow unless you have bound another), or a click. It goes
with the list when the list moves beside another session.

There is still one cursor, on the side where the keyboard is, and `j` and
`k` stop at the end of that side. When the keyboard goes down from the
list to the agents, the cursor goes to the same session among them, so
the session shown beside the list stays as it is. From an entry that is
no session it goes to the first of the agents. Coming back up, it goes to
that session's row in the list. Every key of the list does in the agents'
pane what it does in the list. Help, a search and a question such as
whether to stop a session still show in the list's pane and the footer.

The session under the cursor is marked on the other side as well. Its
row there has the cursor's background and a thinner bar, `▎`, in grey,
and that side scrolls to show it. So with the cursor among the agents the
list shows which project the session is in, and with the cursor in the
list the agents show where it stands in their order. The bar is in the
accent colour only on the cursor's own row, in the pane that has the
keyboard. A terminal and a project's rule are listed once, so nothing
else is marked for them.

While the cockpit or the task picker is open, the list is zoomed over the
agents' pane and draws the agents itself, as its last lines under a rule
of their own, and there `j` and `k` walk on from the list into them. It
draws them itself in a window too short for the pane as well.

The footer shows the keys for where the keyboard is, or a note when
overview has something to say. A note stays until the next key or click
that does something, or for six seconds. The wheel leaves it. A newer
note replaces it. The footer starts with what runs in the background:
the orchestrator when it is off, silent or not publishing, and a digest
while one is being written. When the line is short these give way first, the digest
before the orchestrator, then the end of a note. The first two keys
always keep their room, a search keeps its input, and a long path is
cut from the left.

A project that tracks its work with the `issues` tool, in a `.issues`
directory, counts its issues in review in its heading, and each of them
counts as needing you in the list's title. overview does not join issues
to sessions. Which session works on which issue depends on how each
agent and workflow is set up, so the list shows sessions, and the
cockpit and the task picker show issues. A session started on an issue
from overview opens with the prompt `Work on <project>#<n>: <title>`,
and its title usually names the issue after that.

overview reads a project's issues with the `issues` binary, reads them
again when a file in `.issues` changes, and retries a failed read after a
few seconds. The list never waits for a read, and a run that takes more
than three seconds is stopped. When the last read of a project's issues
failed, its heading says `issues failed` where it would count the
issues, and its cockpit's issues card says why. Without the binary or a
`.issues`, a project's sessions are listed as above.

`o` opens the cockpit for the selected entry's project. The list's pane
zooms to fill its window, so the session beside it keeps running out of
sight and comes back as it was. The list stays down the left at its
usual width, and cards about the project take the rest. When the window
is too narrow for both, only the cards show. `o` closes the cockpit, and
so does `esc`, once it has cleared any filter on the list. So does going
to another pane, since tmux ends the zoom then. A pane of the window
closing also ends tmux's zoom, but the cockpit stays open and zooms
again; a list left alone in its window fills it without a zoom. While
the cockpit is open the list stays in its window, and the cards follow
the cursor. `enter`, `c`, `t` and `v` close it first, then do what they
always do. `s` replaces it with the task picker, which keeps the zoom,
and `d` with the digests, which keep it too.

The cockpit shows the project's root and the kind of repository, its
sessions and terminals, its uncommitted changes, most changed first, and
its open issues: those in review, those in progress, the blocked ones,
the ready ones by priority, and how many sit in the inbox. A card the
window has no room for is left out, from the bottom up. The last card
shown fills the rows that are left, cut short with a line that says how
many more it has, or, with one row left, its rule alone saying `↓ 3 more
issues`. The issues card lists every issue and comes last, so a long
list scrolls with its cursor in the rows below the other cards.

The cockpit's issues card can take the keyboard, and the other cards only
show. The header offers `enter` only when the footer does, with the same
word. While the issues card has the keyboard, `enter` and `m` act on the
issue under its cursor, so the header offers neither. `l` or the right
arrow moves the keyboard from the list into the issues card while the
window has room to show the card, and `h` or the left arrow moves it
back. `tab` does either. There, `j` and `k` move between the issues, and
`enter` starts a session with the first prompt `Work on <project>#<n>:
<title>`, whatever the issue's status. The cockpit closes, and the new
session shows beside the list with the keyboard in it.

`m` gives the issue under the issues card's cursor a verdict through the
`issues` tool. A box asks for the verdict first. On an issue in review,
`a` approves it as done, `c` sends it back to ready and `r` rejects it,
which drops it. On an issue in any other status, `a` marks it done and
`r` drops it, and `c` is not offered. Any other key cancels. While the
box is open, the footer lists its keys. The box then asks for a note for
the issue's details log, which `enter` sends and `esc` abandons. A note
is optional except when sending an issue back. In that case the cockpit
closes and a new session starts on the issue, with the note under its
opening prompt. A done or dropped issue leaves the card once the tracker
is next read.

A project that does not track its tasks gets a card in the issues
card's place. It says what the `issues` tool would add, and that
`issues init` in the project's root starts it, or that the tool needs
installing when overview has none. overview reads the changes with git
or jj when the cockpit opens and when one of its sessions changes
state.

A terminal is a window in overview's tmux that runs no Claude session: a
shell for a one-off command, or a dev server. `t` opens one at the root of
the selected entry's project. Its row is named after what runs in it, such
as `node`, or after the shell when nothing else does, and shows the
directory it is in. A terminal belongs to the project it was opened for. One
that overview did not open, such as a window you made with `ctrl+b c`,
belongs to the project of the directory its first pane is in.

The right side follows the cursor. Each session that runs in overview's tmux
has a tmux window of its own in the session `overview-<home>`, and so does
each terminal. Moving the cursor moves the list into the selected entry's
window. A session with no pane there, such as a background session, one in
another app, or one started in some other terminal or in the overview of
another config directory, gets a pane that shows where it runs, what it is
waiting on, and its last few turns from the transcript.

You can split the right side as you would any tmux window. The prefix is
tmux's default `ctrl+b`, and `ctrl+b %` and `ctrl+b "` split the current pane
in its own directory. The splits belong to the session's window, so they go
when you move to another session and come back with it. Each is a panel,
and `ctrl+[` returns to the list from any of them.

While the keyboard is in a pane on the right, the list stays where it is,
beside you. The cursor follows the window you are typing in: when Claude
exits and leaves a split, the window becomes a terminal and the cursor
stays on it, and when you start `claude` in a terminal, or a session's id
changes, the cursor moves to the session there. Otherwise the cursor stays
put, even when a search stops matching its entry; the search is cleared
when you come back. Once the keyboard is back in the list, or you use the
mouse or a key there, the cursor's own rules apply again.

tmux's own keys for windows work as well: the prefix and a window's
number, `ctrl+b n` and `ctrl+b p` for the next and the previous window,
the chooser on `ctrl+b w`, and `ctrl+b c` for a new one. Each shows a
window the list is not in, and the list goes after you. Within about half
a second its column, the agents' pane included, is down the left of the
window you went to. That window stays the one shown and the keyboard
stays in the pane you landed in, so what you type there meanwhile reaches
it. The cursor goes to that window's session or terminal. In a window
with no entry in the list, such as the one the details pane waits in, the
cursor stays where it was. A cockpit, a task picker or the digests close
first, as they do when you go to another pane.

When Claude, or a terminal's shell, exits and the list was its only
neighbour, the list takes the keyboard and moves on to the next entry.
Until it has, tmux keeps the exited pane open beside it, frozen on its last
screen, so the list keeps its width instead of filling the window for a
moment. An exited pane with anything else beside it closes at once.

Keys. The keyboard starts out in the list, and comes back to it from a
pane on the right however it comes back: by `ctrl+[`, by a tmux key that
selects the list's pane, or by a click. In a pane `esc` belongs to the
program, which is why `ctrl+[` is the way back. The pane with the keyboard
is tmux's active pane, and tmux lights its rule and border.

`esc` in the list, once it has cleared any search filter, puts the client
in the panels mode, which is a key table of tmux's own. In the list
`ctrl+[` does the same, since the default binding sends the list an
Escape there, and so does a terminal that cannot send extended keys. The footer says
`panels`, the cursor's row and the row that echoes it lose their
background, and the focused pane's rule says `enter to act` after its
title. In the mode `h`, `j`, `k` and
`l`, or the arrows, move the focus to the pane that way, and the mode
stays on: `j` from the list goes down to the agents, and `k` from there
back up. `enter` or `esc` leaves it, and the keys then go to what the
focused pane runs: the list, where they move the cursor, or a session.
`ctrl+[` goes to the list and leaves the mode. While a client is in the
mode, whichever pane has the focus, the footer says `panels`, `hjkl move`,
`ctrl+[ list` and `enter act`. A move off the edge of the
window wraps around to the other side. Any other key leaves the mode: a
click or a tmux key does what it always does, and a letter is dropped, so
nothing typed by mistake reaches a session. The
cockpit has no panels mode, since it fills the window.

In the list, `j`/`k` move, as far as its first and last entries: the
agents have their own pane below it.
`g` goes to the first entry under the top project's rule, and `G` to the
last entry. `z` folds or opens a group, as above. `n` jumps to the next session
that needs you, `N` to the previous one, and `/`
searches. In the agents' pane the same keys move among the agents: `g`
and `G` go to the first and last of them, and `n` and `N` to the next and
previous session that needs you. Search looks at the project,
title, last prompt and name, and the app's name for a session in another
app, ignoring case. Each space-separated word has to match one of
those fields, and a word never matches across two of them. The cursor
moves to the first match, `up` and `down` step through the matches, and
`esc` clears the search. `enter` (or `tab`, `l` or the right arrow) moves the keyboard into the
selected session. In the panels mode `l` and the right arrow move the
focus right instead, and in the cockpit's list they go into the issues
card, where they do nothing more. On a background session, `enter` first attaches to it in a
window of its own; the attach stays there for when you come back to it. On
a session in another app, `enter` brings that app to the front, on the
machine overview runs on; typed from another machine, it says so instead.
While you are searching, `enter` acts on the selected match and clears the
search. The footer names what `enter` does on the selected entry, in the
list, in the cockpit and while searching: `type`, `attach`, `open app`, or on a group's heading `fold` or `unfold`. Where `enter` would only say how to start something, the
footer leaves it out. On a terminal, `enter` moves the keyboard into the pane right of
the list, and of several splits there, the one you used last. `x` stops a
background session or closes a terminal, and asks first; closing a
terminal kills what runs in it. `y` copies the attach command, to this
machine's clipboard and through tmux to the terminal it was typed in. To end a
session in another app, close it in that app. `v` reviews the selected
session's changes, as the next section describes. `c` starts a new session
at the root of the selected entry's project, or where overview was started
when the list is empty, shows it on the right and moves the keyboard into
it, with no prompt. `t` does the same with a terminal. `R` resumes a past
session, as described below. `d` opens the digests, as described below, and `1` and `2` go to the list and the digests
directly. `D` writes a new digest from either.
`r` refreshes the list now rather than waiting for the next tick. `o` opens the cockpit, and `m`
in its issues card gives an issue a verdict, as described above. `q` detaches, leaving the view and its
sessions running. No key quits the view, since it is the point of the
app; running `overview` again restarts it in place when it needs to.
`ctrl+c` is `q` in the list. In the search, the
project picker, the task picker and the resume picker it cancels that input as `esc` does,
and never quits. `?` lists every key. In a pane too narrow for a key and
its description on one line, the description wraps under the key, so no
word of it is cut. When the list's pane is too short for
all of it, the help scrolls with `j` and `k` or the arrows, `ctrl+d` and
`ctrl+u` or `pgdn` and `pgup`, `g` and `G`, or the wheel. A dim `↑ more` or
`↓ more` on the box's edge says there is more that way. Any other key
closes it.

`a` adds a project to the list. A picker takes the list's place and offers
the folders beside the projects already listed, and typing words narrows
them down as search does. A query that starts with `/` or `~/` is a path
instead: the picker offers the directories in it, and `tab` completes the
selected one. `enter` pins the project the selected directory belongs to,
or the path you typed when nothing matches. A path that ends in `/`, as
`tab` leaves it, selects nothing until you press `down`, so `enter` pins
that directory's project. When the project cannot be added, the picker
comes back with what you typed, and the footer says why. `esc` closes the
picker. A note in the footer that names a long directory cuts the
directory from its left before its message. A
pinned project stays in the list when nothing runs in it, with a line
under its rule that offers `c` and `t`, and either starts something in
it. In a project that tracks its tasks the line offers `s` too. `x` on
the rule of a pinned project asks to unpin it, and `y` does it. The pinned projects are kept in `<home>/overview/projects`.

`s` starts work on one of a project's tasks. On any entry of a project
that tracks its tasks, a picker takes the list's place and lists the
project's open issues, and the footer names the project. Like the
cockpit, it zooms the list's pane to fill its window. The issues go down
the left at the list's width, and the selected issue's details fill the
rest, read with `issues show` as the cursor reaches each one and
reflowed to fit. `pgdn` and `pgup`, `ctrl+d` and `ctrl+u`, or the wheel
over the details scroll them when they run long. When the window is too
narrow for both, only the issues show. Ready issues
come first, then the inbox, then those in review, in progress and
blocked, and by priority within each. Each issue shows its number and
title, its status and its priority, with a blank line between issues. A title too long for one line wraps under
itself, so the whole of it shows.
Typing words narrows the list as search does, on the issue's reference,
such as `#6` or `overview#6`, and its title. `up` and `down`, or `ctrl+p`
and `ctrl+n`, move. `enter` starts a session at the project's root
with the first prompt `Work on <project>#<n>: <title>`, and shows it
beside the list. A click selects an issue, a double click acts on it, and `esc`
closes the picker. Closing it ends the zoom, and so does going to
another pane, which closes the picker too. In a project without
`.issues`, `s` says how to start tracking its tasks.

`R` resumes a past session. A picker takes the list's place, zoomed as
the task picker is, and lists the last 50 conversations of the config
directory that no session runs now, newest first. Each shows the name
the session was given, else the title Claude Code gave it, else its
last prompt, and under that its directory and how long ago it was last
written. It leaves out the orchestrator, conversations run headless
with `claude -p`, conversations with no prompt, and those whose
directory has gone. Typing words narrows the list as search does, on
the title, the directory and the last prompt, and `up` and `down` move.
`enter` runs `claude --resume` on the selected one in its own
directory, with the same environment `c` gives, then shows it beside
the list and moves the keyboard into it, and the cursor goes to it once
Claude Code lists it. When that session has started running since the
picker opened, `enter` moves the cursor to it instead. `esc` closes the
picker.

`d` opens the digests as a page. Like the cockpit, it zooms the list's
pane to fill its window, and it draws the newest digest in a column in
the middle of it, at most 96 cells wide. The rule along the top says when
the digest looked at the sessions, how long ago it was written, and its
place among the digests kept. Each section starts with a rule of its own
that has its title and how many items it holds. An item starts with a
mark, `!` for one that needs you, `✓` for one that is finished and `●`
for one in progress, then its session and project, with how long it has
waited at the right. The issue is on the next line. What you are asked to
do follows an arrow, in bold, and the reason and any other lines come
under it. A digest written before items had a `Do:` line shows each
session's paragraph apart, its first sentence on a line of its own.
`j` and `k` scroll, `g` and `G` go to the top and the end, and `ctrl+d`,
`ctrl+u` and the wheel move faster. The footer says how many lines are
below. `[` and `]`, or `h` and `l`, step through older digests. `d` or
`esc` goes back to the list and ends the zoom, and so does going to
another pane.

The mouse works too. A click selects a session and puts the keyboard in
the list, or in the agents' pane when the row is there, a double click
moves the keyboard into the session as `enter`
does, and the wheel moves through the list, or the agents when it is over
their pane, and
scrolls the digests. A click also closes help and cancels a stop. tmux has
the mouse on, so a click on a pane focuses it, and you can drag the borders
between panes. The list keeps the width you drag it to, in every window it
moves into and when the terminal is resized. It stays at least 24 columns
wide and leaves 20 beside it, when the window has room for both. Most
terminals, Ghostty included, select text when you hold shift.

The first run writes overview's tmux settings to `tmux.conf` in overview's
config directory (`~/.config/overview` unless `--config` names another).
From then on the file is yours to change, and overview never writes it
again. tmux reads it when the server starts. To apply an edit to the
running server, press `ctrl+b :` inside overview and run `source-file`
with the file's path. The `ctrl+[` binding and the splits live there. The
rules along the panes' tops and the keys of the panels mode are not in the
file: the view sets them up each time it starts, the rules in its theme's
colours. A `tmux.conf` written before
the panels sends `ctrl+[` in the list to the session beside it. To make
it come out to the panels instead, change the binding to:

```
bind -n C-[ if -F "#{@overview-list}" "send-keys Escape" "select-pane -t '{top-left}'"
```

tmux can only tell `ctrl+[` from Esc when the terminal sends extended
keys. A terminal that does not sends a plain Esc, which goes
to the session. Sessions started from overview get `CLAUDE_CONFIG_DIR`
set to the config directory it is watching, so they show up in the list.
Terminals get it too, so a `claude` you type into one shows up as well.
That is Claude Code's own way to pick a config directory, and the only
environment variable overview sets. The `~/.claude` home is the
exception: there overview leaves the variable unset, and removes one it
inherited, because Claude Code keeps its login and trusted folders in
`~/.claude.json` only while the variable is unset. Set, even to
`~/.claude`, it starts sessions on a second, empty state file.

## Reviewing a session's changes

`v` on a session opens a review of what it changed, in a split above
the session, and moves the keyboard into it. `v` again, from the list,
goes back to that review. The review shows the diff side by side when
the pane is wide enough and inline otherwise, and `m` switches between
the two. It starts from where the repository was when the session
started, so the commits the session made are part of it, and `b`
switches to only the changes not yet committed. It works the same in a
git repository and a jj one.

You write notes on the diff. `enter` or `c` opens a note on the line
under the cursor, and `v` there starts a range: move to the range's
other end and press `enter`. `enter` saves the note, `ctrl+j` starts a
new line in it and `esc` cancels, asking first when you have written
something. A note sits under its lines, and `enter` on a note replies
to it. `e` edits a note or reply you have not sent yet.

`s` sends everything you have not sent yet to the session, as one
message pasted into its prompt, with the commands the agent answers
with. That works whether the session is idle or busy: a busy session
reads the message after its current step. Sending refuses when the
prompt has a draft in it or the session is showing a question, so it
never mixes into what you were typing.

The agent answers each note in its thread with `overview review reply`,
and can say it has dealt with one with `overview review addressed`. Its
replies appear under your notes as it writes them, and the diff reloads
as the session works. The list shows how many notes a session has open,
and `reply` when an answer waits for you. A note is never deleted: `x`
resolves it, and `x` again reopens it. Only you can do either; nothing
the agent runs can. `h` shows the resolved notes again.

`z` makes the review taller, then gives it the whole window, then puts
it back. `?` lists every key, and `q` closes the review. The notes stay
in `<home>/overview/reviews/`, one file per session, and come back when
you open the review again.

## Configuration

overview takes its settings from flags and from one file,
`~/.config/overview/config`, and reads them once when it starts. `--config
<dir>` uses another directory in place of `~/.config/overview`, for the
file, the themes and `tmux.conf` alike. The file holds `key = value` lines
for `home`, `theme`, `socket`, `claude`, `issues` and `orchestrator_dir`,
each taking what its flag takes.
Lines starting with `#` are comments, and a comment cannot follow a value on
the same line:

```
# the Claude Code config directory to watch
home   = work
theme  = revdiff
socket = overview
claude = /opt/bin/claude
issues = ~/.local/bin/issues
```

A flag wins over the file, and the file over the default. An unknown key is
an error. A theme, claude or issues given as a path, with a `/` in it, may start
with `~/`. A relative one is from the current directory in a flag and from
the config directory in the file. `--claude` and `claude =` pick the claude
that overview runs, by default `claude` on your PATH, which overview looks
up as it starts so the view and its panes run that one whatever PATH its
tmux has. `--issues` and `issues =` pick the `issues` CLI the same way, by
default `issues` on your PATH. It is optional: if there is no `issues` on
your PATH, nothing is wrong and overview works as before. One you name
with `--issues` or `issues =` that cannot be run stops overview as it
starts. The orchestrator runs in
`~/.local/state/overview/<home>/orchestrator`, and each start writes the
instructions built into overview there as `AGENTS.md`. `<home>` is the
name the header shows, `work` for `~/.claude-work`, or `.claude` for
`~/.claude`; any other config directory is named by its whole path,
escaped. It is not under the config directory, because Claude Code does
not let a session in `dontAsk` mode write there, and the orchestrator
could not save its draft. `--orchestrator-dir` or `orchestrator_dir =`
runs it in a directory of your own instead, which has to hold its own
`AGENTS.md`. A relative one is from the current directory in the flag and
from the config directory in the file, with or without a `/` in it.

The list itself runs as `overview view`, which overview starts in its tmux
with every setting given as a flag, resolved, including the path of the
tmux socket, and which reads no config file. It finds its own pane by its
process id and talks to no other tmux server. You never need to run it
yourself.

## Themes

The view comes with three themes: `one-dark`, the default, after Atom's One
Dark; `one-light`, after Atom's One Light; and `revdiff`, with revdiff's
amber accent. Themes draw on the terminal's own background, so `one-light`
needs a light terminal. `--theme` picks one for a
run. Without the flag, overview uses the `theme =` line in
`~/.config/overview/config`, then `one-dark`:

```
theme = revdiff
```

A theme is a file of `key = colour` lines. A colour is `#rgb`, `#rrggbb` or
an ANSI 256-colour index, and lines starting with `#` are comments.
`overview themes` lists the themes and marks the one in use, and
`overview themes <name>` prints one with all its keys, which is the easiest
way to start your own:

```
overview themes one-dark > ~/.config/overview/themes/mine.theme
```

A file in `~/.config/overview/themes/` is found by its name without the
`.theme`, and it replaces a built-in of the same name. `--theme` also takes a
path. A theme only needs the colours it changes. The rest come from
`one-dark`, or from the built-in named on a `base =` line:

```
base   = revdiff
accent = #c678dd
```

The keys are `accent` (headings, the rule of the panel with the keys and
the block its name is on, keys in the footer and the help), `border`
(rules, the cursor's bar while the keyboard is elsewhere, and the bar of
a row that echoes the cursor), `text`,
`muted`,
`cursor-bg` (the cursor's bar while the keyboard is in the list), `cursor-dim-bg` (the background of the selected row and of a row that echoes it),
`status-fg` and `status-bg` (the review's bottom bar, and a panel's name
in its rule and the block it is on),
`pill-fg` (text on the state badge beside a session's details, and the
name of the panel with the keys, on the accent), `blocked`,
`asking`, `working`,
`code`, and for reviews `added` and `removed` (the signs and numbers of
changed lines), `added-bg` and `removed-bg` (their backgrounds),
`added-word-bg` and `removed-word-bg` (the words that changed), and
`syntax`, the name of the chroma style that colours code, such as
`onedark` or `github`. An unknown key, a bad colour or an unknown style
is an error, so a typo does not silently fall back to the default.

## From another machine

The sessions, the list and tmux all run on the machine overview runs on,
so another machine needs only a terminal and ssh to reach them:

```
ssh -t <host> 'zsh -lic "overview --home work"'
```

Use the login shell the host has: `bash -lc` in place of `zsh -lic` on
most Linux machines.

That attaches to the same view, with every session still running. Each
home's view is a tmux session of its own on the one server, so another
home, from another terminal, attaches to its own view beside it. Without
`--home` or a `home =` line, the view is `~/.claude`'s.
Closing the terminal, or the laptop, only detaches it. The login shell
gives overview the PATH it has on that machine, so it finds the same
`tmux` and `claude` and keeps the view as it is. The window takes the
size of the terminal typed in last, so moving from one machine to
another needs nothing more.

tmux has to know the far terminal, from a terminfo entry on the machine
overview runs on. Ghostty's comes with Ghostty, but only its own shells
can find it, so copy it to `~/.terminfo` there once, from a Ghostty
window on the machine you type at:

```
infocmp -x xterm-ghostty | ssh <host> -- tic -x -
```

`y`, and a review's copy, reach the far terminal's clipboard through
tmux with an OSC 52 escape, when the terminal accepts one, as Ghostty
does. A session in another app can only be brought to the front on the
machine's own screen, so from another machine `enter` on it says that
and opens nothing.

## Limits

- An interrupted turn fires no hook. The view falls back to Claude Code's own
  busy or idle in that case, but a session interrupted while blocked stays
  marked blocked until its next prompt.
- The view never sends a session a message, except a review's notes when
  you press `s`. It shows you the session's own terminal, and stopping
  keeps its conversation.
- Only you resolve a note through overview, and the agent has no command
  for it. A program running as you could still write to the review's
  file directly.
- Sending notes reads Claude Code's prompt off the screen to check it is
  empty. A Claude Code that draws its prompt differently makes sending
  refuse until overview learns the new look.
- A terminal is told from a session by its panes: a window with a pane on
  the tty of a listed Claude session is that session's. A Claude typed into
  a terminal turns the terminal into a session once Claude Code lists it,
  and when the session ends the window is a terminal again.
- Only sessions started inside overview's tmux can be shown live. A session
  started in another terminal stays there, and the right side only describes
  it.

## License

MIT. See [LICENSE](LICENSE).
