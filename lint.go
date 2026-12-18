package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// skillFileName is the manifest required by the Agent Skills
	// directory structure:
	// https://agentskills.io/specification#directory-structure
	// "A skill is a directory containing, at minimum, a SKILL.md file".
	// OpenAI matches that name case-insensitively
	// (https://developers.openai.com/api/docs/guides/tools-skills), but
	// the spec spells it SKILL.md, and any other case fails on Linux.
	skillFileName = "SKILL.md"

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
	// "no format restrictions". Keeping SKILL.md under 500 lines is
	// guidance, not a lint error:
	// https://agentskills.io/specification#progressive-disclosure
	// OpenAI plugin upload rejects an empty body (skill_body_empty,
	// https://developers.openai.com/plugins/deploy/submission-errors).
	// The spec's own minimal example has no body, so an empty body is
	// allowed here.
	maxSkillFileBytes int64 = 1 << 20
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

type diagnostic struct {
	path  string
	field string
	msg   string
}

func (d diagnostic) String() string {
	switch {
	case d.path != "" && d.field != "":
		return fmt.Sprintf("%s: field %q: %s", d.path, d.field, d.msg)
	case d.path != "":
		return fmt.Sprintf("%s: %s", d.path, d.msg)
	case d.field != "":
		return fmt.Sprintf("field %q: %s", d.field, d.msg)
	default:
		return d.msg
	}
}

type fieldMsg struct {
	field string
	msg   string
}

func toDiags(path string, msgs []fieldMsg) []diagnostic {
	out := make([]diagnostic, len(msgs))
	for i, m := range msgs {
		out[i] = diagnostic{path: path, field: m.field, msg: m.msg}
	}
	return out
}

// lint checks one skill folder. path may be the folder itself; a nested
// SKILL.md in a subdirectory is not a substitute for one at the folder root.
func lint(path string) []diagnostic {
	if strings.TrimSpace(path) == "" {
		return []diagnostic{{msg: "path is required"}}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return []diagnostic{{path: path, msg: "cannot read path: " + err.Error()}}
	}
	info, diags := statFollow(abs)
	if diags != nil {
		return diags
	}
	if !info.IsDir() {
		return []diagnostic{{path: abs, msg: "not a directory"}}
	}
	// Use the folder name the caller pointed at. FileInfo.Name after Stat
	// follows symlinks and would be the target directory, not the name the
	// skill ships under.
	return lintDir(abs, filepath.Base(abs))
}

func statFollow(path string) (os.FileInfo, []diagnostic) {
	lst, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, []diagnostic{{path: path, msg: "path does not exist"}}
		}
		return nil, []diagnostic{{path: path, msg: "cannot read path: " + err.Error()}}
	}
	if lst.Mode()&os.ModeSymlink != 0 {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, []diagnostic{{path: path, msg: "broken symlink"}}
			}
			return nil, []diagnostic{{path: path, msg: "cannot read path: " + err.Error()}}
		}
		return info, nil
	}
	return lst, nil
}

func lintDir(dir, dirBase string) []diagnostic {
	skillPath := filepath.Join(dir, skillFileName)
	lst, err := os.Lstat(skillPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []diagnostic{{path: dir, msg: "missing SKILL.md"}}
		}
		return []diagnostic{{path: skillPath, msg: "cannot read file: " + err.Error()}}
	}
	if lst.Mode()&os.ModeSymlink != 0 {
		info, err := os.Stat(skillPath)
		if err != nil {
			if os.IsNotExist(err) {
				return []diagnostic{{path: skillPath, msg: "broken symlink"}}
			}
			return []diagnostic{{path: skillPath, msg: "cannot read file: " + err.Error()}}
		}
		lst = info
	}
	if !lst.Mode().IsRegular() {
		return []diagnostic{{path: skillPath, msg: "SKILL.md is not a regular file"}}
	}
	if lst.Size() > maxSkillFileBytes {
		return []diagnostic{{path: skillPath, msg: tooLargeMsg(lst.Size())}}
	}
	data, err := os.ReadFile(skillPath)
	if err != nil {
		return []diagnostic{{path: skillPath, msg: "cannot read file: " + err.Error()}}
	}
	return validateSkill(skillPath, dirBase, string(data))
}

func tooLargeMsg(n int64) string {
	return fmt.Sprintf("file is too large (%d bytes; limit is %d)", n, maxSkillFileBytes)
}

func validateSkill(skillPath, dirBase, content string) []diagnostic {
	if int64(len(content)) > maxSkillFileBytes {
		return []diagnostic{{path: skillPath, msg: tooLargeMsg(int64(len(content)))}}
	}
	raw, _, err := extractFrontmatter(content)
	if err != nil {
		return []diagnostic{{path: skillPath, msg: err.Error()}}
	}
	fields, problems, err := decodeFrontmatter(raw)
	if err != nil {
		return []diagnostic{{path: skillPath, msg: err.Error()}}
	}
	if len(problems) > 0 {
		return toDiags(skillPath, problems)
	}
	return validateFields(skillPath, dirBase, fields)
}

