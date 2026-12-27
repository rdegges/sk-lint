// Package report prints lint findings.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/rdegges/sk-lint/internal/lint"
)

// Formats are the values --format accepts. The first one is the default.
var Formats = []string{"text", "json", "github", "sarif"}

// Write prints result in one of Formats. Text goes to stderr when the run has
// errors. Everything else goes to stdout.
func Write(format string, result lint.Result, version string, stdout, stderr io.Writer) error {
	switch format {
	case "text":
		w := stdout
		if errs, _ := lint.Count(result.Findings); errs > 0 {
			w = stderr
		}
		Findings(w, result.Findings)
		writeOK(stdout, result)
		return nil
	case "json":
		return writeJSON(stdout, result)
	case "github":
		writeGitHub(stdout, result)
		writeOK(stdout, result)
		return nil
	case "sarif":
		return writeSARIF(stdout, result, version)
	}
	return fmt.Errorf("unknown format %q", format)
}

// Findings prints each finding on one line, with its hint on the next.
func Findings(w io.Writer, diags []lint.Diagnostic) {
	for _, d := range diags {
		fmt.Fprintln(w, d.String())
		if d.Hint != "" {
			fmt.Fprintf(w, "    hint: %s\n", d.Hint)
		}
	}
}

// writeOK prints a line for a run without errors.
func writeOK(w io.Writer, result lint.Result) {
	errs, warnings := lint.Count(result.Findings)
	if errs > 0 {
		return
	}
	var notes []string
	if !result.Single {
		notes = append(notes, plural(result.Skills, "skill"))
	}
	if warnings > 0 {
		notes = append(notes, plural(warnings, "warning"))
	}
	suffix := ""
	if len(notes) > 0 {
		suffix = " (" + strings.Join(notes, ", ") + ")"
	}
	fmt.Fprintf(w, "%s: ok%s\n", result.Path, suffix)
}

func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// The JSON output is a public interface. Adding a key is fine. Renaming or
// removing one, or changing its type, needs a new schema_version.
type jsonReport struct {
	SchemaVersion int           `json:"schema_version"`
	Path          string        `json:"path"`
	Skills        int           `json:"skills"`
	Errors        int           `json:"errors"`
	Warnings      int           `json:"warnings"`
	Findings      []jsonFinding `json:"findings"`
}

type jsonFinding struct {
	RuleID   string        `json:"rule_id"`
	Severity lint.Severity `json:"severity"`
	File     string        `json:"file"`
	Line     *int          `json:"line"`
	Column   *int          `json:"column"`
	Field    string        `json:"field"`
	Message  string        `json:"message"`
	Hint     string        `json:"hint"`
	SpecURL  string        `json:"spec_url"`
}

func writeJSON(w io.Writer, result lint.Result) error {
	out := jsonReport{SchemaVersion: 1, Path: result.Path, Skills: result.Skills, Findings: []jsonFinding{}}
	out.Errors, out.Warnings = lint.Count(result.Findings)
	for _, d := range result.Findings {
		out.Findings = append(out.Findings, jsonFinding{
			RuleID: d.Rule, Severity: d.Severity,
			File: relative(d.Path), Line: known(d.Line), Column: known(d.Column),
			Field: d.Field, Message: d.Text(), Hint: d.Hint, SpecURL: d.URL,
		})
	}
	return encode(w, out)
}

