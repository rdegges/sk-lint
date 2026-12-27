// Command sk-lint checks agent skill folders.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/rdegges/sk-lint/internal/lint"
	"github.com/rdegges/sk-lint/internal/report"
	"github.com/rdegges/sk-lint/internal/verify"
)

const usageText = `Usage: sk-lint <command> [arguments]

Commands:
  lint <path>                      statically check skills
  verify --harness <name> <path>   lint one skill, then verify it with a live harness

Flags:
  -h, --help           show this help
  -version, --version  print the build version

lint takes a SKILL.md, a skill folder, or a repository. In a folder it checks
every SKILL.md it finds, including those under .claude/skills, .agents/skills,
.cursor/skills, and .github/skills. The rules come from the Agent Skills spec:
https://agentskills.io/specification

lint flags:
  --format <name>      text (default), json, github (Actions annotations), or sarif

lint exit codes:
  0   no errors; there may be warnings
  1   errors, including a path that does not exist and a folder without skills
  2   bad usage

verify flags:
  --harness <name>     harness to run; repeat or comma-separate names, or use all
  --require <name>     exit non-zero unless this harness reports loaded; repeat or
                       comma-separate names, or use all for every harness in the run
  --live               optional live session check (needs harness auth; off by default)

verify takes one skill, as a folder or a SKILL.md. It runs the static lint
first, then each requested harness, and prints one status per harness:
  loaded          the harness reported the skill
  failed          the harness did not accept the skill, or a check broke
  not verified    the harness ran but cannot say whether the skill loaded
  not installed   the harness CLI was not found
It exits 1 when lint finds an error, a harness failed, a harness you named is
not installed, or a --require harness is not loaded. Bad usage exits 2.
`

const lintUsage = "usage: sk-lint lint <path> [--format text|json|github|sarif]"

// version, commit, and date are overridden with -ldflags on release builds.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usageText)
		return 0
	case "-version", "--version":
		fmt.Fprint(stdout, versionText())
		return 0
	case "lint":
		return runLint(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, usageText)
		return 2
	}
}

func runLint(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelp(args[0]) {
		fmt.Fprint(stdout, usageText)
		return 0
	}
	path, format, errMsg := parseLintArgs(args)
	if errMsg != "" {
		fmt.Fprintln(stderr, errMsg)
		return 2
	}
	result := lint.Scan(path)
	if err := report.Write(format, result, version, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "cannot write the report: %s\n", err)
		return 1
	}
	if errs, _ := lint.Count(result.Findings); errs > 0 {
		return 1
	}
	return 0
}

func parseLintArgs(args []string) (path, format, errMsg string) {
	format = report.Formats[0]
	for i := 0; i < len(args); i++ {
		flag, value, hasValue := strings.Cut(args[i], "=")
		switch {
		case flag == "--format":
			if !hasValue {
				if i+1 >= len(args) {
					return "", "", "--format needs a value\n" + lintUsage
				}
				i++
				value = args[i]
			}
			if !slices.Contains(report.Formats, value) {
				return "", "", fmt.Sprintf("unknown format %q\n%s", value, lintUsage)
			}
			format = value
		case strings.HasPrefix(args[i], "-"):
			return "", "", fmt.Sprintf("unknown lint flag %q\n%s", args[i], lintUsage)
		case path != "" || strings.TrimSpace(args[i]) == "":
			return "", "", lintUsage
		default:
			path = args[i]
		}
	}
	if path == "" {
		return "", "", lintUsage
	}
	return path, format, ""
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelp(args[0]) {
		fmt.Fprint(stdout, usageText)
		return 0
	}
	return verify.Run(args, stdout, stderr)
}

func isHelp(s string) bool {
	return s == "-h" || s == "--help" || s == "help"
}

func versionText() string {
	return fmt.Sprintf("sk-lint %s\ncommit: %s\ndate: %s\n", version, commit, date)
}
