package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// SkillFileName is the manifest required by the Agent Skills
	// directory structure:
	// https://agentskills.io/specification#directory-structure
	// "A skill is a directory containing, at minimum, a SKILL.md file".
	// OpenAI matches that name case-insensitively
	// (https://developers.openai.com/api/docs/guides/tools-skills), but
	// the spec spells it SKILL.md, and any other case fails on Linux.
	SkillFileName = "SKILL.md"

	// minNameLen and maxNameLen bound `name` after surrounding whitespace
	// is trimmed. Unicode code points, not UTF-16 code units and not bytes.
	// https://agentskills.io/specification#name-field
	// "Must be 1-64 characters".
	// Same section, the allowed set: "unicode lowercase alphanumeric
	// characters (`a-z`, `0-9`) and hyphens (`-`)". Must not start or end
	// with "-" or contain "--", and must match the parent directory name.
	// The parenthetical is the whole set. skills-ref also accepts Unicode
	// letters via str.isalnum() after NFKC
	// (https://github.com/agentskills/agentskills/blob/main/skills-ref/src/skills_ref/validator.py).
	// Claude, Codex, and Cursor/Grok Build all say letters, digits, and
	// hyphens: https://platform.claude.com/docs/en/agents-and-tools/agent-skills/overview
	// https://developers.openai.com/api/docs/guides/tools-skills
	// https://cursor.com/docs/skills
	// The Claude API additionally rejects the reserved words "anthropic"
	// and "claude". Those names stay legal here; the Agent Skills spec
	// does not reserve them.
	minNameLen = 1
	maxNameLen = 64

	// maxDescriptionLen is the maximum for `description`, in Unicode code
	// points of the raw YAML string. A trailing space counts. Trimming is
	// only the non-empty check.
	// https://agentskills.io/specification#description-field
	// "Must be 1-1024 characters". The frontmatter table also says "Non-empty".
	// skills-ref uses Python len() on the raw string, which is this count:
	// one emoji (U+1F600) is one character, two UTF-16 code units, four bytes.
	// https://github.com/agentskills/agentskills/blob/main/skills-ref/src/skills_ref/validator.py
	maxDescriptionLen = 1024

	// minCompatibilityLen and maxCompatibilityLen bound `compatibility`
	// when the field is present. Count is Unicode code points of the raw
	// string, including spaces. A value of three spaces is three characters.
	// https://agentskills.io/specification#compatibility-field
	// "Must be 1-500 characters if provided".
	// Claude Code documents the same 500-character cap and does not act on
	// the field: https://code.claude.com/docs/en/skills
	minCompatibilityLen = 1
	maxCompatibilityLen = 500

	// maxSkillFileBytes is a local guard so a huge SKILL.md is not read
	// into memory. The Agent Skills spec does not cap file size.
	// https://agentskills.io/specification#body-content says the body has
	// "no format restrictions".
	// OpenAI plugin upload rejects an empty body (skill_body_empty,
	// https://developers.openai.com/plugins/deploy/submission-errors).
	// The spec's own minimal example has no body, so an empty body is
	// allowed here.
	maxSkillFileBytes int64 = 1 << 20

	// minDescriptionWords and minDescriptionLen are local thresholds, not
	// spec limits. A description under both is reported as terse. The spec's
	// own poor example, "Helps with PDFs.", has three words:
	// https://agentskills.io/specification#description-field
	minDescriptionWords = 4
	minDescriptionLen   = 40
)

