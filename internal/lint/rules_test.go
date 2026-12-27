package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const okFrontmatter = "---\nname: my-skill\ndescription: A fixture for the lint tests.\n---\n"

// withLine builds valid frontmatter plus extra lines, which start on line 4.
func withLine(extra string) string {
	return "---\nname: my-skill\ndescription: A fixture for the lint tests.\n" + extra + "\n---\n"
}

// Users store these IDs. Changing one is a breaking change.
func TestRuleIDsAreStable(t *testing.T) {
	want := `SK001 unreadable-path error
SK002 missing-skill-file error
SK003 unreadable-skill-file error
SK004 skill-file-too-large error
SK101 missing-frontmatter error
SK102 invalid-frontmatter error
SK103 duplicate-field error
SK104 unknown-field error
SK105 empty-field error
SK106 field-type error
SK107 name-format error
SK108 name-directory-mismatch error
SK109 field-length error
SK110 metadata-value error
SK111 vague-name warning
SK112 terse-description warning
SK201 broken-link warning
SK202 missing-file-reference warning
SK203 body-too-long warning
SK301 duplicate-skill-name warning
`
	var got strings.Builder
	for _, r := range Rules() {
		fmt.Fprintln(&got, r.ID, r.Name, r.Severity)
		if r.Summary == "" || !strings.HasPrefix(r.URL, "https://") {
			t.Errorf("%s has no summary or URL", r.ID)
		}
	}
	if got.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got.String(), want)
	}
}

