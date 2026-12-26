package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RunFakeClaude is a cross-platform stand-in for the Claude Code CLI.
// Tests point SK_LINT_CLAUDE at the test binary and set SK_LINT_FAKE_CLAUDE=1
// so this runs through TestMain on Linux, macOS, and Windows.
func RunFakeClaude(args []string) int {
	logFakeClaude(args)

	if os.Getenv("SK_LINT_FAKE_CLAUDE_VERSION_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "fake claude refused to print a version")
		return 1
	}

	pluginDir := ""
	filtered := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--plugin-dir" && i+1 < len(args) {
			pluginDir = args[i+1]
			i++
			continue
		}
		filtered = append(filtered, args[i])
	}
	args = filtered

	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Fprintln(os.Stdout, "2.1.353 (Claude Code)")
		return 0
	}
	if len(args) >= 2 && args[0] == "auth" && args[1] == "status" {
		if os.Getenv("SK_LINT_FAKE_CLAUDE_AUTH") == "1" {
			fmt.Fprintln(os.Stdout, `{"loggedIn":true,"authMethod":"api_key"}`)
			return 0
		}
		fmt.Fprintln(os.Stdout, `{"loggedIn":false,"authMethod":"none"}`)
		return 1
	}
	if len(args) >= 2 && args[0] == "plugin" && args[1] == "validate" {
		return fakeClaudeValidate(args[2:])
	}
	if len(args) >= 2 && args[0] == "plugin" && args[1] == "details" {
		return fakeClaudeDetails(pluginDir, args[2:])
	}
	if hasArg(args, "-p") || hasArg(args, "--print") {
		return fakeClaudeLive(pluginDir)
	}
	fmt.Fprintf(os.Stderr, "fake claude: unsupported args %q\n", args)
	return 2
}

func logFakeClaude(args []string) {
	path := os.Getenv("SK_LINT_FAKE_CLAUDE_LOG")
	if path == "" {
		return
	}
	rec := map[string]any{
		"args":              args,
		"home":              os.Getenv("HOME"),
		"userprofile":       os.Getenv("USERPROFILE"),
		"claude_config_dir": os.Getenv("CLAUDE_CONFIG_DIR"),
		"cwd":               mustGetwd(),
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
	if cfg := os.Getenv("CLAUDE_CONFIG_DIR"); cfg != "" {
		_ = os.MkdirAll(cfg, 0o755)
		_ = os.WriteFile(filepath.Join(cfg, "fake-claude-ran"), []byte("1\n"), 0o644)
	}
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

func fakeClaudeValidate(args []string) int {
	strict := hasArg(args, "--strict")
	jsonOut := hasArg(args, "--json")
	path := ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		path = arg
		break
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "fake claude: validate needs a path")
		return 2
	}
	if os.Getenv("SK_LINT_FAKE_CLAUDE_VALIDATE") == "fail" {
		return writeFakeValidate(jsonOut, strict, path, false, []fakeIssue{{
			File:    filepath.Join(path, "SKILL.md"),
			Path:    "frontmatter",
			Message: "forced validate failure",
			Warning: false,
		}}, nil)
	}

	skills := findFakeSkills(path)
	var issues []fakeIssue
	provides := []string{}
	for _, skill := range skills {
		provides = append(provides, "sk-lint-verify:"+skill.name)
		body, err := os.ReadFile(skill.file)
		if err != nil {
			issues = append(issues, fakeIssue{File: skill.file, Message: "cannot read SKILL.md"})
			continue
		}
		text := string(body)
		if strings.Contains(text, "CLAUDE_VALIDATE_FAIL") {
			issues = append(issues, fakeIssue{File: skill.file, Path: "frontmatter", Message: "forced validate failure"})
			continue
		}
		if !strings.HasPrefix(strings.TrimPrefix(text, "\uFEFF"), "---") {
			issues = append(issues, fakeIssue{
				File:    skill.file,
				Path:    "frontmatter",
				Message: "No frontmatter block found. Add YAML frontmatter between --- delimiters at the top of the file to set description and other metadata.",
				Warning: true,
			})
			continue
		}
		if !strings.Contains(text, "description:") {
			issues = append(issues, fakeIssue{
				File:    skill.file,
				Path:    "description",
				Message: "No description in frontmatter. A description helps users and Claude understand when to use this skill.",
				Warning: true,
			})
		}
		if strings.Contains(text, "\n- ") && strings.Contains(text, "got an array") {
			issues = append(issues, fakeIssue{File: skill.file, Path: "frontmatter", Message: "Frontmatter must be a YAML mapping (key: value pairs), got an array."})
		}
	}

	ok := true
	for _, issue := range issues {
		if !issue.Warning || strict {
			ok = false
			break
		}
	}
	return writeFakeValidate(jsonOut, strict, path, ok, issues, provides)
}

