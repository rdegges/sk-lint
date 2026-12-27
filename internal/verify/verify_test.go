package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rdegges/sk-lint/internal/lint"
)

func useFakeClaude(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_CLAUDE", os.Args[0])
	t.Setenv("SK_LINT_FAKE_CLAUDE", "1")
}

func runVerify(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func basicMD(name, desc string) string {
	return fmt.Sprintf("---\nname: %s\ndescription: %s Use it in tests.\n---\n# %s\n", name, desc, name)
}

func skillDir(t *testing.T, name, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	writeFile(t, filepath.Join(dir, lint.SkillFileName), content)
	return dir
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestParseVerifyArgs(t *testing.T) {
	dir := "skill"
	cases := []struct {
		name     string
		args     []string
		wantPath string
		want     []string
		live     bool
		wantErr  string
	}{
		{name: "long flag", args: []string{"--harness", "claude", dir}, wantPath: dir, want: []string{"claude"}},
		{name: "equals flag", args: []string{"--harness=claude", dir}, wantPath: dir, want: []string{"claude"}},
		{name: "path first", args: []string{dir, "--harness", "claude"}, wantPath: dir, want: []string{"claude"}},
		{name: "comma", args: []string{"--harness", "claude,claude", dir}, wantPath: dir, want: []string{"claude"}},
		{name: "repeated", args: []string{"--harness", "claude", "--harness=claude", dir}, wantPath: dir, want: []string{"claude"}},
		{name: "all", args: []string{"--harness", "all", dir}, wantPath: dir, want: knownHarnessNames()},
		{name: "live", args: []string{"--harness", "claude", "--live", dir}, wantPath: dir, want: []string{"claude"}, live: true},
		{name: "unknown", args: []string{"--harness", "nope", dir}, wantErr: `unknown harness "nope"`},
		{name: "missing harness", args: []string{dir}, wantErr: verifyUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, errMsg := parseVerifyArgs(tc.args)
			if tc.wantErr != "" {
				if !strings.Contains(errMsg, tc.wantErr) {
					t.Fatalf("errMsg=%q want %q", errMsg, tc.wantErr)
				}
				return
			}
			if errMsg != "" {
				t.Fatalf("unexpected err %q", errMsg)
			}
			if req.path != tc.wantPath {
				t.Fatalf("path=%q want %q", req.path, tc.wantPath)
			}
			if strings.Join(req.names, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("names=%v want %v", req.names, tc.want)
			}
			if req.opt.live != tc.live {
				t.Fatalf("live=%v want %v", req.opt.live, tc.live)
			}
		})
	}
}

func TestVerifyMissingClaude(t *testing.T) {
	t.Setenv("SK_LINT_CLAUDE", filepath.Join(t.TempDir(), "missing-claude"))
	t.Setenv("SK_LINT_FAKE_CLAUDE", "")
	dir := skillDir(t, "needs-claude", basicMD("needs-claude", "Needs the Claude CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "claude", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("lint should still pass: stdout=%q", stdout)
	}
	if !strings.Contains(stderr, "claude executable not found") || !strings.Contains(stderr, "SK_LINT_CLAUDE") {
		t.Fatalf("stderr %q", stderr)
	}
	if !strings.Contains(stderr, "https://code.claude.com/docs/en/setup") {
		t.Fatalf("missing install hint: %q", stderr)
	}
}

func TestVerifyClaudeSuccess(t *testing.T) {
	useFakeClaude(t)
	dir := skillDir(t, "good-skill", basicMD("good-skill", "A skill Claude Code can load."))
	stdout, stderr, code := runVerify(t, "--harness=claude", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "claude 2.1.353: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestVerifyClaudeFailureCapturesDiagnostics(t *testing.T) {
	useFakeClaude(t)
	dir := skillDir(t, "bad-skill", "no frontmatter\nCLAUDE_VALIDATE_FAIL\n")
	stdout, stderr, code := runVerify(t, "--harness", "claude", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "missing YAML frontmatter") {
		t.Fatalf("lint diagnostic missing: %q", stderr)
	}
	if !strings.Contains(stderr, "claude") || !strings.Contains(stderr, "failed") {
		t.Fatalf("harness failure missing: %q", stderr)
	}
	if !strings.Contains(stderr, "forced validate failure") && !strings.Contains(stderr, "No frontmatter block found") {
		t.Fatalf("validate diagnostic missing: %q", stderr)
	}
}

func TestVerifyClaudeDetailsFailure(t *testing.T) {
	useFakeClaude(t)
	t.Setenv("SK_LINT_FAKE_CLAUDE_DETAILS", "fail")
	dir := skillDir(t, "detail-skill", basicMD("detail-skill", "Discovery should fail."))
	stdout, stderr, code := runVerify(t, "--harness", "claude", dir)
	if code != 1 || !strings.Contains(stderr, "forced details failure") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyClaudeReservedName(t *testing.T) {
	useFakeClaude(t)
	dir := skillDir(t, "synced", basicMD("synced", "Reserved Claude Code folder name."))
	_, stderr, code := runVerify(t, "--harness", "claude", dir)
	if code != 1 || !strings.Contains(stderr, `reserves the folder name "synced"`) {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyIsolationLeavesUserHomeAlone(t *testing.T) {
	useFakeClaude(t)
	logPath := filepath.Join(t.TempDir(), "claude-calls.jsonl")
	t.Setenv("SK_LINT_FAKE_CLAUDE_LOG", logPath)

	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	realClaude := filepath.Join(realHome, ".claude")
	before, beforeErr := os.Stat(realClaude)
	beforeList := dirListing(t, realClaude)

	dir := skillDir(t, "iso-skill", basicMD("iso-skill", "Must stay inside a temp workspace."))
	stdout, stderr, code := runVerify(t, "--harness", "claude", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("fake claude was not invoked")
	}
	var isolatedRoots []string
	for _, line := range lines {
		var rec struct {
			Home            string `json:"home"`
			UserProfile     string `json:"userprofile"`
			ClaudeConfigDir string `json:"claude_config_dir"`
			Cwd             string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Home == "" || rec.ClaudeConfigDir == "" {
			t.Fatalf("missing isolation env: %s", line)
		}
		if samePath(rec.Home, realHome) {
			t.Fatalf("claude ran with the real home directory: %s", line)
		}
		if rec.UserProfile != "" && samePath(rec.UserProfile, realHome) {
			t.Fatalf("claude ran with the real USERPROFILE: %s", line)
		}
		if strings.Contains(rec.ClaudeConfigDir, realClaude) && samePath(filepath.Dir(rec.ClaudeConfigDir), realHome) {
			t.Fatalf("CLAUDE_CONFIG_DIR pointed at the real config: %s", line)
		}
		if rec.Cwd != "" && (samePath(rec.Cwd, realHome) || samePath(rec.Cwd, dir)) {
			t.Fatalf("claude cwd was not the isolated workspace: %s", line)
		}
		isolatedRoots = append(isolatedRoots, rec.ClaudeConfigDir, rec.Home, rec.Cwd)
	}
	for _, path := range isolatedRoots {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("isolated path still exists after verify: %s", path)
		}
	}

	after, afterErr := os.Stat(realClaude)
	if (beforeErr == nil) != (afterErr == nil) {
		t.Fatalf("real ~/.claude existence changed")
	}
	if beforeErr == nil && afterErr == nil && !before.ModTime().Equal(after.ModTime()) && beforeList != dirListing(t, realClaude) {
		t.Fatalf("real ~/.claude changed during verify")
	}
	if beforeList != dirListing(t, realClaude) {
		t.Fatalf("real ~/.claude listing changed")
	}
}

func TestVerifyLiveRequiresAuth(t *testing.T) {
	useFakeClaude(t)
	dir := skillDir(t, "live-skill", basicMD("live-skill", "Live check needs auth."))
	_, stderr, code := runVerify(t, "--harness", "claude", "--live", dir)
	if code != 1 || !strings.Contains(stderr, "--live needs a Claude Code login") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyLiveSuccess(t *testing.T) {
	useFakeClaude(t)
	t.Setenv("SK_LINT_FAKE_CLAUDE_AUTH", "1")
	dir := skillDir(t, "live-ok", basicMD("live-ok", "Live check with fake auth."))
	stdout, stderr, code := runVerify(t, "--harness", "claude", "--live", dir)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "claude 2.1.353: loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyMissingPathSkipsHarness(t *testing.T) {
	useFakeClaude(t)
	missing := filepath.Join(t.TempDir(), "no-such-skill")
	stdout, stderr, code := runVerify(t, "--harness", "claude", missing)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "path does not exist") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "claude") {
		t.Fatalf("missing path should not invoke the harness: %q", stderr)
	}
}

func TestClaudeRealCLI(t *testing.T) {
	bin := realClaudeBin()
	if bin == "" {
		t.Skip("claude CLI is not installed")
	}
	t.Setenv("SK_LINT_CLAUDE", bin)
	t.Setenv("SK_LINT_FAKE_CLAUDE", "")

	good := skillDir(t, "real-good", basicMD("real-good", "A valid skill for the real Claude Code CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "claude", good)
	if code != 0 || stderr != "" {
		t.Fatalf("valid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "claude ") || !strings.Contains(stdout, ": loaded") {
		t.Fatalf("stdout %q", stdout)
	}

	bad := skillDir(t, "real-bad", "---\n- not a mapping\n---\n# bad\n")
	stdout, stderr, code = runVerify(t, "--harness", "claude", bad)
	if code != 1 {
		t.Fatalf("invalid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "claude") {
		t.Fatalf("expected Claude diagnostics, stderr=%q", stderr)
	}
}

func realClaudeBin() string {
	if p := strings.TrimSpace(os.Getenv("SK_LINT_REAL_CLAUDE")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	for _, p := range []string{"/tmp/claude-install/bin/claude"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func dirListing(t *testing.T, path string) string {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return strings.Join(names, "\n")
}

func samePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return a == b
	}
	return aa == bb
}
