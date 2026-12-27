package verify

import (
	"path/filepath"
	"strings"
	"testing"
)

// onlyFakes points every harness at a missing binary, so a test sees the same
// machine wherever it runs. Tests then turn on the fakes they need.
func onlyFakes(t *testing.T) {
	t.Helper()
	for _, name := range knownHarnessNames() {
		t.Setenv("SK_LINT_"+strings.ToUpper(name), filepath.Join(t.TempDir(), "missing"))
	}
}

func TestVerifyAllReportsStatusPerHarness(t *testing.T) {
	onlyFakes(t)
	useFakeClaude(t)
	dir := skillDir(t, "some", basicMD("some", "Only one harness is installed."))
	stdout, stderr, code := runVerify(t, "--harness", "all", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("a missing CLI failed the run: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{
		"claude 2.1.353: loaded\n",
		"codex: not installed\n",
		"cursor: not installed\n",
		"opencode: not installed\n",
		"pi: not installed\n",
		"codex executable not found",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q in %q", want, stdout)
		}
	}
}

func TestVerifyAllStillFailsOnFailedHarness(t *testing.T) {
	onlyFakes(t)
	useFakeClaude(t)
	t.Setenv("SK_LINT_FAKE_CLAUDE_DETAILS", "fail")
	dir := skillDir(t, "broken", basicMD("broken", "Discovery fails."))
	_, stderr, code := runVerify(t, "--harness", "all", dir)
	if code != 1 || !strings.Contains(stderr, "claude 2.1.353: failed\n") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyNamedHarnessMustBeInstalled(t *testing.T) {
	onlyFakes(t)
	useFakeClaude(t)
	dir := skillDir(t, "named", basicMD("named", "Names a missing harness."))
	for _, value := range []string{"codex", "all,codex"} {
		_, stderr, code := runVerify(t, "--harness", value, dir)
		if code != 1 || !strings.Contains(stderr, "codex: not installed\n") {
			t.Errorf("%s: code=%d stderr=%q", value, code, stderr)
		}
	}
}

func TestVerifyRequire(t *testing.T) {
	dir := skillDir(t, "needed", basicMD("needed", "CI requires a harness."))
	cases := []struct {
		name     string
		args     []string
		noCursor bool // drop the inspect command, so cursor is not verified
		code     int
		stderr   []string
	}{
		{name: "loaded", args: []string{"--harness", "all", "--require", "claude"}},
		{name: "loaded, others absent", args: []string{"--harness=all", "--require=claude,cursor"}},
		{name: "not installed", args: []string{"--harness", "all", "--require", "codex"}, code: 1,
			stderr: []string{"codex: not installed\n", "--require needs codex to be loaded"}},
		{name: "all of all", args: []string{"--harness", "all", "--require", "all"}, code: 1,
			stderr: []string{"codex: not installed\n", "pi: not installed\n"}},
		{name: "all means the harnesses in the run", args: []string{"--harness", "claude,cursor", "--require", "all"}},
		{name: "not verified", args: []string{"--harness", "cursor", "--require", "cursor"}, noCursor: true, code: 1,
			stderr: []string{"cursor 2026.12.15-99da7c2: not verified\n", "--require needs cursor to be loaded"}},
		{name: "not verified elsewhere", args: []string{"--harness", "all", "--require", "claude"}, noCursor: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			onlyFakes(t)
			useFakeClaude(t)
			useFakeCursor(t)
			if tc.noCursor {
				t.Setenv("SK_LINT_FAKE_CURSOR_NO_INSPECT", "1")
			}
			stdout, stderr, code := runVerify(t, append(tc.args, dir)...)
			if code != tc.code {
				t.Fatalf("code=%d want %d stdout=%q stderr=%q", code, tc.code, stdout, stderr)
			}
			if tc.code == 0 && stderr != "" {
				t.Errorf("stderr %q", stderr)
			}
			for _, want := range tc.stderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("missing %q in %q", want, stderr)
				}
			}
		})
	}
}

func TestVerifyRequireUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--harness", "claude", "skill", "--require"}, "--require needs a harness name or all"},
		{[]string{"--harness", "claude", "--require=", "skill"}, "--require needs a harness name or all"},
		{[]string{"--harness", "claude", "--require", "nope", "skill"}, `unknown harness "nope"`},
		{[]string{"--harness", "claude", "--require", "codex", "skill"}, "--require codex needs --harness codex"},
		{[]string{"--require", "claude", "skill"}, verifyUsage},
	} {
		stdout, stderr, code := runVerify(t, tc.args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tc.args, code, stdout, stderr)
		}
	}
}

// A SKILL.md path stands for its folder, and warnings do not fail the run.
func TestVerifySkillFileAndWarnings(t *testing.T) {
	useFakeCursor(t)
	dir := skillDir(t, "warn-skill", "---\nname: warn-skill\ndescription: Helps with PDFs.\n---\n")
	stdout, stderr, code := runVerify(t, "--harness", "cursor", filepath.Join(dir, "SKILL.md"))
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"warning SK112", dir + ": ok\n", "cursor 2.0.25: loaded\n"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("missing %q: %q", want, stdout)
		}
	}
}
