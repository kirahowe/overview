# Releasing

A release is a `v<major>.<minor>.<patch>` tag, a GitHub release with a
prebuilt tarball for each platform, and a Homebrew formula that installs
from those tarballs. `scripts/release` builds the tarballs for macOS and
Linux, on arm64 and amd64, and writes the formula with their checksums.
Only `brew install --HEAD` compiles on the user's machine.

The formula is `Formula/overview.rb` in the tap,
`~/code/projects/homebrew-tap` (a plain git repo, remote
`github.com/kirahowe/homebrew-tap`). Its source is
`packaging/overview.rb.tmpl` here, so make changes there: each release
overwrites the tap's copy.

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
   git switch main
   git merge --ff-only <commit>
   git tag v0.2.0
   git push origin main v0.2.0
   ```

4. Build the tarballs and the formula into `bin/release/`:

   ```
   scripts/release 0.2.0
   ```

   Each tarball has a `LICENSE-third-party.txt` with the licence notices
   of Go's standard library and of every module in that binary.
   `scripts/notices` writes it from the module cache and the Go
   installation. The release stops if one of them has no licence file:
   find that module's licence before you ship it.

   If the release needs a new dependency or installs new files, change
   the template (and the script, for files) before tagging.

5. Write the GitHub release and attach the tarballs. It comes before the
   formula, which downloads from it. Lead with what a user notices, then
   the install line:

   ```
   gh release create v0.2.0 bin/release/*.tar.gz --verify-tag --repo kirahowe/overview --title "overview 0.2.0" --notes-file <notes.md>
   ```

   Rebuilding changes the checksums. If you run `scripts/release` again
   after this step, upload the new tarballs with `gh release upload
   --clobber` and use the new formula.

   The README's demo gif is an asset of the v0.1.0 release, and the
   README links to it there. Leave it there unless the demo is
   re-recorded (see `scripts/demo/README.md`).

6. Copy the formula into the tap, commit it and push (Kira runs
   `git push`). Clone the tap first if this machine does not have it:

   ```
   cp bin/release/overview.rb ~/code/projects/homebrew-tap/Formula/
   git -C ~/code/projects/homebrew-tap commit -am "Update overview to 0.2.0"
   ```

   Homebrew reads the formula from its own clone of the tap,
   `$(brew --repo kirahowe/tap)`, not from this checkout, so check the
   formula only after the push:

   ```
   brew update && brew upgrade overview && brew test overview
   overview version
   ```

7. Upgrade the other machines the same way. The next launch restarts a
   running view, because the view notices a new build.
