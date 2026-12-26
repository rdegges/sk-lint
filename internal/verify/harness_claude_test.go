package verify

import (
	"strings"
	"testing"
)

// These names all appear in the temporary plugin's own name, so searching the
// whole output for them used to pass no matter what Claude Code loaded.
var pluginNameSkills = []string{"lint", "verify", "sk-lint-verify"}

func TestVerifyClaudePluginNameIsNotDiscovery(t *testing.T) {
	useFakeClaude(t)
	for _, name := range pluginNameSkills {
		t.Run(name, func(t *testing.T) {
			dir := skillDir(t, name, basicMD(name, "Shares a word with the plugin name."))
			stdout, stderr, code := runVerify(t, "--harness", "claude", dir)
			if code != 0 || !strings.Contains(stdout, "claude 2.1.353: loaded") {
				t.Fatalf("listed skill: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}

			t.Setenv("SK_LINT_FAKE_CLAUDE_DETAILS", "other")
			_, stderr, code = runVerify(t, "--harness", "claude", dir)
			if code != 1 || !strings.Contains(stderr, "did not discover skill") {
				t.Fatalf("unlisted skill: code=%d stderr=%q", code, stderr)
			}
		})
	}
}

func TestClaudeDetailsListsSkill(t *testing.T) {
	// Output of Claude Code 2.1.352, shortened.
	const details = `sk-lint-verify 0.0.0
  Description: Temporary plugin used by sk-lint to verify a skill
  Source: sk-lint-verify@inline

Component inventory
  Skills (2)  gamma-lint, real-good
  Agents (0)

Per-component (rounded)
  component  always-on  on-invoke
  gamma-lint      < 20       < 20
`
	for name, want := range map[string]bool{
		"gamma-lint":     true,
		"real-good":      true,
		"lint":           false,
		"verify":         false,
		"sk-lint-verify": false,
		"gamma":          false,
		"component":      false,
	} {
		if got := claudeDetailsListsSkill(details, name); got != want {
			t.Errorf("%s: got %v want %v", name, got, want)
		}
	}
	if claudeDetailsListsSkill("sk-lint-verify 0.0.0\n  Skills (0)\n", "verify") {
		t.Error("an empty inventory listed a skill")
	}
}

func TestVerifyClaudeLiveNeedsExactSkill(t *testing.T) {
	useFakeClaude(t)
	t.Setenv("SK_LINT_FAKE_CLAUDE_AUTH", "1")
	dir := skillDir(t, "verify", basicMD("verify", "Same name as a built-in skill."))
	for reply, want := range map[string]int{
		"- `sk-lint-verify:verify`":                    0,
		"verify":                                       1, // a skill Claude Code ships
		"sk-lint-verify:other":                         1,
		"sk-lint-verify:verify-more":                   1,
		"I cannot verify which skills sk-lint has set": 1,
	} {
		t.Setenv("SK_LINT_FAKE_CLAUDE_REPLY", reply)
		_, stderr, code := runVerify(t, "--harness", "claude", "--live", dir)
		if code != want {
			t.Errorf("reply %q: code=%d want %d stderr=%q", reply, code, want, stderr)
		}
		if want == 1 && !strings.Contains(stderr, "did not list skill") {
			t.Errorf("reply %q: stderr=%q", reply, stderr)
		}
	}
}

func TestLiveReplyListsSkill(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  bool
	}{
		{"other\nlint\n", true},
		{"* lint", true},
		{"2. **lint**", true},
		{"gamma-lint", false},
		{"lint-more", false},
		{"I found no lint skill", false},
		{"", false},
	} {
		if got := liveReplyListsSkill(tc.reply, "lint"); got != tc.want {
			t.Errorf("%q: got %v want %v", tc.reply, got, tc.want)
		}
	}
}
