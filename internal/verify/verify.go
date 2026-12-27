package verify

import (
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/rdegges/sk-lint/internal/lint"
	"github.com/rdegges/sk-lint/internal/report"
)

const verifyUsage = "usage: sk-lint verify --harness <name> <path>"

// verifyOpts are the Layer 2 flags that every harness can see.
// live is off by default so verification stays deterministic and does not
// need a paid model call or an API key.
type verifyOpts struct {
	live bool
}

// verifyRequest is a parsed `sk-lint verify` command line.
type verifyRequest struct {
	path     string
	names    []string
	opt      verifyOpts
	named    map[string]bool // passed to --harness by name, not through "all"
	required map[string]bool // passed to --require, with "all" expanded
}

// fails reports whether a harness status makes the whole run exit non-zero.
// A harness that --harness all merely looked for may be absent. One the user
// named may not, and one passed to --require has to be loaded.
func (r verifyRequest) fails(result verifyResult) bool {
	switch result.Status {
	case statusLoaded:
		return false
	case statusNotInstalled:
		return r.named[result.Harness] || r.required[result.Harness]
	case statusNotVerified:
		return r.required[result.Harness]
	default:
		return true
	}
}

// harnessStatus is what one harness run established about the skill.
type harnessStatus string

const (
	// statusLoaded means the harness itself reported the skill.
	statusLoaded harnessStatus = "loaded"
	// statusFailed means the harness did not accept the skill, or a check
	// that should have worked broke.
	statusFailed harnessStatus = "failed"
	// statusNotVerified means the harness ran but offers no way to ask
	// whether the skill loaded.
	statusNotVerified harnessStatus = "not verified"
	// statusNotInstalled means the harness CLI was not found.
	statusNotInstalled harnessStatus = "not installed"
)

// verifyResult is one harness run. Findings are printed the same way lint
// diagnostics are printed. Version is the harness CLI version when the
// binary reports one. Notes never change the status.
type verifyResult struct {
	Harness  string
	Status   harnessStatus
	Version  string
	Findings []lint.Diagnostic
	Notes    []lint.Diagnostic
}

// harness is one live coding-agent checker. Adding Cursor, Codex, OpenCode,
// or another harness is a new implementation plus a registerHarness call.
type harness interface {
	Name() string
	Verify(skillDir string, opt verifyOpts) verifyResult
}

var harnessRegistry = map[string]harness{}

func registerHarness(h harness) {
	name := strings.ToLower(strings.TrimSpace(h.Name()))
	if name == "" {
		panic("harness name is empty")
	}
	if _, exists := harnessRegistry[name]; exists {
		panic("duplicate harness " + name)
	}
	harnessRegistry[name] = h
}

func init() {
	registerHarness(claudeHarness{})
}

