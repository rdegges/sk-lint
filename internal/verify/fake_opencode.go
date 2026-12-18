package verify

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// RunFakeOpenCode is a cross-platform stand-in for the OpenCode CLI.
// Tests point SK_LINT_OPENCODE at the test binary and set SK_LINT_FAKE_OPENCODE=1
// so this runs through TestMain on Linux, macOS, and Windows.
func RunFakeOpenCode(args []string) int {
	logFakeOpenCode(args)

	if os.Getenv("SK_LINT_FAKE_OPENCODE_VERSION_FAIL") == "1" {
		fmt.Fprintln(os.Stderr, "fake opencode refused to print a version")
		return 1
	}

	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Fprintln(os.Stdout, "opencode v2.6.4")
		return 0
	}
	if len(args) >= 2 && args[0] == "debug" && args[1] == "paths" {
		return fakeOpenCodePaths()
	}
	if len(args) >= 1 && args[0] == "serve" {
		return fakeOpenCodeServe()
	}
	if hasArg(args, "run") {
		return fakeOpenCodeLive()
	}
	fmt.Fprintf(os.Stderr, "fake opencode: unsupported args %q\n", args)
	return 2
}

func logFakeOpenCode(args []string) {
	path := os.Getenv("SK_LINT_FAKE_OPENCODE_LOG")
	if path == "" {
		return
	}
	rec := map[string]any{
		"args":            args,
		"home":            os.Getenv("HOME"),
		"userprofile":     os.Getenv("USERPROFILE"),
		"xdg_config_home": os.Getenv("XDG_CONFIG_HOME"),
		"xdg_data_home":   os.Getenv("XDG_DATA_HOME"),
		"xdg_state_home":  os.Getenv("XDG_STATE_HOME"),
		"xdg_cache_home":  os.Getenv("XDG_CACHE_HOME"),
		"cwd":             mustGetwd(),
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
	if cfg := os.Getenv("XDG_CONFIG_HOME"); cfg != "" {
		dir := filepath.Join(cfg, "opencode")
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "fake-opencode-ran"), []byte("1\n"), 0o644)
	}
}

func fakeOpenCodePaths() int {
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	data := os.Getenv("XDG_DATA_HOME")
	cache := os.Getenv("XDG_CACHE_HOME")
	state := os.Getenv("XDG_STATE_HOME")
	if os.Getenv("SK_LINT_FAKE_OPENCODE_PATHS") == "escape" {
		if runtime.GOOS == "windows" {
			config = `C:\sk-lint-escaped-opencode`
		} else {
			config = "/sk-lint-escaped-opencode"
		}
	}
	fmt.Fprintf(os.Stdout, "home       %s\n", home)
	fmt.Fprintf(os.Stdout, "data       %s\n", filepath.Join(data, "opencode"))
	fmt.Fprintf(os.Stdout, "cache      %s\n", filepath.Join(cache, "opencode"))
	fmt.Fprintf(os.Stdout, "config     %s\n", filepath.Join(config, "opencode"))
	fmt.Fprintf(os.Stdout, "state      %s\n", filepath.Join(state, "opencode"))
	return 0
}

func fakeOpenCodeServe() int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(os.Stderr, "fake opencode: %s\n", err)
		return 1
	}
	fmt.Fprintf(os.Stdout, "server listening on http://%s\n", ln.Addr().String())

	mux := http.NewServeMux()
	mux.HandleFunc("/api/skill", fakeOpenCodeSkillList)
	mux.HandleFunc("/api/experimental/skill/", fakeOpenCodeSkillFile)
	srv := &http.Server{Handler: mux}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	go func() {
		_ = srv.Serve(ln)
	}()
	<-done
	_ = srv.Close()
	_ = ln.Close()
	return 0
}

func fakeOpenCodeAuthorized(r *http.Request) bool {
	password := os.Getenv("OPENCODE_SERVER_PASSWORD")
	if password == "" {
		return true
	}
	user, pass, ok := r.BasicAuth()
	return ok && user == "opencode" && pass == password
}

func fakeOpenCodeSkillList(w http.ResponseWriter, r *http.Request) {
	if !fakeOpenCodeAuthorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	skills := findFakeOpenCodeSkills()
	type item struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Path        string `json:"path"`
		Content     string `json:"content"`
	}
	data := make([]item, 0, len(skills)+1)
	data = append(data, item{
		ID:          "opencode",
		Name:        "OpenCode",
		Description: "Built-in OpenCode skill",
		Path:        "skill://opencode/SKILL.md",
		Content:     "built-in",
	})
	if os.Getenv("SK_LINT_FAKE_OPENCODE_DISCOVER") != "fail" {
		for _, skill := range skills {
			data = append(data, item{
				ID:          skill.name,
				Name:        skill.name,
				Description: skill.description,
				Path:        skill.file,
				Content:     skill.body,
			})
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"location": map[string]string{"directory": mustGetwd()},
		"data":     data,
	})
}

func fakeOpenCodeSkillFile(w http.ResponseWriter, r *http.Request) {
	if !fakeOpenCodeAuthorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// /api/experimental/skill/<id>/file/SKILL.md
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/experimental/skill/"), "/")
	if len(parts) < 3 || parts[1] != "file" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	for _, skill := range findFakeOpenCodeSkills() {
		if skill.name == id {
			_, _ = w.Write([]byte(skill.body))
			return
		}
	}
	http.Error(w, `{"_tag":"SkillNotFoundError"}`, http.StatusNotFound)
}

func fakeOpenCodeLive() int {
	if os.Getenv("SK_LINT_FAKE_OPENCODE_LIVE") == "fail" {
		fmt.Fprintln(os.Stderr, "forced live failure")
		return 1
	}
	skills := findFakeOpenCodeSkills()
	var names []string
	for _, skill := range skills {
		if skill.description == "" {
			continue
		}
		names = append(names, skill.name)
		fmt.Fprintln(os.Stdout, skill.name)
	}
	if len(names) == 0 {
		fmt.Fprintln(os.Stdout, "no skills")
	}
	return 0
}

type fakeOpenCodeSkill struct {
	name        string
	file        string
	body        string
	description string
}

func findFakeOpenCodeSkills() []fakeOpenCodeSkill {
	root := filepath.Join(mustGetwd(), ".opencode", "skills")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []fakeOpenCodeSkill
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		file := filepath.Join(root, entry.Name(), "SKILL.md")
		body, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text := string(body)
		if strings.Contains(text, "OPENCODE_VALIDATE_FAIL") {
			continue
		}
		if strings.Contains(text, "\n- ") && strings.Contains(text, "not a mapping") {
			continue
		}
		if !strings.HasPrefix(strings.TrimPrefix(text, "\uFEFF"), "---") {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(file); err == nil {
			file = resolved
		}
		out = append(out, fakeOpenCodeSkill{
			name:        entry.Name(),
			file:        file,
			body:        text,
			description: fakeOpenCodeDescription(text),
		})
	}
	return out
}

func fakeOpenCodeDescription(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "description:") {
			return strings.TrimSpace(strings.TrimPrefix(trim, "description:"))
		}
	}
	return ""
}