type fakeIssue struct {
	File    string
	Path    string
	Message string
	Warning bool
}

type fakeSkill struct {
	name string
	file string
}

func findFakeSkills(path string) []fakeSkill {
	var roots []string
	base := filepath.Base(path)
	switch {
	case base == "skills":
		roots = append(roots, path)
	case fileExists(filepath.Join(path, ".claude-plugin", "plugin.json")):
		roots = append(roots, filepath.Join(path, "skills"))
	case dirExists(filepath.Join(path, ".claude", "skills")):
		roots = append(roots, filepath.Join(path, ".claude", "skills"))
	default:
		roots = append(roots, path)
	}
	var out []fakeSkill
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			file := filepath.Join(root, entry.Name(), "SKILL.md")
			if fileExists(file) {
				out = append(out, fakeSkill{name: entry.Name(), file: file})
			}
		}
	}
	return out
}

func writeFakeValidate(jsonOut, strict bool, path string, ok bool, issues []fakeIssue, provides []string) int {
	if jsonOut {
		report := map[string]any{
			"success":  ok,
			"strict":   strict,
			"target":   path,
			"manifest": nil,
			"contents": []any{},
			"provides": map[string]any{"skills": provides},
		}
		contents := make([]map[string]any, 0, len(issues))
		for _, issue := range issues {
			item := map[string]any{
				"file":     issue.File,
				"type":     "skill",
				"errors":   []any{},
				"warnings": []any{},
			}
			entry := map[string]any{"path": issue.Path, "message": issue.Message, "code": nil}
			if issue.Warning {
				item["warnings"] = []any{entry}
			} else {
				item["errors"] = []any{entry}
			}
			contents = append(contents, item)
		}
		report["contents"] = contents
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(report)
	} else if ok {
		fmt.Fprintln(os.Stdout, "Validation passed")
	} else {
		for _, issue := range issues {
			fmt.Fprintf(os.Stdout, "%s: %s\n", issue.File, issue.Message)
		}
		fmt.Fprintln(os.Stdout, "Validation failed")
	}
	if ok {
		return 0
	}
	return 1
}

func fakeClaudeDetails(pluginDir string, args []string) int {
	if pluginDir == "" {
		fmt.Fprintln(os.Stderr, "fake claude: plugin details needs --plugin-dir")
		return 1
	}
	if os.Getenv("SK_LINT_FAKE_CLAUDE_DETAILS") == "fail" {
		fmt.Fprintln(os.Stderr, "forced details failure")
		return 1
	}
	skills := findFakeSkills(pluginDir)
	if os.Getenv("SK_LINT_FAKE_CLAUDE_DETAILS") == "other" {
		skills = []fakeSkill{{name: "other-skill"}}
	}
	fmt.Fprintf(os.Stdout, "sk-lint-verify 0.0.0\n")
	fmt.Fprintf(os.Stdout, "Component inventory\n")
	if len(skills) == 0 {
		fmt.Fprintln(os.Stdout, "  Skills (0)")
		return 0
	}
	names := make([]string, len(skills))
	for i, skill := range skills {
		names[i] = skill.name
	}
	fmt.Fprintf(os.Stdout, "  Skills (%d)  %s\n", len(skills), strings.Join(names, ", "))
	_ = args
	return 0
}

func fakeClaudeLive(pluginDir string) int {
	if os.Getenv("SK_LINT_FAKE_CLAUDE_AUTH") != "1" && os.Getenv("ANTHROPIC_API_KEY") == "" {
		fmt.Fprintln(os.Stderr, "not logged in")
		return 1
	}
	if reply := os.Getenv("SK_LINT_FAKE_CLAUDE_REPLY"); reply != "" {
		fmt.Fprintln(os.Stdout, reply)
		return 0
	}
	skills := findFakeSkills(pluginDir)
	for _, skill := range skills {
		fmt.Fprintln(os.Stdout, claudePluginName+":"+skill.name)
	}
	return 0
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
