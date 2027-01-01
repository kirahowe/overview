package main

import (
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runNotices runs scripts/notices for the program in dir.
func runNotices(t *testing.T, dir string, env ...string) (stdout, stderr string, err error) {
	t.Helper()
	script, err := filepath.Abs("scripts/notices")
	if err != nil {
		t.Fatal(err)
	}
	var out, errs strings.Builder
	cmd := exec.Command(script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	return out.String(), errs.String(), err
}

// The binary's own build info says which modules it has, whatever the
// script believes.
func TestNoticesCoverEveryModuleInTheBinary(t *testing.T) {
	for _, platform := range []string{"darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"} {
		t.Run(platform, func(t *testing.T) {
			goos, goarch, _ := strings.Cut(platform, "/")
			env := []string{"CGO_ENABLED=0", "GOOS=" + goos, "GOARCH=" + goarch}
			bin := filepath.Join(t.TempDir(), "overview")
			build := exec.Command("go", "build", "-o", bin, ".")
			build.Env = append(os.Environ(), env...)
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build: %v\n%s", err, out)
			}
			info, err := buildinfo.ReadFile(bin)
			if err != nil {
				t.Fatal(err)
			}
			if len(info.Deps) == 0 {
				t.Fatal("the binary lists no modules")
			}
			got, stderr, err := runNotices(t, ".", env...)
			if err != nil {
				t.Fatalf("notices: %v\n%s", err, stderr)
			}
			sections := strings.Split(got, strings.Repeat("=", 72)+"\n")[1:]
			if len(sections) != len(info.Deps)+1 {
				t.Errorf("%d sections, want Go and %d modules", len(sections), len(info.Deps))
			}
			notice := map[string]string{}
			for _, s := range sections {
				title, text, _ := strings.Cut(s, "\n")
				notice[title] = text
			}
			if !strings.Contains(notice["Go standard library "+info.GoVersion], "The Go Authors") {
				t.Errorf("no notice for %s", info.GoVersion)
			}
			for _, dep := range info.Deps {
				if !strings.Contains(strings.ToLower(notice[dep.Path+" "+dep.Version]), "copyright") {
					t.Errorf("no notice for %s %s", dep.Path, dep.Version)
				}
			}
			if !strings.Contains(got, "Copyright (c) Microsoft Corporation") {
				t.Error("regexp2's ATTRIB is missing")
			}
		})
	}
}

func TestNoticesFailWithoutALicenceFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module prog\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n\nreplace example.com/dep => ./dep\n")
	write("main.go", "package main\n\nimport _ \"example.com/dep\"\n\nfunc main() {}\n")
	write("dep/go.mod", "module example.com/dep\n\ngo 1.27\n")
	write("dep/dep.go", "package dep\n")
	write("dep/NOTICE", "not a licence\n")

	_, stderr, err := runNotices(t, dir)
	if err == nil || !strings.Contains(stderr, "example.com/dep v1.0.0 has no licence file") {
		t.Fatalf("err %v, stderr %q; want a failure that names the module", err, stderr)
	}

	write("dep/COPYING", "Copyright someone\n")
	got, stderr, err := runNotices(t, dir)
	if err != nil {
		t.Fatalf("with a licence: %v\n%s", err, stderr)
	}
	if !strings.Contains(got, "Copyright someone") {
		t.Error("the module's licence is not in the output")
	}
}
