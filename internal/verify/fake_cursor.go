package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RunFakeCursor is a cross-platform stand-in for the Cursor / Grok Build CLI.
// Tests point SK_LINT_CURSOR at the test binary and set SK_LINT_FAKE_CURSOR=1
// so this runs through TestMain on Linux, macOS, and Windows.
func RunFakeCursor(args []string) int {
	logFakeCursor(args)

	if os.Getenv("SK_LINT_FAKE_CURSOR_VERSION_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "fake cursor refused to print a version")
		return 1
	}

	trust := false
	filtered := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--trust":
			trust = true
			continue
		case "--workspace", "--plugin-dir", "--mode", "--output-format", "--permission-mode", "--cwd", "--format":
			if i+1 < len(args) {
				i++
			}
			continue
		}
		filtered = append(filtered, args[i])
	}
	args = filtered

	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v" || args[0] == "version") {
		if os.Getenv("SK_LINT_FAKE_CURSOR_NO_INSPECT") == "1" {
			fmt.Fprintln(os.Stdout, "2026.12.15-99da7c2")
			return 0
		}
		fmt.Fprintln(os.Stdout, "grok 2.0.25 (fake)")
		return 0
	}
	if len(args) >= 1 && (args[0] == "whoami" || args[0] == "status") {
		if fakeCursorAuthed() {
			fmt.Fprintln(os.Stdout, `{"status":"authenticated","isAuthenticated":true}`)
			return 0
		}
		fmt.Fprintln(os.Stdout, `{"status":"unauthenticated","isAuthenticated":false,"message":"Not logged in"}`)
		return 0
	}
	if len(args) >= 1 && args[0] == "inspect" {
		return fakeCursorInspect(trust, hasArg(args, "--json"))
	}
	if hasArg(args, "-p") || hasArg(args, "--print") || hasArg(args, "--single") {
		return fakeCursorLive()
	}
	fmt.Fprintf(os.Stderr, "fake cursor: unsupported args %q\n", args)
	return 2
}

func logFakeCursor(args []string) {
	path := os.Getenv("SK_LINT_FAKE_CURSOR_LOG")
	if path == "" {
		return
	}
	rec := map[string]any{
		"args":              args,
		"home":              os.Getenv("HOME"),
		"userprofile":       os.Getenv("USERPROFILE"),
		"cursor_config_dir": os.Getenv("CURSOR_CONFIG_DIR"),
		"grok_home":         os.Getenv("GROK_HOME"),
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
	if cfg := os.Getenv("CURSOR_CONFIG_DIR"); cfg != "" {
		_ = os.MkdirAll(cfg, 0o755)
		_ = os.WriteFile(filepath.Join(cfg, "fake-cursor-ran"), []byte("1\n"), 0o644)
	}
	if grokHome := os.Getenv("GROK_HOME"); grokHome != "" {
		_ = os.MkdirAll(grokHome, 0o755)
		_ = os.WriteFile(filepath.Join(grokHome, "fake-cursor-ran"), []byte("1\n"), 0o644)
	}
}

func fakeCursorInspect(trust, jsonOut bool) int {
	if os.Getenv("SK_LINT_FAKE_CURSOR_NO_INSPECT") == "1" {
		fmt.Fprintln(os.Stderr, "error: unknown option '--json'")
		return 1
	}
	if os.Getenv("SK_LINT_FAKE_CURSOR_INSPECT") == "fail" {
		fmt.Fprintln(os.Stderr, "forced inspect failure")
		return 1
	}
	skills := []map[string]any{}
	if os.Getenv("SK_LINT_FAKE_CURSOR_INSPECT") == "other" {
		// Trusted, but only some unrelated skill was loaded.
		skills = append(skills, map[string]any{
			"name": "bundled-review",
			"source": map[string]any{
				"type": "project",
				"path": filepath.Join(mustGetwd(), ".cursor", "skills", "bundled-review", "SKILL.md"),
			},
		})
	} else if trust {
		for _, skill := range findFakeCursorSkills(mustGetwd()) {
			body, err := os.ReadFile(skill.file)
			if err != nil {
				continue
			}
			if strings.Contains(string(body), "CURSOR_INSPECT_FAIL") {
				continue
			}
			skills = append(skills, map[string]any{
				"name":        skill.name,
				"description": "fake",
				"source": map[string]any{
					"type": "project",
					"path": skill.file,
				},
				"userInvocable": true,
			})
		}
	}
	report := map[string]any{
		"grokVersion":    "2.0.25",
		"projectTrusted": trust,
		"skills":         skills,
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(report)
		return 0
	}
	fmt.Fprintf(os.Stdout, "skills: %d\n", len(skills))
	return 0
}

func findFakeCursorSkills(workDir string) []fakeSkill {
	roots := []string{
		filepath.Join(workDir, ".cursor", "skills"),
		filepath.Join(workDir, ".agents", "skills"),
		filepath.Join(workDir, ".grok", "skills"),
	}
	seen := map[string]struct{}{}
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
			if _, ok := seen[entry.Name()]; ok {
				continue
			}
			file := filepath.Join(root, entry.Name(), "SKILL.md")
			if fileExists(file) {
				seen[entry.Name()] = struct{}{}
				out = append(out, fakeSkill{name: entry.Name(), file: file})
			}
		}
	}
	return out
}

func fakeCursorLive() int {
	if !fakeCursorAuthed() {
		fmt.Fprintln(os.Stderr, "Authentication required. Please run 'agent login' first, or set CURSOR_API_KEY environment variable")
		return 1
	}
	for _, skill := range findFakeCursorSkills(mustGetwd()) {
		fmt.Fprintln(os.Stdout, skill.name)
	}
	return 0
}

func fakeCursorAuthed() bool {
	return os.Getenv("SK_LINT_FAKE_CURSOR_AUTH") == "1" ||
		os.Getenv("CURSOR_API_KEY") != "" ||
		os.Getenv("GROK_BUILD_API_KEY") != "" ||
		os.Getenv("XAI_API_KEY") != ""
}
