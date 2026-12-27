package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func texts(diags []Diagnostic) string {
	var b strings.Builder
	for _, d := range diags {
		b.WriteString(d.String())
		b.WriteByte('\n')
	}
	return b.String()
}

func mustClean(t *testing.T, diags []Diagnostic) {
	t.Helper()
	if len(diags) != 0 {
		t.Fatalf("expected a clean lint, got:\n%s", texts(diags))
	}
}

func mustContain(t *testing.T, diags []Diagnostic, subs ...string) {
	t.Helper()
	got := texts(diags)
	if got == "" {
		t.Fatalf("expected diagnostics containing %q, got none", subs)
	}
	for _, s := range subs {
		if !strings.Contains(got, s) {
			t.Fatalf("expected %q in:\n%s", s, got)
		}
	}
}

func mustNotContain(t *testing.T, diags []Diagnostic, subs ...string) {
	t.Helper()
	got := texts(diags)
	for _, s := range subs {
		if strings.Contains(got, s) {
			t.Fatalf("did not expect %q in:\n%s", s, got)
		}
	}
}

func mustCount(t *testing.T, diags []Diagnostic, n int) {
	t.Helper()
	if len(diags) != n {
		t.Fatalf("got %d diagnostics, want %d:\n%s", len(diags), n, texts(diags))
	}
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
	writeFile(t, filepath.Join(dir, "SKILL.md"), content)
	return dir
}

func validateSkill(skillPath, dirBase, content string) []Diagnostic {
	return checkSkill(skillPath, dirBase, content).diags
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// symlinkOrSkip creates a symlink, or skips when Windows refuses because the
// process lacks SeCreateSymbolicLinkPrivilege. Hosted runners usually have it.
func symlinkOrSkip(t *testing.T, oldname, newname string) {
	t.Helper()
	err := os.Symlink(oldname, newname)
	if err == nil {
		return
	}
	if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(err.Error()), "privilege") {
		t.Skip("creating symlinks is not permitted: " + err.Error())
	}
	t.Fatal(err)
}

// caseSensitiveFS reports whether "SKILL.md" and "skill.md" are different
// files. macOS and Windows volumes usually fold case, so both names are one
// file and a test cannot put different contents in each.
func caseSensitiveFS(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "skill.md"))
	if err != nil {
		if os.IsNotExist(err) {
			return true
		}
		t.Fatal(err)
	}
	f.Close()
	return false
}

const specExample = `---
name: pdf-processing
description: Extract PDF text, fill forms, merge files. Use when handling PDFs.
license: Apache-2.0
compatibility: Requires poppler-utils and network access
metadata:
  author: example-org
  version: "1.0"
allowed-tools: "Bash(pdftotext:*) Read"
---

# PDF processing

See references/REFERENCE.md.

---

Thematic break above is body content, not frontmatter.
`

