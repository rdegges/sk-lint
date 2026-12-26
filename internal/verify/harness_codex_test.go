package verify

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func useFakeCodex(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_CODEX", os.Args[0])
	t.Setenv("SK_LINT_FAKE_CODEX", "1")
}

func TestCodexHarnessRegistered(t *testing.T) {
	if _, ok := lookupHarness("codex"); !ok {
		t.Fatal("codex harness is not registered")
	}
	names := knownHarnessNames()
	found := false
	for _, name := range names {
		if name == "codex" {
			found = true
		}
	}
	if !found {
		t.Fatalf("known harnesses %v missing codex", names)
	}
}

func TestCodexPromptListsSkillWindowsJSON(t *testing.T) {
	staged := codexStage{
		skillDir:  `C:\Users\RUNNER~1\AppData\Local\Temp\sk-lint-codex-abc\work\.agents\skills\good-skill`,
		skillFile: `C:\Users\RUNNER~1\AppData\Local\Temp\sk-lint-codex-abc\work\.agents\skills\good-skill\SKILL.md`,
		folder:    "good-skill",
	}
	// Fake and real Codex both emit prompt-input as JSON, which escapes
	// Windows path separators. The matcher has to decode that JSON.
	raw := "[{\"type\":\"input_text\",\"text\":\"<skills_instructions>\\n- good-skill: (file: C:\\\\Users\\\\RUNNER~1\\\\AppData\\\\Local\\\\Temp\\\\sk-lint-codex-abc\\\\work\\\\.agents\\\\skills\\\\good-skill\\\\SKILL.md)\\n</skills_instructions>\"}]"
	if !codexPromptListsSkill(raw, staged) {
		t.Fatalf("decoded Windows JSON path was not recognized: %s", raw)
	}
	abbreviated := "[{\"type\":\"input_text\",\"text\":\"### Skill roots\\n- `r1` = `C:\\\\Users\\\\RUNNER~1\\\\AppData\\\\Local\\\\Temp\\\\sk-lint-codex-abc\\\\work\\\\.agents\\\\skills`\\n### Available skills\\n- good-skill: (file: r1/good-skill/SKILL.md)\\n\"}]"
	if !codexPromptListsSkill(abbreviated, staged) {
		t.Fatalf("abbreviated Windows skill root was not recognized: %s", abbreviated)
	}
	if codexPromptListsSkill(`[{"type":"input_text","text":"- other-skill: (file: r1/other-skill/SKILL.md)"}]`, staged) {
		t.Fatal("unrelated skill should not match")
	}
}

