package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rdegges/sk-lint/internal/lint"
	"gopkg.in/yaml.v3"
)

type actionStep struct {
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	Env  map[string]string `yaml:"env"`
}

func readYAML(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %s", path, err)
	}
}

func TestActionMetadata(t *testing.T) {
	var action struct {
		Inputs map[string]struct {
			Description string `yaml:"description"`
		} `yaml:"inputs"`
		Runs struct {
			Using string       `yaml:"using"`
			Steps []actionStep `yaml:"steps"`
		} `yaml:"runs"`
	}
	readYAML(t, "action.yml", &action)
	if action.Runs.Using != "composite" {
		t.Errorf("runs.using = %q", action.Runs.Using)
	}

	pinned := regexp.MustCompile(`@[0-9a-f]{40}$`)
	passed := map[string]bool{}
	for _, step := range action.Runs.Steps {
		if strings.Contains(step.Run, "${{") {
			t.Errorf("a run block has an expression, so an input can add code to it: %s", step.Run)
		}
		if step.Uses != "" && !pinned.MatchString(step.Uses) {
			t.Errorf("%s is not pinned to a commit", step.Uses)
		}
		for _, value := range step.Env {
			passed[value] = true
		}
	}
	for name, input := range action.Inputs {
		if input.Description == "" {
			t.Errorf("input %s has no description", name)
		}
		if !passed["${{ inputs."+name+" }}"] {
			t.Errorf("input %s does not reach a script", name)
		}
	}
}

func TestPreCommitHook(t *testing.T) {
	var hooks []struct {
		ID            string   `yaml:"id"`
		Entry         string   `yaml:"entry"`
		Language      string   `yaml:"language"`
		Args          []string `yaml:"args"`
		Files         string   `yaml:"files"`
		PassFilenames bool     `yaml:"pass_filenames"`
	}
	readYAML(t, ".pre-commit-hooks.yaml", &hooks)
	if len(hooks) != 1 || hooks[0].ID != "sk-lint" || hooks[0].Language != "golang" || hooks[0].PassFilenames {
		t.Fatalf("hooks = %+v", hooks)
	}
	args := append(strings.Fields(hooks[0].Entry), hooks[0].Args...)
	if !slices.Equal(args, []string{"sk-lint", "lint", "."}) {
		t.Errorf("the hook runs %q", args)
	}
	files := regexp.MustCompile(hooks[0].Files)
	for path, want := range map[string]bool{
		"SKILL.md":                      true,
		"pdf-tools/skill.md":            true,
		".claude/skills/pdf/scripts/x":  true,
		"skills/pdf/references/form.md": true,
		"README.md":                     false,
		"docs/SKILL.md.txt":             false,
		"my-skills/notes.txt":           false,
	} {
		if files.MatchString(path) != want {
			t.Errorf("files matches %s = %v", path, !want)
		}
	}
}