func TestLintSpecExample(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pdf-processing")
	writeFile(t, filepath.Join(dir, "SKILL.md"), specExample)
	writeFile(t, filepath.Join(dir, "scripts", "extract.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(dir, "references", "REFERENCE.md"), "details\n")
	writeFile(t, filepath.Join(dir, "assets", "logo.txt"), "logo\n")
	writeFile(t, filepath.Join(dir, "notes.txt"), "junk is fine\n")
	mustClean(t, Lint(dir))
}

func TestLintValidShapes(t *testing.T) {
	cases := []struct {
		name    string
		dir     string
		content string
	}{
		{name: "minimal", dir: "my-skill", content: basicMD("my-skill", "Does the thing when asked.")},
		{name: "empty body", dir: "empty-body", content: "---\nname: empty-body\ndescription: This one has no body.\n---"},
		{name: "single letter", dir: "a", content: basicMD("a", "Short name.")},
		{name: "digits", dir: "123", content: "---\nname: \"123\"\ndescription: The name is only digits.\n---\n"},
		{name: "hyphenated", dir: "a-b-c", content: basicMD("a-b-c", "Hyphens are fine.")},
		{name: "yes is a yaml string", dir: "yes", content: basicMD("yes", "YAML 1.2 leaves yes as a string.")},
		{name: "trimmed padding", dir: "my-skill", content: "---\nname: \" my-skill \"\ndescription: \" Pads the name with spaces. \"\n---\n"},
		{name: "block scalar name", dir: "my-skill", content: "---\nname: |\n  my-skill\ndescription: The name is a block scalar.\n---\n"},
		{name: "quoted true", dir: "true", content: "---\nname: \"true\"\ndescription: Quoted so it stays a string.\n---\n"},
		{name: "quoted date name", dir: "2024-01-01", content: "---\nname: \"2024-01-01\"\ndescription: A quoted date is a legal name.\n---\n"},
		{name: "metadata empty map", dir: "meta-skill", content: "---\nname: meta-skill\ndescription: The metadata map is empty.\nmetadata: {}\n---\n"},
		{name: "quoted description with colon", dir: "colon-skill", content: "---\nname: colon-skill\ndescription: \"Use when: the user asks.\"\n---\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := skillDir(t, tc.dir, tc.content)
			mustClean(t, Lint(dir))
		})
	}
}

func TestLintNameLength(t *testing.T) {
	name64 := strings.Repeat("a", 64)
	mustClean(t, validateSkill("SKILL.md", name64, basicMD(name64, "At the limit.")))
	dir := skillDir(t, name64, basicMD(name64, "At the limit on disk."))
	mustClean(t, Lint(dir))

	name65 := strings.Repeat("b", 65)
	diags := validateSkill("SKILL.md", name65, basicMD(name65, "Too long."))
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "name": must be at most 64 characters (got 65)`)
	mustNotContain(t, diags, "must match", "hyphen")
}

func TestLintNameFormat(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		dir     string
		want    []string
		notWant []string
		count   int
	}{
		{
			name:  "leading hyphen",
			value: "-ab",
			dir:   "-ab",
			want:  []string{"must not start or end with a hyphen"},
			count: 1,
		},
		{
			name:  "trailing hyphen",
			value: "ab-",
			dir:   "ab-",
			want:  []string{"must not start or end with a hyphen"},
			count: 1,
		},
		{
			name:  "consecutive hyphens",
			value: "ab--cd",
			dir:   "ab--cd",
			want:  []string{"must not contain consecutive hyphens"},
			count: 1,
		},
		{
			name:  "only hyphens",
			value: "--",
			dir:   "--",
			want:  []string{"must not start or end with a hyphen", "must not contain consecutive hyphens"},
			count: 2,
		},
		{
			name:    "sixty four hyphens",
			value:   strings.Repeat("-", 64),
			dir:     strings.Repeat("-", 64),
			want:    []string{"must not start or end with a hyphen", "must not contain consecutive hyphens"},
			notWant: []string{"must be at most"},
			count:   2,
		},
		{
			name:  "uppercase",
			value: "PDF",
			dir:   "PDF",
			want:  []string{"must contain only lowercase letters, digits, and hyphens"},
			count: 1,
		},
		{
			name:  "uppercase in other folder",
			value: "PDF",
			dir:   "pdf",
			want:  []string{"must contain only lowercase letters, digits, and hyphens", `directory name "pdf" must match skill name "PDF"`},
			count: 2,
		},
		{
			name:  "underscore",
			value: "a_b",
			dir:   "a_b",
			want:  []string{"must contain only lowercase letters, digits, and hyphens"},
			count: 1,
		},
		{
			name:  "dot",
			value: "a.b",
			dir:   "a.b",
			want:  []string{"must contain only lowercase letters, digits, and hyphens"},
			count: 1,
		},
		{
			name:  "space",
			value: "a b",
			dir:   "a b",
			want:  []string{"must contain only lowercase letters, digits, and hyphens"},
			count: 1,
		},
		{
			name:  "unicode",
			value: "é",
			dir:   "é",
			want:  []string{"must contain only lowercase letters, digits, and hyphens"},
			count: 1,
		},
		{
			name:  "leading hyphen and uppercase and consecutive",
			value: "-A--",
			dir:   "-A--",
			want: []string{
				"must not start or end with a hyphen",
				"must not contain consecutive hyphens",
				"must contain only lowercase letters, digits, and hyphens",
			},
			count: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := fmt.Sprintf("---\nname: %q\ndescription: Says hi when asked to.\n---\n", tc.value)
			diags := validateSkill("SKILL.md", tc.dir, content)
			mustCount(t, diags, tc.count)
			mustContain(t, diags, tc.want...)
			if len(tc.notWant) > 0 {
				mustNotContain(t, diags, tc.notWant...)
			}
			for _, d := range diags {
				if d.Field != "name" {
					t.Fatalf("field %q, want name: %s", d.Field, d)
				}
				if !strings.HasSuffix(d.Path, "SKILL.md") {
					t.Fatalf("path %q", d.Path)
				}
			}
		})
	}
}

func TestLintDescriptionLength(t *testing.T) {
	ok := strings.Repeat("a", 1024)
	mustClean(t, validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: %s\n---\n", ok)))

	// A trailing space counts. The spec limit is the raw string, in
	// Unicode code points (https://agentskills.io/specification#description-field).
	padded := strings.Repeat("a", 1024) + " "
	diags := validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: %q\n---\n", padded))
	mustCount(t, diags, 1)
	mustContain(t, diags, "must be at most 1024 characters (got 1025)")

	// U+4F60 is one code point and three UTF-8 bytes. U+1F600 is one
	// code point, two UTF-16 code units, and four UTF-8 bytes. 1024 of
	// either must pass; a byte or UTF-16 counter would reject them.
	runes := strings.Repeat("你", 1024)
	mustClean(t, validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: %s\n---\n", runes)))
	emoji := strings.Repeat("😀", 1024)
	mustClean(t, validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: %s\n---\n", emoji)))

	tooMany := strings.Repeat("你", 1025)
	diags = validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: %s\n---\n", tooMany))
	mustCount(t, diags, 1)
	mustContain(t, diags, "must be at most 1024 characters (got 1025)")
}

func TestLintCompatibilityLength(t *testing.T) {
	ok := strings.Repeat("你", 500)
	content := fmt.Sprintf("---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: %s\n---\n", ok)
	mustClean(t, validateSkill("SKILL.md", "my-skill", content))

	too := strings.Repeat("你", 501)
	content = fmt.Sprintf("---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: %s\n---\n", too)
	diags := validateSkill("SKILL.md", "my-skill", content)
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "compatibility": must be at most 500 characters (got 501)`)

	// Spaces are characters. "Must be 1-500 characters if provided"
	// (https://agentskills.io/specification#compatibility-field).
	mustClean(t, validateSkill("SKILL.md", "my-skill", "---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: \"   \"\n---\n"))
	spaces := strings.Repeat(" ", 500)
	mustClean(t, validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: %q\n---\n", spaces)))
	tooSpaces := strings.Repeat(" ", 501)
	diags = validateSkill("SKILL.md", "my-skill", fmt.Sprintf("---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: %q\n---\n", tooSpaces))
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "compatibility": must be at most 500 characters (got 501)`)

	diags = validateSkill("SKILL.md", "my-skill", "---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: \"\"\n---\n")
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "compatibility": must be at least 1 character (got 0)`)
}

