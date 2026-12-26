package verify

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// fakeHarnessMain dispatches a re-executed test binary to the matching fake
// CLI. The return value is the fake process exit code, or -1 when this
// process is a normal test run.
func fakeHarnessMain(args []string) int {
	if os.Getenv("SK_LINT_FAKE_CODEX") == "1" && fakeCodexChild(args) {
		return RunFakeCodex(args)
	}
	// A test can turn on several fakes. The isolated config dir says which
	// harness started this process.
	if os.Getenv("SK_LINT_FAKE_CURSOR") == "1" && strings.Contains(os.Getenv("CURSOR_CONFIG_DIR"), "sk-lint-cursor-") {
		return RunFakeCursor(args)
	}
	if os.Getenv("SK_LINT_FAKE_CLAUDE") == "1" {
		return RunFakeClaude(args)
	}
	if os.Getenv("SK_LINT_FAKE_CURSOR") == "1" {
		return RunFakeCursor(args)
	}
	if os.Getenv("SK_LINT_FAKE_OPENCODE") == "1" {
		return RunFakeOpenCode(args)
	}
	if os.Getenv("SK_LINT_FAKE_PI") == "1" {
		return RunFakePi(args)
	}
	return -1
}

func fakeCodexChild(args []string) bool {
	if strings.Contains(os.Getenv("CODEX_HOME"), "sk-lint-codex-") {
		return true
	}
	for _, arg := range args {
		switch arg {
		case "app-server", "debug", "exec", "login":
			return true
		}
	}
	return false
}

// RunFakeCodex is a cross-platform stand-in for the Codex CLI.
// Tests point SK_LINT_CODEX at the test binary and set SK_LINT_FAKE_CODEX=1
// so this runs through TestMain on Linux, macOS, and Windows.
func RunFakeCodex(args []string) int {
	logFakeCodex(args)

	if os.Getenv("SK_LINT_FAKE_CODEX_VERSION_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "fake codex refused to print a version")
		return 1
	}

	if len(args) == 1 && (args[0] == "--version" || args[0] == "-V" || args[0] == "-v") {
		fmt.Fprintln(os.Stdout, "codex-cli 0.179.0")
		return 0
	}
	if len(args) >= 2 && args[0] == "login" && args[1] == "status" {
		if fakeCodexLoggedIn() {
			fmt.Fprintln(os.Stdout, "Logged in using API key")
			return 0
		}
		fmt.Fprintln(os.Stdout, "Not logged in")
		return 1
	}
	if len(args) >= 1 && args[0] == "app-server" {
		return fakeCodexAppServer()
	}
	if len(args) >= 2 && args[0] == "debug" && args[1] == "prompt-input" {
		return fakeCodexPromptInput()
	}
	if len(args) >= 1 && args[0] == "exec" {
		return fakeCodexLive()
	}
	fmt.Fprintf(os.Stderr, "fake codex: unsupported args %q\n", args)
	return 2
}