// allowedFields is the closed set in the Agent Skills frontmatter table.
// https://agentskills.io/specification#frontmatter
// skills-ref rejects every other key. Claude Code loads extra keys
// (when_to_use, paths, disable-model-invocation, hooks, and others) and
// ignores keys it does not know, but claude.ai and the Skills API reject
// them: https://code.claude.com/docs/en/skills
// Cursor/Grok Build also documents paths, disable-model-invocation, icon,
// color, and legacy globs (https://cursor.com/docs/skills). Those stay
// unknown here so a skill that passes lint uses only the spec's fields.
//
//	name           required string, minNameLen-maxNameLen
//	description    required string, non-empty, at most maxDescriptionLen
//	license        optional string, no spec maximum ("recommend keeping it short")
//	compatibility  optional string, minCompatibilityLen-maxCompatibilityLen
//	metadata       optional map of string keys to string values
//	               https://agentskills.io/specification#metadata-field
//	allowed-tools  optional space-separated string (experimental)
//	               https://agentskills.io/specification#allowed-tools-field
//	               Claude Code also accepts a comma-separated string or a YAML list.
var allowedFields = map[string]struct{}{
	"name":          {},
	"description":   {},
	"license":       {},
	"compatibility": {},
	"metadata":      {},
	"allowed-tools": {},
}

// vagueNames are whole names that say nothing about the skill. Names that only
// contain one of these words, such as test-runner, are fine. The first group is
// Anthropic's own list of names to avoid:
// https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices#naming-conventions
var vagueNames = map[string]struct{}{
	"helper": {}, "utils": {}, "tools": {}, "documents": {}, "data": {}, "files": {},

	"helpers": {}, "util": {}, "utility": {}, "utilities": {}, "tool": {},
	"document": {}, "file": {}, "misc": {}, "miscellaneous": {}, "stuff": {},
	"general": {}, "common": {}, "skill": {}, "test": {}, "tests": {},
	"temp": {}, "tmp": {}, "untitled": {},
}

// Diagnostic is one lint or harness finding. Any field but Msg may be empty.
// Lint findings always have a Rule, Severity, Hint, and URL. Line and Column
// are 1-based, and zero when the finding is not about a place in a file.
type Diagnostic struct {
	Path  string
	Field string
	Msg   string

	Rule     string
	Severity Severity
	Line     int
	Column   int
	Hint     string
	URL      string
}

// String is the finding on one line, without its hint.
func (d Diagnostic) String() string {
	var b strings.Builder
	if d.Path != "" {
		b.WriteString(d.Path)
		if d.Line > 0 {
			fmt.Fprintf(&b, ":%d", d.Line)
			if d.Column > 0 {
				fmt.Fprintf(&b, ":%d", d.Column)
			}
		}
		b.WriteString(": ")
	}
	if d.Rule != "" {
		fmt.Fprintf(&b, "%s %s: ", d.Severity, d.Rule)
	}
	b.WriteString(d.Text())
	return b.String()
}

// Text is the message with the field it is about, and no location or rule.
func (d Diagnostic) Text() string {
	if d.Field != "" {
		return fmt.Sprintf("field %q: %s", d.Field, d.Msg)
	}
	return d.Msg
}

// Count returns the number of errors and warnings in diags.
func Count(diags []Diagnostic) (errors, warnings int) {
	for _, d := range diags {
		if d.Severity == SeverityWarning {
			warnings++
		} else {
			errors++
		}
	}
	return errors, warnings
}

// skill is one linted skill. name is empty when the frontmatter has no usable
// name.
type skill struct {
	path    string // SKILL.md, or the folder when there is none
	name    string
	namePos position
	diags   []Diagnostic
}

// Lint checks one skill. path is the skill folder or the SKILL.md in it. A
// nested SKILL.md in a subdirectory is not a substitute for one at the folder
// root; Scan is what looks for skills below a directory.
func Lint(path string) []Diagnostic {
	dir, diags := resolveSkillDir(path)
	if diags != nil {
		return diags
	}
	return lintDir(dir).diags
}

// SkillDir returns the absolute folder of the skill at path, which may be the
// folder or the SKILL.md in it. A path that cannot be a skill is returned
// unchanged.
func SkillDir(path string) string {
	dir, diags := resolveSkillDir(path)
	if diags != nil {
		return path
	}
	return dir
}

