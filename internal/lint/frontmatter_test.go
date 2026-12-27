package lint

import (
	"strings"
	"testing"
	"time"
)

func TestExtractFrontmatter(t *testing.T) {
	tests := []struct {
		name string
		in   string
		fm   string
		body string
		err  string
	}{
		{name: "missing", in: "hello", err: "must start with ---"},
		{name: "empty", in: "", err: "must start with ---"},
		{name: "whitespace only", in: "  \n\t\n", err: "must start with ---"},
		{name: "blank line before", in: "\n---\nname: a\n---\n", err: "must start with ---"},
		{name: "leading space", in: " ---\nname: a\n---\n", err: "must start with ---"},
		{name: "bom only", in: "\uFEFF", err: "must start with ---"},
		{name: "bom then text", in: "\uFEFFhello", err: "must start with ---"},
		{name: "only delim", in: "---", err: "not closed"},
		{name: "only delim crlf", in: "---\r\n", err: "not closed"},
		{name: "unclosed", in: "---\nname: a\n", err: "not closed"},
		{name: "unclosed crlf", in: "---\r\nname: a\r\n", err: "not closed"},
		{name: "unclosed no final nl", in: "---\nname: a", err: "not closed"},
		{name: "four dashes is not a closer", in: "---\nname: a\n----\n", err: "not closed"},
		{name: "closer with comment", in: "---\nname: a\n--- # end\nbody\n", fm: "name: a\n", body: "body\n"},
		{name: "hash glued to delim is not a closer", in: "---\nname: a\n---#nope\n", err: "not closed"},
		{name: "empty fm", in: "---\n---\n", fm: "", body: ""},
		{name: "empty fm crlf", in: "---\r\n---\r\n", fm: "", body: ""},
		{name: "simple", in: "---\nname: a\n---\n# hi\n", fm: "name: a\n", body: "# hi\n"},
		{name: "no trailing nl on closer", in: "---\nname: a\n---", fm: "name: a\n", body: ""},
		{name: "crlf", in: "---\r\nname: a\r\ndescription: b\r\n---\r\nbody\r\n", fm: "name: a\ndescription: b\n", body: "body\r\n"},
		{name: "cr only", in: "---\rname: a\rdescription: b\r---\rbody", fm: "name: a\ndescription: b\n", body: "body"},
		{name: "mixed endings", in: "---\r\nname: a\ndescription: b\r\n---\nrest", fm: "name: a\ndescription: b\n", body: "rest"},
		{name: "trailing space on delims", in: "---  \nname: a\n---\t\nbody", fm: "name: a\n", body: "body"},
		{name: "bom and crlf", in: "\uFEFF---\r\nname: a\r\n---\r\n", fm: "name: a\n", body: ""},
		{name: "inline dashes", in: "---\nname: a\ndescription: \"use --- sparingly\"\n---\n", fm: "name: a\ndescription: \"use --- sparingly\"\n"},
		{name: "body keeps its own delim", in: "---\nname: a\n---\n---\nmore\n", fm: "name: a\n", body: "---\nmore\n"},
		{name: "indented delim stays in frontmatter", in: "---\nname: a\ndescription: |\n  ---\n  still\n---\nBODY\n", fm: "name: a\ndescription: |\n  ---\n  still\n", body: "BODY\n"},
		{name: "unicode dash is not a delim", in: "—--\nname: a\n---\n", err: "must start with ---"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, body, err := extractFrontmatter(tt.in)
			if tt.err != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got fm %q body %q", tt.err, fm, body)
				}
				if !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error %q does not contain %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if fm != tt.fm || body != tt.body {
				t.Fatalf("fm=%q body=%q, want fm=%q body=%q", fm, body, tt.fm, tt.body)
			}
		})
	}
}

