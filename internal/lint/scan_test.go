package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func addSkill(t *testing.T, root, dir string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(dir))
	name := filepath.Base(full)
	writeFile(t, filepath.Join(full, "SKILL.md"), basicMD(name, "Fixture."))
	return full
}

func TestScanFindsSkills(t *testing.T) {
	root := t.TempDir()
	found := []string{
		".agents/skills/agents-skill", ".claude/skills/claude-skill", ".cursor/skills/cursor-skill",
		".github/skills/github-skill", ".codex/skills/.system/system-skill", "skills/plain-skill",
		"plugins/deep/skills/nested-skill", "packages/web/.claude/skills/package-skill",
		"skills/plain-skill/child-skill",
	}
	ignored := []string{
		"node_modules/pkg/skills/dep-skill", "vendor/x/vendored-skill", ".git/git-skill", ".cache/cached-skill",
		".claude/worktrees/copy/.claude/skills/claude-skill", "skills/plain-skill/assets/template-skill",
	}
	for _, dir := range append(found, ignored...) {
		addSkill(t, root, dir)
	}
	// A page that happens to be called skill.md is not a skill.
	writeFile(t, filepath.Join(root, "docs", "skill.md"), "# Skill\n")

	result := Scan(root)
	mustClean(t, result.Findings)
	if result.Skills != len(found) || result.Single || result.Path != root {
		t.Fatalf("got %+v, want %d skills", result, len(found))
	}
}

func TestScanReportsEachSkill(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"b-skill", "a-skill"} {
		writeFile(t, filepath.Join(root, "skills", name, "SKILL.md"), "nope\n")
	}
	writeFile(t, filepath.Join(root, "skills", "c-skill", "skill.md"), basicMD("c-skill", "Fixture."))
	diags := Scan(root).Findings
	mustCount(t, diags, 3)
	for i, want := range []string{"a-skill", "b-skill", `found "skill.md"`} {
		if !strings.Contains(diags[i].String(), want) {
			t.Errorf("finding %d: %s, want %q", i, diags[i], want)
		}
	}
}

func TestScanSinglePaths(t *testing.T) {
	root := t.TempDir()
	dir := addSkill(t, root, "my-skill")
	child := filepath.Join(dir, "child")
	writeFile(t, filepath.Join(child, "SKILL.md"), "nope\n")

	// The file is one skill. The folder also includes what is below it.
	result := Scan(filepath.Join(dir, "SKILL.md"))
	mustClean(t, result.Findings)
	if !result.Single || result.Skills != 1 || result.Path != dir {
		t.Fatalf("file: %+v", result)
	}
	if result = Scan(dir); result.Skills != 2 || result.Single {
		t.Fatalf("folder: %+v", result)
	}
	mustContain(t, result.Findings, "SK101")

	if err := os.RemoveAll(child); err != nil {
		t.Fatal(err)
	}
	if result = Scan(dir); !result.Single || result.Skills != 1 {
		t.Fatalf("folder without children: %+v", result)
	}
	mustClean(t, Lint(filepath.Join(dir, "SKILL.md")))
	if got := SkillDir(filepath.Join(dir, "SKILL.md")); got != dir {
		t.Fatalf("SkillDir %q", got)
	}
}

func TestScanWithoutSkills(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "README.md"), "# Hi\n")
	result := Scan(root)
	mustCount(t, result.Findings, 1)
	mustContain(t, result.Findings, "error SK002", "no skills found")
	if result.Skills != 0 {
		t.Fatalf("%+v", result)
	}

	for _, path := range []string{"", filepath.Join(root, "nope"), filepath.Join(root, "README.md")} {
		diags := Scan(path).Findings
		mustCount(t, diags, 1)
		mustContain(t, diags, "error SK001")
	}

	// The wrong case gets its own message, by folder and by file.
	wrong := filepath.Join(root, "wrong-case")
	writeFile(t, filepath.Join(wrong, "skill.md"), basicMD("wrong-case", "Fixture."))
	for _, path := range []string{wrong, filepath.Join(wrong, "skill.md")} {
		diags := Scan(path).Findings
		mustCount(t, diags, 1)
		mustContain(t, diags, `found "skill.md"`)
	}
}

func TestScanDuplicateNames(t *testing.T) {
	root := t.TempDir()
	addSkill(t, root, ".agents/skills/my-skill")
	second := addSkill(t, root, ".claude/skills/my-skill")
	addSkill(t, root, ".claude/skills/other-skill")
	diags := Scan(root).Findings
	mustCount(t, diags, 1)
	mustBeComplete(t, diags)
	d := diags[0]
	if d.Rule != RuleDuplicateSkill || d.Path != filepath.Join(second, "SKILL.md") || d.Line != 2 || d.Column != 7 {
		t.Fatalf("got %+v", d)
	}
	mustContain(t, diags, `"my-skill" is already defined in .agents/skills/my-skill/SKILL.md`)

	// Skills without a readable name are not duplicates of each other.
	root = t.TempDir()
	for _, name := range []string{"a-skill", "b-skill"} {
		writeFile(t, filepath.Join(root, name, "SKILL.md"), "nope\n")
	}
	mustNotContain(t, Scan(root).Findings, RuleDuplicateSkill)
}

func TestScanSymlinks(t *testing.T) {
	root := t.TempDir()
	addSkill(t, root, "skills/my-skill")
	if err := os.MkdirAll(filepath.Join(root, ".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Both ways of sharing one copy between harnesses, a loop, and a broken link.
	symlinkOrSkip(t, filepath.Join(root, "skills", "my-skill"), filepath.Join(root, ".claude", "skills", "my-skill"))
	symlinkOrSkip(t, filepath.Join(root, "skills"), filepath.Join(root, ".cursor", "skills"))
	symlinkOrSkip(t, root, filepath.Join(root, "skills", "loop"))
	symlinkOrSkip(t, filepath.Join(root, "gone"), filepath.Join(root, "skills", "broken"))
	result := Scan(root)
	mustClean(t, result.Findings)
	if result.Skills != 1 {
		t.Fatalf("one skill reached through links: %+v", result)
	}

	// Links that leave the tree: a skill is followed, any other folder is not.
	outside := t.TempDir()
	addSkill(t, outside, "linked-skill")
	addSkill(t, outside, "big/hidden-skill")
	symlinkOrSkip(t, filepath.Join(outside, "linked-skill"), filepath.Join(root, "skills", "linked-skill"))
	symlinkOrSkip(t, filepath.Join(outside, "big"), filepath.Join(root, "big"))
	result = Scan(root)
	mustClean(t, result.Findings)
	if result.Skills != 2 {
		t.Fatalf("links out of the tree: %+v", result)
	}
}

func TestScanUnreadableFolder(t *testing.T) {
	root := t.TempDir()
	addSkill(t, root, "my-skill")
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user can read mode 000 folders")
	}
	diags := Scan(root).Findings
	mustCount(t, diags, 1)
	mustContain(t, diags, "SK001", "cannot read path", "locked")
}
