package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/rdegges/sk-lint/internal/lint"
)

const (
	cursorHarnessName = "cursor"
	cursorBinEnv      = "SK_LINT_CURSOR"
	cursorCmdTimeout  = 45 * time.Second
)

// cursorHarness verifies a skill with Cursor / Grok Build.
//
// Default checks, none of which need a login or a model call:
//   - CLI --version
//   - stage the skill into an isolated workspace under .cursor/skills,
//     .agents/skills, and .grok/skills
//   - when the CLI supports it, `--trust inspect --json`, which must list
//     the staged skill
//   - the legacy Cursor Agent CLI has no inspect command, so without --live
//     the result there is "not verified"
//
// --live starts a short print-mode session and checks that the reply
// lists the skill. That path needs a login or API key.
//
// Docs:
//
//	https://cursor.com/docs/skills
//	https://cursor.com/docs/cli/overview
//	https://docs.grok.com/build/cli/reference
//	https://docs.grok.com/build/features/skills-plugins-marketplaces
type cursorHarness struct{}

func init() {
	registerHarness(cursorHarness{})
}

func (cursorHarness) Name() string { return cursorHarnessName }

func (cursorHarness) Verify(skillDir string, opt verifyOpts) (result verifyResult) {
	bin, err := lookCursor()
	if err != nil {
		return notInstalledResult(cursorHarnessName, err.Error())
	}

	ws, err := createIsolatedWorkspace("sk-lint-cursor-")
	if err != nil {
		return failResult(cursorHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	defer ws.Close()
	defer func() { result.Notes = ws.notes }()

	cursorHome := filepath.Join(ws.Home, ".cursor")
	grokHome := filepath.Join(ws.Home, ".grok")
	for _, dir := range []string{cursorHome, grokHome, filepath.Join(ws.Home, ".agents")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return failResult(cursorHarnessName, "", "cannot create isolated workspace: "+err.Error())
		}
	}

	env := isolatedEnv(ws, map[string]string{
		"CURSOR_CONFIG_DIR": cursorHome,
		"GROK_HOME":         grokHome,
		"NO_OPEN_BROWSER":   "1",
	})
	// Default verification must not spend a key or start a billed session.
	if !opt.live {
		env = dropEnv(env, "CURSOR_API_KEY", "CURSOR_API_KEY_FILE", "GROK_BUILD_API_KEY", "XAI_API_KEY")
	}

	version, verOut, err := cursorVersion(bin, ws, env)
	if err != nil {
		msg := "cannot run Cursor / Grok Build --version: " + err.Error()
		if strings.TrimSpace(verOut) != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", verOut))
		}
		return failResult(cursorHarnessName, version, msg)
	}

	folder := skillFolderName(skillDir)
	var findings []lint.Diagnostic

	if err := stageCursorSkill(ws, skillDir, folder); err != nil {
		findings = append(findings, lint.Diagnostic{Path: skillDir, Msg: "cannot stage skill for Cursor / Grok Build: " + err.Error()})
		return failFindings(cursorHarnessName, version, findings)
	}

	var unverified []lint.Diagnostic
	if cursorSupportsInspect(bin, ws, env) {
		findings = append(findings, discoverCursorSkillInspect(bin, ws, env, folder)...)
	} else if status, reason := checkCursorAgentCLI(ws, folder); status == statusFailed {
		findings = append(findings, reason)
	} else if !opt.live {
		// A live session that lists the skill is real evidence, so only a
		// default run is left unverified.
		unverified = append(unverified, reason)
	}

	if opt.live {
		findings = append(findings, liveCursorSession(bin, ws, env, folder)...)
	}

	findings = rewriteCursorFindings(skillDir, findings)
	if len(findings) > 0 {
		return failFindings(cursorHarnessName, version, findings)
	}
	if len(unverified) > 0 {
		return verifyResult{Harness: cursorHarnessName, Status: statusNotVerified, Version: version, Findings: unverified}
	}
	return verifyResult{Harness: cursorHarnessName, Status: statusLoaded, Version: version}
}

