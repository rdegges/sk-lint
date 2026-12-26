// Command sk-lint checks agent skill folders.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rdegges/sk-lint/internal/lint"
	"github.com/rdegges/sk-lint/internal/verify"
)

const usageText = `Usage: sk-lint <command> [arguments]

Commands:
  lint <path>                      statically check a skill folder
  verify --harness <name> <path>   lint, then verify with a live harness

Flags:
  -h, --help           show this help
  -version, --version  print the build version

verify flags:
  --harness <name>     harness to run; repeat or comma-separate names, or use all
  --require <name>     exit non-zero unless this harness reports loaded; repeat or
                       comma-separate names, or use all for every harness in the run
  --live               optional live session check (needs harness auth; off by default)

lint exits 0 when the skill folder is valid. Problems and bad usage exit non-zero.
verify runs the static lint first, then each requested harness, and prints one
status per harness:
  loaded          the harness reported the skill
  failed          the harness did not accept the skill, or a check broke
  not verified    the harness ran but cannot say whether the skill loaded
  not installed   the harness CLI was not found
It exits non-zero when lint fails, a harness failed, a harness you named is not
installed, or a --require harness is not loaded.
`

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
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(stderr, "usage: sk-lint lint <path>")
		return 2
	}
	diags := lint.Lint(args[0])
	if len(diags) == 0 {
		abs, err := filepath.Abs(args[0])
		if err != nil {
			fmt.Fprintf(stderr, "%s: cannot read path: %s\n", args[0], err)
			return 1
		}
		fmt.Fprintf(stdout, "%s: ok\n", abs)
		return 0
	}
	for _, d := range diags {
		fmt.Fprintln(stderr, d.String())
	}
	return 1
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
