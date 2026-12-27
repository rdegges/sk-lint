package report

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rdegges/sk-lint/internal/lint"
)

// chdir moves into a temporary checkout and returns it.
func chdir(t *testing.T) string {
	t.Helper()
	t.Setenv("GITHUB_WORKSPACE", "")
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// scan lints a folder with one error, one warning, and one finding about a
// whole folder.
func scan(t *testing.T, root string) lint.Result {
	t.Helper()
	for path, content := range map[string]string{
		"skills/a b/SKILL.md":      "---\nname: a b\ndescription: A fixture for the report tests.\nmetadata:\n  version: 1.0\n---\n",
		"skills/my-skill/SKILL.md": "---\nname: my-skill\ndescription: Too short.\n---\n",
		"skills/wrong/skill.md":    "x\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return lint.Scan(root)
}

func write(t *testing.T, format string, result lint.Result) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := Write(format, result, "1.2.3", &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() > 0 {
		t.Fatalf("%s wrote to stderr: %q", format, stderr.String())
	}
	return stdout.String()
}

func TestJSON(t *testing.T) {
	root := chdir(t)
	out := write(t, "json", scan(t, root))
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got["schema_version"] != 1.0 || got["path"] != root || got["skills"] != 3.0 || got["errors"] != 3.0 || got["warnings"] != 1.0 {
		t.Fatalf("summary: %s", out)
	}
	findings := got["findings"].([]any)
	if len(findings) != 4 {
		t.Fatalf("findings: %s", out)
	}
	var version, folder map[string]any
	for _, f := range findings {
		f := f.(map[string]any)
		for _, key := range []string{"rule_id", "severity", "file", "line", "column", "field", "message", "hint", "spec_url"} {
			if _, ok := f[key]; !ok {
				t.Errorf("missing %q in %v", key, f)
			}
		}
		switch f["rule_id"] {
		case "SK110":
			version = f
		case "SK002":
			folder = f
		}
	}
	want := map[string]any{
		"rule_id": "SK110", "severity": "error", "file": "skills/a b/SKILL.md", "line": 5.0, "column": 12.0,
		"field": "metadata.version", "message": `field "metadata.version": must be a string (got float)`,
		"hint":     "quote `1.0` so that YAML reads it as a string: `version: \"1.0\"`",
		"spec_url": "https://agentskills.io/specification#metadata-field",
	}
	for k, v := range want {
		if version[k] != v {
			t.Errorf("%s = %v, want %v", k, version[k], v)
		}
	}
	if folder["file"] != "skills/wrong" || folder["line"] != nil || folder["column"] != nil {
		t.Errorf("a finding without a line: %v", folder)
	}

	// No findings is an empty list, not null.
	if out := write(t, "json", lint.Result{Path: root, Skills: 1}); !strings.Contains(out, `"findings": []`) {
		t.Errorf("clean: %s", out)
	}
}

func TestGitHub(t *testing.T) {
	root := chdir(t)
	lines := strings.Split(strings.TrimSpace(write(t, "github", scan(t, root))), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines: %q", len(lines), lines)
	}
	for _, want := range []string{
		"::error file=skills/a b/SKILL.md,line=5,col=12,title=sk-lint SK110::field \"metadata.version\": must be a string (got float)%0AHint: ",
		"::warning file=skills/my-skill/SKILL.md,line=3,col=14,title=sk-lint SK112::",
		"::error file=skills/wrong,title=sk-lint SK002::",
	} {
		found := false
		for _, line := range lines {
			found = found || strings.HasPrefix(line, want)
		}
		if !found {
			t.Errorf("missing %q in %q", want, lines)
		}
	}

	out := write(t, "github", lint.Result{Findings: []lint.Diagnostic{{
		Path: filepath.Join(root, "a,b%"), Severity: lint.SeverityError, Rule: "SK001", Msg: "50%\r\n::error::x",
	}}})
	if out != "::error file=a%2Cb%25,title=sk-lint SK001::50%25%0D%0A::error::x\n" {
		t.Errorf("escaping: %q", out)
	}
	if out := write(t, "github", lint.Result{Path: "/x", Skills: 2}); out != "/x: ok (2 skills)\n" {
		t.Errorf("clean: %q", out)
	}
}

func TestSARIF(t *testing.T) {
	root := chdir(t)
	var log struct {
		Schema  string `json:"$schema"`
		Version string
		Runs    []struct {
			ColumnKind string
			Tool       struct {
				Driver struct {
					Name, Version, InformationURI string
					Rules                         []struct {
						ID, Name, HelpURI    string
						ShortDescription     struct{ Text string }
						DefaultConfiguration struct{ Level string }
					}
				}
			}
			Results []struct {
				RuleID    string
				RuleIndex int
				Level     string
				Message   struct{ Text string }
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct{ URI string }
						Region           *struct{ StartLine, StartColumn int }
					}
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(write(t, "sarif", scan(t, root))), &log); err != nil {
		t.Fatal(err)
	}
	if log.Version != "2.1.0" || !strings.Contains(log.Schema, "sarif-2.1.0") || len(log.Runs) != 1 {
		t.Fatalf("log: %+v", log)
	}
	run := log.Runs[0]
	driver := run.Tool.Driver
	if driver.Name != "sk-lint" || driver.Version != "1.2.3" || run.ColumnKind != "unicodeCodePoints" {
		t.Errorf("run: %+v", run)
	}
	if len(driver.Rules) != len(lint.Rules()) {
		t.Errorf("%d rules", len(driver.Rules))
	}
	for i, r := range lint.Rules() {
		got := driver.Rules[i]
		if got.ID != r.ID || got.Name != r.Name || got.HelpURI != r.URL || got.ShortDescription.Text != r.Summary || got.DefaultConfiguration.Level != string(r.Severity) {
			t.Errorf("rule %d: %+v", i, got)
		}
	}
	if len(run.Results) != 4 {
		t.Fatalf("results: %+v", run.Results)
	}
	for _, r := range run.Results {
		if driver.Rules[r.RuleIndex].ID != r.RuleID || (r.Level != "error" && r.Level != "warning") || r.Message.Text == "" || len(r.Locations) != 1 {
			t.Errorf("result: %+v", r)
			continue
		}
		loc := r.Locations[0].PhysicalLocation
		switch r.RuleID {
		case "SK110":
			if loc.ArtifactLocation.URI != "skills/a%20b/SKILL.md" || loc.Region == nil || loc.Region.StartLine != 5 || loc.Region.StartColumn != 12 {
				t.Errorf("location: %+v", loc)
			}
		case "SK002":
			if loc.ArtifactLocation.URI != "skills/wrong" || loc.Region != nil {
				t.Errorf("location without a line: %+v", loc)
			}
		}
	}
	if out := write(t, "sarif", lint.Result{}); !strings.Contains(out, `"results": []`) {
		t.Errorf("clean: %s", out)
	}
}

func TestRelativePaths(t *testing.T) {
	root := chdir(t)
	outside := filepath.Join(filepath.Dir(root), "other", "SKILL.md")
	if got := relative(outside); got != filepath.ToSlash(outside) {
		t.Errorf("outside: %q", got)
	}
	// Actions matches annotations against the checkout, even when the job runs
	// in one of its folders.
	t.Setenv("GITHUB_WORKSPACE", filepath.Dir(root))
	if got := relative(outside); got != "other/SKILL.md" {
		t.Errorf("workspace: %q", got)
	}
}

func TestFileURI(t *testing.T) {
	for path, want := range map[string]string{
		"a b/SKILL.md": "a%20b/SKILL.md",
		"a:b":          "./a:b",
	} {
		if got := fileURI(path); got != want {
			t.Errorf("fileURI(%q) = %q, want %q", path, got, want)
		}
	}
	got := fileURI(filepath.ToSlash(filepath.Join(t.TempDir(), "SKILL.md")))
	if !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "/SKILL.md") {
		t.Errorf("absolute: %q", got)
	}
}

func TestUnknownFormat(t *testing.T) {
	if err := Write("xml", lint.Result{}, "", &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("unknown format was accepted")
	}
}
