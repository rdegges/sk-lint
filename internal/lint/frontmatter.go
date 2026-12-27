package lint

import (
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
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

// yamlError is a frontmatter failure at a known place in the raw YAML.
type yamlError struct {
	msg  string
	hint string
	pos  position
}

func (e *yamlError) Error() string { return e.msg }

// fieldNode is where one field sits in the raw YAML.
type fieldNode struct {
	key   position
	value position
	// raw is the source text of a plain scalar, such as 1.0 for a float that
	// prints as 1.
	raw string
}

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
// nodes holds the position of each field, with metadata entries under
// "metadata.<key>". Lines count from the start of raw.
// problems are structural issues that name a field (duplicate keys).
// err is a single failure that prevents field validation (syntax, shape, depth).
func decodeFrontmatter(raw string) (fields map[string]any, nodes map[string]fieldNode, problems []finding, err error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil, nil, nil
	}
	if frontmatterTooDeep(raw) {
		return nil, nil, nil, errFrontmatterTooDeep
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if err == io.EOF {
			return map[string]any{}, nil, nil, nil
		}
		return nil, nil, nil, malformedYAML(raw, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		return nil, nil, nil, &yamlError{
			msg:  "frontmatter contains multiple YAML documents",
			hint: "keep one YAML document between the --- lines",
			pos:  nodePos(&extra),
		}
	} else if err != io.EOF {
		return nil, nil, nil, malformedYAML(raw, err)
	}

	root := documentRoot(&doc)
	if root == nil || (root.Kind == yaml.ScalarNode && root.Tag == "!!null") {
		return map[string]any{}, nil, nil, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, nil, nil, &yamlError{
			msg:  "frontmatter must be a YAML mapping",
			hint: "write the frontmatter as `key: value` lines",
			pos:  nodePos(root),
		}
	}
	if key := nonStringKey(root); key != nil {
		return nil, nil, nil, &yamlError{
			msg:  "frontmatter keys must be strings",
			hint: "use a plain word as the key, or put quotes around it",
			pos:  nodePos(key),
		}
	}
	nodes = fieldNodes(root)
	if dups := duplicateFields(root); len(dups) > 0 {
		return nil, nodes, dups, nil
	}
	if err := root.Decode(&fields); err != nil {
		return nil, nil, nil, malformedYAML(raw, err)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	return fields, nodes, nil, nil
}

var yamlErrorLine = regexp.MustCompile(`^(?:yaml: )?(?:unmarshal errors: )?line (\d+): `)

// yaml.v3 counts lines from zero in parser errors and from one in scanner
// errors. These are the parser's messages.
var yamlParserError = regexp.MustCompile(`^did not find expected (?:key|node content|'-' indicator|',' or|<)`)

// malformedYAML moves the line number out of a yaml.v3 message. It counts from
// the top of the YAML, so it would contradict the finding's own location.
func malformedYAML(raw string, err error) error {
	msg := oneLine(err)
	line := 1
	if m := yamlErrorLine.FindStringSubmatch(msg); m != nil {
		line, _ = strconv.Atoi(m[1])
		msg = msg[len(m[0]):]
		if yamlParserError.MatchString(msg) {
			line++
		}
	}
	line = min(max(line, 1), max(strings.Count(raw, "\n"), 1))
	return &yamlError{
		msg:  "malformed YAML in frontmatter: " + strings.TrimPrefix(msg, "yaml: "),
		hint: "check the indentation, and put quotes around a value that contains `: `, `#`, or brackets",
		pos:  position{line, 1},
	}
}

func nodePos(n *yaml.Node) position {
	return position{n.Line, n.Column}
}

// fieldNodes records where each top-level field and metadata entry is. The
// first occurrence of a duplicated key wins.
func fieldNodes(root *yaml.Node) map[string]fieldNode {
	nodes := map[string]fieldNode{}
	var walk func(n *yaml.Node, prefix string)
	walk = func(n *yaml.Node, prefix string) {
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, value := concrete(n.Content[i]), concrete(n.Content[i+1])
			if key == nil || value == nil || key.Tag == "!!merge" {
				continue
			}
			name := prefix + key.Value
			if _, ok := nodes[name]; ok {
				continue
			}
			// An alias is reported where it is used, not where it points.
			node := fieldNode{key: nodePos(n.Content[i]), value: nodePos(n.Content[i+1])}
			if value.Kind == yaml.ScalarNode {
				node.raw = value.Value
			}
			nodes[name] = node
			if prefix == "" && key.Value == "metadata" && value.Kind == yaml.MappingNode {
				walk(value, "metadata.")
			}
		}
	}
	walk(root, "")
	return nodes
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

// nonStringKey returns the first key of the frontmatter, or of its metadata
// map, that is not a string.
func nonStringKey(root *yaml.Node) *yaml.Node {
	if bad := badKey(root); bad != nil {
		return bad
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if k := concrete(root.Content[i]); k == nil || k.Value != "metadata" {
			continue
		}
		// One level only. An alias can make metadata contain itself.
		if child := concrete(root.Content[i+1]); child != nil && child.Kind == yaml.MappingNode {
			if bad := badKey(child); bad != nil {
				return bad
			}
		}
	}
	return nil
}

func badKey(n *yaml.Node) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := concrete(n.Content[i])
		if k == nil || k.Tag == "!!merge" {
			continue
		}
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
			return n.Content[i]
		}
	}
	return nil
}

// duplicateFields reports each repeated key once, at its second occurrence.
func duplicateFields(root *yaml.Node) []finding {
	out := dupInMapping(root, "")
	sort.Slice(out, func(i, j int) bool { return out[i].field < out[j].field })
	return out
}

func dupInMapping(n *yaml.Node, prefix string) []finding {
	seen := map[string]int{}
	var out []finding
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := concrete(n.Content[i])
		if k == nil || k.Tag == "!!merge" || k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
			continue
		}
		seen[k.Value]++
		if seen[k.Value] == 2 {
			out = append(out, finding{
				rule: RuleDuplicateField, field: prefix + k.Value, msg: "is duplicated",
				hint: "keep one " + code(k.Value) + " line and delete the others",
				pos:  nodePos(n.Content[i]),
			})
		}
		if prefix == "" && k.Value == "metadata" {
			child := concrete(n.Content[i+1])
			if child != nil && child.Kind == yaml.MappingNode {
				out = append(out, dupInMapping(child, "metadata.")...)
			}
		}
	}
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
