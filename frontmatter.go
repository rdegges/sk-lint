package main

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxFrontmatterDepth is a local parser guard, not an Agent Skills limit.
// The spec does not cap YAML nesting
// (https://agentskills.io/specification#frontmatter). Frontmatter deeper
// than this (more than 40 nested braces or brackets, or an indent past
// 80 columns — is rejected so the YAML decoder cannot recurse without
// bound. See frontmatterTooDeep.
const maxFrontmatterDepth = 40

var (
	errMissingFrontmatter  = errors.New("missing YAML frontmatter (file must start with ---)")
	errUnclosedFrontmatter = errors.New("frontmatter is not closed (missing closing ---)")
	errFrontmatterTooDeep  = errors.New("frontmatter is too deeply nested")
)

// extractFrontmatter splits a SKILL.md into YAML frontmatter and body.
// The closing delimiter is a line that is "---", optionally with trailing
// spaces, tabs, or a YAML comment ("--- # end"). A "---" inside a line, or
// an indented "---" in a block scalar, does not close the frontmatter.
// Line endings may be LF, CRLF, or CR. A single leading UTF-8 BOM is ignored.
func extractFrontmatter(content string) (frontmatter string, body string, err error) {
	content = strings.TrimPrefix(content, "\uFEFF")
	line, rest, foundNL := splitLine(content)
	if !isDelim(line) {
		return "", "", errMissingFrontmatter
	}
	if !foundNL {
		return "", "", errUnclosedFrontmatter
	}
	var b strings.Builder
	for {
		if rest == "" {
			return "", "", errUnclosedFrontmatter
		}
		line, next, foundNL := splitLine(rest)
		if isDelim(line) {
			return b.String(), next, nil
		}
		if !foundNL {
			return "", "", errUnclosedFrontmatter
		}
		b.WriteString(line)
		b.WriteByte('\n')
		rest = next
	}
}

// isDelim reports whether line closes or opens frontmatter.
// "---", "---   ", and "--- # comment" count. "----" and "---comment" do not.
func isDelim(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	if trimmed == "---" {
		return true
	}
	if !strings.HasPrefix(trimmed, "---") {
		return false
	}
	rest := trimmed[3:]
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return false
	}
	rest = strings.TrimLeft(rest, " \t")
	return strings.HasPrefix(rest, "#")
}

func splitLine(s string) (line, rest string, foundNL bool) {
	if s == "" {
		return "", "", false
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n':
			return s[:i], s[i+1:], true
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				return s[:i], s[i+2:], true
			}
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

// decodeFrontmatter parses frontmatter YAML into a field map.
// problems are structural issues that name a field (duplicate keys).
// err is a single failure that prevents field validation (syntax, shape, depth).
func decodeFrontmatter(raw string) (map[string]any, []fieldMsg, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil, nil
	}
	if frontmatterTooDeep(raw) {
		return nil, nil, errFrontmatterTooDeep
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if err == io.EOF {
			return map[string]any{}, nil, nil
		}
		return nil, nil, fmt.Errorf("malformed YAML in frontmatter: %s", oneLine(err))
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		return nil, nil, errors.New("frontmatter contains multiple YAML documents")
	} else if err != io.EOF {
		return nil, nil, fmt.Errorf("malformed YAML in frontmatter: %s", oneLine(err))
	}

	root := documentRoot(&doc)
	if root == nil || (root.Kind == yaml.ScalarNode && root.Tag == "!!null") {
		return map[string]any{}, nil, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, nil, errors.New("frontmatter must be a YAML mapping")
	}
	if hasNonStringKey(root) {
		return nil, nil, errors.New("frontmatter keys must be strings")
	}
	if dups := duplicateFields(root); len(dups) > 0 {
		msgs := make([]fieldMsg, len(dups))
		for i, field := range dups {
			msgs[i] = fieldMsg{field, "is duplicated"}
		}
		return nil, msgs, nil
	}
	var fields map[string]any
	if err := root.Decode(&fields); err != nil {
		return nil, nil, fmt.Errorf("malformed YAML in frontmatter: %s", oneLine(err))
	}
	if fields == nil {
		fields = map[string]any{}
	}
	return fields, nil, nil
}

func documentRoot(n *yaml.Node) *yaml.Node {
	if n != nil && n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		return n.Content[0]
	}
	return n
}

func concrete(n *yaml.Node) *yaml.Node {
	for hops := 0; n != nil && n.Kind == yaml.AliasNode && hops < 16; hops++ {
		n = n.Alias
	}
	return n
}

func hasNonStringKey(n *yaml.Node) bool {
	n = concrete(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := concrete(n.Content[i])
		if k == nil || k.Tag == "!!merge" {
			continue
		}
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
			return true
		}
		if k.Value == "metadata" {
			child := concrete(n.Content[i+1])
			if child != nil && child.Kind == yaml.MappingNode && hasNonStringKey(child) {
				return true
			}
		}
	}
	return false
}

func duplicateFields(n *yaml.Node) []string {
	n = concrete(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	out := dupInMapping(n, "")
	sort.Strings(out)
	return out
}

func dupInMapping(n *yaml.Node, prefix string) []string {
	seen := map[string]struct{}{}
	dupSet := map[string]struct{}{}
	var nested []string
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := concrete(n.Content[i])
		if k == nil || k.Tag == "!!merge" || k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
			continue
		}
		full := k.Value
		if prefix != "" {
			full = prefix + "." + k.Value
		}
		if _, ok := seen[k.Value]; ok {
			dupSet[full] = struct{}{}
		}
		seen[k.Value] = struct{}{}
		if prefix == "" && k.Value == "metadata" {
			child := concrete(n.Content[i+1])
			if child != nil && child.Kind == yaml.MappingNode {
				nested = append(nested, dupInMapping(child, "metadata")...)
			}
		}
	}
	out := make([]string, 0, len(dupSet)+len(nested))
	for field := range dupSet {
		out = append(out, field)
	}
	out = append(out, nested...)
	return out
}

// frontmatterTooDeep rejects inputs that would blow the YAML parser's stack
// or expand into a huge tree. Quoted strings are not counted, so a
// description may mention braces freely.
func frontmatterTooDeep(raw string) bool {
	brace := 0
	indent := 0
	lineStart := true
	inSingle := false
	inDouble := false
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if c == '\'' {
				if i+1 < len(raw) && raw[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		if lineStart {
			if c == ' ' || c == '\t' {
				indent++
				if indent > maxFrontmatterDepth*2 {
					return true
				}
				continue
			}
			lineStart = false
			indent = 0
		}
		switch c {
		case '\n':
			lineStart = true
			indent = 0
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '{', '[':
			brace++
			if brace > maxFrontmatterDepth {
				return true
			}
		case '}', ']':
			if brace > 0 {
				brace--
			}
		}
	}
	return false
}

func oneLine(err error) string {
	return strings.Join(strings.Fields(err.Error()), " ")
}