func resolveSkillDir(path string) (string, []Diagnostic) {
	if strings.TrimSpace(path) == "" {
		return "", pathDiag(path, "path is required", "pass a skill folder, a SKILL.md, or a repository")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", pathDiag(path, "cannot read path: "+err.Error(), "check that the path is valid")
	}
	info, diags := statFollow(abs)
	if diags != nil {
		return "", diags
	}
	if info.IsDir() {
		return abs, nil
	}
	// The name is compared without case so that skill.md gets the specific
	// "case-sensitive" finding from its folder.
	if strings.EqualFold(filepath.Base(abs), SkillFileName) {
		return filepath.Dir(abs), nil
	}
	return "", pathDiag(abs, "not a directory or a SKILL.md file", "pass a skill folder, a SKILL.md, or a repository")
}

func pathDiag(path, msg, hint string) []Diagnostic {
	return []Diagnostic{finding{rule: RulePath, msg: msg, hint: hint}.at(path)}
}

func statFollow(path string) (os.FileInfo, []Diagnostic) {
	const permission = "check that you have permission to read it"
	lst, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, pathDiag(path, "path does not exist", "check the spelling, and the directory you are running from")
		}
		return nil, pathDiag(path, "cannot read path: "+err.Error(), permission)
	}
	if lst.Mode()&os.ModeSymlink != 0 {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, pathDiag(path, "broken symlink", "point the link at a skill folder, or delete it")
			}
			return nil, pathDiag(path, "cannot read path: "+err.Error(), permission)
		}
		return info, nil
	}
	return lst, nil
}

// lintDir checks the skill in dir. The expected name is the folder name the
// caller pointed at. FileInfo.Name after Stat follows symlinks and would be the
// target directory, not the name the skill ships under.
func lintDir(dir string) skill {
	fail := func(path, rule, msg, hint string) skill {
		return skill{path: path, diags: []Diagnostic{finding{rule: rule, msg: msg, hint: hint}.at(path)}}
	}
	const permission = "check that you have permission to read it"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fail(dir, RulePath, "cannot read path: "+err.Error(), permission)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	if msg, hint := checkSkillFileName(names); msg != "" {
		return fail(dir, RuleMissingSkillFile, msg, hint)
	}
	skillPath := filepath.Join(dir, SkillFileName)
	info, err := os.Stat(skillPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fail(skillPath, RuleUnreadableFile, "broken symlink", "point the link at a file, or replace it with a real SKILL.md")
		}
		return fail(skillPath, RuleUnreadableFile, "cannot read file: "+err.Error(), permission)
	}
	if !info.Mode().IsRegular() {
		return fail(skillPath, RuleUnreadableFile, "SKILL.md is not a regular file", "replace it with a Markdown file named SKILL.md")
	}
	if info.Size() > maxSkillFileBytes {
		return fail(skillPath, RuleFileTooLarge, tooLargeMsg(info.Size()), tooLargeHint)
	}
	data, err := os.ReadFile(skillPath)
	if err != nil {
		return fail(skillPath, RuleUnreadableFile, "cannot read file: "+err.Error(), permission)
	}
	return checkSkill(skillPath, filepath.Base(dir), string(data))
}

// checkSkillFileName looks for SKILL.md in a directory listing and returns a
// problem and its hint, or "" when it is there. Opening SKILL.md is not enough: macOS and
// Windows volumes usually fold case, so a skill.md would open there and then
// be missing on Linux.
func checkSkillFileName(names []string) (msg, hint string) {
	wrongCase := ""
	for _, name := range names {
		if name == SkillFileName {
			return "", ""
		}
		if wrongCase == "" && strings.EqualFold(name, SkillFileName) {
			wrongCase = name
		}
	}
	if wrongCase != "" {
		return fmt.Sprintf("missing SKILL.md (found %q; the name is case-sensitive)", wrongCase),
			"rename " + code(wrongCase) + " to `SKILL.md`"
	}
	return "missing SKILL.md", "add a SKILL.md with `name` and `description` frontmatter"
}

const tooLargeHint = "move reference material into separate files under references/"

func tooLargeMsg(n int64) string {
	return fmt.Sprintf("file is too large (%d bytes; limit is %d)", n, maxSkillFileBytes)
}

