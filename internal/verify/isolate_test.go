package verify

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("creating symlinks is not permitted: " + err.Error())
		}
		t.Fatal(err)
	}
}

// A skipped directory symlink used to end the walk of its parent directory.
// "0-link" sorts before SKILL.md and scripts/, so both went missing.
func TestCopyDirKeepsSiblingsOfDirSymlink(t *testing.T) {
	src := skillDir(t, "linked", basicMD("linked", "Has a directory symlink."))
	writeFile(t, filepath.Join(src, "scripts", "run.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(src, "scripts", "z.txt"), "z\n")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.txt"), "outside\n")
	symlinkOrSkip(t, outside, filepath.Join(src, "0-link"))
	symlinkOrSkip(t, outside, filepath.Join(src, "scripts", "a-link"))

	dest := filepath.Join(t.TempDir(), "copy")
	skipped, err := copyDir(src, dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"SKILL.md", "scripts/run.sh", "scripts/z.txt"} {
		if !fileExists(filepath.Join(dest, filepath.FromSlash(rel))) {
			t.Errorf("%s was not staged", rel)
		}
	}
	for _, rel := range []string{"0-link", "scripts/a-link"} {
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s should not be staged: err=%v", rel, err)
		}
	}
	if got := filepath.ToSlash(strings.Join(skipped, ",")); got != "0-link,scripts/a-link" {
		t.Errorf("skipped=%q", got)
	}
}

func TestVerifyReportsSkippedDirSymlink(t *testing.T) {
	useFakeClaude(t)
	dir := skillDir(t, "noted", basicMD("noted", "Has a directory symlink."))
	link := filepath.Join(dir, "0-link")
	symlinkOrSkip(t, t.TempDir(), link)

	stdout, stderr, code := runVerify(t, "--harness", "claude", dir)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "claude 2.1.353: loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	// Claude stages the skill twice. The note is still printed once.
	if strings.Count(stdout, "note: "+link+": directory symlink was not copied") != 1 {
		t.Fatalf("stdout %q", stdout)
	}
}

func TestCopyDirKeepsFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	src := skillDir(t, "modes", basicMD("modes", "Has scripts."))
	modes := map[string]os.FileMode{
		"scripts/run.sh":   0o755,
		"scripts/group.sh": 0o775, // the default umask would clear group write
		"scripts/data.txt": 0o644,
		"scripts/ro.txt":   0o444,
	}
	for rel, mode := range modes {
		path := filepath.Join(src, filepath.FromSlash(rel))
		writeFile(t, path, "x\n")
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "copy")
	if _, err := copyDir(src, dest); err != nil {
		t.Fatal(err)
	}
	for rel, want := range modes {
		info, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s mode=%o want %o", rel, got, want)
		}
	}
}
