package fleet

import (
	"os"
	"path/filepath"
)

// Executable is the path overview runs from, with symlinks resolved, as
// the view's tmux pane, the review's message to an agent and the
// orchestrator's permissions name it. A Homebrew install is the
// exception: it is named by its opt link, since the Cellar directory of
// one version is removed when the formula is upgraded and its opt link
// moves on to the next.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return lasting(exe, filepath.EvalSymlinks), nil
}

// lasting gives exe's opt link when exe is <prefix>/Cellar/<formula>/
// <version>/bin/<name> and <prefix>/opt/<formula>/bin/<name> resolves to
// it, and exe itself otherwise.
func lasting(exe string, resolve func(string) (string, error)) string {
	bin := filepath.Dir(exe)
	keg := filepath.Dir(bin)
	formula := filepath.Dir(keg)
	cellar := filepath.Dir(formula)
	if filepath.Base(bin) != "bin" || filepath.Base(cellar) != "Cellar" {
		return exe
	}
	opt := filepath.Join(filepath.Dir(cellar), "opt", filepath.Base(formula), "bin", filepath.Base(exe))
	if r, err := resolve(opt); err != nil || r != exe {
		return exe
	}
	return opt
}