func TestDecodeFrontmatterShapes(t *testing.T) {
	t.Run("inline dashes survive", func(t *testing.T) {
		fields, _, problems, err := decodeFrontmatter("name: dash-value\ndescription: \"use --- between parts\"\n")
		if err != nil || len(problems) > 0 {
			t.Fatalf("err=%v problems=%v", err, problems)
		}
		if fields["name"] != "dash-value" || fields["description"] != "use --- between parts" {
			t.Fatalf("fields=%#v", fields)
		}
	})

	t.Run("block scalar keeps internal delim line", func(t *testing.T) {
		raw, _, err := extractFrontmatter("---\nname: a\ndescription: |\n  hello\n  ---\n  still\n---\n")
		if err != nil {
			t.Fatal(err)
		}
		fields, _, problems, err := decodeFrontmatter(raw)
		if err != nil || len(problems) > 0 {
			t.Fatalf("err=%v problems=%v raw=%q", err, problems, raw)
		}
		if fields["description"] != "hello\n---\nstill\n" {
			t.Fatalf("description=%q", fields["description"])
		}
	})

	t.Run("comment only is an empty map", func(t *testing.T) {
		fields, _, problems, err := decodeFrontmatter("# just a comment\n")
		if err != nil || len(problems) > 0 {
			t.Fatalf("err=%v problems=%v", err, problems)
		}
		if len(fields) != 0 {
			t.Fatalf("fields=%#v", fields)
		}
	})

	t.Run("null document is an empty map", func(t *testing.T) {
		for _, raw := range []string{"null\n", "~\n", "Null\n", "NULL\n"} {
			fields, _, problems, err := decodeFrontmatter(raw)
			if err != nil || len(problems) > 0 || len(fields) != 0 {
				t.Fatalf("raw %q err=%v problems=%v fields=%#v", raw, err, problems, fields)
			}
		}
	})

	t.Run("list is not a mapping", func(t *testing.T) {
		_, _, _, err := decodeFrontmatter("- a\n- b\n")
		if err == nil || !strings.Contains(err.Error(), "must be a YAML mapping") {
			t.Fatal(err)
		}
	})

	t.Run("scalar is not a mapping", func(t *testing.T) {
		_, _, _, err := decodeFrontmatter("hello\n")
		if err == nil || !strings.Contains(err.Error(), "must be a YAML mapping") {
			t.Fatal(err)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		_, _, _, err := decodeFrontmatter("name: [unterminated\n")
		if err == nil || !strings.Contains(err.Error(), "malformed YAML") {
			t.Fatal(err)
		}
		if strings.Contains(err.Error(), "\n") {
			t.Fatalf("multiline yaml error leaked: %q", err)
		}
	})

	t.Run("duplicate top-level key", func(t *testing.T) {
		_, _, problems, err := decodeFrontmatter("name: a\nname: b\ndescription: c\n")
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) != 1 || problems[0].field != "name" || problems[0].msg != "is duplicated" {
			t.Fatalf("problems=%+v", problems)
		}
	})

	t.Run("duplicate metadata key", func(t *testing.T) {
		_, _, problems, err := decodeFrontmatter("metadata:\n  author: a\n  author: b\nname: n\n")
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) != 1 || problems[0].field != "metadata.author" {
			t.Fatalf("problems=%+v", problems)
		}
	})

	t.Run("triple duplicate reports once", func(t *testing.T) {
		_, _, problems, err := decodeFrontmatter("name: a\nname: b\nname: c\n")
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) != 1 || problems[0].field != "name" {
			t.Fatalf("problems=%+v", problems)
		}
	})

	t.Run("alias resolves", func(t *testing.T) {
		fields, _, problems, err := decodeFrontmatter("name: &n my-skill\ndescription: *n\n")
		if err != nil || len(problems) > 0 {
			t.Fatalf("err=%v problems=%v", err, problems)
		}
		if fields["name"] != "my-skill" || fields["description"] != "my-skill" {
			t.Fatalf("fields=%#v", fields)
		}
	})

	t.Run("alias cycle errors", func(t *testing.T) {
		_, _, _, err := decodeFrontmatter("name: &a [*a]\ndescription: x\n")
		if err == nil || !strings.Contains(err.Error(), "malformed YAML") {
			t.Fatal(err)
		}
	})

	t.Run("timestamp type", func(t *testing.T) {
		fields, _, problems, err := decodeFrontmatter("description: 2024-01-01\nname: a\n")
		if err != nil || len(problems) > 0 {
			t.Fatalf("err=%v problems=%v", err, problems)
		}
		if _, ok := fields["description"].(time.Time); !ok {
			t.Fatalf("description type %T", fields["description"])
		}
	})

	t.Run("yes is a string", func(t *testing.T) {
		fields, _, _, err := decodeFrontmatter("name: yes\n")
		if err != nil {
			t.Fatal(err)
		}
		if fields["name"] != "yes" {
			t.Fatalf("name=%#v (%T)", fields["name"], fields["name"])
		}
	})

	t.Run("true is a bool", func(t *testing.T) {
		fields, _, _, err := decodeFrontmatter("name: true\n")
		if err != nil {
			t.Fatal(err)
		}
		if fields["name"] != true {
			t.Fatalf("name=%#v (%T)", fields["name"], fields["name"])
		}
	})

	t.Run("quoted number is a string", func(t *testing.T) {
		fields, _, _, err := decodeFrontmatter("name: \"123\"\n")
		if err != nil {
			t.Fatal(err)
		}
		if fields["name"] != "123" {
			t.Fatalf("name=%#v (%T)", fields["name"], fields["name"])
		}
	})

	t.Run("unquoted 123 is an int", func(t *testing.T) {
		fields, _, _, err := decodeFrontmatter("name: 123\n")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := fields["name"].(int); !ok {
			t.Fatalf("name=%#v (%T)", fields["name"], fields["name"])
		}
	})

	t.Run("multiple documents", func(t *testing.T) {
		_, _, _, err := decodeFrontmatter("a: 1\n---\nb: 2\n")
		if err == nil || !strings.Contains(err.Error(), "multiple YAML documents") {
			t.Fatal(err)
		}
	})

	t.Run("document end marker", func(t *testing.T) {
		fields, _, problems, err := decodeFrontmatter("name: my-skill\ndescription: hi\n...\n")
		if err != nil || len(problems) > 0 {
			t.Fatalf("err=%v problems=%v", err, problems)
		}
		if fields["name"] != "my-skill" || fields["description"] != "hi" {
			t.Fatalf("fields=%#v", fields)
		}
	})

	t.Run("complex key", func(t *testing.T) {
		_, _, _, err := decodeFrontmatter("? [a, b]\n: value\nname: my-skill\n")
		if err == nil || !strings.Contains(err.Error(), "keys must be strings") {
			t.Fatal(err)
		}
	})

	t.Run("block name keeps newline", func(t *testing.T) {
		fields, _, _, err := decodeFrontmatter("name: |\n  my-skill\n")
		if err != nil {
			t.Fatal(err)
		}
		if fields["name"] != "my-skill\n" {
			t.Fatalf("name=%q", fields["name"])
		}
	})
}

