package verify

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func useFakeCursor(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_CURSOR", os.Args[0])
	t.Setenv("SK_LINT_FAKE_CURSOR", "1")
}

func TestParseVerifyArgsCursor(t *testing.T) {
	dir := "skill"
	req, errMsg := parseVerifyArgs([]string{"--harness", "cursor", dir})
	if errMsg != "" || req.path != dir || strings.Join(req.names, ",") != "cursor" || req.opt.live {
		t.Fatalf("req=%+v err=%q", req, errMsg)
	}
	req, errMsg = parseVerifyArgs([]string{"--harness", "all", dir})
	if errMsg != "" {
		t.Fatalf("all err %q", errMsg)
	}
	joined := strings.Join(req.names, ",")
	if !strings.Contains(joined, "claude") || !strings.Contains(joined, "cursor") {
		t.Fatalf("all names=%v", req.names)
	}
}

func TestVerifyMissingCursor(t *testing.T) {
	t.Setenv("SK_LINT_CURSOR", filepath.Join(t.TempDir(), "missing-cursor"))
	t.Setenv("SK_LINT_FAKE_CURSOR", "")
	dir := skillDir(t, "needs-cursor", basicMD("needs-cursor", "Needs the Cursor CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("lint should still pass: stdout=%q", stdout)
	}
	if !strings.Contains(stderr, "Cursor / Grok Build executable not found") || !strings.Contains(stderr, "SK_LINT_CURSOR") {
		t.Fatalf("stderr %q", stderr)
	}
	if !strings.Contains(stderr, "https://cursor.com/docs/cli/overview") {
		t.Fatalf("missing install hint: %q", stderr)
	}
}

func TestVerifyCursorSuccess(t *testing.T) {
	useFakeCursor(t)
	dir := skillDir(t, "good-skill", basicMD("good-skill", "A skill Cursor can load."))
	stdout, stderr, code := runVerify(t, "--harness=cursor", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "cursor 2.0.25: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestVerifyCursorFailureCapturesDiagnostics(t *testing.T) {
	useFakeCursor(t)
	dir := skillDir(t, "bad-skill", "no frontmatter\nCURSOR_INSPECT_FAIL\n")
	stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "missing YAML frontmatter") {
		t.Fatalf("lint diagnostic missing: %q", stderr)
	}
	if !strings.Contains(stderr, "cursor") || !strings.Contains(stderr, "failed") {
		t.Fatalf("harness failure missing: %q", stderr)
	}
	if !strings.Contains(stderr, "did not discover skill") {
		t.Fatalf("inspect diagnostic missing: %q", stderr)
	}
}

func TestVerifyCursorInspectFailure(t *testing.T) {
	useFakeCursor(t)
	t.Setenv("SK_LINT_FAKE_CURSOR_INSPECT", "fail")
	dir := skillDir(t, "inspect-skill", basicMD("inspect-skill", "Inspect should fail."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
	if code != 1 || !strings.Contains(stderr, "forced inspect failure") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

// Every staged path contains the folders "work", ".cursor", and "skills", so a
// skill with one of those names used to count as loaded whenever inspect listed
// any other skill.
func TestVerifyCursorPathSegmentIsNotDiscovery(t *testing.T) {
	useFakeCursor(t)
	t.Setenv("SK_LINT_FAKE_CURSOR_INSPECT", "other")
	for _, name := range []string{"work", "skills"} {
		dir := skillDir(t, name, basicMD(name, "Shares its name with a parent folder."))
		stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
		if code != 1 || strings.Contains(stdout, "loaded") {
			t.Fatalf("%s: code=%d stdout=%q stderr=%q", name, code, stdout, stderr)
		}
		if !strings.Contains(stderr, "did not discover skill") || !strings.Contains(stderr, "inspect listed bundled-review") {
			t.Fatalf("%s: stderr %q", name, stderr)
		}
	}
}

func TestCursorInspectListsSkill(t *testing.T) {
	const file = "/home/user/work/.cursor/skills/pdf-tools/SKILL.md"
	for _, tc := range []struct {
		folder, name, path string
		want               bool
	}{
		{"pdf-tools", "pdf-tools", "", true},
		{"pdf-tools", "other-name", file, true},
		{"pdf-tools", "", "/w/.cursor/skills/pdf-tools", true},
		{"pdf-tools", "", "/w/.cursor/skills/pdf-tools/", true},
		{"work", "pdf-tools", file, false},
		{"skills", "pdf-tools", file, false},
		{"home", "pdf-tools", file, false},
		{"pdf", "pdf-tools", file, false},
		{"tools", "pdf-tools", file, false},
		{"SKILL.md", "pdf-tools", file, false},
		{".", "", "", false},
	} {
		skill := cursorInspectSkill{Name: tc.name}
		skill.Source.Path = tc.path
		report := cursorInspectReport{Skills: []cursorInspectSkill{skill}}
		if got := cursorInspectListsSkill(report, tc.folder); got != tc.want {
			t.Errorf("folder %q in name %q path %q: got %v, want %v", tc.folder, tc.name, tc.path, got, tc.want)
		}
	}
}

func TestVerifyCursorAgentWithoutInspect(t *testing.T) {
	useFakeCursor(t)
	t.Setenv("SK_LINT_FAKE_CURSOR_NO_INSPECT", "1")
	dir := skillDir(t, "legacy-skill", basicMD("legacy-skill", "Legacy Cursor Agent CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "cursor 2026.12.15-99da7c2: not verified") {
		t.Fatalf("missing harness status: %q", stdout)
	}

	missing := filepath.Join(t.TempDir(), "no-manifest")
	if err := os.MkdirAll(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runVerify(t, "--harness", "cursor", missing)
	if code != 1 || !strings.Contains(stderr, "missing SKILL.md") {
		t.Fatalf("missing manifest code=%d stderr=%q", code, stderr)
	}
}

// The staged copy existing on disk used to count as a pass here.
func TestVerifyCursorWithoutInspectIsNotVerified(t *testing.T) {
	useFakeCursor(t)
	t.Setenv("SK_LINT_FAKE_CURSOR_NO_INSPECT", "1")
	dir := skillDir(t, "legacy", basicMD("legacy", "This CLI cannot list skills."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
	if code != 0 || stderr != "" || strings.Contains(stdout, "loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "cursor 2026.12.15-99da7c2: not verified\n") || !strings.Contains(stdout, "cannot tell whether it loads skill") {
		t.Fatalf("stdout %q", stdout)
	}

	// A live session that lists the skill does prove it loaded.
	t.Setenv("SK_LINT_FAKE_CURSOR_AUTH", "1")
	stdout, stderr, code = runVerify(t, "--harness", "cursor", "--live", "--require", "cursor", dir)
	if code != 0 || !strings.Contains(stdout, "cursor 2026.12.15-99da7c2: loaded\n") {
		t.Fatalf("live: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyCursorIsolationLeavesUserHomeAlone(t *testing.T) {
	useFakeCursor(t)
	logPath := filepath.Join(t.TempDir(), "cursor-calls.jsonl")
	t.Setenv("SK_LINT_FAKE_CURSOR_LOG", logPath)

	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	realCursor := filepath.Join(realHome, ".cursor")
	realGrok := filepath.Join(realHome, ".grok")
	beforeCursor, beforeCursorErr := os.Stat(realCursor)
	beforeGrok, beforeGrokErr := os.Stat(realGrok)
	beforeCursorList := dirListing(t, realCursor)
	beforeGrokList := dirListing(t, realGrok)

	dir := skillDir(t, "iso-skill", basicMD("iso-skill", "Must stay inside a temp workspace."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("fake cursor was not invoked")
	}
	var isolatedRoots []string
	for _, line := range lines {
		var rec struct {
			Home            string `json:"home"`
			UserProfile     string `json:"userprofile"`
			CursorConfigDir string `json:"cursor_config_dir"`
			GrokHome        string `json:"grok_home"`
			Cwd             string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Home == "" || rec.CursorConfigDir == "" || rec.GrokHome == "" {
			t.Fatalf("missing isolation env: %s", line)
		}
		if samePath(rec.Home, realHome) {
			t.Fatalf("cursor ran with the real home directory: %s", line)
		}
		if rec.UserProfile != "" && samePath(rec.UserProfile, realHome) {
			t.Fatalf("cursor ran with the real USERPROFILE: %s", line)
		}
		if strings.Contains(rec.CursorConfigDir, realCursor) && samePath(filepath.Dir(rec.CursorConfigDir), realHome) {
			t.Fatalf("CURSOR_CONFIG_DIR pointed at the real config: %s", line)
		}
		if strings.Contains(rec.GrokHome, realGrok) && samePath(filepath.Dir(rec.GrokHome), realHome) {
			t.Fatalf("GROK_HOME pointed at the real config: %s", line)
		}
		if rec.Cwd != "" && (samePath(rec.Cwd, realHome) || samePath(rec.Cwd, dir)) {
			t.Fatalf("cursor cwd was not the isolated workspace: %s", line)
		}
		isolatedRoots = append(isolatedRoots, rec.CursorConfigDir, rec.GrokHome, rec.Home, rec.Cwd)
	}
	for _, path := range isolatedRoots {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("isolated path still exists after verify: %s", path)
		}
	}

	afterCursor, afterCursorErr := os.Stat(realCursor)
	if (beforeCursorErr == nil) != (afterCursorErr == nil) {
		t.Fatalf("real ~/.cursor existence changed")
	}
	if beforeCursorErr == nil && afterCursorErr == nil && !beforeCursor.ModTime().Equal(afterCursor.ModTime()) && beforeCursorList != dirListing(t, realCursor) {
		t.Fatalf("real ~/.cursor changed during verify")
	}
	if beforeCursorList != dirListing(t, realCursor) {
		t.Fatalf("real ~/.cursor listing changed")
	}

	afterGrok, afterGrokErr := os.Stat(realGrok)
	if (beforeGrokErr == nil) != (afterGrokErr == nil) {
		t.Fatalf("real ~/.grok existence changed")
	}
	if beforeGrokErr == nil && afterGrokErr == nil && !beforeGrok.ModTime().Equal(afterGrok.ModTime()) && beforeGrokList != dirListing(t, realGrok) {
		t.Fatalf("real ~/.grok changed during verify")
	}
	if beforeGrokList != dirListing(t, realGrok) {
		t.Fatalf("real ~/.grok listing changed")
	}
}

func TestVerifyCursorLiveRequiresAuth(t *testing.T) {
	useFakeCursor(t)
	dir := skillDir(t, "live-skill", basicMD("live-skill", "Live check needs auth."))
	_, stderr, code := runVerify(t, "--harness", "cursor", "--live", dir)
	if code != 1 || !strings.Contains(stderr, "--live needs a Cursor / Grok Build login") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyCursorLiveSuccess(t *testing.T) {
	useFakeCursor(t)
	t.Setenv("SK_LINT_FAKE_CURSOR_AUTH", "1")
	dir := skillDir(t, "live-ok", basicMD("live-ok", "Live check with fake auth."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", "--live", dir)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "cursor 2.0.25: loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestCursorRealCLI(t *testing.T) {
	bin := realCursorBin()
	if bin == "" {
		t.Skip("Cursor / Grok Build CLI is not installed")
	}
	t.Setenv("SK_LINT_CURSOR", bin)
	t.Setenv("SK_LINT_FAKE_CURSOR", "")

	good := skillDir(t, "real-good", basicMD("real-good", "A valid skill for the real Cursor / Grok Build CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "cursor", good)
	if code != 0 || stderr != "" {
		t.Fatalf("valid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	// cursor-agent has no inspect command and cannot report more than this.
	if !strings.Contains(stdout, "cursor ") || (!strings.Contains(stdout, ": loaded") && !strings.Contains(stdout, ": not verified")) {
		t.Fatalf("stdout %q", stdout)
	}

	missing := filepath.Join(t.TempDir(), "real-missing")
	if err := os.MkdirAll(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = runVerify(t, "--harness", "cursor", missing)
	if code != 1 {
		t.Fatalf("missing SKILL.md code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "cursor") {
		t.Fatalf("expected Cursor diagnostics, stderr=%q", stderr)
	}

	bad := skillDir(t, "real-bad", "---\n- not a mapping\n---\n# bad\n")
	stdout, stderr, code = runVerify(t, "--harness", "cursor", bad)
	if code != 1 {
		t.Fatalf("invalid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "frontmatter") && !strings.Contains(stderr, "cursor") {
		t.Fatalf("expected lint or Cursor diagnostics, stderr=%q", stderr)
	}
}

func realCursorBin() string {
	if p := strings.TrimSpace(os.Getenv("SK_LINT_REAL_CURSOR")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	for _, name := range []string{"grok", "cursor-agent", "agent", "cursor"} {
		if p, err := exec.LookPath(name); err == nil {
			if name == "agent" || name == "cursor" {
				if !looksLikeCursorCLI(p) {
					continue
				}
			}
			return p
		}
	}
	return ""
}