func checkSkill(skillPath, dirBase, content string) skill {
	sk := skill{path: skillPath}
	report := func(findings ...finding) {
		for _, f := range findings {
			sk.diags = append(sk.diags, f.at(skillPath))
		}
	}
	if int64(len(content)) > maxSkillFileBytes {
		report(finding{rule: RuleFileTooLarge, msg: tooLargeMsg(int64(len(content))), hint: tooLargeHint})
		return sk
	}
	raw, body, err := extractFrontmatter(content)
	if err != nil {
		hint := "start the file with a --- line, then `name` and `description`, then another --- line"
		if err == errUnclosedFrontmatter {
			hint = "add a --- line after the last frontmatter field"
		}
		report(finding{rule: RuleNoFrontmatter, msg: err.Error(), hint: hint, pos: position{1, 1}})
		return sk
	}

	fields, nodes, problems, err := decodeFrontmatter(raw)
	if err != nil {
		f := finding{rule: RuleInvalidFrontmatter, msg: err.Error(), hint: "flatten the nested values", pos: position{1, 1}}
		if yerr, ok := err.(*yamlError); ok {
			f.hint, f.pos = yerr.hint, yerr.pos
		}
		problems = []finding{f}
	} else if len(problems) == 0 {
		problems = validateFields(dirBase, fields, nodes)
		if name, ok := fields["name"].(string); ok {
			sk.name = strings.TrimSpace(name)
			sk.namePos = inFile(nodes["name"].value)
		}
	}
	for _, f := range problems {
		f.pos = inFile(f.pos)
		report(f)
	}

	// The body checks do not depend on the frontmatter being valid.
	// extractFrontmatter ends every line with one newline, so the count is
	// the number of frontmatter lines. Two more are the --- lines.
	report(checkBody(filepath.Dir(skillPath), body, strings.Count(raw, "\n")+3)...)
	return sk
}

// inFile turns a position in the frontmatter YAML into one in SKILL.md, where
// a --- line comes first. A field that is not in the YAML has no position and
// is reported on that --- line.
func inFile(p position) position {
	if p.line == 0 {
		return position{1, 1}
	}
	return position{p.line + 1, max(p.col, 1)}
}

func validateFields(dirBase string, fields map[string]any, nodes map[string]fieldNode) []finding {
	var out []finding
	out = append(out, unknownFields(fields)...)
	out = append(out, validateName(fields, dirBase)...)
	out = append(out, validateDescription(fields)...)
	out = append(out, validateOptionalString(fields, "license")...)
	out = append(out, validateCompatibility(fields)...)
	out = append(out, validateMetadata(fields, nodes)...)
	out = append(out, validateOptionalString(fields, "allowed-tools")...)
	for i, f := range out {
		node := nodes[f.field]
		out[i].pos = node.value
		if f.rule == RuleUnknownField {
			out[i].pos = node.key
		}
		if f.rule == RuleFieldType {
			out[i].hint = typeHint(f.field, fields[f.field], node.raw)
		}
	}
	return out
}

// typeHint says how to make a value a string.
func typeHint(key string, v any, raw string) string {
	switch v := v.(type) {
	case nil:
		return "give " + code(key) + " a value, or delete the line"
	case []any:
		if key == "allowed-tools" {
			return "write the tools as one string separated by spaces, such as `Bash Read`"
		}
		return "replace the list with one string"
	case map[string]any:
		return "replace the nested values with one string"
	default:
		if raw == "" {
			raw = fmt.Sprint(v)
		}
		return fmt.Sprintf("quote %s so that YAML reads it as a string: %s", code(raw), code(key+`: "`+raw+`"`))
	}
}