// known turns the zero of an unknown line or column into null.
func known(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func encode(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// relative makes path relative to the repository GitHub Actions checked out, or
// to the working directory, with forward slashes. Annotations and code scanning
// match files by that path. A path outside both stays absolute.
func relative(path string) string {
	wd, _ := os.Getwd()
	for _, base := range []string{os.Getenv("GITHUB_WORKSPACE"), wd} {
		if base == "" {
			continue
		}
		if rel, err := filepath.Rel(base, path); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

// writeGitHub prints workflow commands, which Actions turns into annotations.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands#setting-an-error-message
func writeGitHub(w io.Writer, result lint.Result) {
	data := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	property := strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
	for _, d := range result.Findings {
		props := "file=" + property.Replace(relative(d.Path))
		if d.Line > 0 {
			props += fmt.Sprintf(",line=%d", d.Line)
		}
		if d.Column > 0 {
			props += fmt.Sprintf(",col=%d", d.Column)
		}
		msg := d.Text()
		if d.Hint != "" {
			msg += "\nHint: " + d.Hint
		}
		if d.URL != "" {
			msg += "\n" + d.URL
		}
		fmt.Fprintf(w, "::%s %s,title=sk-lint %s::%s\n", d.Severity, props, property.Replace(d.Rule), data.Replace(msg))
	}
}

// SARIF 2.1.0: https://docs.oasis-open.org/sarif/sarif/v2.1.0/sarif-v2.1.0.html
type (
	sarifLog struct {
		Schema  string     `json:"$schema"`
		Version string     `json:"version"`
		Runs    []sarifRun `json:"runs"`
	}
	sarifRun struct {
		Tool       sarifTool     `json:"tool"`
		ColumnKind string        `json:"columnKind"`
		Results    []sarifResult `json:"results"`
	}
	sarifTool struct {
		Driver sarifDriver `json:"driver"`
	}
	sarifDriver struct {
		Name           string      `json:"name"`
		Version        string      `json:"version"`
		InformationURI string      `json:"informationUri"`
		Rules          []sarifRule `json:"rules"`
	}
	sarifRule struct {
		ID                   string      `json:"id"`
		Name                 string      `json:"name"`
		ShortDescription     sarifText   `json:"shortDescription"`
		HelpURI              string      `json:"helpUri"`
		DefaultConfiguration sarifConfig `json:"defaultConfiguration"`
	}
	sarifConfig struct {
		Level string `json:"level"`
	}
	sarifText struct {
		Text string `json:"text"`
	}
	sarifResult struct {
		RuleID    string          `json:"ruleId"`
		RuleIndex int             `json:"ruleIndex"`
		Level     string          `json:"level"`
		Message   sarifText       `json:"message"`
		Locations []sarifLocation `json:"locations"`
	}
	sarifLocation struct {
		PhysicalLocation sarifPhysical `json:"physicalLocation"`
	}
	sarifPhysical struct {
		ArtifactLocation sarifArtifact `json:"artifactLocation"`
		Region           *sarifRegion  `json:"region,omitempty"`
	}
	sarifArtifact struct {
		URI string `json:"uri"`
	}
	sarifRegion struct {
		StartLine   int `json:"startLine"`
		StartColumn int `json:"startColumn,omitempty"`
	}
)

func writeSARIF(w io.Writer, result lint.Result, version string) error {
	driver := sarifDriver{Name: "sk-lint", Version: version, InformationURI: "https://github.com/rdegges/sk-lint"}
	index := map[string]int{}
	for i, r := range lint.Rules() {
		index[r.ID] = i
		driver.Rules = append(driver.Rules, sarifRule{
			ID: r.ID, Name: r.Name,
			ShortDescription:     sarifText{r.Summary},
			HelpURI:              r.URL,
			DefaultConfiguration: sarifConfig{string(r.Severity)},
		})
	}
	results := []sarifResult{}
	for _, d := range result.Findings {
		loc := sarifPhysical{ArtifactLocation: sarifArtifact{fileURI(relative(d.Path))}}
		if d.Line > 0 {
			loc.Region = &sarifRegion{StartLine: d.Line, StartColumn: d.Column}
		}
		msg := d.Text()
		if d.Hint != "" {
			msg += ". Hint: " + d.Hint
		}
		results = append(results, sarifResult{
			RuleID: d.Rule, RuleIndex: index[d.Rule], Level: string(d.Severity),
			Message:   sarifText{msg},
			Locations: []sarifLocation{{loc}},
		})
	}
	return encode(w, sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs:    []sarifRun{{Tool: sarifTool{driver}, ColumnKind: "unicodeCodePoints", Results: results}},
	})
}

// fileURI is a relative reference for a relative path, and a file URI for an
// absolute one.
func fileURI(path string) string {
	if !filepath.IsAbs(filepath.FromSlash(path)) {
		return (&url.URL{Path: path}).String()
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/dir becomes file:///C:/dir
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}