func fakeCodexLoggedIn() bool {
	return os.Getenv("SK_LINT_FAKE_CODEX_AUTH") == "1" ||
		strings.TrimSpace(os.Getenv("CODEX_API_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("CODEX_ACCESS_TOKEN")) != ""
}

func logFakeCodex(args []string) {
	path := os.Getenv("SK_LINT_FAKE_CODEX_LOG")
	if path == "" {
		return
	}
	rec := map[string]any{
		"args":        args,
		"home":        os.Getenv("HOME"),
		"userprofile": os.Getenv("USERPROFILE"),
		"codex_home":  os.Getenv("CODEX_HOME"),
		"cwd":         mustGetwd(),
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
	if home := os.Getenv("CODEX_HOME"); home != "" {
		_ = os.MkdirAll(home, 0o755)
		_ = os.WriteFile(filepath.Join(home, "fake-codex-ran"), []byte("1\n"), 0o644)
	}
}

func fakeCodexAppServer() int {
	if os.Getenv("SK_LINT_FAKE_CODEX_LIST") == "fail" {
		fmt.Fprintln(os.Stderr, "forced skills/list failure")
		return 1
	}
	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if len(bytesTrim(line)) > 0 {
			if code := handleFakeCodexRPC(bytesTrim(line)); code != 0 {
				return code
			}
		}
		if err != nil {
			return 0
		}
	}
}

func bytesTrim(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func handleFakeCodexRPC(line []byte) int {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		fmt.Fprintln(os.Stderr, "fake codex: invalid rpc")
		return 1
	}
	if req.Method == "initialized" || len(req.ID) == 0 {
		return 0
	}
	var id any
	_ = json.Unmarshal(req.ID, &id)
	switch req.Method {
	case "initialize":
		return writeFakeCodexRPC(map[string]any{
			"id": id,
			"result": map[string]any{
				"userAgent": "sk-lint-fake-codex/0.179.0",
				"codexHome": os.Getenv("CODEX_HOME"),
			},
		})
	case "skills/list":
		skills, errors := fakeCodexDiscover()
		return writeFakeCodexRPC(map[string]any{
			"id": id,
			"result": map[string]any{
				"data": []any{
					map[string]any{
						"cwd":    mustGetwd(),
						"skills": skills,
						"errors": errors,
					},
				},
			},
		})
	default:
		return writeFakeCodexRPC(map[string]any{
			"id": id,
			"error": map[string]any{
				"code":    -32600,
				"message": "unknown method " + req.Method,
			},
		})
	}
}

func writeFakeCodexRPC(msg map[string]any) int {
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(msg); err != nil {
		return 1
	}
	return 0
}

func fakeCodexPromptInput() int {
	if os.Getenv("SK_LINT_FAKE_CODEX_PROMPT") == "fail" {
		fmt.Fprintln(os.Stderr, "forced prompt-input failure")
		return 1
	}
	skills, _ := fakeCodexDiscover()
	var b strings.Builder
	b.WriteString("<skills_instructions>\n## Skills\n### Available skills\n")
	for _, skill := range skills {
		name, _ := skill["name"].(string)
		path, _ := skill["path"].(string)
		fmt.Fprintf(&b, "- %s: (file: %s)\n", name, path)
	}
	b.WriteString("</skills_instructions>")
	payload := []map[string]any{{
		"type": "input_text",
		"text": b.String(),
	}}
	enc := json.NewEncoder(os.Stdout)
	_ = enc.Encode(payload)
	return 0
}

func fakeCodexLive() int {
	if !fakeCodexLoggedIn() {
		fmt.Fprintln(os.Stderr, "Error: Not logged in. Run `codex login` or set CODEX_API_KEY.")
		return 1
	}
	skills, _ := fakeCodexDiscover()
	for _, skill := range skills {
		name, _ := skill["name"].(string)
		fmt.Fprintln(os.Stdout, name)
	}
	return 0
}

func fakeCodexDiscover() ([]map[string]any, []map[string]any) {
	root := filepath.Join(mustGetwd(), ".agents", "skills")
	entries, err := os.ReadDir(root)
	if err != nil {
		return []map[string]any{}, []map[string]any{}
	}
	var skills []map[string]any
	var issues []map[string]any
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(root, entry.Name(), "SKILL.md")
		body, err := os.ReadFile(file)
		if err != nil {
			issues = append(issues, map[string]any{"path": file, "message": "failed to read file: " + err.Error()})
			continue
		}
		text := string(body)
		if strings.Contains(text, "CODEX_VALIDATE_FAIL") || os.Getenv("SK_LINT_FAKE_CODEX_VALIDATE") == "fail" {
			issues = append(issues, map[string]any{"path": file, "message": "forced validate failure"})
			continue
		}
		name, desc, problem := parseFakeCodexSkill(text, entry.Name())
		if problem != "" {
			issues = append(issues, map[string]any{"path": file, "message": problem})
			continue
		}
		skills = append(skills, map[string]any{
			"name":        name,
			"description": desc,
			"path":        file,
			"scope":       "repo",
			"enabled":     true,
		})
	}
	if skills == nil {
		skills = []map[string]any{}
	}
	if issues == nil {
		issues = []map[string]any{}
	}
	return skills, issues
}

func parseFakeCodexSkill(text, folder string) (string, string, string) {
	text = strings.TrimPrefix(text, "\uFEFF")
	if !strings.HasPrefix(strings.TrimSpace(text), "---") {
		return "", "", "missing YAML frontmatter delimited by ---"
	}
	parts := strings.SplitN(text, "---", 3)
	if len(parts) < 3 {
		return "", "", "missing YAML frontmatter delimited by ---"
	}
	front := parts[1]
	if strings.Contains(front, "\n- ") || strings.HasPrefix(strings.TrimSpace(front), "- ") {
		return "", "", "invalid YAML: invalid type: sequence, expected struct SkillFrontmatter"
	}
	name := folder
	desc := ""
	for _, line := range strings.Split(front, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "name:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		case strings.HasPrefix(line, "description:"):
			desc = strings.TrimSpace(strings.TrimPrefix(line, "description:"))
			desc = strings.Trim(desc, `"'`)
		}
	}
	if strings.TrimSpace(desc) == "" {
		return "", "", "missing field `description`"
	}
	if len([]rune(name)) > 64 {
		return "", "", "invalid name: exceeds maximum length of 64 characters"
	}
	return name, desc, ""
}
