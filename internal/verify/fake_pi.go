package verify

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RunFakePi is a cross-platform stand-in for the Pi coding-agent CLI.
// Tests point SK_LINT_PI at the test binary and set SK_LINT_FAKE_PI=1
// so this runs through TestMain on Linux, macOS, and Windows.
func RunFakePi(args []string) int {
	logFakePi(args)

	if os.Getenv("SK_LINT_FAKE_PI_VERSION_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "fake pi refused to print a version")
		return 1
	}

	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Fprintln(os.Stdout, "1.10.0")
		return 0
	}
	if hasArg(args, "--help") || hasArg(args, "-h") {
		fmt.Fprintln(os.Stdout, "pi - fake coding agent")
		fmt.Fprintln(os.Stdout, "  --skill <path>")
		fmt.Fprintln(os.Stdout, "  --no-skills, -ns")
		fmt.Fprintln(os.Stdout, "  --approve, -a")
		fmt.Fprintln(os.Stdout, "  --agent-dir <dir>")
		fmt.Fprintln(os.Stdout, "  --no-mcp")
		fmt.Fprintln(os.Stdout, "  --mode <mode>")
		return 0
	}
	if hasArg(args, "--mode") && argValue(args, "--mode") == "rpc" {
		return fakePiRPC(args)
	}
	if hasArg(args, "--list-models") {
		return fakePiListModels()
	}
	if hasArg(args, "-p") || hasArg(args, "--print") {
		return fakePiLive(args)
	}
	fmt.Fprintf(os.Stderr, "fake pi: unsupported args %q\n", args)
	return 2
}

func logFakePi(args []string) {
	path := os.Getenv("SK_LINT_FAKE_PI_LOG")
	if path == "" {
		return
	}
	rec := map[string]any{
		"args":                args,
		"home":                os.Getenv("HOME"),
		"userprofile":         os.Getenv("USERPROFILE"),
		"pi_coding_agent_dir": os.Getenv("PI_CODING_AGENT_DIR"),
		"cwd":                 mustGetwd(),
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
	if cfg := os.Getenv("PI_CODING_AGENT_DIR"); cfg != "" {
		_ = os.MkdirAll(cfg, 0o755)
		_ = os.WriteFile(filepath.Join(cfg, "fake-pi-ran"), []byte("1\n"), 0o644)
	}
}

func fakePiRPC(args []string) int {
	fmt.Fprintln(os.Stderr, "Warning: No models available. Use /login to log into a provider via OAuth or API key.")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			fmt.Fprintf(os.Stdout, `{"type":"response","command":"parse","success":false,"error":"bad json"}`+"\n")
			continue
		}
		if req.Type != "get_commands" {
			fmt.Fprintf(os.Stdout, `{"id":%q,"type":"response","command":%q,"success":false,"error":"unsupported"}`+"\n", req.ID, req.Type)
			continue
		}
		commands := fakePiCommands(args)
		resp := map[string]any{
			"id":      req.ID,
			"type":    "response",
			"command": "get_commands",
			"success": true,
			"data":    map[string]any{"commands": commands},
		}
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(resp)
	}
	return 0
}

func fakePiCommands(args []string) []map[string]any {
	if os.Getenv("SK_LINT_FAKE_PI_DISCOVER") == "fail" {
		fmt.Fprintln(os.Stderr, "Warning: description is required")
		return []map[string]any{}
	}
	skills := findFakePiSkills(args)
	out := make([]map[string]any, 0, len(skills))
	for _, skill := range skills {
		out = append(out, map[string]any{
			"name":        "skill:" + skill.name,
			"description": skill.description,
			"source":      "skill",
			"sourceInfo":  map[string]any{"path": skill.file},
		})
	}
	return out
}

type fakePiSkill struct {
	name        string
	description string
	file        string
}