func TestLintRequiredAndEmpty(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		want  []string
		count int
	}{
		{
			name:  "empty frontmatter",
			in:    "---\n---\n",
			want:  []string{`field "name": is required`, `field "description": is required`},
			count: 2,
		},
		{
			name:  "comment only",
			in:    "---\n# nothing to see\n---\n",
			want:  []string{`field "name": is required`, `field "description": is required`},
			count: 2,
		},
		{
			name:  "null document",
			in:    "---\nnull\n---\n",
			want:  []string{`field "name": is required`, `field "description": is required`},
			count: 2,
		},
		{
			name:  "missing description",
			in:    "---\nname: my-skill\n---\n",
			want:  []string{`field "description": is required`},
			count: 1,
		},
		{
			name:  "missing name",
			in:    "---\ndescription: Says hi when asked to.\n---\n",
			want:  []string{`field "name": is required`},
			count: 1,
		},
		{
			name:  "empty strings",
			in:    "---\nname: \"\"\ndescription: \"\"\n---\n",
			want:  []string{`field "name": must be a non-empty string`, `field "description": must be a non-empty string`},
			count: 2,
		},
		{
			name:  "whitespace only",
			in:    "---\nname: \"   \"\ndescription: \"\\t\\n \"\n---\n",
			want:  []string{`field "name": must be a non-empty string`, `field "description": must be a non-empty string`},
			count: 2,
		},
		{
			name:  "null fields",
			in:    "---\nname:\ndescription: ~\n---\n",
			want:  []string{`field "name": must be a string (got null)`, `field "description": must be a string (got null)`},
			count: 2,
		},
		{
			name:  "whitespace block description",
			in:    "---\nname: my-skill\ndescription: |\n   \n---\n",
			want:  []string{`field "description": must be a non-empty string`},
			count: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateSkill("SKILL.md", "my-skill", tc.in)
			mustCount(t, diags, tc.count)
			mustContain(t, diags, tc.want...)
			mustNotContain(t, diags, "must match", "hyphen", "lowercase")
		})
	}
}