func knownHarnessNames() []string {
	names := make([]string, 0, len(harnessRegistry))
	for name := range harnessRegistry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func lookupHarness(name string) (harness, bool) {
	h, ok := harnessRegistry[strings.ToLower(strings.TrimSpace(name))]
	return h, ok
}

// Run executes Layer 2 verification for the arguments after `sk-lint verify`.
// Help handling stays in main so the top-level usage text is printed there.
func Run(args []string, stdout, stderr io.Writer) int {
	req, errMsg := parseVerifyArgs(args)
	if errMsg != "" {
		fmt.Fprintln(stderr, errMsg)
		return 2
	}

	diags := lint.Lint(req.path)
	// A path that is not a skill folder cannot be staged into a harness.
	// Other lint failures still go through Layer 2 so harness-specific
	// findings are visible.
	if notASkillPath(diags) {
		report.Findings(stderr, diags)
		return 1
	}
	// Warnings do not fail the run, so they stay off stderr like every other
	// line of a passing verify.
	abs := lint.SkillDir(req.path)
	errs, _ := lint.Count(diags)
	failed := errs > 0
	if failed {
		report.Findings(stderr, diags)
	} else {
		report.Findings(stdout, diags)
		fmt.Fprintf(stdout, "%s: ok\n", abs)
	}

	for _, name := range req.names {
		h, ok := lookupHarness(name)
		if !ok {
			fmt.Fprintln(stderr, unknownHarness(name))
			return 2
		}
		result := h.Verify(abs, req.opt)
		if req.fails(result) {
			failed = true
			printVerifyResult(stderr, result, req.required[name])
		} else {
			printVerifyResult(stdout, result, false)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func notASkillPath(diags []lint.Diagnostic) bool {
	for _, d := range diags {
		if d.Rule == lint.RulePath {
			return true
		}
	}
	return false
}

func printVerifyResult(w io.Writer, result verifyResult, required bool) {
	label := result.Harness
	if result.Version != "" {
		label = result.Harness + " " + result.Version
	}
	fmt.Fprintf(w, "%s: %s\n", label, result.Status)
	if required {
		fmt.Fprintf(w, "--require needs %s to be loaded\n", result.Harness)
	}
	for _, d := range result.Findings {
		fmt.Fprintln(w, d.String())
	}
	for _, d := range result.Notes {
		fmt.Fprintf(w, "note: %s\n", d.String())
	}
}

func parseVerifyArgs(args []string) (verifyRequest, string) {
	var req verifyRequest
	var harnesses, required []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		flag, value, hasValue := strings.Cut(arg, "=")
		switch {
		case arg == "--live":
			req.opt.live = true
		case flag == "--harness" || flag == "--require":
			if !hasValue {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
					return verifyRequest{}, missingValue(flag)
				}
				i++
				value = args[i]
			}
			list := splitHarnessList(value)
			if len(list) == 0 {
				return verifyRequest{}, missingValue(flag)
			}
			if flag == "--harness" {
				harnesses = append(harnesses, list...)
			} else {
				required = append(required, list...)
			}
		case arg == "-h" || arg == "--help" || arg == "help":
			return verifyRequest{}, verifyUsage
		case strings.HasPrefix(arg, "-"):
			return verifyRequest{}, fmt.Sprintf("unknown verify flag %q\n%s", arg, verifyUsage)
		case strings.TrimSpace(arg) == "":
			return verifyRequest{}, verifyUsage
		default:
			if req.path != "" {
				return verifyRequest{}, verifyUsage
			}
			req.path = arg
		}
	}
	if req.path == "" || len(harnesses) == 0 {
		return verifyRequest{}, verifyUsage
	}
	var errMsg string
	if req.names, errMsg = resolveHarnessNames(harnesses); errMsg != "" {
		return verifyRequest{}, errMsg
	}
	req.named = map[string]bool{}
	for _, name := range harnesses {
		if name != "all" {
			req.named[name] = true
		}
	}
	if req.required, errMsg = resolveRequired(required, req.names); errMsg != "" {
		return verifyRequest{}, errMsg
	}
	return req, ""
}

func missingValue(flag string) string {
	return fmt.Sprintf("%s needs a harness name or all\n%s", flag, verifyUsage)
}

// resolveRequired expands "all" to the harnesses this run was asked for, not
// to every harness sk-lint knows.
func resolveRequired(raw, requested []string) (map[string]bool, string) {
	required := map[string]bool{}
	for _, name := range raw {
		if name == "all" {
			for _, r := range requested {
				required[r] = true
			}
			continue
		}
		if _, ok := lookupHarness(name); !ok {
			return nil, unknownHarness(name)
		}
		if !slices.Contains(requested, name) {
			return nil, fmt.Sprintf("--require %s needs --harness %s or --harness all", name, name)
		}
		required[name] = true
	}
	return required, ""
}

func unknownHarness(name string) string {
	return fmt.Sprintf("unknown harness %q\nknown harnesses: %s", name, strings.Join(knownHarnessNames(), ", "))
}

func splitHarnessList(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func resolveHarnessNames(raw []string) ([]string, string) {
	seen := map[string]struct{}{}
	var names []string
	add := func(name string) {
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	for _, name := range raw {
		if name == "all" {
			for _, known := range knownHarnessNames() {
				add(known)
			}
			continue
		}
		if _, ok := lookupHarness(name); !ok {
			return nil, unknownHarness(name)
		}
		add(name)
	}
	if len(names) == 0 {
		return nil, verifyUsage
	}
	return names, ""
}

func notInstalledResult(name, msg string) verifyResult {
	return verifyResult{
		Harness:  name,
		Status:   statusNotInstalled,
		Findings: []lint.Diagnostic{{Msg: msg}},
	}
}

func failResult(name, version, msg string) verifyResult {
	return verifyResult{
		Harness:  name,
		Status:   statusFailed,
		Version:  version,
		Findings: []lint.Diagnostic{{Msg: msg}},
	}
}

func failFindings(name, version string, findings []lint.Diagnostic) verifyResult {
	if len(findings) == 0 {
		findings = []lint.Diagnostic{{Msg: "verification failed"}}
	}
	return verifyResult{
		Harness:  name,
		Status:   statusFailed,
		Version:  version,
		Findings: findings,
	}
}

// liveListMarker matches the bullet or number a model may put before a name.
var liveListMarker = regexp.MustCompile(`^(?:[-*+•]|\d+[.)])\s+`)

// liveReplyListsSkill reports whether a line of a model's reply is exactly one
// of ids, ignoring list markers and Markdown quoting. The prompt asks for one
// name per line. Searching the whole reply would match a skill named "lint"
// inside some other skill's name, or a skill named "skills" in a sentence.
func liveReplyListsSkill(reply string, ids ...string) bool {
	for _, line := range strings.Split(reply, "\n") {
		line = liveListMarker.ReplaceAllString(strings.TrimSpace(line), "")
		if slices.Contains(ids, strings.Trim(line, " \t\"'`*")) {
			return true
		}
	}
	return false
}

func skillFolderName(skillDir string) string {
	return filepath.Base(skillDir)
}
