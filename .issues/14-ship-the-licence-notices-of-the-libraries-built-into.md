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

- [x] Each release tarball has the notices of every module in its binary and of the Go standard library
  - Receipt: trial `scripts/release 0.0.1` in a throwaway clone: in all four tarballs the headings in LICENSE-third-party.txt match the 18 modules `go version -m` lists for that binary, plus Go
  - Receipt: `go test -run TestNoticesCoverEveryModuleInTheBinary .` compares the same lists for each platform; part of `scripts/check`, which passed on 939c377
- [x] `scripts/release` generates them from the module cache, and fails if a module has no licence file
  - Receipt: `scripts/notices`, called for each platform by `scripts/release`, commit 939c377
  - Receipt: with uniseg replaced by a copy without LICENSE.txt, `scripts/release` exited 1: "notices: github.com/rivo/uniseg v0.4.7 has no licence file in ..."; `TestNoticesFailWithoutALicenceFile` covers the script (run on the commit before the rebase; the script is unchanged)
- [x] A Homebrew install puts the notices on disk
  - Receipt: in `homebrew/brew` containers (arm64 Linux), the generated formula from a trial tap put LICENSE-third-party.txt in the prefix with 19 notices, and `brew test` passed, both from the tarball and with --HEAD

## Plan

## Log

- 2027-01-01: what is still untested about the tarballs from `063f8d9`.
  Homebrew has installed the generated formula only in an arm64 Linux
  container, not on a Mac, and the two amd64 binaries have never been
  run. Kira's Mac runs the installed overview live, so don't install a
  trial build over it there.
- 2027-01-01: built on branch `licence-notices`, rebased onto main after
  #10 landed. The Go licence comes from GOROOT, or from the directory
  above it, where Homebrew moves it. regexp2's ATTRIB is included for
  Microsoft's notice on the code ported from .NET.
- Not covered: notices that exist only as comments in source files. Go's
  `math` has some from Sun and Stephen Moshier, its amd64 `memmove` has an
  MIT notice from Lucent and Vita Nuova, and go-colorful's `hsluv.go` says
  it came from hsluv-go under MIT, with no notice text in the module.
- Still not tried: a Homebrew install on a Mac, and the amd64 binaries.
