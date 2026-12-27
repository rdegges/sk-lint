package lint

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxBodyLines is the spec's guidance: "Keep your main SKILL.md under 500
// lines". https://agentskills.io/specification#progressive-disclosure
const maxBodyLines = 500

var (
	// inlineLink matches the end of [label](target "title"). Matching from
	// the closing bracket also finds an image used as a link label.
	inlineLink = regexp.MustCompile(`\]\(\s*(<[^<>]*>|[^\s()<>]*(?:\([^\s()]*\)[^\s()<>]*)*)(?:\s+(?:"[^"]*"|'[^']*'|\([^()]*\)))?\s*\)`)
	// linkDefinition matches [label]: target. A label that starts with ^ is a
	// footnote, whose text is not a target.
	linkDefinition = regexp.MustCompile(`^[ >]*\[[^\]^][^\]]*\]:\s*(<[^<>]*>|\S+)\s*(?:["'(].*)?$`)

	urlScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

	// fileMention matches a path into one of the spec's optional directories.
	// It has to start the word, so that my-app/scripts/x.sh is left alone.
	fileMention = regexp.MustCompile("(?:^|[\\s\"'`(\\[<=*_|])((?:\\./)?(?:scripts|references|assets)/[A-Za-z0-9._/-]+)")
	hasFileExt  = regexp.MustCompile(`[^/.]\.[A-Za-z0-9]+$`)

	markdownEscape = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
)

// checkBody runs the Markdown checks. dir is the skill folder and firstLine is
// the line of SKILL.md that the body starts on.
func checkBody(dir, body string, firstLine int) []finding {
	var lines []string
	for rest := body; rest != ""; {
		var line string
		line, rest, _ = splitLine(rest)
		lines = append(lines, line)
	}

	var out []finding
	files := fileIndex{dir: dir, names: map[string][]string{}}
	seen := map[string]bool{}
	parsed := parseMarkdown(lines)

	// Links go first, so that a target which is also mentioned as a path is
	// only reported as a broken link.
	for i, line := range parsed {
		for _, m := range linkTargets(line.prose) {
			target, ok := localTarget(m.text)
			if !ok || seen[target] {
				continue
			}
			seen[target] = true
			if exists, hint := files.check(target); !exists {
				out = append(out, finding{
					rule: RuleBrokenLink,
					msg:  fmt.Sprintf("link target %q does not exist in the skill directory", target),
					hint: hint,
					pos:  position{firstLine + i, column(lines[i], m.start)},
				})
			}
		}
	}
	for i, line := range parsed {
		for _, m := range fileMention.FindAllStringSubmatchIndex(line.text, -1) {
			// A path that runs into a placeholder, such as
			// scripts/<name>.py or references/{topic}.md, is not a file.
			if m[3] < len(line.text) && strings.ContainsRune("<{$", rune(line.text[m[3]])) {
				continue
			}
			target := strings.TrimRight(line.text[m[2]:m[3]], ".-/_")
			if !hasFileExt.MatchString(target) || strings.Contains(target, "...") {
				continue
			}
			target = path.Clean(target)
			if seen[target] {
				continue
			}
			seen[target] = true
			if exists, hint := files.check(target); !exists {
				out = append(out, finding{
					rule: RuleMissingFile,
					msg:  fmt.Sprintf("%q is mentioned but does not exist in the skill directory", target),
					hint: hint,
					pos:  position{firstLine + i, column(lines[i], m[2])},
				})
			}
		}
	}
	if len(lines) > maxBodyLines {
		out = append(out, finding{
			rule: RuleBodyLength,
			msg:  fmt.Sprintf("body is %d lines long (the spec recommends staying under %d)", len(lines), maxBodyLines),
			hint: "move detailed reference material into files under references/ and link to them",
			pos:  position{firstLine + maxBodyLines, 1},
		})
	}
	return out
}

func column(line string, offset int) int {
	return utf8.RuneCountInString(line[:offset]) + 1
}

type textMatch struct {
	text  string
	start int
}

func linkTargets(line string) []textMatch {
	var out []textMatch
	for _, m := range inlineLink.FindAllStringSubmatchIndex(line, -1) {
		if m[0] > 0 && line[m[0]-1] == '\\' {
			continue
		}
		out = append(out, textMatch{line[m[2]:m[3]], m[2]})
	}
	if m := linkDefinition.FindStringSubmatchIndex(line); m != nil {
		out = append(out, textMatch{line[m[2]:m[3]], m[2]})
	}
	return out
}

