package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/rdegges/sk-lint/internal/lint"
)

const (
	claudeHarnessName = "claude"
	claudeBinEnv      = "SK_LINT_CLAUDE"
	claudePluginName  = "sk-lint-verify"
	claudeCmdTimeout  = 45 * time.Second
)

// claudeHarness verifies a skill with the real Claude Code CLI.
//
// Default checks, none of which need a login or a model call:
//   - claude --version
//   - stage the skill as a plugin and as a skills/ directory in an isolated workspace
//   - claude plugin validate on the staged skills directory, with --strict
//   - claude plugin validate on the staged plugin
//   - claude --plugin-dir <plugin> plugin details <plugin>, which must list the skill
//
// Docs:
//
//	https://code.claude.com/docs/en/skills
//	https://code.claude.com/docs/en/plugins/cli-reference
//	https://code.claude.com/docs/en/cli-reference
type claudeHarness struct{}

func (claudeHarness) Name() string { return claudeHarnessName }

func (claudeHarness) Verify(skillDir string, opt verifyOpts) (result verifyResult) {
	bin, err := lookClaude()
	if err != nil {
		return notInstalledResult(claudeHarnessName, err.Error())
	}

	ws, err := createIsolatedWorkspace("sk-lint-claude-")
	if err != nil {
		return failResult(claudeHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	defer ws.Close()
	defer func() { result.Notes = ws.notes }()

	env := isolatedEnv(ws, map[string]string{
		"CLAUDE_CONFIG_DIR":                         ws.ConfigDir,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":  "1",
		"DISABLE_TELEMETRY":                         "1",
		"DISABLE_AUTOUPDATER":                       "1",
		"CLAUDE_CODE_DISABLE_NONINTERACTIVE_UPDATE": "1",
	})
	// Default verification must not spend a key or start a billed session.
	if !opt.live {
		env = dropEnv(env, "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN")
	}

	version, verOut, err := claudeVersion(bin, ws, env)
	if err != nil {
		msg := "cannot run claude --version: " + err.Error()
		if strings.TrimSpace(verOut) != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", verOut))
		}
		return failResult(claudeHarnessName, version, msg)
	}

	folder := skillFolderName(skillDir)
	var findings []lint.Diagnostic
	findings = append(findings, claudeReservedName(skillDir, folder)...)

	staged, err := stageClaudeSkill(ws, skillDir, folder)
	if err != nil {
		findings = append(findings, lint.Diagnostic{Path: skillDir, Msg: "cannot stage skill for Claude Code: " + err.Error()})
		return failFindings(claudeHarnessName, version, findings)
	}

	findings = append(findings, validateClaudeSkills(bin, ws, env, staged.skillsDir)...)
	findings = append(findings, validateClaudePlugin(bin, ws, env, staged.pluginDir, folder)...)
	findings = append(findings, discoverClaudeSkill(bin, ws, env, staged.pluginDir, folder)...)

	if opt.live {
		findings = append(findings, liveClaudeSession(bin, ws, env, staged.pluginDir, folder)...)
	}

	findings = rewriteClaudeFindings(skillDir, findings)
	if len(findings) > 0 {
		return failFindings(claudeHarnessName, version, findings)
	}
	return verifyResult{Harness: claudeHarnessName, Status: statusLoaded, Version: version}
}

// rewriteClaudeFindings points diagnostics at the original skill instead of
// the temporary staged copy, and drops duplicate messages from validating
// both the skills directory and the plugin tree.
func rewriteClaudeFindings(skillDir string, findings []lint.Diagnostic) []lint.Diagnostic {
	skillFile := filepath.Join(skillDir, lint.SkillFileName)
	seen := map[string]struct{}{}
	out := make([]lint.Diagnostic, 0, len(findings))
	for _, d := range findings {
		if d.Path != "" && (strings.HasSuffix(d.Path, lint.SkillFileName) || strings.Contains(d.Path, string(os.PathSeparator)+"skills"+string(os.PathSeparator))) {
			d.Path = skillFile
		} else if d.Path != "" && strings.Contains(d.Path, "sk-lint-claude-") {
			d.Path = skillDir
		}
		key := d.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, d)
	}
	return out
}

type claudeStage struct {
	pluginDir string
	skillsDir string
}

