package lint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// agentDirs are the hidden folders where harnesses keep project skills. Only
// their skills/ folder is searched. The rest is not a skill, and
// .claude/worktrees can hold whole copies of the repository.
var agentDirs = map[string]bool{
	".agents": true, ".claude": true, ".codex": true, ".cursor": true,
	".github": true, ".grok": true, ".opencode": true, ".pi": true,
}

// Folders that hold other people's code.
var dependencyDirs = map[string]bool{"node_modules": true, "vendor": true}

// The spec's optional directories inside a skill. A SKILL.md in one of them is
// a template or an example that belongs to the skill.
// https://agentskills.io/specification#optional-directories
var skillResourceDirs = map[string]bool{"scripts": true, "references": true, "assets": true}

// Result is what Scan found.
type Result struct {
	// Path is the absolute path that was scanned, or the path as given when it
	// cannot be resolved.
	Path string
	// Skills is the number of skills that were linted.
	Skills int
	// Single is true when the only skill is the one at Path itself.
	Single   bool
	Findings []Diagnostic
}

// Scan lints every skill at path. path may be a SKILL.md, which lints that one
// skill, or a directory, which lints the skill there and every skill below it.
// A directory with no skills is an error, so that a wrong path in CI does not
// pass.
func Scan(path string) Result {
	dir, diags := resolveSkillDir(path)
	if diags != nil {
		return Result{Path: diags[0].Path, Findings: diags}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = dir
	}
	if dir != abs {
		return Result{Path: dir, Skills: 1, Single: true, Findings: lintDir(dir).diags}
	}

	w := walker{root: dir, seen: map[string]bool{}}
	w.walk(dir, false)
	w.followLinks()
	sort.Strings(w.skills)
	result := Result{Path: dir, Skills: len(w.skills), Findings: w.diags}
	if len(w.skills) == 0 {
		if len(w.diags) == 0 {
			result.Findings = noSkills(dir)
		}
		return result
	}
	result.Single = len(w.skills) == 1 && w.skills[0] == dir
	skills := make([]skill, len(w.skills))
	for i, dir := range w.skills {
		skills[i] = lintDir(dir)
	}
	markDuplicates(dir, skills)
	for _, s := range skills {
		result.Findings = append(result.Findings, s.diags...)
	}
	return result
}

func noSkills(dir string) []Diagnostic {
	return []Diagnostic{finding{
		rule: RuleMissingSkillFile,
		msg:  "no skills found: missing SKILL.md here and in every folder below",
		hint: "add a SKILL.md, or pass the folder that holds your skills",
	}.at(dir)}
}

// markDuplicates adds a finding to every skill whose name an earlier skill
// already has. Two paths to one file are not duplicates. The message names the
// earlier skill relative to root, so it is the same on every machine.
func markDuplicates(root string, skills []skill) {
	first := map[string]skill{}
	for i, s := range skills {
		if s.name == "" {
			continue
		}
		prev, ok := first[s.name]
		if !ok {
			first[s.name] = s
			continue
		}
		if realPath(prev.path) == realPath(s.path) {
			continue
		}
		other := prev.path
		if rel, err := filepath.Rel(root, other); err == nil {
			other = filepath.ToSlash(rel)
		}
		skills[i].diags = append(skills[i].diags, finding{
			rule: RuleDuplicateSkill, field: "name",
			msg:  fmt.Sprintf("skill %q is already defined in %s", s.name, other),
			hint: "rename or delete one of them; a harness that sees both may load only one",
			pos:  s.namePos,
		}.at(s.path))
	}
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// walker collects skill folders. seen holds resolved directories, so each one
// is linted once however many links lead to it. Links wait in links until the
// real directories are done, so findings name the real path when it is in the
// tree.
type walker struct {
	root   string
	seen   map[string]bool
	skills []string
	links  []string
	diags  []Diagnostic
}

// walk searches dir. inSkill is true below a folder that has a SKILL.md.
func (w *walker) walk(dir string, inSkill bool) {
	real := realPath(dir)
	if w.seen[real] {
		return
	}
	w.seen[real] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			w.diags = append(w.diags, pathDiag(dir, "cannot read path: "+err.Error(), "check that you have permission to read it")...)
		}
		return
	}

	base, parent := filepath.Base(dir), filepath.Base(filepath.Dir(dir))
	isSkill := false
	for _, e := range entries {
		// With the wrong case, only the path the user gave and folders in a
		// skills/ directory are clearly skills. docs/skill.md may be a page.
		if e.Name() == SkillFileName || ((dir == w.root || parent == "skills") && strings.EqualFold(e.Name(), SkillFileName)) {
			isSkill = true
		}
	}
	if isSkill {
		w.skills = append(w.skills, dir)
	}
	for _, e := range entries {
		name := e.Name()
		path := filepath.Join(dir, name)
		if !canHoldSkills(base, name) || ((inSkill || isSkill) && skillResourceDirs[name]) {
			continue
		}
		switch {
		case e.IsDir():
			w.walk(path, inSkill || isSkill)
		case e.Type()&fs.ModeSymlink != 0:
			w.links = append(w.links, path)
		}
	}
}

// canHoldSkills reports whether the folder name inside parent can hold skills.
func canHoldSkills(parent, name string) bool {
	switch {
	case dependencyDirs[name] || name == ".git":
		return false
	case agentDirs[parent]:
		return name == "skills"
	case strings.HasPrefix(name, "."):
		// skills/.system and similar groups are real skill folders.
		return agentDirs[name] || parent == "skills"
	}
	return true
}

// followLinks follows a directory link when it leads to a skill, or when it
// stands in for the skills folder of an agent directory. Any other link could
// lead out of the repository into something huge.
func (w *walker) followLinks() {
	for len(w.links) > 0 {
		link := w.links[0]
		w.links = w.links[1:]
		if info, err := os.Stat(link); err != nil || !info.IsDir() {
			continue
		}
		_, err := os.Stat(filepath.Join(link, SkillFileName))
		skillsRoot := filepath.Base(link) == "skills" && agentDirs[filepath.Base(filepath.Dir(link))]
		if err == nil || skillsRoot {
			w.walk(link, false)
		}
	}
}