// runScript runs an action script with only the given variables added, and
// returns its output and the content of GITHUB_OUTPUT.
func runScript(t *testing.T, script string, env map[string]string, args ...string) (out, outputs string, code int) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	outputFile := filepath.Join(t.TempDir(), "output")
	writeFile(t, outputFile, "")
	cmd := exec.Command(bash, append([]string{"scripts/action/" + script}, args...)...)
	cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+outputFile)
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	data, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	written, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), string(written), cmd.ProcessState.ExitCode()
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	writeFile(t, path, content)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestActionRunScript(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "sk-lint")
	writeExecutable(t, bin, `#!/usr/bin/env bash
if [ "$1" = "--version" ]; then
  echo "sk-lint 1.2.3"
  echo "commit: abc"
  exit 0
fi
printf '[%s]' "$@"
exit "${FAKE_EXIT:-0}"
`)
	report := filepath.Join(t.TempDir(), "out dir", "report.sarif")
	if err := os.MkdirAll(filepath.Dir(report), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		env  map[string]string
		want string
		code int
	}{
		{"defaults", nil, "[lint][--format=github][.]", 0},
		{"exit code", map[string]string{"FAKE_EXIT": "1"}, "[lint][--format=github][.]", 1},
		{"path is one literal argument", map[string]string{"INPUT_PATH": `a b"; $(touch pwned) *`}, `[lint][--format=github][a b"; $(touch pwned) *]`, 0},
		{"path is not a flag", map[string]string{"INPUT_PATH": "--help"}, "[lint][--format=github][./--help]", 0},
		{"report file", map[string]string{"INPUT_FORMAT": "sarif", "INPUT_OUTPUT_FILE": report, "FAKE_EXIT": "1"}, "sk-lint exited 1. The report is in", 1},
		{"verify", map[string]string{"INPUT_MODE": "verify", "INPUT_HARNESS": "claude,pi"}, "[verify][--harness=claude,pi][.]", 0},
		{"verify flags", map[string]string{"INPUT_MODE": "verify", "INPUT_HARNESS": "all", "INPUT_REQUIRE": "claude", "INPUT_LIVE": "true"}, "[verify][--harness=all][--require=claude][--live][.]", 0},
		{"harness is not a flag", map[string]string{"INPUT_MODE": "verify", "INPUT_HARNESS": "--live"}, "[verify][--harness=--live][.]", 0},

		{"bad mode", map[string]string{"INPUT_MODE": "lint; id"}, "mode must be", 2},
		{"bad format", map[string]string{"INPUT_FORMAT": "xml"}, "format must be", 2},
		{"bad live", map[string]string{"INPUT_LIVE": "yes"}, "live must be", 2},
		{"empty path", map[string]string{"INPUT_PATH": ""}, "path is empty", 2},
		{"verify without harness", map[string]string{"INPUT_MODE": "verify"}, "needs harness", 2},
		{"lint with require", map[string]string{"INPUT_REQUIRE": "claude"}, "need mode: verify", 2},
		{"lint with live", map[string]string{"INPUT_LIVE": "true"}, "need mode: verify", 2},
		{"text report file", map[string]string{"INPUT_FORMAT": "text", "INPUT_OUTPUT_FILE": report}, "output-file needs", 2},
		{"verify report file", map[string]string{"INPUT_MODE": "verify", "INPUT_HARNESS": "all", "INPUT_OUTPUT_FILE": report}, "output-file needs", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{
				"SK_LINT_BIN": bin, "INPUT_MODE": "lint", "INPUT_PATH": ".", "INPUT_FORMAT": "github",
				"INPUT_OUTPUT_FILE": "", "INPUT_HARNESS": "", "INPUT_REQUIRE": "", "INPUT_LIVE": "false",
			}
			for k, v := range tt.env {
				env[k] = v
			}
			out, outputs, code := runScript(t, "run.sh", env)
			if code != tt.code || !strings.Contains(out, tt.want) {
				t.Fatalf("code=%d output=%q", code, out)
			}
			wantOutputs := fmt.Sprintf("version=1.2.3\nexit-code=%d\n", code)
			if code == 2 {
				wantOutputs = ""
			}
			if outputs != wantOutputs {
				t.Errorf("outputs = %q", outputs)
			}

			// --check gives the same verdict on the input and runs nothing.
			out, _, checkCode := runScript(t, "run.sh", env, "--check")
			if (checkCode == 2) != (code == 2) || strings.Contains(out, "[lint]") {
				t.Errorf("--check code=%d output=%q", checkCode, out)
			}
		})
	}
	data, err := os.ReadFile(report)
	if err != nil || string(data) != "[lint][--format=sarif][.]" {
		t.Errorf("report = %q, %v", data, err)
	}
}

// fakeCurl stands in for GitHub Releases. It serves files from FAKE_RELEASES
// by the end of the URL, and answers the redirect that names the latest release.
const fakeCurl = `#!/usr/bin/env bash
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    -w | --proto | --retry) shift ;;
    https://*) url="$1" ;;
  esac
  shift
done
case "$url" in
  */releases/latest) printf '%s' "$FAKE_LATEST" ;;
  *) cp "$FAKE_RELEASES/${url#*/releases/download/}" "$out" ;;
esac
`