// Every rule is triggered here, and every finding must carry all its parts.
func TestDiagnosticsAreComplete(t *testing.T) {
	cases := []struct {
		rule, content string
		line, col     int
		hint, url     string
	}{
		{RuleFileTooLarge, strings.Repeat("a", int(maxSkillFileBytes)+1), 0, 0, "references/", "#progressive-disclosure"},
		{RuleNoFrontmatter, "# Hi\n", 1, 1, "start the file with a --- line", "#frontmatter"},
		{RuleNoFrontmatter, "---\nname: my-skill\n", 1, 1, "add a --- line after", "#frontmatter"},
		{RuleInvalidFrontmatter, withLine("license: a: b"), 4, 1, "put quotes around", "#frontmatter"},
		{RuleInvalidFrontmatter, withLine("metadata:\n  a: b\n c: d"), 6, 1, "indentation", "#frontmatter"},
		{RuleInvalidFrontmatter, withLine("metadata:\n  1: b"), 5, 3, "quotes around it", "#frontmatter"},
		{RuleInvalidFrontmatter, "---\n- a\n---\n", 2, 1, "`key: value` lines", "#frontmatter"},
		{RuleInvalidFrontmatter, withLine("license: " + strings.Repeat("[", 50)), 2, 1, "flatten", "#frontmatter"},
		{RuleDuplicateField, withLine("name: my-skill"), 4, 1, "keep one `name` line", "#name-field"},
		{RuleDuplicateField, withLine("metadata:\n  a: b\n  a: c"), 6, 3, "keep one `a` line", "#frontmatter"},
		{RuleUnknownField, withLine("allowed_tools: Bash"), 4, 1, "did you mean `allowed-tools`?", "#frontmatter"},
		{RuleUnknownField, withLine("version: 1"), 4, 1, "move it under `metadata`", "#frontmatter"},
		{RuleEmptyField, "---\ndescription: A fixture for the tests.\n---\n", 1, 1, "add `name: my-skill`", "#name-field"},
		{RuleEmptyField, "---\nname: my-skill\n---\n", 1, 1, "when to use it", "#description-field"},
		{RuleEmptyField, withLine("license: \"\""), 4, 10, "give `license` a value", "#license-field"},
		{RuleFieldType, withLine("license: 1.0"), 4, 10, "quote `1.0`", "#license-field"},
		{RuleFieldType, withLine("allowed-tools:\n  - Bash"), 5, 3, "separated by spaces", "#allowed-tools-field"},
		{RuleNameFormat, "---\nname: My_Skill\ndescription: A fixture for the tests.\n---\n", 2, 7, "rename it to `my-skill`", "#name-field"},
		{RuleNameDirectory, "---\nname: other\ndescription: A fixture for the tests.\n---\n", 2, 7, "rename the folder", "#name-field"},
		{RuleFieldLength, withLine("compatibility: " + strings.Repeat("a", 501)), 4, 16, "only what the skill needs", "#compatibility-field"},
		{RuleMetadataValue, withLine("metadata:\n  version: 1.0"), 5, 12, "quote `1.0`", "#metadata-field"},
		{RuleMetadataValue, withLine("metadata: x"), 4, 11, "under `metadata`", "#metadata-field"},
		{RuleVagueName, "---\nname: utils\ndescription: A fixture for the tests.\n---\n", 2, 7, "name the task", "#naming-conventions"},
		{RuleTerseDescription, "---\nname: my-skill\ndescription: Helps with PDFs.\n---\n", 3, 14, "when to use it", "#description-field"},
		{RuleBrokenLink, okFrontmatter + "See [it](nope.md).\n", 5, 10, "create the file", "#file-references"},
		{RuleMissingFile, okFrontmatter + "Run scripts/nope.sh\n", 5, 5, "create the file", "#file-references"},
		{RuleBodyLength, okFrontmatter + strings.Repeat("a\n", 501), 505, 1, "references/", "#progressive-disclosure"},
	}
	triggered := map[string]bool{RulePath: true, RuleMissingSkillFile: true, RuleUnreadableFile: true, RuleDuplicateSkill: true}
	for _, tc := range cases {
		triggered[tc.rule] = true
		found := false
		diags := validateSkill(filepath.Join(t.TempDir(), "SKILL.md"), "my-skill", tc.content)
		mustBeComplete(t, diags)
		for _, d := range diags {
			if d.Rule != tc.rule {
				continue
			}
			found = true
			if d.Line != tc.line || d.Column != tc.col {
				t.Errorf("%s at %d:%d, want %d:%d", d, d.Line, d.Column, tc.line, tc.col)
			}
			if !strings.Contains(d.Hint, tc.hint) {
				t.Errorf("%s: hint %q, want %q", d, d.Hint, tc.hint)
			}
			if !strings.HasSuffix(d.URL, tc.url) {
				t.Errorf("%s: URL %q, want %q", d, d.URL, tc.url)
			}
		}
		if !found {
			t.Errorf("%s was not reported for %.80q:\n%s", tc.rule, tc.content, texts(diags))
		}
	}

	// These need files on disk.
	root := t.TempDir()
	missing := Lint(filepath.Join(root, "nope"))
	noFile := Lint(root)
	if err := os.MkdirAll(filepath.Join(root, "dir-file", "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	notRegular := Lint(filepath.Join(root, "dir-file"))
	for rule, diags := range map[string][]Diagnostic{RulePath: missing, RuleMissingSkillFile: noFile, RuleUnreadableFile: notRegular} {
		mustCount(t, diags, 1)
		mustBeComplete(t, diags)
		if diags[0].Rule != rule || diags[0].Line != 0 {
			t.Errorf("got %+v, want rule %s and no line", diags[0], rule)
		}
	}
	for _, r := range Rules() {
		if !triggered[r.ID] {
			t.Errorf("%s has no case in this test", r.ID)
		}
	}
}

func mustBeComplete(t *testing.T, diags []Diagnostic) {
	t.Helper()
	for _, d := range diags {
		rule := ruleByID(d.Rule)
		if d.Severity != rule.Severity || d.Path == "" || d.Msg == "" || d.Hint == "" || !strings.HasPrefix(d.URL, "https://") {
			t.Errorf("incomplete finding: %+v", d)
		}
	}
}

func TestQuoteHintKeepsSourceText(t *testing.T) {
	for value, want := range map[string]string{
		"1.0":        "quote `1.0` so that YAML reads it as a string: `v: \"1.0\"`",
		"0x1F":       "quote `0x1F`",
		"true":       "quote `true`",
		"2024-01-01": "quote `2024-01-01`",
		"":           "give `v` a value",
		"~":          "give `v` a value",
		"[a]":        "replace the list",
		"{a: b}":     "replace the nested values",
	} {
		diags := validateSkill("SKILL.md", "my-skill", withLine("metadata:\n  v: "+value))
		mustCount(t, diags, 1)
		if !strings.Contains(diags[0].Hint, want) {
			t.Errorf("%q: hint %q, want %q", value, diags[0].Hint, want)
		}
	}
}

func TestClosestField(t *testing.T) {
	known := []string{"name", "description", "license", "compatibility", "metadata", "allowed-tools"}
	for key, want := range map[string]string{
		"allowed_tools": "allowed-tools", "allowedTools": "allowed-tools", "Name": "name", "nme": "name",
		"licence": "license", "descripton": "description", "meta-data": "metadata", "compatability": "compatibility",
		"version": "", "tags": "", "when_to_use": "", "x": "", "": "",
	} {
		if got := closest(key, known); got != want {
			t.Errorf("closest(%q) = %q, want %q", key, got, want)
		}
	}
	for _, tc := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"", "abc", 3}, {"kitten", "sitting", 3}, {"é", "e", 1}} {
		if got := editDistance(tc.a, tc.b); got != tc.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// Skill text must not be able to start a line of its own: GitHub Actions reads
// lines that start with :: as commands.
func TestFindingsStayOnOneLine(t *testing.T) {
	long := strings.Repeat("k", 200)
	diags := validateSkill("SKILL.md", "my-skill", withLine("\"a\\n::error::x\": 1\n"+long+": 1"))
	mustCount(t, diags, 2)
	for _, d := range diags {
		if strings.ContainsAny(d.String()+d.Hint, "\r\n") {
			t.Errorf("control characters in %q, hint %q", d.String(), d.Hint)
		}
		if strings.Contains(d.Hint, long) {
			t.Errorf("hint repeats a long value: %q", d.Hint)
		}
	}
}

func TestPositionsWithCRLFAndUnicode(t *testing.T) {
	content := "\uFEFF" + strings.ReplaceAll(withLine("metadata: {é: a, v: 1}")+"é [é](nope.md)\n", "\n", "\r\n")
	diags := validateSkill(filepath.Join(t.TempDir(), "SKILL.md"), "my-skill", content)
	mustCount(t, diags, 2)
	mustContain(t, diags, ":4:21: error SK110", ":6:7: warning SK201")
}

func TestMetadataAliasCycle(t *testing.T) {
	diags := validateSkill("SKILL.md", "my-skill", withLine("metadata: &a\n  metadata: *a"))
	mustCount(t, diags, 1)
	mustContain(t, diags, "SK102")
}

func TestVagueNames(t *testing.T) {
	for name, want := range map[string]bool{
		"helper": true, "utils": true, "misc": true, "test": true,
		"test-runner": false, "pdf-utils": false, "testing-code": false, "yes": false,
	} {
		diags := validateSkill("SKILL.md", name, basicMD(name, "Fixture."))
		if got := strings.Contains(texts(diags), RuleVagueName); got != want {
			t.Errorf("%q: vague=%v, want %v", name, got, want)
		}
	}
}

func TestTerseDescriptions(t *testing.T) {
	for desc, want := range map[string]bool{
		"Helps with PDFs.":                     true,
		"PDF":                                  true,
		"Fill in PDF forms.":                   false,
		"从PDF文件中提取文本":                          false,
		"Donaudampfschifffahrtsgesellschaften": true,
		strings.Repeat("a", minDescriptionLen): false,
	} {
		if got := terse(desc); got != want {
			t.Errorf("terse(%q) = %v, want %v", desc, got, want)
		}
	}
}

// bodyFindings lints body in a skill with a few files, and returns
// "line:col rule target" for each finding.
func bodyFindings(t *testing.T, body string) string {
	t.Helper()
	dir := skillDir(t, "my-skill", okFrontmatter+body)
	for _, f := range []string{"references/REFERENCE.md", "references/with space.md", "references/a(b).md", "scripts/run.py", "assets/logo.png", "LICENSE"} {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(f)), "x\n")
	}
	writeFile(t, filepath.Join(filepath.Dir(dir), "sibling.md"), "x\n")
	var out []string
	for _, d := range Lint(dir) {
		quoted := regexp.MustCompile(`"([^"]*)"`).FindStringSubmatch(d.Msg)
		out = append(out, fmt.Sprintf("%d:%d %s %s", d.Line, d.Column, d.Rule, quoted[1]))
	}
	return strings.Join(out, "\n")
}