func validateFields(skillPath, dirBase string, fields map[string]any) []diagnostic {
	var msgs []fieldMsg
	msgs = append(msgs, unknownFields(fields)...)
	msgs = append(msgs, validateName(fields, dirBase)...)
	msgs = append(msgs, validateDescription(fields)...)
	msgs = append(msgs, validateOptionalString(fields, "license")...)
	msgs = append(msgs, validateCompatibility(fields)...)
	msgs = append(msgs, validateMetadata(fields)...)
	msgs = append(msgs, validateOptionalString(fields, "allowed-tools")...)
	return toDiags(skillPath, msgs)
}

func unknownFields(fields map[string]any) []fieldMsg {
	var keys []string
	for k := range fields {
		if _, ok := allowedFields[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	msgs := make([]fieldMsg, len(keys))
	for i, k := range keys {
		msgs[i] = fieldMsg{k, "is not a known frontmatter field"}
	}
	return msgs
}

func validateName(fields map[string]any, dirBase string) []fieldMsg {
	v, ok := fields["name"]
	if !ok {
		return []fieldMsg{{"name", "is required"}}
	}
	s, ok := v.(string)
	if !ok {
		return []fieldMsg{{"name", fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	// Length and the directory match use the trimmed value. Padding
	// around an otherwise valid name is not a different name.
	// https://agentskills.io/specification#name-field
	// "Must match the parent directory name".
	trimmed := strings.TrimSpace(s)
	n := utf8.RuneCountInString(trimmed)
	if n < minNameLen {
		return []fieldMsg{{"name", "must be a non-empty string"}}
	}
	var msgs []fieldMsg
	if n > maxNameLen {
		msgs = append(msgs, fieldMsg{"name", fmt.Sprintf("must be at most %d characters (got %d)", maxNameLen, n)})
	}
	// https://agentskills.io/specification#name-field
	// "Must not start or end with a hyphen (`-`)".
	// "Must not contain consecutive hyphens (`--`)".
	if strings.HasPrefix(trimmed, "-") || strings.HasSuffix(trimmed, "-") {
		msgs = append(msgs, fieldMsg{"name", "must not start or end with a hyphen"})
	}
	if strings.Contains(trimmed, "--") {
		msgs = append(msgs, fieldMsg{"name", "must not contain consecutive hyphens"})
	}
	// Allowed set from the same section: a-z, 0-9, and "-".
	if !asciiNameChars(trimmed) {
		msgs = append(msgs, fieldMsg{"name", "must contain only lowercase letters, digits, and hyphens"})
	}
	if trimmed != dirBase {
		msgs = append(msgs, fieldMsg{"name", fmt.Sprintf("directory name %q must match skill name %q", dirBase, trimmed)})
	}
	return msgs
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

func validateDescription(fields map[string]any) []fieldMsg {
	v, ok := fields["description"]
	if !ok {
		return []fieldMsg{{"description", "is required"}}
	}
	s, ok := v.(string)
	if !ok {
		return []fieldMsg{{"description", fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	// "Non-empty" (frontmatter table) is the trimmed string. skills-ref
	// uses the same split: strip() for emptiness, len() for the cap.
	if strings.TrimSpace(s) == "" {
		return []fieldMsg{{"description", "must be a non-empty string"}}
	}
	// Raw YAML string, in Unicode code points. Not trimmed, not bytes,
	// not UTF-16 code units. https://agentskills.io/specification#description-field
	if n := utf8.RuneCountInString(s); n > maxDescriptionLen {
		return []fieldMsg{{"description", fmt.Sprintf("must be at most %d characters (got %d)", maxDescriptionLen, n)}}
	}
	return nil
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
func validateOptionalString(fields map[string]any, key string) []fieldMsg {
	v, ok := fields[key]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return []fieldMsg{{key, fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	if strings.TrimSpace(s) == "" {
		return []fieldMsg{{key, "must be a non-empty string"}}
	}
	return nil
}

func validateCompatibility(fields map[string]any) []fieldMsg {
	v, ok := fields["compatibility"]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return []fieldMsg{{"compatibility", fmt.Sprintf("must be a string (got %s)", describeType(v))}}
	}
	// Raw Unicode code points, including spaces. The spec's minimum is
	// one character, not one non-whitespace character.
	// https://agentskills.io/specification#compatibility-field
	// "Must be 1-500 characters if provided".
	n := utf8.RuneCountInString(s)
	if n < minCompatibilityLen {
		return []fieldMsg{{"compatibility", fmt.Sprintf("must be at least %d character (got %d)", minCompatibilityLen, n)}}
	}
	if n > maxCompatibilityLen {
		return []fieldMsg{{"compatibility", fmt.Sprintf("must be at most %d characters (got %d)", maxCompatibilityLen, n)}}
	}
	return nil
}

// validateMetadata checks the optional metadata map.
// https://agentskills.io/specification#metadata-field
// "A map from string keys to string values".
func validateMetadata(fields map[string]any) []fieldMsg {
	v, ok := fields["metadata"]
	if !ok {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return []fieldMsg{{"metadata", fmt.Sprintf("must be a mapping of strings (got %s)", describeType(v))}}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var msgs []fieldMsg
	for _, k := range keys {
		if _, isString := m[k].(string); !isString {
			msgs = append(msgs, fieldMsg{
				"metadata." + k,
				fmt.Sprintf("must be a string (got %s)", describeType(m[k])),
			})
		}
	}
	return msgs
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
