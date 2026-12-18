package verify

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rdegges/sk-lint/internal/lint"
)

const verifyUsage = "usage: sk-lint verify --harness <name> <path>"

// verifyOpts are the Layer 2 flags that every harness can see.
// live is off by default so verification stays deterministic and does not
// need a paid model call or an API key.
type verifyOpts struct {
	live bool
}

// verifyResult is one harness run. Findings are printed the same way lint
// diagnostics are printed. Version is the harness CLI version when the
// binary reports one.
type verifyResult struct {
	Harness  string
	Passed   bool
	Version  string
	Findings []lint.Diagnostic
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
	path, names, opt, errMsg := parseVerifyArgs(args)
	if errMsg != "" {
		fmt.Fprintln(stderr, errMsg)
		return 2
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		fmt.Fprintf(stderr, "%s: cannot read path: %s\n", path, err)
		return 1
	}

	failed := false
	diags := lint.Lint(path)
	if len(diags) == 0 {
		fmt.Fprintf(stdout, "%s: ok\n", abs)
	} else {
		failed = true
		for _, d := range diags {
			fmt.Fprintln(stderr, d.String())
		}
	}

	// A missing path cannot be staged into a harness. Other lint failures
	// still go through Layer 2 so Claude-specific findings are visible.
	if pathMissing(diags) {
		return 1
	}

	for _, name := range names {
		h, ok := lookupHarness(name)
		if !ok {
			fmt.Fprintf(stderr, "unknown harness %q\nknown harnesses: %s\n", name, strings.Join(knownHarnessNames(), ", "))
			return 2
		}
		result := h.Verify(abs, opt)
		printVerifyResult(stdout, stderr, result)
		if !result.Passed {
			failed = true
		}
	}
	if failed {
		return 1
	}
	return 0
}

func pathMissing(diags []lint.Diagnostic) bool {
	for _, d := range diags {
		if d.Msg == "path does not exist" || d.Msg == "path is required" || d.Msg == "not a directory" || d.Msg == "broken symlink" {
			return true
		}
	}
	return false
}

func printVerifyResult(stdout, stderr io.Writer, result verifyResult) {
	label := result.Harness
	if result.Version != "" {
		label = result.Harness + " " + result.Version
	}
	if result.Passed && len(result.Findings) == 0 {
		fmt.Fprintf(stdout, "%s: ok\n", label)
		return
	}
	if result.Passed {
		fmt.Fprintf(stdout, "%s: ok\n", label)
	} else {
		fmt.Fprintf(stderr, "%s: failed\n", label)
	}
	for _, d := range result.Findings {
		fmt.Fprintln(stderr, d.String())
	}
}

func parseVerifyArgs(args []string) (path string, names []string, opt verifyOpts, errMsg string) {
	var raw []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--live":
			opt.live = true
		case arg == "--harness":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return "", nil, opt, verifyUsage
			}
			i++
			raw = append(raw, splitHarnessList(args[i])...)
		case strings.HasPrefix(arg, "--harness="):
			value := strings.TrimPrefix(arg, "--harness=")
			if strings.TrimSpace(value) == "" {
				return "", nil, opt, verifyUsage
			}
			raw = append(raw, splitHarnessList(value)...)
		case arg == "-h" || arg == "--help" || arg == "help":
			return "", nil, opt, verifyUsage
		case strings.HasPrefix(arg, "-"):
			return "", nil, opt, fmt.Sprintf("unknown verify flag %q\n%s", arg, verifyUsage)
		case strings.TrimSpace(arg) == "":
			return "", nil, opt, verifyUsage
		default:
			if path != "" {
				return "", nil, opt, verifyUsage
			}
			path = arg
		}
	}
	if path == "" || len(raw) == 0 {
		return "", nil, opt, verifyUsage
	}
	names, errMsg = resolveHarnessNames(raw)
	return path, names, opt, errMsg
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
			return nil, fmt.Sprintf("unknown harness %q\nknown harnesses: %s", name, strings.Join(knownHarnessNames(), ", "))
		}
		add(name)
	}
	if len(names) == 0 {
		return nil, verifyUsage
	}
	return names, ""
}

func failResult(name, version, msg string) verifyResult {
	return verifyResult{
		Harness:  name,
		Passed:   false,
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
		Passed:   false,
		Version:  version,
		Findings: findings,
	}
}

func skillFolderName(skillDir string) string {
	return filepath.Base(skillDir)
}
