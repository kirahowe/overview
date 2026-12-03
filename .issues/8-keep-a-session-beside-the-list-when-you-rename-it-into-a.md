# Keep a session beside the list when you rename it into a folded group

## Context

Found in review of the grouping change. You are typing in session `plain`
and run `/rename auth: plain` while `auth` is folded. On the next refresh
the list's cursor follows the pane to `agents/plain`, since the row is now
hidden. When the keyboard comes back to the list, the cursor stands in on
the `auth` heading, and the pane beside the list switches from plain's
window to the holder's cockpit cards. The session you just renamed goes
out of sight.

The stand-in rule is right for sessions renamed elsewhere. For the session
whose pane has the keyboard, the rename is a deliberate act on it, so
opening its group (as `n` does) may fit better.

## Acceptance criteria

- [ ] Renaming the session whose pane has the keyboard into a folded group
      leaves that session beside the list when the keyboard returns
- [ ] A session renamed into a folded group from elsewhere still stands in
      on the heading