// releaseArchive builds an archive with the layout GoReleaser gives it.
func releaseArchive(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	files := []struct{ name, content string }{{"README.md", "readme"}, {"sk-lint", content}}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if strings.HasSuffix(name, ".zip") {
		w := zip.NewWriter(&buf)
		files[1].name = "sk-lint.exe"
		for _, f := range files {
			fw, err := w.Create(f.name)
			check(err)
			_, err = fw.Write([]byte(f.content))
			check(err)
		}
		check(w.Close())
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for _, f := range files {
		check(w.WriteHeader(&tar.Header{Name: f.name, Mode: 0o755, Size: int64(len(f.content))}))
		_, err := w.Write([]byte(f.content))
		check(err)
	}
	check(w.Close())
	check(gz.Close())
	return buf.Bytes()
}

func TestActionInstallScript(t *testing.T) {
	goreleaser, err := os.ReadFile(".goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// install.sh builds the archive name, so the two files have to agree.
	if !strings.Contains(string(goreleaser), `name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"`) {
		t.Fatal("the archive name in .goreleaser.yaml changed. Update scripts/action/install.sh and this test")
	}

	releases := t.TempDir()
	publish := func(version string, archives ...string) {
		var sums strings.Builder
		for _, name := range archives {
			data := releaseArchive(t, name, "binary for "+name)
			writeFile(t, filepath.Join(releases, "v"+version, name), string(data))
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
		}
		writeFile(t, filepath.Join(releases, "v"+version, "checksums.txt"), sums.String())
	}
	publish("1.2.3",
		"sk-lint_1.2.3_linux_amd64.tar.gz", "sk-lint_1.2.3_linux_arm64.tar.gz",
		"sk-lint_1.2.3_darwin_amd64.tar.gz", "sk-lint_1.2.3_darwin_arm64.tar.gz",
		"sk-lint_1.2.3_windows_amd64.zip")
	publish("1.2.4", "sk-lint_1.2.4_linux_amd64.tar.gz")
	writeFile(t, filepath.Join(releases, "v1.2.4", "sk-lint_1.2.4_linux_amd64.tar.gz"), "tampered")
	publish("1.2.5")
	writeFile(t, filepath.Join(releases, "v1.2.5", "sk-lint_1.2.5_linux_amd64.tar.gz"), "unlisted")

	tools := t.TempDir()
	writeExecutable(t, filepath.Join(tools, "curl"), fakeCurl)
	// cygpath only exists in Git Bash. Here every path is a Unix path already.
	if _, err := exec.LookPath("cygpath"); err != nil {
		writeExecutable(t, filepath.Join(tools, "cygpath"), "#!/usr/bin/env bash\nprintf '%s\\n' \"$2\"\n")
	}

	const page = "https://github.com/rdegges/sk-lint/releases"
	tests := []struct {
		name, version, os, arch, latest string
		want                            string // archive, or error text
		ok                              bool
	}{
		{name: "linux", version: "v1.2.3", os: "Linux", arch: "X64", want: "sk-lint_1.2.3_linux_amd64.tar.gz", ok: true},
		{name: "no v", version: "1.2.3", os: "Linux", arch: "ARM64", want: "sk-lint_1.2.3_linux_arm64.tar.gz", ok: true},
		{name: "macos intel", version: "v1.2.3", os: "macOS", arch: "X64", want: "sk-lint_1.2.3_darwin_amd64.tar.gz", ok: true},
		{name: "macos arm", version: "v1.2.3", os: "macOS", arch: "ARM64", want: "sk-lint_1.2.3_darwin_arm64.tar.gz", ok: true},
		{name: "windows", version: "v1.2.3", os: "Windows", arch: "X64", want: "sk-lint_1.2.3_windows_amd64.zip", ok: true},
		{name: "latest", version: "latest", latest: page + "/tag/v1.2.3", os: "Linux", arch: "X64", want: "sk-lint_1.2.3_linux_amd64.tar.gz", ok: true},

		{name: "no release yet", version: "latest", latest: page, os: "Linux", arch: "X64", want: "no release yet"},
		{name: "tampered archive", version: "v1.2.4", os: "Linux", arch: "X64", want: "checksum mismatch"},
		{name: "unlisted archive", version: "v1.2.5", os: "Linux", arch: "X64", want: "does not list"},
		{name: "missing release", version: "v9.9.9", os: "Linux", arch: "X64", want: "Does that release exist?"},
		{name: "bad version", version: "../../evil", os: "Linux", arch: "X64", want: "version must be"},
		{name: "version with code", version: "1.2.3; id", os: "Linux", arch: "X64", want: "version must be"},
		{name: "windows arm", version: "v1.2.3", os: "Windows", arch: "ARM64", want: "no sk-lint release for Windows/ARM64"},
		{name: "32-bit arm", version: "v1.2.3", os: "Linux", arch: "ARM", want: "no sk-lint release for Linux/ARM"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if strings.HasSuffix(tt.want, ".zip") {
				if _, err := exec.LookPath("unzip"); err != nil {
					t.Skip("unzip is not installed")
				}
			}
			temp := t.TempDir()
			out, outputs, code := runScript(t, "install.sh", map[string]string{
				"INPUT_VERSION": tt.version, "RUNNER_OS": tt.os, "RUNNER_ARCH": tt.arch, "RUNNER_TEMP": temp,
				"FAKE_RELEASES": releases, "FAKE_LATEST": tt.latest,
				"PATH": tools + string(os.PathListSeparator) + os.Getenv("PATH"),
			})
			if !tt.ok {
				if code != 1 || outputs != "" || !strings.Contains(out, "::error") || !strings.Contains(out, tt.want) {
					t.Fatalf("code=%d outputs=%q output=%q", code, outputs, out)
				}
				return
			}
			if code != 0 || !strings.HasPrefix(outputs, "bin=") {
				t.Fatalf("code=%d outputs=%q output=%q", code, outputs, out)
			}
			installed, err := filepath.Glob(filepath.Join(temp, "sk-lint.*", filepath.Base(strings.TrimSpace(outputs))))
			if err != nil || len(installed) != 1 {
				t.Fatalf("installed %q, %v", installed, err)
			}
			data, err := os.ReadFile(installed[0])
			if err != nil || string(data) != "binary for "+tt.want {
				t.Errorf("installed %q, %v", data, err)
			}
		})
	}
}

// CI and the docs depend on what these two skills report.
func TestFixtureSkills(t *testing.T) {
	if diags := lint.Lint("testdata/skills/clean-skill"); len(diags) != 0 {
		t.Errorf("clean-skill: %s", texts(diags))
	}
	if errs, _ := lint.Count(lint.Lint("testdata/skills/broken-skill")); errs == 0 {
		t.Error("broken-skill has no errors")
	}
}