func TestVerifyMissingCodex(t *testing.T) {
	t.Setenv("SK_LINT_CODEX", filepath.Join(t.TempDir(), "missing-codex"))
	t.Setenv("SK_LINT_FAKE_CODEX", "")
	dir := skillDir(t, "needs-codex", basicMD("needs-codex", "Needs the Codex CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "codex", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("lint should still pass: stdout=%q", stdout)
	}
	if !strings.Contains(stderr, "codex executable not found") || !strings.Contains(stderr, "SK_LINT_CODEX") {
		t.Fatalf("stderr %q", stderr)
	}
	if !strings.Contains(stderr, "https://developers.openai.com/codex/cli") {
		t.Fatalf("missing install hint: %q", stderr)
	}
}

func TestVerifyCodexSuccess(t *testing.T) {
	useFakeCodex(t)
	dir := skillDir(t, "good-skill", basicMD("good-skill", "A skill Codex can load."))
	stdout, stderr, code := runVerify(t, "--harness=codex", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "codex 0.179.0: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestVerifyCodexFailureCapturesDiagnostics(t *testing.T) {
	useFakeCodex(t)
	dir := skillDir(t, "bad-skill", "no frontmatter\nCODEX_VALIDATE_FAIL\n")
	stdout, stderr, code := runVerify(t, "--harness", "codex", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "missing YAML frontmatter") {
		t.Fatalf("lint diagnostic missing: %q", stderr)
	}
	if !strings.Contains(stderr, "codex") || !strings.Contains(stderr, "failed") {
		t.Fatalf("harness failure missing: %q", stderr)
	}
	if !strings.Contains(stderr, "forced validate failure") && !strings.Contains(stderr, "missing YAML frontmatter delimited by ---") {
		t.Fatalf("validate diagnostic missing: %q", stderr)
	}
	if !strings.Contains(stderr, filepath.Join(dir, "SKILL.md")) && !strings.Contains(stderr, "SKILL.md") {
		t.Fatalf("finding should point at the original skill: %q", stderr)
	}
}

func TestVerifyCodexMissingDescription(t *testing.T) {
	useFakeCodex(t)
	dir := skillDir(t, "no-desc", "---\nname: no-desc\n---\n# no-desc\n")
	_, stderr, code := runVerify(t, "--harness", "codex", dir)
	if code != 1 || !strings.Contains(stderr, "missing field `description`") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyCodexPromptFailure(t *testing.T) {
	useFakeCodex(t)
	t.Setenv("SK_LINT_FAKE_CODEX_PROMPT", "fail")
	dir := skillDir(t, "prompt-skill", basicMD("prompt-skill", "Discovery prompt should fail."))
	stdout, stderr, code := runVerify(t, "--harness", "codex", dir)
	if code != 1 || !strings.Contains(stderr, "forced prompt-input failure") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyCodexIsolationLeavesUserHomeAlone(t *testing.T) {
	useFakeCodex(t)
	logPath := filepath.Join(t.TempDir(), "codex-calls.jsonl")
	t.Setenv("SK_LINT_FAKE_CODEX_LOG", logPath)

	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	realCodex := filepath.Join(realHome, ".codex")
	before, beforeErr := os.Stat(realCodex)
	beforeList := dirListing(t, realCodex)

	dir := skillDir(t, "iso-skill", basicMD("iso-skill", "Must stay inside a temp workspace."))
	stdout, stderr, code := runVerify(t, "--harness", "codex", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("fake codex was not invoked")
	}
	var isolatedRoots []string
	for _, line := range lines {
		var rec struct {
			Home        string `json:"home"`
			UserProfile string `json:"userprofile"`
			CodexHome   string `json:"codex_home"`
			Cwd         string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Home == "" || rec.CodexHome == "" {
			t.Fatalf("missing isolation env: %s", line)
		}
		if samePath(rec.Home, realHome) {
			t.Fatalf("codex ran with the real home directory: %s", line)
		}
		if rec.UserProfile != "" && samePath(rec.UserProfile, realHome) {
			t.Fatalf("codex ran with the real USERPROFILE: %s", line)
		}
		if strings.Contains(rec.CodexHome, realCodex) && samePath(filepath.Dir(rec.CodexHome), realHome) {
			t.Fatalf("CODEX_HOME pointed at the real config: %s", line)
		}
		if rec.Cwd != "" && (samePath(rec.Cwd, realHome) || samePath(rec.Cwd, dir)) {
			t.Fatalf("codex cwd was not the isolated workspace: %s", line)
		}
		isolatedRoots = append(isolatedRoots, rec.CodexHome, rec.Home, rec.Cwd)
	}
	for _, path := range isolatedRoots {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("isolated path still exists after verify: %s", path)
		}
	}

	after, afterErr := os.Stat(realCodex)
	if (beforeErr == nil) != (afterErr == nil) {
		t.Fatalf("real ~/.codex existence changed")
	}
	if beforeErr == nil && afterErr == nil && !before.ModTime().Equal(after.ModTime()) && beforeList != dirListing(t, realCodex) {
		t.Fatalf("real ~/.codex changed during verify")
	}
	if beforeList != dirListing(t, realCodex) {
		t.Fatalf("real ~/.codex listing changed")
	}
}

func TestVerifyCodexLiveRequiresAuth(t *testing.T) {
	useFakeCodex(t)
	dir := skillDir(t, "live-skill", basicMD("live-skill", "Live check needs auth."))
	_, stderr, code := runVerify(t, "--harness", "codex", "--live", dir)
	if code != 1 || !strings.Contains(stderr, "--live needs a Codex login") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyCodexLiveSuccess(t *testing.T) {
	useFakeCodex(t)
	t.Setenv("SK_LINT_FAKE_CODEX_AUTH", "1")
	dir := skillDir(t, "live-ok", basicMD("live-ok", "Live check with fake auth."))
	stdout, stderr, code := runVerify(t, "--harness", "codex", "--live", dir)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "codex 0.179.0: loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyCodexMissingPathSkipsHarness(t *testing.T) {
	useFakeCodex(t)
	missing := filepath.Join(t.TempDir(), "no-such-skill")
	stdout, stderr, code := runVerify(t, "--harness", "codex", missing)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "path does not exist") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "codex") {
		t.Fatalf("missing path should not invoke the harness: %q", stderr)
	}
}

func TestCodexRealCLI(t *testing.T) {
	bin := realCodexBin()
	if bin == "" {
		t.Skip("codex CLI is not installed")
	}
	t.Setenv("SK_LINT_CODEX", bin)
	t.Setenv("SK_LINT_FAKE_CODEX", "")

	good := skillDir(t, "real-good", basicMD("real-good", "A valid skill for the real Codex CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "codex", good)
	if code != 0 || stderr != "" {
		t.Fatalf("valid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "codex ") || !strings.Contains(stdout, ": loaded") {
		t.Fatalf("stdout %q", stdout)
	}

	bad := skillDir(t, "real-bad", "---\n- not a mapping\n---\n# bad\n")
	stdout, stderr, code = runVerify(t, "--harness", "codex", bad)
	if code != 1 {
		t.Fatalf("invalid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "codex") {
		t.Fatalf("expected Codex diagnostics, stderr=%q", stderr)
	}
	if !strings.Contains(stderr, "invalid YAML") && !strings.Contains(stderr, "frontmatter") && !strings.Contains(stderr, "failed") {
		t.Fatalf("expected Codex load diagnostics, stderr=%q", stderr)
	}
}

func realCodexBin() string {
	if p := strings.TrimSpace(os.Getenv("SK_LINT_REAL_CODEX")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p
	}
	for _, p := range []string{
		"/tmp/codex-install/node_modules/.bin/codex",
		"/tmp/codex-install/bin/codex",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
