package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rdegges/sk-lint/internal/lint"
	"github.com/rdegges/sk-lint/internal/verify"
)

func TestMain(m *testing.M) {
	if os.Getenv("SK_LINT_FAKE_CODEX") == "1" && fakeCodexChild(os.Args[1:]) {
		os.Exit(verify.RunFakeCodex(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_FAKE_CLAUDE") == "1" {
		os.Exit(verify.RunFakeClaude(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_FAKE_CURSOR") == "1" {
		os.Exit(verify.RunFakeCursor(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_FAKE_OPENCODE") == "1" {
		os.Exit(verify.RunFakeOpenCode(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_FAKE_PI") == "1" {
		os.Exit(verify.RunFakePi(os.Args[1:]))
	}
	if os.Getenv("SK_LINT_HELPER") == "1" {
		args := os.Args[1:]
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		os.Exit(run(args, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func fakeCodexChild(args []string) bool {
	if strings.Contains(os.Getenv("CODEX_HOME"), "sk-lint-codex-") {
		return true
	}
	for _, arg := range args {
		switch arg {
		case "app-server", "debug", "exec", "login":
			return true
		}
	}
	return false
}

func cli(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func basicMD(name, desc string) string {
	return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n# %s\n", name, desc, name)
}

func skillDir(t *testing.T, name, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	writeFile(t, filepath.Join(dir, lint.SkillFileName), content)
	return dir
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func texts(diags []lint.Diagnostic) string {
	var b strings.Builder
	for _, d := range diags {
		b.WriteString(d.String())
		b.WriteByte('\n')
	}
	return b.String()
}

func useFakeClaude(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_CLAUDE", os.Args[0])
	t.Setenv("SK_LINT_FAKE_CLAUDE", "1")
}

func useFakeOpenCode(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_OPENCODE", os.Args[0])
	t.Setenv("SK_LINT_FAKE_OPENCODE", "1")
}

func TestCLILintSuccessAndFailure(t *testing.T) {
	dir := skillDir(t, "cli-skill", basicMD("cli-skill", "Works from the CLI."))
	stdout, stderr, code := cli(t, "lint", dir)
	if code != 0 || stderr != "" || stdout != mustAbs(t, dir)+": ok\n" {
		t.Fatalf("success code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	bad := skillDir(t, "bad-skill", "nope\n")
	stdout, stderr, code = cli(t, "lint", bad)
	if code != 1 || stdout != "" {
		t.Fatalf("failure code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "missing YAML frontmatter") || !strings.Contains(stderr, "SKILL.md") {
		t.Fatalf("stderr %q", stderr)
	}
	if strings.Contains(stderr, ": ok\n") {
		t.Fatalf("failure printed ok: %q", stderr)
	}

	// The CLI prints the same text the library returns.
	if stderr != texts(lint.Lint(bad)) {
		t.Fatalf("cli stderr:\n%s\nlint:\n%s", stderr, texts(lint.Lint(bad)))
	}
}

func TestCLIRelativePath(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// The skill folder has to live on the same volume as the working
	// directory. filepath.Rel cannot cross Windows drives, and CI temp
	// directories are often on a different drive from the checkout.
	parent, err := os.MkdirTemp(wd, "rel-skill-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(parent); err != nil {
			t.Error(err)
		}
	})
	dir := filepath.Join(parent, "rel-skill")
	writeFile(t, filepath.Join(dir, "SKILL.md"), basicMD("rel-skill", "Relative path."))
	rel, err := filepath.Rel(wd, dir)
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := cli(t, "lint", rel)
	if code != 0 || stderr != "" || stdout != mustAbs(t, dir)+": ok\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q rel=%q", code, stdout, stderr, rel)
	}
}

func TestCLIUsage(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "no args", args: nil, want: "Usage:"},
		{name: "unknown", args: []string{"nope"}, want: "unknown command \"nope\""},
		{name: "lint missing", args: []string{"lint"}, want: "usage: sk-lint lint <path>"},
		{name: "lint extra", args: []string{"lint", "a", "b"}, want: "usage: sk-lint lint <path>"},
		{name: "lint flag", args: []string{"lint", "--json"}, want: "usage: sk-lint lint <path>"},
		{name: "lint blank", args: []string{"lint", "   "}, want: "usage: sk-lint lint <path>"},
		{name: "lint dash", args: []string{"lint", "-"}, want: "usage: sk-lint lint <path>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := cli(t, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if strings.Contains(stderr, ": ok") || strings.Contains(stderr, "path does not exist") {
				t.Fatalf("usage treated as a lint: %q", stderr)
			}
		})
	}
}

func TestCLIHelp(t *testing.T) {
	cases := [][]string{
		{"--help"},
		{"-h"},
		{"help"},
		{"lint", "--help"},
		{"lint", "-h"},
		{"verify", "--help"},
		{"verify", "-h"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := cli(t, args...)
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if !strings.Contains(stdout, "lint <path>") || !strings.Contains(stdout, "verify") {
				t.Fatalf("help missing commands: %q", stdout)
			}
			if !strings.Contains(stdout, "--version") || !strings.Contains(stdout, "-version") {
				t.Fatalf("help missing version flag: %q", stdout)
			}
		})
	}
}

func TestVersionFlag(t *testing.T) {
	origVersion, origCommit, origDate := version, commit, date
	t.Cleanup(func() {
		version, commit, date = origVersion, origCommit, origDate
	})

	version, commit, date = "dev", "none", "unknown"
	for _, args := range [][]string{{"--version"}, {"-version"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := cli(t, args...)
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if stdout != "sk-lint dev\ncommit: none\ndate: unknown\n" {
				t.Fatalf("stdout %q", stdout)
			}
		})
	}

	version, commit, date = "1.2.3", "abc123", "2026-12-18T00:00:00Z"
	stdout, stderr, code := cli(t, "--version")
	if code != 0 || stderr != "" || stdout != "sk-lint 1.2.3\ncommit: abc123\ndate: 2026-12-18T00:00:00Z\n" {
		t.Fatalf("injected code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// The re-exec path uses the values linked into the test binary.
	stdout, stderr, code = runBin(t, "--version")
	if code != 0 || stderr != "" || stdout != "sk-lint dev\ncommit: none\ndate: unknown\n" {
		t.Fatalf("subprocess code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	stdout, stderr, code = runBin(t, "-version")
	if code != 0 || stderr != "" || stdout != "sk-lint dev\ncommit: none\ndate: unknown\n" {
		t.Fatalf("subprocess -version code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyUsage(t *testing.T) {
	dir := skillDir(t, "verify-skill", basicMD("verify-skill", "Needs a harness flag."))
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "no args", args: []string{"verify"}, want: "usage: sk-lint verify --harness <name> <path>"},
		{name: "path only", args: []string{"verify", dir}, want: "usage: sk-lint verify --harness <name> <path>"},
		{name: "missing path", args: []string{"verify", "--harness", "claude"}, want: "usage: sk-lint verify --harness <name> <path>"},
		{name: "unknown flag", args: []string{"verify", "--bogus", dir}, want: "unknown verify flag"},
		{name: "unknown harness", args: []string{"verify", "--harness", "nope", dir}, want: `unknown harness "nope"`},
		{name: "empty harness", args: []string{"verify", "--harness=", dir}, want: "usage: sk-lint verify --harness <name> <path>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := cli(t, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestVerifyHelpStillWorks(t *testing.T) {
	stdout, stderr, code := cli(t, "verify", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"verify --harness", "--live", "--require", "loaded", "failed", "not verified", "not installed"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("help missing %q: %q", want, stdout)
		}
	}
}

func useFakeCursor(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_CURSOR", os.Args[0])
	t.Setenv("SK_LINT_FAKE_CURSOR", "1")
}

func TestCLIVerifyClaudeSuccess(t *testing.T) {
	useFakeClaude(t)
	dir := skillDir(t, "cli-verify-skill", basicMD("cli-verify-skill", "CLI verify with fake Claude."))
	stdout, stderr, code := cli(t, "verify", "--harness", "claude", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "claude 2.1.353: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestCLIVerifyCursorSuccess(t *testing.T) {
	useFakeCursor(t)
	dir := skillDir(t, "cli-verify-cursor", basicMD("cli-verify-cursor", "CLI verify with fake Cursor."))
	stdout, stderr, code := cli(t, "verify", "--harness", "cursor", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "cursor 2.0.25: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestCLIVerifyOpenCodeSuccess(t *testing.T) {
	useFakeOpenCode(t)
	dir := skillDir(t, "cli-opencode-skill", basicMD("cli-opencode-skill", "CLI verify with fake OpenCode."))
	stdout, stderr, code := cli(t, "verify", "--harness", "opencode", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "opencode 2.6.4: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestCLICombinedOutput(t *testing.T) {
	dir := skillDir(t, "my-skill", "---\nname: Bad_Name\ndescription: \"   \"\nextra: 1\n---\n")
	stdout, stderr, code := cli(t, "lint", dir)
	if code != 1 || stdout != "" {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
	if stderr != texts(lint.Lint(dir)) {
		t.Fatalf("stderr:\n%s", stderr)
	}
}

func runBin(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"--"}, args...)...)
	cmd.Env = append(os.Environ(), "SK_LINT_HELPER=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return stdout.String(), stderr.String(), ee.ExitCode()
	}
	t.Fatal(err)
	return "", "", -1
}

func TestSubprocessExitCodes(t *testing.T) {
	dir := skillDir(t, "proc-skill", basicMD("proc-skill", "Process exit codes."))
	stdout, stderr, code := runBin(t, "lint", dir)
	if code != 0 || stderr != "" || stdout != mustAbs(t, dir)+": ok\n" {
		t.Fatalf("lint ok code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	bad := skillDir(t, "proc-bad", "")
	stdout, stderr, code = runBin(t, "lint", bad)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "missing YAML frontmatter") {
		t.Fatalf("lint bad code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	stdout, stderr, code = runBin(t, "verify", dir)
	if code != 2 || stdout != "" || !strings.Contains(stderr, "usage: sk-lint verify --harness <name> <path>") {
		t.Fatalf("verify code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	stdout, stderr, code = runBin(t)
	if code != 2 || stdout != "" || !strings.Contains(stderr, "Usage:") {
		t.Fatalf("usage code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	stdout, stderr, code = runBin(t, "lint", filepath.Join(t.TempDir(), "missing"))
	if code != 1 || !strings.Contains(stderr, "path does not exist") {
		t.Fatalf("missing code=%d stderr=%q", code, stderr)
	}
}
