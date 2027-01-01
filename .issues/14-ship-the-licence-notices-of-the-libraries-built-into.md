# Ship the licence notices of the libraries built into overview

## Context

Since `063f8d9` a release ships prebuilt binaries, with only overview's
own LICENSE beside them in the tarball. The binary has 18 other modules
compiled in. The six licences read so far (chroma, regexp2, uniseg,
lipgloss, go-colorful and golang.org/x/sys) are MIT or BSD, and each
asks for its notice to go with copies of the software. The Go standard
library is compiled in too.

No release has shipped a binary yet, so this should land before the
next one.

List the modules with this, once per platform since the set can differ:

```
GOOS=linux CGO_ENABLED=0 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u
```

Every module has a LICENSE, LICENSE.txt or COPYING at its root (chroma's
is COPYING). Homebrew's Go keeps no LICENSE in `go env GOROOT`, so the
standard library's text has to come from somewhere else.

## Acceptance criteria

- [ ] Each release tarball has the notices of every module in its binary and of the Go standard library
- [ ] `scripts/release` generates them from the module cache, and fails if a module has no licence file
- [ ] A Homebrew install puts the notices on disk

## Plan

## Log

- 2027-01-01: what is still untested about the tarballs from `063f8d9`.
  Homebrew has installed the generated formula only in an arm64 Linux
  container, not on a Mac, and the two amd64 binaries have never been
  run. Kira's Mac runs the installed overview live, so don't install a
  trial build over it there.
- The `remove-digest` branch (#10) also edits `scripts/release` and
  `packaging/overview.rb.tmpl`, where it takes out the launchd and
  systemd scripts. Whichever lands second has to merge those lines.
