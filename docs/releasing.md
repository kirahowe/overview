# Releasing

A release is a `v<major>.<minor>.<patch>` tag on GitHub plus a Homebrew
formula that builds from that tag's source tarball. Nothing is built or
uploaded by hand: `brew install kirahowe/tap/overview` compiles the tag
with `-X main.version=<version>`, so `overview version` reports it.

The formula is `Formula/overview.rb` in the tap,
`~/code/projects/homebrew-tap` (a plain git repo, remote
`github.com/kirahowe/homebrew-tap`).

Pushes go over ssh, which an agent's shell cannot do. An agent prepares
each step and hands Kira the push commands. `gh` works from the agent
shell, so it can create the release once the tag is on GitHub.

## Steps

1. Pick the version. Before 1.0, a change in behaviour bumps the minor
   version and a fix bumps the patch.

2. Check the release commit. It is the commit the tag will point at,
   normally the tip of `main` once the work has landed:

   ```
   scripts/check
   ```

   Run `scripts/e2e` as well if launch, the view, tmux handling or
   reviews changed since the last tag.

3. Point `main` at it, tag it and push both (Kira runs the push):

   ```
   jj bookmark set main -r <commit>
   jj tag set v0.2.0 -r main
   jj git push --bookmark main --tag v0.2.0
   ```

4. Take the tarball's checksum. GitHub builds the tarball on request, and
   the checksum is stable once the tag exists:

   ```
   curl -sL https://github.com/kirahowe/overview/archive/refs/tags/v0.2.0.tar.gz | shasum -a 256
   ```

5. Update the formula's `url` and `sha256` in
   `~/code/projects/homebrew-tap/Formula/overview.rb`. If the release
   needs a new dependency or installs new files, change `install` too.
   Commit it (`commitp -m "Update overview to 0.2.0"`) and push the tap
   (Kira runs `git push`). Homebrew reads the formula from its own clone
   of the tap, `$(brew --repo kirahowe/tap)`, not from this checkout, so
   check the formula only after the push:

   ```
   brew update && brew upgrade overview && brew test overview
   overview version
   ```

6. Write the GitHub release. Lead with what a user notices, then the
   install line:

   ```
   gh release create v0.2.0 --repo kirahowe/overview --title "overview 0.2.0" --notes-file <notes.md>
   ```

   The README's demo gif is an asset of the v0.1.0 release, and the
   README links to it there. Leave it there unless the demo is
   re-recorded (see `scripts/demo/README.md`).

7. Upgrade the other machines the same way. The next launch restarts a
   running view, because the view notices a new build.