// localTarget turns a link target into a clean relative path. ok is false for
// URLs, anchors, absolute paths, and templates.
func localTarget(target string) (string, bool) {
	if strings.HasPrefix(target, "<") {
		target = strings.Trim(target, "<>")
	}
	target = markdownEscape.ReplaceAllString(target, "$1")
	if urlScheme.MatchString(target) || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "~") {
		return "", false
	}
	if strings.ContainsAny(target, "{}<>$*") || strings.Contains(target, "...") {
		return "", false
	}
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	if decoded, err := url.PathUnescape(target); err == nil {
		target = decoded
	}
	if strings.TrimSpace(target) == "" || strings.ContainsRune(target, 0) {
		return "", false
	}
	return path.Clean(target), true
}

// fileIndex answers whether a file exists, comparing names exactly. os.Stat
// would accept the wrong case on macOS and Windows, and the same skill would
// then be broken on Linux.
type fileIndex struct {
	dir   string
	names map[string][]string // directory to the names in it
}

func (x fileIndex) check(target string) (exists bool, hint string) {
	const create = "create the file, or fix the path (it is relative to the skill directory)"
	full := filepath.Join(x.dir, filepath.FromSlash(target))
	if target == "." || target == ".." || strings.HasPrefix(target, "../") {
		_, err := os.Stat(full)
		return !os.IsNotExist(err), create
	}
	cur := x.dir
	parts := strings.Split(target, "/")
	for i, part := range parts {
		names, err := x.list(cur)
		if err != nil {
			// An unreadable directory does not prove that the file is missing.
			return !os.IsNotExist(err) && !isFile(cur), create
		}
		found := false
		for _, name := range names {
			if name == part {
				found = true
				break
			}
		}
		if !found {
			if match := closest(part, names); match != "" {
				parts[i] = match
				if _, err := os.Stat(filepath.Join(x.dir, filepath.Join(parts...))); err == nil {
					return false, "did you mean " + code(strings.Join(parts, "/")) + "?"
				}
			}
			return false, create
		}
		cur = filepath.Join(cur, part)
	}
	// A symlink can be listed and still point nowhere.
	_, err := os.Stat(full)
	return !os.IsNotExist(err), create
}

func (x fileIndex) list(dir string) ([]string, error) {
	if names, ok := x.names[dir]; ok {
		return names, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	x.names[dir] = names
	return names, nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// markdownLine is one body line with the parts that are not read blanked out.
// Blanking keeps every byte offset, so a match can be located in the original.
type markdownLine struct {
	text  string // without HTML comments; code is kept
	prose string // also without code spans and fenced code blocks
}

// parseMarkdown knows just enough Markdown to tell prose from code and
// comments. Links in code are examples, but a script path in a code block is
// usually a command the agent will run.
func parseMarkdown(lines []string) []markdownLine {
	out := make([]markdownLine, len(lines))
	fence := ""
	inComment := false
	for i, line := range lines {
		if !inComment {
			marker, info := fenceMarker(line)
			if fence != "" {
				if marker != "" && marker[0] == fence[0] && len(marker) >= len(fence) && strings.TrimSpace(info) == "" {
					fence = ""
				} else {
					out[i].text = line
				}
				continue
			}
			if marker != "" && !(marker[0] == '`' && strings.Contains(info, "`")) {
				fence = marker
				continue
			}
		}
		out[i], inComment = maskLine(line, inComment)
	}
	return out
}

// fenceMarker returns the run of backticks or tildes that opens or closes a
// code block, and what follows it. Any indent is accepted, because a block in a
// list item is indented by the width of the list marker.
func fenceMarker(line string) (marker, info string) {
	line = strings.TrimLeft(line, " \t>")
	for _, c := range []string{"`", "~"} {
		if n := len(line) - len(strings.TrimLeft(line, c)); n >= 3 {
			return line[:n], line[n:]
		}
	}
	return "", ""
}

func maskLine(line string, inComment bool) (markdownLine, bool) {
	text, prose := []byte(line), []byte(line)
	blank := func(b []byte, from, to int) {
		for i := from; i < to; i++ {
			b[i] = ' '
		}
	}
	for i := 0; i < len(line); {
		if inComment {
			end := strings.Index(line[i:], "-->")
			stop := len(line)
			if end >= 0 {
				stop = i + end + len("-->")
				inComment = false
			}
			blank(text, i, stop)
			blank(prose, i, stop)
			i = stop
			continue
		}
		switch {
		case strings.HasPrefix(line[i:], "<!--"):
			inComment = true
		case line[i] == '\\':
			i += 2
		case line[i] == '`':
			run := len(line[i:]) - len(strings.TrimLeft(line[i:], "`"))
			if end := closingBackticks(line[i+run:], run); end >= 0 {
				blank(prose, i, i+run+end+run)
				i += run + end
			}
			i += run
		default:
			i++
		}
	}
	return markdownLine{string(text), string(prose)}, inComment
}

// closingBackticks finds a run of exactly n backticks in s.
func closingBackticks(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		if run == n {
			return i
		}
		i += run
	}
	return -1
}
