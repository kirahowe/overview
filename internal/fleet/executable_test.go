package fleet

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLastingNamesABrewInstallByItsOptLink(t *testing.T) {
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(prefix, "Cellar", "overview", "0.1.0", "bin", "overview")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := lasting(exe, filepath.EvalSymlinks); got != exe {
		t.Fatalf("with no opt link: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(prefix, "opt"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Homebrew's own link is relative, from opt/<formula> to the keg.
	if err := os.Symlink(filepath.Join("..", "Cellar", "overview", "0.1.0"), filepath.Join(prefix, "opt", "overview")); err != nil {
		t.Fatal(err)
	}
	opt := filepath.Join(prefix, "opt", "overview", "bin", "overview")
	if got := lasting(exe, filepath.EvalSymlinks); got != opt {
		t.Fatalf("got %s, want %s", got, opt)
	}
	// An opt link that has moved on to another version is not this binary.
	other := filepath.Join(prefix, "Cellar", "overview", "0.0.9", "bin", "overview")
	if got := lasting(other, filepath.EvalSymlinks); got != other {
		t.Fatalf("an older keg: %s", got)
	}
	for _, p := range []string{"/usr/local/bin/overview", "/home/me/code/overview/bin/overview", "overview", "/"} {
		if got := lasting(p, filepath.EvalSymlinks); got != p {
			t.Errorf("%s: %s", p, got)
		}
	}
}