func TestBodyFileChecks(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"existing targets", "[a](references/REFERENCE.md) [b](./references/REFERENCE.md#top) [c](references) [d](LICENSE) " +
			"[e](<references/with space.md>) [f](references/with%20space.md) [g](references/a(b).md \"title\") ![h](assets/logo.png) [i](../sibling.md)\n" +
			"Run `scripts/run.py --fast`, then read references/REFERENCE.md.\n", ""},
		{"not local", "[a](https://x.dev/a.md) [b](mailto:a@b.c) [c](#top) [d](/abs/a.md) [e](//x.dev/a.md) [f](ftp://x/a) [g]() [h](~/a.md)\n", ""},
		{"templates", "[a]({{url}}) [b](<name>.md) [c](docs/*.md) [d](...) scripts/<name>.py references/{topic}.md scripts/*.py assets/$x.png\n", ""},
		{"not file mentions", "my-app/scripts/x.sh /path/scripts/x.sh scripts/ references/assets scripts/... https://x.dev/scripts/x.sh ${ROOT}/scripts/x.sh\n", ""},
		{"broken link", "See [guide](references/nope.md).\n", "5:13 SK201 references/nope.md"},
		{"broken image", "![x](nope.png)\n", "5:6 SK201 nope.png"},
		{"image in a link", "[![x](a.png)](b.md)\n", "5:7 SK201 a.png\n5:15 SK201 b.md"},
		{"definition", "[guide][g]\n\n[g]: nope.md \"Guide\"\n[^1]: footnote text\n", "7:6 SK201 nope.md"},
		{"missing mention", "Run `scripts/nope.py` now.\n", "5:6 SK202 scripts/nope.py"},
		{"mention at end of sentence", "Read references/nope.md.\n", "5:6 SK202 references/nope.md"},
		{"mention in bold", "**scripts/nope.py**\n", "5:3 SK202 scripts/nope.py"},
		{"mention in a table", "|scripts/nope.py|\n", "5:2 SK202 scripts/nope.py"},
		{"mention in a code block", "```bash\npython ./scripts/nope.py x\n```\n", "6:8 SK202 scripts/nope.py"},
		{"link and mention once", "`scripts/nope.py` is [`scripts/nope.py`](./scripts/nope.py), see [it](scripts/nope.py)\n", "5:42 SK201 scripts/nope.py"},
		{"repeated mention once", "scripts/nope.py scripts/nope.py\n", "5:1 SK202 scripts/nope.py"},
		{"wrong case", "[a](references/reference.md)\n", "5:5 SK201 references/reference.md"},
		{"outside the skill", "[a](../nope.md)\n", "5:5 SK201 ../nope.md"},
		{"below a file", "[a](LICENSE/x.md)\n", "5:5 SK201 LICENSE/x.md"},
		{"links in code", "`[a](nope.md)` ``[b](`nope.md)`` \n~~~\n[c](nope.md)\n~~~\n  ```md\n  [d](nope.md)\n  ```\n", ""},
		{"escaped link", "\\[a\\](nope.md)\n", ""},
		{"comments", "<!-- [a](nope.md) scripts/nope.py -->\n<!--\n[b](nope.md)\n```\n--> [c](gone.md)\n", "9:9 SK201 gone.md"},
		{"after a code block", "```\n```` not a fence\n```\n[a](nope.md)\n", "8:5 SK201 nope.md"},
		{"longer fence", "````md\n```\n[a](nope.md)\n```\n[b](nope.md)\n````\n[c](gone.md)\n", "11:5 SK201 gone.md"},
		{"unmatched backtick", "a ` b [a](nope.md)\n", "5:11 SK201 nope.md"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bodyFindings(t, tc.body); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestBrokenLinkSuggestsNearbyFile(t *testing.T) {
	dir := skillDir(t, "my-skill", okFrontmatter+"[a](references/reference.md)\n")
	writeFile(t, filepath.Join(dir, "references", "REFERENCE.md"), "x\n")
	diags := Lint(dir)
	mustCount(t, diags, 1)
	if diags[0].Hint != "did you mean `references/REFERENCE.md`?" {
		t.Fatalf("hint %q", diags[0].Hint)
	}
}

// The body is still checked when the frontmatter has errors.
func TestBodyCheckedWithBadFrontmatter(t *testing.T) {
	diags := validateSkill(filepath.Join(t.TempDir(), "SKILL.md"), "my-skill", "---\na: b: c\n---\n[a](nope.md)\n")
	mustCount(t, diags, 2)
	mustContain(t, diags, "SK102", ":4:5: warning SK201")
}

func TestBodyLength(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{strings.Repeat("a\n", 500), 0},
		{strings.Repeat("a\n", 499) + "a", 0},
		{strings.Repeat("a\n", 501), 1},
		{strings.Repeat("a\n", 500) + "a", 1},
	} {
		mustCount(t, validateSkill("SKILL.md", "my-skill", okFrontmatter+tc.body), tc.want)
	}
}