func TestFrontmatterDepthGuard(t *testing.T) {
	var nested strings.Builder
	nested.WriteString("name: ")
	for i := 0; i < maxFrontmatterDepth+5; i++ {
		nested.WriteByte('{')
	}
	nested.WriteString("a: b")
	for i := 0; i < maxFrontmatterDepth+5; i++ {
		nested.WriteByte('}')
	}
	nested.WriteString("\ndescription: hi\n")
	_, _, _, err := decodeFrontmatter(nested.String())
	if err == nil || !strings.Contains(err.Error(), "too deeply nested") {
		t.Fatalf("nested: %v", err)
	}

	// Deep indent, still inside the size limit, must not reach the parser.
	var indented strings.Builder
	for i := 0; i < maxFrontmatterDepth+5; i++ {
		indented.WriteString(strings.Repeat(" ", (i+1)*2))
		indented.WriteString("a:\n")
	}
	_, _, _, err = decodeFrontmatter(indented.String())
	if err == nil || !strings.Contains(err.Error(), "too deeply nested") {
		t.Fatalf("indent: %v", err)
	}

	quoted := "name: brace-skill\ndescription: \"" + strings.Repeat("{", 80) + strings.Repeat("}", 80) + "\"\n"
	fields, _, problems, err := decodeFrontmatter(quoted)
	if err != nil || len(problems) > 0 {
		t.Fatalf("quoted braces: err=%v problems=%v", err, problems)
	}
	if _, ok := fields["description"].(string); !ok {
		t.Fatalf("description %#v", fields["description"])
	}

	single := "name: brace-skill\ndescription: '" + strings.Repeat("{", 80) + "'\n"
	if _, _, _, err := decodeFrontmatter(single); err != nil {
		t.Fatal(err)
	}
}

func TestAliasExpansionDoesNotHang(t *testing.T) {
	// A modest alias tower. yaml.v3 should reject it instead of expanding forever.
	content := "---\n" +
		"a: &a [\"x\",\"x\",\"x\",\"x\",\"x\",\"x\",\"x\",\"x\",\"x\",\"x\"]\n" +
		"b: &b [*a,*a,*a,*a,*a,*a,*a,*a,*a,*a]\n" +
		"c: &c [*b,*b,*b,*b,*b,*b,*b,*b,*b,*b]\n" +
		"d: &d [*c,*c,*c,*c,*c,*c,*c,*c,*c,*c]\n" +
		"name: *d\n" +
		"description: hi\n" +
		"---\n"
	done := make(chan []Diagnostic, 1)
	go func() {
		done <- validateSkill("SKILL.md", "skill", content)
	}()
	select {
	case diags := <-done:
		if len(diags) == 0 {
			t.Fatal("expected alias expansion to fail")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("parser hung on alias expansion")
	}
}

func TestBinaryContentDoesNotPanic(t *testing.T) {
	samples := []string{
		string([]byte{0xff, 0xfe, 0x00, 0x01}),
		string([]byte("---\nname: \xff\ndescription: b\n---\n")),
		"---\x00\nname: a\n---\n",
		strings.Repeat("\x00", 100),
		"\uFEFF\x00---\n",
	}
	for i, sample := range samples {
		diags := validateSkill("SKILL.md", "skill", sample)
		if len(diags) == 0 {
			t.Fatalf("sample %d unexpectedly clean", i)
		}
	}
}

func FuzzSkillContent(f *testing.F) {
	seeds := []string{
		"",
		"---",
		"---\n---\n",
		"---\nname: a\ndescription: b\n---\n",
		"---\r\nname: a\r\n---\r\n",
		"\uFEFF---\nname: a\n---\n",
		"---\nname: [unterminated\n---\n",
		"---\n- a\n---\n",
		"---\nname: true\ndescription: 1\n---\n",
		"---\nname: a\nname: b\n---\n",
		"---\nname: \"a---b\"\ndescription: x\n---\n",
		"---\nname: |\n  ---\n  still\n---\n",
		string([]byte{0xff, 0xfe, 0x00}),
		"---\nnull\n---\n",
		"---\nname: 2024-01-01\ndescription: hi\n---\n",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		_ = validateSkill("SKILL.md", "skill", content)
		_, _, _ = extractFrontmatter(content)
	})
}