func unknownFields(fields map[string]any) []finding {
	var keys []string
	for k := range fields {
		if _, ok := allowedFields[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	known := make([]string, 0, len(allowedFields))
	for k := range allowedFields {
		known = append(known, k)
	}
	out := make([]finding, len(keys))
	for i, k := range keys {
		hint := "delete " + code(k) + ", or move it under `metadata`"
		if match := closest(k, known); match != "" {
			hint = "did you mean " + code(match) + "?"
		}
		out[i] = finding{rule: RuleUnknownField, field: k, msg: "is not a known frontmatter field", hint: hint}
	}
	return out
}

func validateName(fields map[string]any, dirBase string) []finding {
	v, ok := fields["name"]
	if !ok {
		return []finding{{rule: RuleEmptyField, field: "name", msg: "is required", hint: "add " + code("name: "+dirBase)}}
	}
	s, ok := v.(string)
	if !ok {
		return []finding{{rule: RuleFieldType, field: "name", msg: fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	// Length and the directory match use the trimmed value. Padding
	// around an otherwise valid name is not a different name.
	// https://agentskills.io/specification#name-field
	// "Must match the parent directory name".
	trimmed := strings.TrimSpace(s)
	n := utf8.RuneCountInString(trimmed)
	if n < minNameLen {
		return []finding{{rule: RuleEmptyField, field: "name", msg: "must be a non-empty string", hint: "set it to the folder name, " + code(dirBase)}}
	}
	formatHint := "use words of a-z and 0-9 joined by single hyphens, such as `pdf-processing`"
	if fixed := slug(trimmed); fixed != "" && fixed != trimmed && n <= maxNameLen {
		formatHint = "rename it to " + code(fixed)
	}
	var out []finding
	badFormat := func(msg, hint string) {
		out = append(out, finding{rule: RuleNameFormat, field: "name", msg: msg, hint: hint})
	}
	if n > maxNameLen {
		badFormat(fmt.Sprintf("must be at most %d characters (got %d)", maxNameLen, n), "shorten the name and rename the folder to match")
	}
	// https://agentskills.io/specification#name-field
	// "Must not start or end with a hyphen (`-`)".
	// "Must not contain consecutive hyphens (`--`)".
	if strings.HasPrefix(trimmed, "-") || strings.HasSuffix(trimmed, "-") {
		badFormat("must not start or end with a hyphen", formatHint)
	}
	if strings.Contains(trimmed, "--") {
		badFormat("must not contain consecutive hyphens", formatHint)
	}
	// Allowed set from the same section: a-z, 0-9, and "-".
	if !asciiNameChars(trimmed) {
		badFormat("must contain only lowercase letters, digits, and hyphens", formatHint)
	}
	if trimmed != dirBase {
		out = append(out, finding{
			rule: RuleNameDirectory, field: "name",
			msg:  fmt.Sprintf("directory name %q must match skill name %q", dirBase, trimmed),
			hint: "rename the folder or change `name` so that both are the same",
		})
	}
	if _, vague := vagueNames[trimmed]; vague {
		out = append(out, finding{
			rule: RuleVagueName, field: "name",
			msg:  fmt.Sprintf("%q does not say what the skill does", trimmed),
			hint: "name the task, such as `pdf-processing` or `analyze-spreadsheets`",
		})
	}
	return out
}

// slug is the closest valid name, or "" when nothing in s is usable.
func slug(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !asciiNameChars(string(r)) || r == '-'
	})
	return strings.Join(words, "-")
}

func asciiNameChars(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-':
		default:
			return false
		}
	}
	return true
}

func validateDescription(fields map[string]any) []finding {
	const example = "say what the skill does and when to use it, such as `Extracts text from PDF files. Use when the user mentions PDFs.`"
	v, ok := fields["description"]
	if !ok {
		return []finding{{rule: RuleEmptyField, field: "description", msg: "is required", hint: example}}
	}
	s, ok := v.(string)
	if !ok {
		return []finding{{rule: RuleFieldType, field: "description", msg: fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	// "Non-empty" (frontmatter table) is the trimmed string. skills-ref
	// uses the same split: strip() for emptiness, len() for the cap.
	if strings.TrimSpace(s) == "" {
		return []finding{{rule: RuleEmptyField, field: "description", msg: "must be a non-empty string", hint: example}}
	}
	// Raw YAML string, in Unicode code points. Not trimmed, not bytes,
	// not UTF-16 code units. https://agentskills.io/specification#description-field
	if n := utf8.RuneCountInString(s); n > maxDescriptionLen {
		return []finding{{
			rule: RuleFieldLength, field: "description",
			msg:  fmt.Sprintf("must be at most %d characters (got %d)", maxDescriptionLen, n),
			hint: "keep what the skill does and when to use it, and move the rest into the body",
		}}
	}
	if terse(s) {
		return []finding{{
			rule: RuleTerseDescription, field: "description",
			msg:  "is too short to tell an agent when to use the skill",
			hint: example,
		}}
	}
	return nil
}

// terse reports a description that is short in both words and characters.
// Scripts such as Chinese, Japanese, and Thai do not put spaces between words,
// so each of their characters counts as a word.
func terse(description string) bool {
	words := len(strings.Fields(description))
	for _, r := range description {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
			words++
		}
	}
	return words < minDescriptionWords && utf8.RuneCountInString(description) < minDescriptionLen
}

// validateOptionalString checks license and allowed-tools when present.
// license has no spec maximum: "We recommend keeping it short"
// (https://agentskills.io/specification#license-field). A blank value
// is not a license name or a bundled file reference.
// allowed-tools is "a space-separated string of tools that are
// pre-approved to run"
// (https://agentskills.io/specification#allowed-tools-field). A blank
// value is not that list. Claude Code also accepts a YAML list; the
// spec requires a string, so a list is rejected.
func validateOptionalString(fields map[string]any, key string) []finding {
	v, ok := fields[key]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return []finding{{rule: RuleFieldType, field: key, msg: fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	if strings.TrimSpace(s) == "" {
		return []finding{{rule: RuleEmptyField, field: key, msg: "must be a non-empty string", hint: "give " + code(key) + " a value, or delete the line"}}
	}
	return nil
}

func validateCompatibility(fields map[string]any) []finding {
	v, ok := fields["compatibility"]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return []finding{{rule: RuleFieldType, field: "compatibility", msg: fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	// Raw Unicode code points, including spaces. The spec's minimum is
	// one character, not one non-whitespace character.
	// https://agentskills.io/specification#compatibility-field
	// "Must be 1-500 characters if provided".
	n := utf8.RuneCountInString(s)
	if n < minCompatibilityLen {
		return []finding{{
			rule: RuleEmptyField, field: "compatibility",
			msg:  fmt.Sprintf("must be at least %d character (got %d)", minCompatibilityLen, n),
			hint: "give `compatibility` a value, or delete the line",
		}}
	}
	if n > maxCompatibilityLen {
		return []finding{{
			rule: RuleFieldLength, field: "compatibility",
			msg:  fmt.Sprintf("must be at most %d characters (got %d)", maxCompatibilityLen, n),
			hint: "list only what the skill needs to run, and move the rest into the body",
		}}
	}
	return nil
}

// validateMetadata checks the optional metadata map.
// https://agentskills.io/specification#metadata-field
// "A map from string keys to string values".
func validateMetadata(fields map[string]any, nodes map[string]fieldNode) []finding {
	v, ok := fields["metadata"]
	if !ok {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return []finding{{
			rule: RuleMetadataValue, field: "metadata",
			msg:  fmt.Sprintf("must be a mapping of strings (got %s)", describeType(v)),
			hint: "put `key: value` lines under `metadata`, or delete it",
		}}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []finding
	for _, k := range keys {
		if _, isString := m[k].(string); !isString {
			field := "metadata." + k
			out = append(out, finding{
				rule: RuleMetadataValue, field: field,
				msg:  fmt.Sprintf("must be a string (got %s)", describeType(m[k])),
				hint: typeHint(k, m[k], nodes[field].raw),
			})
		}
	}
	return out
}

func describeType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "bool"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return "int"
	case float32, float64:
		return "float"
	case []any:
		return "list"
	case map[string]any:
		return "mapping"
	case time.Time:
		return "timestamp"
	default:
		return fmt.Sprintf("%T", v)
	}
}