func findFakePiSkills(args []string) []fakePiSkill {
	var roots []string
	noSkills := hasArg(args, "--no-skills") || hasArg(args, "-ns")
	if !noSkills {
		if cfg := os.Getenv("PI_CODING_AGENT_DIR"); cfg != "" {
			roots = append(roots, filepath.Join(cfg, "skills"))
		}
		if home := os.Getenv("HOME"); home != "" {
			roots = append(roots, filepath.Join(home, ".pi", "agent", "skills"))
			roots = append(roots, filepath.Join(home, ".agents", "skills"))
		}
		if wd := mustGetwd(); wd != "" {
			roots = append(roots, filepath.Join(wd, ".pi", "skills"))
			roots = append(roots, filepath.Join(wd, ".agents", "skills"))
		}
	}
	for i := 0; i < len(args); i++ {
		if args[i] == "--skill" && i+1 < len(args) {
			roots = append(roots, args[i+1])
			i++
		}
	}
	seen := map[string]struct{}{}
	var out []fakePiSkill
	for _, root := range roots {
		for _, skill := range loadFakePiRoot(root) {
			if _, ok := seen[skill.file]; ok {
				continue
			}
			seen[skill.file] = struct{}{}
			out = append(out, skill)
		}
	}
	return out
}

func loadFakePiRoot(root string) []fakePiSkill {
	if fileExists(root) && strings.HasSuffix(strings.ToLower(root), ".md") {
		if skill, ok := parseFakePiSkill(root, filepath.Base(filepath.Dir(root))); ok {
			return []fakePiSkill{skill}
		}
		return nil
	}
	if fileExists(filepath.Join(root, "SKILL.md")) {
		if skill, ok := parseFakePiSkill(filepath.Join(root, "SKILL.md"), filepath.Base(root)); ok {
			return []fakePiSkill{skill}
		}
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []fakePiSkill
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(root, entry.Name(), "SKILL.md")
		if skill, ok := parseFakePiSkill(file, entry.Name()); ok {
			out = append(out, skill)
		}
	}
	return out
}

func parseFakePiSkill(file, fallback string) (fakePiSkill, bool) {
	body, err := os.ReadFile(file)
	if err != nil {
		return fakePiSkill{}, false
	}
	text := string(body)
	if strings.Contains(text, "PI_VALIDATE_FAIL") {
		fmt.Fprintf(os.Stderr, "Warning: %s: forced skill load failure\n", file)
		return fakePiSkill{}, false
	}
	if !strings.HasPrefix(strings.TrimPrefix(text, "\uFEFF"), "---") {
		fmt.Fprintf(os.Stderr, "Warning: %s: description is required\n", file)
		return fakePiSkill{}, false
	}
	name := fallback
	desc := ""
	for _, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "name:") {
			name = strings.TrimSpace(strings.TrimPrefix(trim, "name:"))
		}
		if strings.HasPrefix(trim, "description:") {
			desc = strings.TrimSpace(strings.TrimPrefix(trim, "description:"))
		}
	}
	if desc == "" {
		fmt.Fprintf(os.Stderr, "Warning: %s: description is required\n", file)
		return fakePiSkill{}, false
	}
	return fakePiSkill{name: name, description: desc, file: file}, true
}

func fakePiListModels() int {
	if os.Getenv("SK_LINT_FAKE_PI_AUTH") == "1" || fakePiHasKey() {
		fmt.Fprintln(os.Stdout, "fake/fake-model")
		return 0
	}
	fmt.Fprintln(os.Stdout, "No models available. Use /login to log into a provider via OAuth or API key.")
	return 0
}

func fakePiLive(args []string) int {
	if os.Getenv("SK_LINT_FAKE_PI_AUTH") != "1" && !fakePiHasKey() {
		fmt.Fprintln(os.Stderr, "No API key found for the selected model.")
		return 1
	}
	for _, skill := range findFakePiSkills(args) {
		fmt.Fprintln(os.Stdout, skill.name)
	}
	return 0
}

func fakePiHasKey() bool {
	for _, key := range piAPIKeyEnv {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

func argValue(args []string, flag string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}
