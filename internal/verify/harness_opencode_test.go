package verify

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rdegges/sk-lint/internal/lint"
)

func useFakeOpenCode(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_OPENCODE", os.Args[0])
	t.Setenv("SK_LINT_FAKE_OPENCODE", "1")
}

func TestVerifyMissingOpenCode(t *testing.T) {
	t.Setenv("SK_LINT_OPENCODE", filepath.Join(t.TempDir(), "missing-opencode"))
	t.Setenv("SK_LINT_FAKE_OPENCODE", "")
	dir := skillDir(t, "needs-opencode", basicMD("needs-opencode", "Needs the OpenCode CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "opencode", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("lint should still pass: stdout=%q", stdout)
	}
	if !strings.Contains(stderr, "opencode executable not found") || !strings.Contains(stderr, "SK_LINT_OPENCODE") {
		t.Fatalf("stderr %q", stderr)
	}
	if !strings.Contains(stderr, "https://opencode.ai/docs/") {
		t.Fatalf("missing install hint: %q", stderr)
	}
}

func TestVerifyOpenCodeSuccess(t *testing.T) {
	useFakeOpenCode(t)
	dir := skillDir(t, "good-skill", basicMD("good-skill", "A skill OpenCode can load."))
	stdout, stderr, code := runVerify(t, "--harness=opencode", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "opencode 2.6.4: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestVerifyOpenCodeFailureCapturesDiagnostics(t *testing.T) {
	useFakeOpenCode(t)
	dir := skillDir(t, "bad-skill", "---\n- not a mapping\nOPENCODE_VALIDATE_FAIL\n---\n# bad\n")
	stdout, stderr, code := runVerify(t, "--harness", "opencode", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "opencode") || !strings.Contains(stderr, "failed") {
		t.Fatalf("harness failure missing: %q", stderr)
	}
	if !strings.Contains(stderr, "did not discover skill") {
		t.Fatalf("discovery diagnostic missing: %q", stderr)
	}
}

func TestVerifyOpenCodeDiscoverFailure(t *testing.T) {
	useFakeOpenCode(t)
	t.Setenv("SK_LINT_FAKE_OPENCODE_DISCOVER", "fail")
	dir := skillDir(t, "hidden-skill", basicMD("hidden-skill", "Discovery should fail."))
	stdout, stderr, code := runVerify(t, "--harness", "opencode", dir)
	if code != 1 || !strings.Contains(stderr, "did not discover skill") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyOpenCodeIsolationLeavesUserHomeAlone(t *testing.T) {
	useFakeOpenCode(t)
	logPath := filepath.Join(t.TempDir(), "opencode-calls.jsonl")
	t.Setenv("SK_LINT_FAKE_OPENCODE_LOG", logPath)

	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	realConfig := filepath.Join(realHome, ".config", "opencode")
	before, beforeErr := os.Stat(realConfig)
	beforeList := dirListing(t, realConfig)

	dir := skillDir(t, "iso-skill", basicMD("iso-skill", "Must stay inside a temp workspace."))
	stdout, stderr, code := runVerify(t, "--harness", "opencode", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("fake opencode was not invoked")
	}
	var isolatedRoots []string
	for _, line := range lines {
		var rec struct {
			Home          string `json:"home"`
			UserProfile   string `json:"userprofile"`
			XDGConfigHome string `json:"xdg_config_home"`
			XDGDataHome   string `json:"xdg_data_home"`
			XDGStateHome  string `json:"xdg_state_home"`
			XDGCacheHome  string `json:"xdg_cache_home"`
			Cwd           string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Home == "" || rec.XDGConfigHome == "" || rec.XDGDataHome == "" || rec.XDGStateHome == "" || rec.XDGCacheHome == "" {
			t.Fatalf("missing isolation env: %s", line)
		}
		if samePath(rec.Home, realHome) {
			t.Fatalf("opencode ran with the real home directory: %s", line)
		}
		if rec.UserProfile != "" && samePath(rec.UserProfile, realHome) {
			t.Fatalf("opencode ran with the real USERPROFILE: %s", line)
		}
		if strings.Contains(rec.XDGConfigHome, realConfig) && samePath(filepath.Dir(filepath.Dir(rec.XDGConfigHome)), realHome) {
			t.Fatalf("XDG_CONFIG_HOME pointed at the real config: %s", line)
		}
		if rec.Cwd != "" && (samePath(rec.Cwd, realHome) || samePath(rec.Cwd, dir)) {
			t.Fatalf("opencode cwd was not the isolated workspace: %s", line)
		}
		isolatedRoots = append(isolatedRoots, rec.Home, rec.XDGConfigHome, rec.XDGDataHome, rec.XDGStateHome, rec.XDGCacheHome, rec.Cwd)
	}
	for _, path := range isolatedRoots {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("isolated path still exists after verify: %s", path)
		}
	}

	after, afterErr := os.Stat(realConfig)
	if (beforeErr == nil) != (afterErr == nil) {
		t.Fatalf("real ~/.config/opencode existence changed")
	}
	if beforeErr == nil && afterErr == nil && !before.ModTime().Equal(after.ModTime()) && beforeList != dirListing(t, realConfig) {
		t.Fatalf("real ~/.config/opencode changed during verify")
	}
	if beforeList != dirListing(t, realConfig) {
		t.Fatalf("real ~/.config/opencode listing changed")
	}
}

func TestVerifyOpenCodeRejectsEscapedConfigPath(t *testing.T) {
	useFakeOpenCode(t)
	t.Setenv("SK_LINT_FAKE_OPENCODE_PATHS", "escape")
	dir := skillDir(t, "escape-skill", basicMD("escape-skill", "Config path must stay isolated."))
	_, stderr, code := runVerify(t, "--harness", "opencode", dir)
	if code != 1 || !strings.Contains(stderr, "outside the isolated workspace") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyOpenCodeLiveSuccess(t *testing.T) {
	useFakeOpenCode(t)
	dir := skillDir(t, "live-ok", basicMD("live-ok", "Live check with fake OpenCode."))
	stdout, stderr, code := runVerify(t, "--harness", "opencode", "--live", dir)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "opencode 2.6.4: loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyOpenCodeLiveFailure(t *testing.T) {
	useFakeOpenCode(t)
	t.Setenv("SK_LINT_FAKE_OPENCODE_LIVE", "fail")
	dir := skillDir(t, "live-fail", basicMD("live-fail", "Live check should fail."))
	_, stderr, code := runVerify(t, "--harness", "opencode", "--live", dir)
	if code != 1 || !strings.Contains(stderr, "forced live failure") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyOpenCodeMissingPathSkipsHarness(t *testing.T) {
	useFakeOpenCode(t)
	missing := filepath.Join(t.TempDir(), "no-such-skill")
	stdout, stderr, code := runVerify(t, "--harness", "opencode", missing)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "path does not exist") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "opencode") {
		t.Fatalf("missing path should not invoke the harness: %q", stderr)
	}
}

func TestOpenCodeRegistered(t *testing.T) {
	if _, ok := lookupHarness("opencode"); !ok {
		t.Fatal("opencode harness is not registered")
	}
	found := false
	for _, name := range knownHarnessNames() {
		if name == "opencode" {
			found = true
		}
	}
	if !found {
		t.Fatalf("known harnesses %v", knownHarnessNames())
	}
}

func TestOpenCodeRealCLI(t *testing.T) {
	bin := realOpenCodeBin()
	if bin == "" {
		t.Skip("opencode CLI is not installed")
	}
	t.Setenv("SK_LINT_OPENCODE", bin)
	t.Setenv("SK_LINT_FAKE_OPENCODE", "")

	good := skillDir(t, "real-good", basicMD("real-good", "A valid skill for the real OpenCode CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "opencode", good)
	if code != 0 || stderr != "" {
		t.Fatalf("valid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "opencode ") || !strings.Contains(stdout, ": loaded") {
		t.Fatalf("stdout %q", stdout)
	}

	bad := skillDir(t, "real-bad", "---\n- not a mapping\n---\n# bad\n")
	stdout, stderr, code = runVerify(t, "--harness", "opencode", bad)
	if code != 1 {
		t.Fatalf("invalid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "opencode") {
		t.Fatalf("expected OpenCode diagnostics, stderr=%q", stderr)
	}
}

func realOpenCodeBin() string {
	if p := strings.TrimSpace(os.Getenv("SK_LINT_REAL_OPENCODE")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("opencode"); err == nil {
		return p
	}
	home, err := os.UserHomeDir()
	if err == nil {
		p := filepath.Join(home, ".opencode", "bin", "opencode")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func TestParseOpenCodeVersion(t *testing.T) {
	if got := parseOpenCodeVersion("opencode v2.6.4\n"); got != "2.6.4" {
		t.Fatalf("got %q", got)
	}
}

func TestMatchOpenCodeSkillIgnoresBuiltin(t *testing.T) {
	staged := filepath.Join(t.TempDir(), ".opencode", "skills", "opencode", lint.SkillFileName)
	skills := []opencodeSkill{{
		ID:   "opencode",
		Name: "OpenCode",
		Path: "skill://opencode/SKILL.md",
	}}
	if matchOpenCodeSkill(skills, "opencode", staged) != nil {
		t.Fatal("built-in skill should not count as the staged skill")
	}
}

func TestMatchOpenCodeSkillResolvesSymlinks(t *testing.T) {
	realRoot := t.TempDir()
	skillFile := filepath.Join(realRoot, ".opencode", "skills", "sym-skill", lint.SkillFileName)
	writeFile(t, skillFile, basicMD("sym-skill", "Matched through a symlink."))

	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Skip("symlinks are unavailable: " + err.Error())
	}
	staged := filepath.Join(alias, ".opencode", "skills", "sym-skill", lint.SkillFileName)
	resolved, err := filepath.EvalSymlinks(skillFile)
	if err != nil {
		t.Fatal(err)
	}
	skills := []opencodeSkill{{
		ID:   "sym-skill",
		Name: "sym-skill",
		Path: resolved,
	}}
	if matchOpenCodeSkill(skills, "sym-skill", staged) == nil {
		t.Fatalf("staged %s should match resolved path %s", staged, resolved)
	}
	if !pathInside(alias, resolved) {
		t.Fatalf("resolved path %s should stay inside symlink workspace %s", resolved, alias)
	}
}

func TestNormalizeOpenCodePathMissingChildInSymlinkedTempDir(t *testing.T) {
	realRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(realRoot, "home", ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Skip("symlinks are unavailable: " + err.Error())
	}
	missing := filepath.Join(alias, "home", ".config", "opencode")
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be missing, stat err=%v", missing, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	got := normalizeOpenCodePath(missing)
	want := filepath.Join(resolvedRoot, "home", ".config", "opencode")
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(got, want) {
			t.Fatalf("normalizeOpenCodePath(%s)=%s want %s", missing, got, want)
		}
	} else if got != want {
		t.Fatalf("normalizeOpenCodePath(%s)=%s want %s", missing, got, want)
	}
	if !pathInside(realRoot, missing) {
		t.Fatalf("missing path %s should stay inside workspace %s", missing, realRoot)
	}
	if !pathInside(alias, filepath.Join(resolvedRoot, "home", ".config", "opencode")) {
		t.Fatalf("resolved missing path should stay inside symlink workspace %s", alias)
	}
	outside := filepath.Join(t.TempDir(), "escaped-opencode")
	if pathInside(realRoot, outside) {
		t.Fatalf("path %s should stay outside workspace %s", outside, realRoot)
	}
}