func TestLintYAMLTypes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"int name", "---\nname: 123\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got int)`},
		{"leading zero int", "---\nname: 01\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got int)`},
		{"bool name", "---\nname: true\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got bool)`},
		{"float name", "---\nname: 1.5\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got float)`},
		{"scientific float", "---\nname: 1e2\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got float)`},
		{"inf", "---\nname: .inf\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got float)`},
		{"list name", "---\nname:\n  - foo\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got list)`},
		{"map name", "---\nname:\n  foo: bar\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got mapping)`},
		{"timestamp name", "---\nname: 2024-01-01\ndescription: Says hi when asked to.\n---\n", `field "name": must be a string (got timestamp)`},
		{"int description", "---\nname: my-skill\ndescription: 42\n---\n", `field "description": must be a string (got int)`},
		{"bool description", "---\nname: my-skill\ndescription: true\n---\n", `field "description": must be a string (got bool)`},
		{"float description", "---\nname: my-skill\ndescription: 1.5\n---\n", `field "description": must be a string (got float)`},
		{"timestamp description", "---\nname: my-skill\ndescription: 2024-01-01\n---\n", `field "description": must be a string (got timestamp)`},
		{"list description", "---\nname: my-skill\ndescription:\n  - a\n  - b\n---\n", `field "description": must be a string (got list)`},
		{"int license", "---\nname: my-skill\ndescription: Says hi when asked to.\nlicense: 1\n---\n", `field "license": must be a string (got int)`},
		{"empty license", "---\nname: my-skill\ndescription: Says hi when asked to.\nlicense: \"\"\n---\n", `field "license": must be a non-empty string`},
		{"int compatibility", "---\nname: my-skill\ndescription: Says hi when asked to.\ncompatibility: 1\n---\n", `field "compatibility": must be a string (got int)`},
		{"list allowed-tools", "---\nname: my-skill\ndescription: Says hi when asked to.\nallowed-tools:\n  - Bash\n  - Read\n---\n", `field "allowed-tools": must be a string (got list)`},
		{"empty allowed-tools", "---\nname: my-skill\ndescription: Says hi when asked to.\nallowed-tools: \"  \"\n---\n", `field "allowed-tools": must be a non-empty string`},
		{"metadata string", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata: hello\n---\n", `field "metadata": must be a mapping of strings (got string)`},
		{"metadata null", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n---\n", `field "metadata": must be a mapping of strings (got null)`},
		{"metadata list", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  - a\n---\n", `field "metadata": must be a mapping of strings (got list)`},
		{"metadata int value", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  version: 1\n---\n", `field "metadata.version": must be a string (got int)`},
		{"metadata float value", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  version: 1.0\n---\n", `field "metadata.version": must be a string (got float)`},
		{"metadata bool value", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  enabled: true\n---\n", `field "metadata.enabled": must be a string (got bool)`},
		{"metadata null value", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  author:\n---\n", `field "metadata.author": must be a string (got null)`},
		{"metadata nested map", "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  author:\n    name: ada\n---\n", `field "metadata.author": must be a string (got mapping)`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateSkill("SKILL.md", "my-skill", tc.in)
			mustContain(t, diags, tc.want)
			for _, d := range diags {
				if d.Field == "" {
					t.Fatalf("type error missing field context: %s", d)
				}
			}
		})
	}
}

func TestLintMetadataValueOrder(t *testing.T) {
	in := "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  zeta: 1\n  alpha: true\n---\n"
	diags := validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 2)
	if diags[0].Field != "metadata.alpha" || diags[1].Field != "metadata.zeta" {
		t.Fatalf("order: %s", texts(diags))
	}
}

func TestLintUnknownFields(t *testing.T) {
	in := "---\nzeta: 1\nalpha: 2\nname: my-skill\ndescription: Says hi when asked to.\n---\n"
	diags := validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 2)
	if diags[0].Field != "alpha" || diags[1].Field != "zeta" {
		t.Fatalf("order: %s", texts(diags))
	}
	mustContain(t, diags, "is not a known frontmatter field")

	in = "---\nName: my-skill\ndescription: Says hi when asked to.\n---\n"
	diags = validateSkill("SKILL.md", "my-skill", in)
	mustContain(t, diags, `field "Name": is not a known frontmatter field`, `field "name": is required`)
	mustNotContain(t, diags, "must match")

	in = "---\nversion: 1\n---\n"
	diags = validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 3)
	mustContain(t, diags,
		`field "version": is not a known frontmatter field`,
		`field "name": is required`,
		`field "description": is required`,
	)

	in = "---\nallowed_tools: Bash\nname: my-skill\ndescription: Says hi when asked to.\n---\n"
	diags = validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "allowed_tools"`)
}

func TestLintDuplicates(t *testing.T) {
	in := "---\nname: good-name\nname: my-skill\ndescription: Says hi when asked to.\n---\n"
	diags := validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "name": is duplicated`)
	mustNotContain(t, diags, "must match", "lowercase")

	in = "---\nname: my-skill\ndescription: Says hi when asked to.\nmetadata:\n  author: a\n  author: b\n---\n"
	diags = validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 1)
	mustContain(t, diags, `field "metadata.author": is duplicated`)
}

func TestLintParseErrorsAreExclusive(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
		skip string
	}{
		{"missing", "hello\n", "missing YAML frontmatter", "is required"},
		{"unclosed", "---\nname: my-skill\ndescription: Says hi when asked to.\n", "not closed", "is required"},
		{"malformed", "---\nname: [unterminated\ndescription: Says hi when asked to.\n---\n", "malformed YAML in frontmatter", "is required"},
		{"list", "---\n- just\n- a\n- list\n---\n", "frontmatter must be a YAML mapping", "is required"},
		{"scalar", "---\nhello\n---\n", "frontmatter must be a YAML mapping", "is required"},
		{"number", "---\n42\n---\n", "frontmatter must be a YAML mapping", "is required"},
		{"too deep", "---\nname: " + strings.Repeat("{", 50) + "a: b" + strings.Repeat("}", 50) + "\ndescription: Says hi when asked to.\n---\n", "too deeply nested", "is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateSkill("SKILL.md", "my-skill", tc.in)
			mustCount(t, diags, 1)
			mustContain(t, diags, tc.want)
			mustNotContain(t, diags, tc.skip)
			if !strings.HasSuffix(diags[0].Path, "SKILL.md") {
				t.Fatalf("path %q", diags[0].Path)
			}
		})
	}
}

func TestLintCRLFAndBOM(t *testing.T) {
	nasty := "\uFEFF---  \r\n" +
		"name: nasty-valid\r\n" +
		"description: \"Handles CRLF, a BOM, and a body --- break.\"\r\n" +
		"license: MIT\r\n" +
		"---\t\r\n" +
		"Body\r\n---\r\nmore\r\n"
	dir := skillDir(t, "nasty-valid", nasty)
	mustClean(t, Lint(dir))

	cr := "---\rname: mac-skill\rdescription: Uses old Mac newlines.\r---\r# hi\r"
	dir = skillDir(t, "mac-skill", cr)
	mustClean(t, Lint(dir))

	ws := "---\r\nname: \"   \"\r\ndescription: \"   \"\r\n---\r\n"
	dir = skillDir(t, "ws-skill", ws)
	diags := Lint(dir)
	mustContain(t, diags, "SKILL.md", `field "name": must be a non-empty string`, `field "description": must be a non-empty string`)

	unclosed := "\uFEFF---\r\nname: x\r\n"
	diags = validateSkill("SKILL.md", "x", unclosed)
	mustCount(t, diags, 1)
	mustContain(t, diags, "not closed")
	mustNotContain(t, diags, "must start")
}

func TestLintCombinedProblems(t *testing.T) {
	dir := skillDir(t, "my-skill", "---\nname: Bad_Name\ndescription: \"   \"\nextra: 1\n---\n")
	diags := Lint(dir)
	skill := filepath.Join(mustAbs(t, dir), "SKILL.md")
	want := strings.Join([]string{
		fmt.Sprintf("%s:4:1: error SK104: field \"extra\": is not a known frontmatter field", skill),
		fmt.Sprintf("%s:2:7: error SK107: field \"name\": must contain only lowercase letters, digits, and hyphens", skill),
		fmt.Sprintf("%s:2:7: error SK108: field \"name\": directory name \"my-skill\" must match skill name \"Bad_Name\"", skill),
		fmt.Sprintf("%s:3:14: error SK105: field \"description\": must be a non-empty string", skill),
	}, "\n") + "\n"
	if texts(diags) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", texts(diags), want)
	}
}

func TestLintDirectoryMatch(t *testing.T) {
	dir := skillDir(t, "other-name", basicMD("my-skill", "Wrong folder."))
	diags := Lint(dir)
	mustCount(t, diags, 1)
	mustContain(t, diags, `directory name "other-name" must match skill name "my-skill"`)

	// Same bytes, different case, is a different folder name.
	dir = skillDir(t, "My-Skill", basicMD("my-skill", "Case matters."))
	diags = Lint(dir)
	mustContain(t, diags, `directory name "My-Skill" must match skill name "my-skill"`)
}

func TestLintPathCleaning(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "clean-skill")
	writeFile(t, filepath.Join(dir, "SKILL.md"), basicMD("clean-skill", "Clean paths."))

	mustClean(t, Lint(dir+string(os.PathSeparator)))
	// Build these with string concat. filepath.Join calls Clean and would
	// hide a linter that forgot to clean the path itself. Slash is a
	// separator on Windows too; also try the native separator when it differs.
	seps := []string{"/"}
	if string(os.PathSeparator) != "/" {
		seps = append(seps, string(os.PathSeparator))
	}
	for _, sep := range seps {
		mustClean(t, Lint(root+sep+"missing"+sep+".."+sep+"clean-skill"))
		mustClean(t, Lint(root+sep+sep+"clean-skill"))
		mustClean(t, Lint(root+sep+"."+sep+"clean-skill"))
		mustClean(t, Lint(dir+sep+".."+sep+"clean-skill"))
	}
}

func TestLintEmptyPath(t *testing.T) {
	for _, path := range []string{"", " ", "\t", "\n"} {
		diags := Lint(path)
		mustCount(t, diags, 1)
		mustContain(t, diags, "path is required")
	}
}

func TestLintSkillFileSymlinkLoop(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "loop-skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(dir, "SKILL.md")
	b := filepath.Join(dir, "other.md")
	symlinkOrSkip(t, b, a)
	symlinkOrSkip(t, a, b)
	diags := Lint(dir)
	mustCount(t, diags, 1)
	mustContain(t, diags, "cannot read file", "SKILL.md")
}

func TestLintTabIndentIsAnError(t *testing.T) {
	in := "---\nname: my-skill\ndescription: Says hi when asked to.\n\tlicense: MIT\n---\n"
	diags := validateSkill("SKILL.md", "my-skill", in)
	if len(diags) == 0 {
		t.Fatal("tab-indented frontmatter was accepted")
	}
	mustContain(t, diags, "SKILL.md")
}

func TestLintDotAndDotDot(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := skillDir(t, "dot-skill", basicMD("dot-skill", "Current directory."))
	// Cleanups run last-in, first-out. Register the restore after skillDir
	// so the working directory is moved out before TempDir deletes it.
	// Windows refuses to remove a directory that is still the process cwd.
	t.Cleanup(func() {
		if err := os.Chdir(wd); err != nil {
			t.Error(err)
		}
	})
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	mustClean(t, Lint("."))

	nested := filepath.Join(dir, "scripts")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(nested); err != nil {
		t.Fatal(err)
	}
	mustClean(t, Lint(".."))
}

func TestLintNestedFolders(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	child := filepath.Join(parent, "child-skill")
	writeFile(t, filepath.Join(child, "SKILL.md"), basicMD("child-skill", "Nested skill."))

	diags := Lint(parent)
	mustCount(t, diags, 1)
	mustContain(t, diags, "missing SKILL.md")
	mustClean(t, Lint(child))

	// A valid parent is not responsible for a broken skill nested inside it.
	writeFile(t, filepath.Join(parent, "SKILL.md"), basicMD("parent", "Parent skill."))
	writeFile(t, filepath.Join(child, "SKILL.md"), "this is not frontmatter\n")
	mustClean(t, Lint(parent))
	diags = Lint(child)
	mustContain(t, diags, "missing YAML frontmatter")
}

// These run on every disk. The check compares the names in the directory
// listing, so a volume that folds case cannot hide the wrong spelling.
func TestLintSkillFilenameCase(t *testing.T) {
	for _, name := range []string{"skill.md", "SKILL.MD", "Skill.md"} {
		dir := filepath.Join(t.TempDir(), "case-skill")
		writeFile(t, filepath.Join(dir, name), basicMD("case-skill", "Wrong case."))
		diags := Lint(dir)
		mustCount(t, diags, 1)
		mustContain(t, diags, "missing SKILL.md", name)
	}
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{nil, "missing SKILL.md"},
		{[]string{"README.md", "SKILL.md.bak"}, "missing SKILL.md"},
		{[]string{"skill.md"}, `missing SKILL.md (found "skill.md"; the name is case-sensitive)`},
		{[]string{"SKILL.md"}, ""},
		{[]string{"SKILL.MD", "SKILL.md", "skill.md"}, ""},
	} {
		if got, _ := checkSkillFileName(tc.names); got != tc.want {
			t.Errorf("%v: got %q want %q", tc.names, got, tc.want)
		}
	}
}

func TestLintIgnoresWrongSkillFilename(t *testing.T) {
	if !caseSensitiveFS(t) {
		t.Skip("filesystem does not distinguish SKILL.md from skill.md")
	}
	dir := filepath.Join(t.TempDir(), "case-skill")
	writeFile(t, filepath.Join(dir, "skill.md"), basicMD("case-skill", "Wrong case."))
	diags := Lint(dir)
	mustContain(t, diags, "missing SKILL.md")

	writeFile(t, filepath.Join(dir, "SKILL.MD"), basicMD("case-skill", "Still wrong."))
	diags = Lint(dir)
	mustContain(t, diags, "missing SKILL.md")

	writeFile(t, filepath.Join(dir, "SKILL.md"), basicMD("case-skill", "The real one."))
	writeFile(t, filepath.Join(dir, "skill.md"), "garbage that must be ignored\n")
	mustClean(t, Lint(dir))
}

func TestLintMissingAndNonDir(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "nope")
	diags := Lint(missing)
	mustCount(t, diags, 1)
	mustContain(t, diags, "path does not exist")
	if !strings.Contains(diags[0].Path, "nope") {
		t.Fatalf("path %q", diags[0].Path)
	}

	file := filepath.Join(root, "file.md")
	writeFile(t, file, "hello\n")
	diags = Lint(file)
	mustContain(t, diags, "not a directory")

	empty := filepath.Join(root, "empty-dir")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	diags = Lint(empty)
	mustContain(t, diags, "missing SKILL.md")
}

func TestLintSymlinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "actual-folder")
	writeFile(t, filepath.Join(target, "SKILL.md"), basicMD("linked-name", "Via symlink."))

	link := filepath.Join(root, "linked-name")
	symlinkOrSkip(t, target, link)
	mustClean(t, Lint(link))

	mismatch := filepath.Join(root, "other-name")
	symlinkOrSkip(t, target, mismatch)
	diags := Lint(mismatch)
	mustContain(t, diags, `directory name "other-name" must match skill name "linked-name"`)

	// Chain: outer -> mid -> target. The outer name is what must match.
	mid := filepath.Join(root, "mid-link")
	symlinkOrSkip(t, target, mid)
	sub := filepath.Join(root, "sub")
	outer := filepath.Join(sub, "linked-name")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, mid, outer)
	mustClean(t, Lint(outer))

	broken := filepath.Join(root, "broken")
	symlinkOrSkip(t, filepath.Join(root, "missing-target"), broken)
	diags = Lint(broken)
	mustCount(t, diags, 1)
	mustContain(t, diags, "broken symlink")
	mustNotContain(t, diags, "missing SKILL.md", "not a directory")

	loopA := filepath.Join(root, "loop-a")
	loopB := filepath.Join(root, "loop-b")
	symlinkOrSkip(t, loopB, loopA)
	symlinkOrSkip(t, loopA, loopB)
	diags = Lint(loopA)
	mustContain(t, diags, "cannot read path")

	fileDir := filepath.Join(root, "link-file")
	if err := os.MkdirAll(fileDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.md")
	writeFile(t, outside, basicMD("link-file", "Linked file."))
	symlinkOrSkip(t, outside, filepath.Join(fileDir, "SKILL.md"))
	mustClean(t, Lint(fileDir))

	brokenFile := filepath.Join(root, "broken-file")
	if err := os.MkdirAll(brokenFile, 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(brokenFile, "nope"), filepath.Join(brokenFile, "SKILL.md"))
	diags = Lint(brokenFile)
	mustCount(t, diags, 1)
	mustContain(t, diags, "broken symlink", "SKILL.md")

	dirFile := filepath.Join(root, "dir-file")
	if err := os.MkdirAll(filepath.Join(dirFile, "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	diags = Lint(dirFile)
	mustContain(t, diags, "SKILL.md is not a regular file")

	// Symlink to a regular file is not a skill folder.
	fileLink := filepath.Join(root, "file-link")
	symlinkOrSkip(t, outside, fileLink)
	diags = Lint(fileLink)
	mustContain(t, diags, "not a directory")
}

func TestLintHugeSparseFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "huge-skill")
	path := filepath.Join(dir, "SKILL.md")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxSkillFileBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	diags := Lint(dir)
	mustCount(t, diags, 1)
	mustContain(t, diags, "file is too large", "SKILL.md")
	mustNotContain(t, diags, "missing YAML", "malformed")
}