func rewriteCursorFindings(skillDir string, findings []lint.Diagnostic) []lint.Diagnostic {
	skillFile := filepath.Join(skillDir, lint.SkillFileName)
	seen := map[string]struct{}{}
	out := make([]lint.Diagnostic, 0, len(findings))
	for _, d := range findings {
		if d.Path != "" && (strings.HasSuffix(d.Path, lint.SkillFileName) || strings.Contains(d.Path, "sk-lint-cursor-")) {
			if strings.HasSuffix(d.Path, lint.SkillFileName) {
				d.Path = skillFile
			} else {
				d.Path = skillDir
			}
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

func lookCursor() (string, error) {
	if override := strings.TrimSpace(os.Getenv(cursorBinEnv)); override != "" {
		if filepath.IsAbs(override) || strings.ContainsAny(override, `/\`) {
			if _, err := os.Stat(override); err != nil {
				return "", fmt.Errorf("Cursor / Grok Build executable not found at %s (%s is set). Install Grok Build from https://cursor.com/docs/cli/overview or the Cursor Agent CLI, or point %s at the grok, cursor-agent, or agent binary", override, cursorBinEnv, cursorBinEnv)
			}
			return override, nil
		}
		path, err := exec.LookPath(override)
		if err != nil {
			return "", fmt.Errorf("Cursor / Grok Build executable %q not found (%s is set). Install Grok Build from https://cursor.com/docs/cli/overview or the Cursor Agent CLI, or point %s at the grok, cursor-agent, or agent binary", override, cursorBinEnv, cursorBinEnv)
		}
		return path, nil
	}
	for _, name := range []string{"grok", "cursor-agent", "agent", "cursor"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if name == "agent" || name == "cursor" {
			if !looksLikeCursorCLI(path) {
				continue
			}
		}
		return path, nil
	}
	return "", fmt.Errorf("Cursor / Grok Build executable not found. Install Grok Build from https://cursor.com/docs/cli/overview (`grok`) or the Cursor Agent CLI (`cursor-agent`), or set %s to the binary", cursorBinEnv)
}

// looksLikeCursorCLI keeps a random `agent` or `cursor` binary on PATH from
// being treated as Grok Build or the Cursor Agent CLI.
func looksLikeCursorCLI(bin string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	_ = cmd.Run()
	text := strings.ToLower(stdout.String() + "\n" + stderr.String())
	if strings.Contains(text, "grok") || strings.Contains(text, "cursor") {
		return true
	}
	cmd = exec.CommandContext(ctx, bin, "--help")
	stdout.Reset()
	stderr.Reset()
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	_ = cmd.Run()
	text = strings.ToLower(stdout.String() + "\n" + stderr.String())
	return strings.Contains(text, "grok build") || strings.Contains(text, "cursor agent") || strings.Contains(text, "start the cursor agent")
}

func cursorVersion(bin string, ws *isolatedWorkspace, env []string) (string, string, error) {
	stdout, stderr, code, err := runCursor(bin, ws, env, "--version")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return "", out, err
	}
	if code != 0 {
		return "", out, fmt.Errorf("exit %d", code)
	}
	return parseCursorVersion(stdout + "\n" + stderr), out, nil
}

func parseCursorVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if strings.EqualFold(fields[0], "grok") && len(fields) > 1 {
			return fields[1]
		}
		return fields[0]
	}
	return ""
}

func stageCursorSkill(ws *isolatedWorkspace, skillDir, folder string) error {
	dests := []string{
		filepath.Join(ws.WorkDir, ".cursor", "skills", folder),
		filepath.Join(ws.WorkDir, ".agents", "skills", folder),
		filepath.Join(ws.WorkDir, ".grok", "skills", folder),
	}
	for _, dest := range dests {
		if err := ws.stageSkill(skillDir, dest); err != nil {
			return err
		}
	}
	return nil
}

func cursorSupportsInspect(bin string, ws *isolatedWorkspace, env []string) bool {
	stdout, stderr, _, err := runCursor(bin, ws, env, "inspect", "--json")
	if err != nil {
		return false
	}
	if _, ok := parseCursorInspectJSON(stdout); ok {
		return true
	}
	combined := strings.ToLower(stdout + "\n" + stderr)
	if strings.Contains(combined, "unknown option") ||
		strings.Contains(combined, "unknown command") ||
		strings.Contains(combined, "unexpected argument") ||
		strings.Contains(combined, "unsupported args") {
		return false
	}
	// inspect exists but failed. The discovery step reports that failure.
	return strings.TrimSpace(combined) != ""
}

func discoverCursorSkillInspect(bin string, ws *isolatedWorkspace, env []string, folder string) []lint.Diagnostic {
	// Project skills are omitted until the workspace is trusted. --trust is a
	// global flag and must come before the inspect subcommand.
	stdout, stderr, code, err := runCursor(bin, ws, env, "--trust", "inspect", "--json")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "Cursor / Grok Build inspect failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "Cursor / Grok Build inspect failed"
		if out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	report, ok := parseCursorInspectJSON(stdout)
	if !ok {
		msg := "Cursor / Grok Build inspect did not return JSON"
		if out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	if !report.ProjectTrusted {
		return []lint.Diagnostic{{Msg: "Cursor / Grok Build inspect did not trust the isolated workspace, so project skills were not loaded"}}
	}
	if cursorInspectListsSkill(report, folder) {
		return nil
	}
	msg := fmt.Sprintf("Cursor / Grok Build did not discover skill %q from the staged workspace", folder)
	if names := cursorInspectSkillNames(report); names != "" {
		msg += ": inspect listed " + names
	} else {
		msg += ": inspect listed no project skills"
	}
	return []lint.Diagnostic{{Path: filepath.Join(ws.WorkDir, ".cursor", "skills", folder, lint.SkillFileName), Msg: msg}}
}

func cursorInspectSkillNames(report cursorInspectReport) string {
	names := make([]string, 0, len(report.Skills))
	for _, skill := range report.Skills {
		if skill.Name != "" {
			names = append(names, skill.Name)
		}
	}
	return strings.Join(names, ", ")
}

type cursorInspectReport struct {
	ProjectTrusted bool                 `json:"projectTrusted"`
	Skills         []cursorInspectSkill `json:"skills"`
}

type cursorInspectSkill struct {
	Name   string `json:"name"`
	Source struct {
		Type string `json:"type"`
		Path string `json:"path"`
	} `json:"source"`
}

func parseCursorInspectJSON(stdout string) (cursorInspectReport, bool) {
	stdout = strings.TrimSpace(stdout)
	if stdout == "" || stdout[0] != '{' {
		return cursorInspectReport{}, false
	}
	var report cursorInspectReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		return cursorInspectReport{}, false
	}
	return report, true
}

// cursorInspectListsSkill compares whole names: the name inspect lists, or the
// skill's own folder. Looking for the folder anywhere in the path would match
// a skill named "skills" or "work" against every other skill, because those
// are also folders above it.
func cursorInspectListsSkill(report cursorInspectReport, folder string) bool {
	for _, skill := range report.Skills {
		if skill.Name == folder || cursorSkillFolder(skill.Source.Path) == folder {
			return true
		}
	}
	return false
}

// cursorSkillFolder is the name of the skill's own folder. source is the path
// of the SKILL.md or of the folder.
func cursorSkillFolder(source string) string {
	if source == "" {
		return ""
	}
	source = path.Clean(filepath.ToSlash(source))
	if strings.EqualFold(path.Base(source), lint.SkillFileName) {
		source = path.Dir(source)
	}
	return path.Base(source)
}

// checkCursorAgentCLI covers the legacy Cursor Agent CLI, which has no
// inspect or skill-validate command. sk-lint can only see its own staged copy
// there, which says nothing about whether the CLI loads the skill. A missing
// SKILL.md is a failure; anything else is not verified. --live is the path
// that gets an answer from this CLI.
func checkCursorAgentCLI(ws *isolatedWorkspace, folder string) (harnessStatus, lint.Diagnostic) {
	staged := filepath.Join(ws.WorkDir, ".cursor", "skills", folder, lint.SkillFileName)
	if !fileExists(staged) {
		return statusFailed, lint.Diagnostic{
			Path: staged,
			Msg:  fmt.Sprintf("Cursor Agent CLI has no inspect command, and staged skill %q is missing SKILL.md", folder),
		}
	}
	return statusNotVerified, lint.Diagnostic{
		Msg: fmt.Sprintf("this CLI did not provide a skill listing (inspect --json), so sk-lint cannot tell whether it loads skill %q. Install Grok Build, or use --live", folder),
	}
}

func liveCursorSession(bin string, ws *isolatedWorkspace, env []string, folder string) []lint.Diagnostic {
	if !cursorLiveAuthenticated(bin, ws, env) {
		return []lint.Diagnostic{{Msg: "--live needs a Cursor / Grok Build login, CURSOR_API_KEY, GROK_BUILD_API_KEY, or XAI_API_KEY. Default verify does not start a model session"}}
	}
	prompt := "List the skills you can use. Reply with only the skill names, one per line."
	var stdout, stderr string
	var code int
	var err error
	if cursorSupportsInspect(bin, ws, env) {
		stdout, stderr, code, err = runCursor(bin, ws, env, "--trust", "--permission-mode", "dontAsk", "-p", prompt)
	} else {
		stdout, stderr, code, err = runCursor(bin, ws, env, "--trust", "--workspace", ws.WorkDir, "--mode", "ask", "-p", "--output-format", "text", prompt)
	}
	combined := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "live Cursor / Grok Build session failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "live Cursor / Grok Build session failed"
		if combined != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", combined))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	if !liveReplyListsSkill(stdout, folder) {
		return []lint.Diagnostic{{Msg: fmt.Sprintf("live Cursor / Grok Build session did not list skill %q", folder)}}
	}
	return nil
}

func cursorLiveAuthenticated(bin string, ws *isolatedWorkspace, env []string) bool {
	if envHasValue(env, "CURSOR_API_KEY") || envHasValue(env, "GROK_BUILD_API_KEY") || envHasValue(env, "XAI_API_KEY") || envHasValue(env, "CURSOR_API_KEY_FILE") {
		return true
	}
	for _, args := range [][]string{
		{"whoami", "--format", "json"},
		{"status", "--format", "json"},
	} {
		stdout, _, code, err := runCursor(bin, ws, env, args...)
		if err != nil || code != 0 {
			continue
		}
		if strings.Contains(stdout, `"isAuthenticated": true`) || strings.Contains(stdout, `"isAuthenticated":true`) {
			return true
		}
	}
	return false
}

func runCursor(bin string, ws *isolatedWorkspace, env []string, args ...string) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cursorCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = ws.WorkDir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), stderr.String(), -1, fmt.Errorf("timed out after %s", cursorCmdTimeout)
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