func lookClaude() (string, error) {
	if override := strings.TrimSpace(os.Getenv(claudeBinEnv)); override != "" {
		if filepath.IsAbs(override) || strings.ContainsAny(override, `/\`) {
			if _, err := os.Stat(override); err != nil {
				return "", fmt.Errorf("claude executable not found at %s (%s is set). Install Claude Code from https://code.claude.com/docs/en/setup, or point %s at the claude binary", override, claudeBinEnv, claudeBinEnv)
			}
			return override, nil
		}
		path, err := exec.LookPath(override)
		if err != nil {
			return "", fmt.Errorf("claude executable %q not found (%s is set). Install Claude Code from https://code.claude.com/docs/en/setup, or point %s at the claude binary", override, claudeBinEnv, claudeBinEnv)
		}
		return path, nil
	}
	path, err := exec.LookPath("claude")
	if err != nil {
		return "", fmt.Errorf("claude executable not found. Install Claude Code from https://code.claude.com/docs/en/setup, or set %s to the claude binary", claudeBinEnv)
	}
	return path, nil
}

func claudeVersion(bin string, ws *isolatedWorkspace, env []string) (string, string, error) {
	stdout, stderr, code, err := runClaude(bin, ws, env, "--version")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return "", out, err
	}
	if code != 0 {
		return "", out, fmt.Errorf("exit %d", code)
	}
	return parseClaudeVersion(stdout + "\n" + stderr), out, nil
}

func parseClaudeVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			return fields[0]
		}
	}
	return ""
}

// claudeReservedName catches names Claude Code refuses to load as a personal
// or project skill. Plugin skills are namespaced, but a skill that cannot
// load from ~/.claude/skills or .claude/skills still fails this harness.
// https://code.claude.com/docs/en/skills
func claudeReservedName(skillDir, folder string) []lint.Diagnostic {
	lower := strings.ToLower(folder)
	switch {
	case lower == "synced":
		return []lint.Diagnostic{{Path: skillDir, Msg: `Claude Code reserves the folder name "synced" and will not load this skill`}}
	case lower == "anthropic-skills" || strings.HasPrefix(lower, "anthropic-skills:"):
		return []lint.Diagnostic{{Path: skillDir, Msg: `Claude Code reserves names that are "anthropic-skills" or start with "anthropic-skills:"`}}
	}
	for _, r := range folder {
		if r == '<' || unicode.Is(unicode.Cf, r) {
			return []lint.Diagnostic{{Path: skillDir, Msg: "Claude Code will not load a skill folder whose name contains a zero-width or reserved character"}}
		}
	}
	return nil
}

func stageClaudeSkill(ws *isolatedWorkspace, skillDir, folder string) (claudeStage, error) {
	pluginDir := filepath.Join(ws.WorkDir, "plugin")
	skillsDir := filepath.Join(ws.WorkDir, "skills")
	pluginSkill := filepath.Join(pluginDir, "skills", folder)
	projectSkills := filepath.Join(skillsDir, folder)
	if err := ws.stageSkill(skillDir, pluginSkill); err != nil {
		return claudeStage{}, err
	}
	if err := ws.stageSkill(skillDir, projectSkills); err != nil {
		return claudeStage{}, err
	}
	manifestDir := filepath.Join(pluginDir, ".claude-plugin")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		return claudeStage{}, err
	}
	manifest := map[string]any{
		"name":        claudePluginName,
		"description": "Temporary plugin used by sk-lint to verify a skill with Claude Code",
		"version":     "0.0.0",
		"author":      map[string]string{"name": "sk-lint"},
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return claudeStage{}, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(manifestDir, "plugin.json"), data, 0o644); err != nil {
		return claudeStage{}, err
	}
	return claudeStage{pluginDir: pluginDir, skillsDir: skillsDir}, nil
}

func validateClaudeSkills(bin string, ws *isolatedWorkspace, env []string, skillsDir string) []lint.Diagnostic {
	// A directory named skills makes Claude Code validate the SKILL.md files
	// inside it. --strict turns missing frontmatter and a missing description
	// into failures. Those are warnings at runtime, and a skill Claude will
	// not list is not a skill that verified.
	// https://code.claude.com/docs/en/plugins/cli-reference
	return runClaudeValidate(bin, ws, env, skillsDir, true)
}

func validateClaudePlugin(bin string, ws *isolatedWorkspace, env []string, pluginDir, folder string) []lint.Diagnostic {
	findings := runClaudeValidate(bin, ws, env, pluginDir, false)
	stdout, _, code, err := runClaude(bin, ws, env, "plugin", "validate", pluginDir, "--json")
	if err != nil || code == 2 {
		return findings
	}
	report, ok := parseClaudeValidateJSON(stdout)
	if !ok || report.Provides == nil {
		return findings
	}
	want := claudePluginName + ":" + folder
	for _, name := range report.Provides.Skills {
		if name == want || name == folder {
			return findings
		}
	}
	findings = append(findings, lint.Diagnostic{
		Path: pluginDir,
		Msg:  fmt.Sprintf("Claude Code plugin validate did not list skill %q", folder),
	})
	return findings
}

func discoverClaudeSkill(bin string, ws *isolatedWorkspace, env []string, pluginDir, folder string) []lint.Diagnostic {
	stdout, stderr, code, err := runClaude(bin, ws, env, "--plugin-dir", pluginDir, "plugin", "details", claudePluginName)
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "claude plugin details failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "claude plugin details failed"
		if out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	if !claudeDetailsListsSkill(stdout, folder) {
		msg := fmt.Sprintf("Claude Code did not discover skill %q from the staged plugin", folder)
		if out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		}
		return []lint.Diagnostic{{Path: pluginDir, Msg: msg}}
	}
	return nil
}

// claudeDetailsListsSkill looks for the skill in the component inventory,
// which Claude Code prints as `Skills (2)  first-skill, second-skill`. The
// rest of the output is ignored: it repeats the plugin name, and that name
// contains words such as "lint" and "verify" that are also valid skill names.
func claudeDetailsListsSkill(out, folder string) bool {
	for _, line := range strings.Split(out, "\n") {
		inventory, ok := strings.CutPrefix(strings.TrimSpace(line), "Skills (")
		if !ok {
			continue
		}
		_, names, _ := strings.Cut(inventory, ")")
		for _, name := range strings.Split(names, ",") {
			name = strings.TrimSpace(name)
			if name == folder || name == claudePluginName+":"+folder {
				return true
			}
		}
	}
	return false
}

func liveClaudeSession(bin string, ws *isolatedWorkspace, env []string, pluginDir, folder string) []lint.Diagnostic {
	stdout, _, code, err := runClaude(bin, ws, env, "auth", "status")
	if err != nil {
		return []lint.Diagnostic{{Msg: "claude auth status failed: " + err.Error()}}
	}
	loggedIn := code == 0 && (strings.Contains(stdout, `"loggedIn": true`) || strings.Contains(stdout, `"loggedIn":true`))
	hasKey := envHasValue(env, "ANTHROPIC_API_KEY") || envHasValue(env, "ANTHROPIC_AUTH_TOKEN") || envHasValue(env, "CLAUDE_CODE_OAUTH_TOKEN")
	if !loggedIn && !hasKey {
		return []lint.Diagnostic{{Msg: "--live needs a Claude Code login or ANTHROPIC_API_KEY. Default verify does not start a model session"}}
	}
	prompt := "List the skills you can use. Reply with only the full skill names, one per line. Keep any plugin prefix, as in plugin-name:skill-name."
	out, errOut, code, err := runClaude(bin, ws, env,
		"--plugin-dir", pluginDir,
		"-p",
		"--permission-mode", "dontAsk",
		"--no-session-persistence",
		prompt,
	)
	combined := strings.TrimSpace(out + "\n" + errOut)
	if err != nil {
		return []lint.Diagnostic{{Msg: "live Claude Code session failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "live Claude Code session failed"
		if combined != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", combined))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	// Claude Code ships its own skills, so an unprefixed name in the reply is
	// not proof that the staged skill loaded.
	if !liveReplyListsSkill(out, claudePluginName+":"+folder) {
		return []lint.Diagnostic{{Msg: fmt.Sprintf("live Claude Code session did not list skill %q", claudePluginName+":"+folder)}}
	}
	return nil
}

func runClaudeValidate(bin string, ws *isolatedWorkspace, env []string, path string, strict bool) []lint.Diagnostic {
	args := []string{"plugin", "validate", path, "--json"}
	if strict {
		args = append(args, "--strict")
	}
	stdout, stderr, code, err := runClaude(bin, ws, env, args...)
	if err != nil {
		return []lint.Diagnostic{{Path: path, Msg: "claude plugin validate failed: " + err.Error()}}
	}
	if report, ok := parseClaudeValidateJSON(stdout); ok {
		findings := findingsFromClaudeReport(report)
		if code != 0 && len(findings) == 0 {
			msg := "claude plugin validate failed"
			if strings.TrimSpace(stderr) != "" {
				msg += ": " + oneLine(fmt.Errorf("%s", stderr))
			}
			findings = append(findings, lint.Diagnostic{Path: path, Msg: msg})
		}
		if code == 0 {
			return nil
		}
		return findings
	}
	// Older Claude Code builds may not support --json. Fall back to the
	// human-readable verdict and the process exit code.
	textOut := strings.TrimSpace(stdout + "\n" + stderr)
	if code == 0 {
		return nil
	}
	msg := "claude plugin validate failed"
	if textOut != "" {
		msg += ": " + oneLine(fmt.Errorf("%s", textOut))
	} else {
		msg += fmt.Sprintf(" (exit %d)", code)
	}
	return []lint.Diagnostic{{Path: path, Msg: msg}}
}

type claudeValidateReport struct {
	Success  bool                   `json:"success"`
	Strict   bool                   `json:"strict"`
	Manifest *claudeValidateFile    `json:"manifest"`
	Contents []claudeValidateFile   `json:"contents"`
	Provides *claudeValidateProvide `json:"provides"`
}

type claudeValidateFile struct {
	File     string                `json:"file"`
	Type     string                `json:"type"`
	Errors   []claudeValidateIssue `json:"errors"`
	Warnings []claudeValidateIssue `json:"warnings"`
}

type claudeValidateIssue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type claudeValidateProvide struct {
	Skills []string `json:"skills"`
}

func parseClaudeValidateJSON(stdout string) (claudeValidateReport, bool) {
	stdout = strings.TrimSpace(stdout)
	if stdout == "" || stdout[0] != '{' {
		return claudeValidateReport{}, false
	}
	var report claudeValidateReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		return claudeValidateReport{}, false
	}
	return report, true
}

func findingsFromClaudeReport(report claudeValidateReport) []lint.Diagnostic {
	var findings []lint.Diagnostic
	add := func(file string, issues []claudeValidateIssue, kind string) {
		for _, issue := range issues {
			msg := issue.Message
			if msg == "" {
				msg = kind
			} else if issue.Path != "" {
				msg = issue.Path + ": " + msg
			}
			findings = append(findings, lint.Diagnostic{Path: file, Msg: msg})
		}
	}
	if report.Manifest != nil {
		add(report.Manifest.File, report.Manifest.Errors, "error")
		if report.Strict {
			add(report.Manifest.File, report.Manifest.Warnings, "warning")
		}
	}
	for _, file := range report.Contents {
		add(file.File, file.Errors, "error")
		add(file.File, file.Warnings, "warning")
	}
	if !report.Success && len(findings) == 0 {
		findings = append(findings, lint.Diagnostic{Msg: "claude plugin validate failed"})
	}
	if report.Success {
		return nil
	}
	return findings
}

func runClaude(bin string, ws *isolatedWorkspace, env []string, args ...string) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), claudeCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = ws.WorkDir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), stderr.String(), -1, fmt.Errorf("timed out after %s", claudeCmdTimeout)
	}
	if err == nil {
		return stdout.String(), stderr.String(), 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return stdout.String(), stderr.String(), ee.ExitCode(), nil
	}
	return stdout.String(), stderr.String(), -1, err
}

func dropEnv(env []string, keys ...string) []string {
	drop := map[string]struct{}{}
	for _, k := range keys {
		drop[k] = struct{}{}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, ok := splitEnv(kv)
		if ok {
			if envDropped(drop, key) {
				continue
			}
		}
		out = append(out, kv)
	}
	return out
}

func envDropped(drop map[string]struct{}, key string) bool {
	if _, skip := drop[key]; skip {
		return true
	}
	if runtime.GOOS != "windows" {
		return false
	}
	for k := range drop {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

func envKeysEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func envHasValue(env []string, key string) bool {
	for _, kv := range env {
		k, v, ok := splitEnv(kv)
		if ok && envKeysEqual(k, key) && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

func oneLine(err error) string {
	return strings.Join(strings.Fields(err.Error()), " ")
}