func TestLintFileSizeLimitInMemory(t *testing.T) {
	big := strings.Repeat("a", int(maxSkillFileBytes)+1)
	diags := validateSkill("SKILL.md", "skill", big)
	mustCount(t, diags, 1)
	mustContain(t, diags, "file is too large")

	small := strings.Repeat("a", 100)
	diags = validateSkill("SKILL.md", "skill", small)
	mustCount(t, diags, 1)
	mustContain(t, diags, "missing YAML frontmatter")
}

func TestLintUnreadableFile(t *testing.T) {
	dir := skillDir(t, "secret-skill", basicMD("secret-skill", "Hidden."))
	path := filepath.Join(dir, "SKILL.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	f, err := os.Open(path)
	if err == nil {
		f.Close()
		t.Skip("this user can read mode 000 files")
	}
	diags := Lint(dir)
	mustContain(t, diags, "cannot read file", "SKILL.md")
}

func TestLintCloserComment(t *testing.T) {
	content := "---\nname: my-skill\ndescription: Says hi when asked to.\n... \n--- # end of frontmatter\n\nBody\n"
	mustClean(t, validateSkill("SKILL.md", "my-skill", content))
	dir := skillDir(t, "my-skill", content)
	mustClean(t, Lint(dir))
}

func TestLintComplexKey(t *testing.T) {
	in := "---\n? [a, b]\n: value\nname: my-skill\ndescription: Says hi when asked to.\n---\n"
	diags := validateSkill("SKILL.md", "my-skill", in)
	mustCount(t, diags, 1)
	mustContain(t, diags, "frontmatter keys must be strings")
}

func TestLintQuotedBracesInDescription(t *testing.T) {
	desc := strings.Repeat("{", 50) + strings.Repeat("}", 50)
	content := fmt.Sprintf("---\nname: brace-skill\ndescription: %q\n---\n", desc)
	mustClean(t, validateSkill("SKILL.md", "brace-skill", content))
}
