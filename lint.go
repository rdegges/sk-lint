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
	skillFileName = "SKILL.md"

	// Limits from the Agent Skills specification.
	maxNameLen          = 64
	maxDescriptionLen   = 1024
	maxCompatibilityLen = 500

	// SKILL.md is instructions plus a bit of frontmatter, not a data file.
	maxSkillFileBytes int64 = 1 << 20
)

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
	// The name that has to match the folder is the trimmed value. Padding
	// around an otherwise valid name is not a different name.
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return []fieldMsg{{"name", "must be a non-empty string"}}
	}
	var msgs []fieldMsg
	if n := utf8.RuneCountInString(trimmed); n > maxNameLen {
		msgs = append(msgs, fieldMsg{"name", fmt.Sprintf("must be at most %d characters (got %d)", maxNameLen, n)})
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasSuffix(trimmed, "-") {
		msgs = append(msgs, fieldMsg{"name", "must not start or end with a hyphen"})
	}
	if strings.Contains(trimmed, "--") {
		msgs = append(msgs, fieldMsg{"name", "must not contain consecutive hyphens"})
	}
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
	if strings.TrimSpace(s) == "" {
		return []fieldMsg{{"description", "must be a non-empty string"}}
	}
	// Length is the raw YAML string, in characters, not bytes.
	if n := utf8.RuneCountInString(s); n > maxDescriptionLen {
		return []fieldMsg{{"description", fmt.Sprintf("must be at most %d characters (got %d)", maxDescriptionLen, n)}}
	}
	return nil
}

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
	if strings.TrimSpace(s) == "" {
		return []fieldMsg{{"compatibility", "must be a non-empty string"}}
	}
	if n := utf8.RuneCountInString(s); n > maxCompatibilityLen {
		return []fieldMsg{{"compatibility", fmt.Sprintf("must be at most %d characters (got %d)", maxCompatibilityLen, n)}}
	}
	return nil
}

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
