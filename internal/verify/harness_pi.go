package verify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rdegges/sk-lint/internal/lint"
)

const (
	piHarnessName = "pi"
	piBinEnv      = "SK_LINT_PI"
	piCmdTimeout  = 45 * time.Second
)

// piAPIKeyEnv is the set of provider credentials Pi documents. Default
// verification drops them so a run cannot start a billed session. --live
// keeps them.
var piAPIKeyEnv = []string{
	"ANTHROPIC_API_KEY",
	"ANTHROPIC_AUTH_TOKEN",
	"ANTHROPIC_OAUTH_TOKEN",
	"OPENAI_API_KEY",
	"AZURE_OPENAI_API_KEY",
	"GEMINI_API_KEY",
	"GROQ_API_KEY",
	"CEREBRAS_API_KEY",
	"XAI_API_KEY",
	"OPENROUTER_API_KEY",
	"MISTRAL_API_KEY",
	"DEEPSEEK_API_KEY",
	"TOGETHER_API_KEY",
	"FIREWORKS_API_KEY",
	"AWS_ACCESS_KEY_ID",
	"AWS_SECRET_ACCESS_KEY",
	"AWS_BEARER_TOKEN_BEDROCK",
}

// piHarness verifies a skill with the real Pi coding-agent CLI.
//
// Default checks, none of which need a login or a model call:
//   - pi --version
//   - stage the skill into an isolated workspace at the locations Pi discovers:
//     <agent-dir>/skills, ~/.agents/skills, .pi/skills, and .agents/skills
//   - pi --mode rpc get_commands, which lists loaded skills without prompting a model
//   - the same RPC check with --no-skills --skill <staged skill>
//
// Docs:
//
//	https://docs.pi.dev/latest/skills
//	https://docs.pi.dev/latest/cli
//	https://github.com/earendil-works/pi
//	https://github.com/badlogic/pi-mono
type piHarness struct{}

func init() {
	registerHarness(piHarness{})
}

func (piHarness) Name() string { return piHarnessName }

func (piHarness) Verify(skillDir string, opt verifyOpts) verifyResult {
	bin, err := lookPi()
	if err != nil {
		return failResult(piHarnessName, "", err.Error())
	}

	ws, err := createIsolatedWorkspace("sk-lint-pi-")
	if err != nil {
		return failResult(piHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	defer ws.Close()

	env := isolatedEnv(ws, map[string]string{
		"PI_CODING_AGENT_DIR":         ws.ConfigDir,
		"PI_CODING_AGENT_SESSION_DIR": filepath.Join(ws.Root, "sessions"),
		"PI_OFFLINE":                  "1",
		"PI_TELEMETRY":                "0",
		"PI_SKIP_VERSION_CHECK":       "1",
	})
	if err := os.MkdirAll(filepath.Join(ws.Root, "sessions"), 0o755); err != nil {
		return failResult(piHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	// Default verification must not spend a key or start a billed session.
	if !opt.live {
		env = dropEnv(env, piAPIKeyEnv...)
	}

	version, verOut, err := piVersion(bin, ws, env)
	if err != nil {
		msg := "cannot run pi --version: " + err.Error()
		if strings.TrimSpace(verOut) != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", verOut))
		}
		return failResult(piHarnessName, version, msg)
	}

	flags := probePiFlags(bin, ws, env)
	folder := skillFolderName(skillDir)
	staged, err := stagePiSkill(ws, skillDir, folder)
	if err != nil {
		return failFindings(piHarnessName, version, []lint.Diagnostic{{
			Path: skillDir,
			Msg:  "cannot stage skill for Pi: " + err.Error(),
		}})
	}

	var findings []lint.Diagnostic
	findings = append(findings, discoverPiSkill(bin, ws, env, flags, folder)...)
	findings = append(findings, loadPiSkillExplicit(bin, ws, env, flags, staged.explicitDir, folder)...)

	if opt.live {
		findings = append(findings, livePiSession(bin, ws, env, flags, folder)...)
	}

	findings = rewritePiFindings(skillDir, findings)
	if len(findings) > 0 {
		return failFindings(piHarnessName, version, findings)
	}
	return verifyResult{Harness: piHarnessName, Passed: true, Version: version}
}

type piStage struct {
	explicitDir string
}

type piFlags struct {
	approve  bool
	agentDir bool
	noMCP    bool
}

func lookPi() (string, error) {
	if override := strings.TrimSpace(os.Getenv(piBinEnv)); override != "" {
		if filepath.IsAbs(override) || strings.ContainsAny(override, `/\`) {
			if _, err := os.Stat(override); err != nil {
				return "", fmt.Errorf("pi executable not found at %s (%s is set). Install Pi from https://github.com/earendil-works/pi (npm install -g @earendil-works/pi-coding-agent), or point %s at the pi binary", override, piBinEnv, piBinEnv)
			}
			return override, nil
		}
		path, err := exec.LookPath(override)
		if err != nil {
			return "", fmt.Errorf("pi executable %q not found (%s is set). Install Pi from https://github.com/earendil-works/pi (npm install -g @earendil-works/pi-coding-agent), or point %s at the pi binary", override, piBinEnv, piBinEnv)
		}
		return path, nil
	}
	path, err := exec.LookPath("pi")
	if err != nil {
		return "", fmt.Errorf("pi executable not found. Install Pi from https://github.com/earendil-works/pi (npm install -g @earendil-works/pi-coding-agent), or set %s to the pi binary", piBinEnv)
	}
	return path, nil
}

func piVersion(bin string, ws *isolatedWorkspace, env []string) (string, string, error) {
	stdout, stderr, code, err := runPi(bin, ws, env, nil, "--version")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return "", out, err
	}
	if code != 0 {
		return "", out, fmt.Errorf("exit %d", code)
	}
	return parsePiVersion(stdout + "\n" + stderr), out, nil
}

func parsePiVersion(out string) string {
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

func probePiFlags(bin string, ws *isolatedWorkspace, env []string) piFlags {
	stdout, stderr, _, err := runPi(bin, ws, env, nil, "--help")
	help := stdout + "\n" + stderr
	if err != nil && strings.TrimSpace(help) == "" {
		return piFlags{}
	}
	return piFlags{
		approve:  strings.Contains(help, "--approve"),
		agentDir: strings.Contains(help, "--agent-dir"),
		noMCP:    strings.Contains(help, "--no-mcp"),
	}
}

func stagePiSkill(ws *isolatedWorkspace, skillDir, folder string) (piStage, error) {
	destinations := []string{
		filepath.Join(ws.ConfigDir, "skills", folder),
		filepath.Join(ws.Home, ".pi", "agent", "skills", folder),
		filepath.Join(ws.Home, ".agents", "skills", folder),
		filepath.Join(ws.WorkDir, ".pi", "skills", folder),
		filepath.Join(ws.WorkDir, ".agents", "skills", folder),
	}
	for _, dest := range destinations {
		if err := copyDir(skillDir, dest); err != nil {
			return piStage{}, err
		}
	}
	return piStage{explicitDir: destinations[0]}, nil
}

func discoverPiSkill(bin string, ws *isolatedWorkspace, env []string, flags piFlags, folder string) []lint.Diagnostic {
	args := piRPCBaseArgs(ws, flags, true)
	return checkPiSkillLoaded(bin, ws, env, args, folder, "Pi did not discover skill")
}

func loadPiSkillExplicit(bin string, ws *isolatedWorkspace, env []string, flags piFlags, skillPath, folder string) []lint.Diagnostic {
	args := piRPCBaseArgs(ws, flags, false)
	args = append(args, "--no-skills", "--skill", skillPath)
	return checkPiSkillLoaded(bin, ws, env, args, folder, "Pi did not load skill from --skill")
}

func piRPCBaseArgs(ws *isolatedWorkspace, flags piFlags, approveProject bool) []string {
	args := []string{
		"--mode", "rpc",
		"--no-session",
		"--offline",
		"--no-extensions",
		"--no-prompt-templates",
		"--no-themes",
		"--no-context-files",
	}
	if flags.agentDir {
		args = append(args, "--agent-dir", ws.ConfigDir)
	}
	if flags.noMCP {
		args = append(args, "--no-mcp")
	}
	if approveProject && flags.approve {
		args = append(args, "--approve")
	}
	return args
}

func checkPiSkillLoaded(bin string, ws *isolatedWorkspace, env []string, args []string, folder, missPrefix string) []lint.Diagnostic {
	stdout, stderr, code, err := runPi(bin, ws, env, strings.NewReader("{\"id\":\"sk-lint\",\"type\":\"get_commands\"}\n"), args...)
	if err != nil {
		return []lint.Diagnostic{{Msg: "pi rpc get_commands failed: " + err.Error()}}
	}
	commands, ok := parsePiCommands(stdout)
	if !ok {
		msg := "pi rpc get_commands failed"
		combined := strings.TrimSpace(stdout + "\n" + stderr)
		if combined != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", combined))
		} else if code != 0 {
			msg += fmt.Sprintf(" (exit %d)", code)
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	if piCommandsListSkill(commands, folder) {
		return piSkillDiagnostics(stderr, folder)
	}
	findings := piSkillDiagnostics(stderr, folder)
	msg := fmt.Sprintf("%s %q", missPrefix, folder)
	if extra := piUsefulStderr(stderr); extra != "" {
		msg += ": " + extra
	}
	findings = append(findings, lint.Diagnostic{Msg: msg})
	return findings
}

type piRPCResponse struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Command string `json:"command"`
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Data    *struct {
		Commands []piRPCCommand `json:"commands"`
	} `json:"data"`
}

type piRPCCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	SourceInfo  *struct {
		Path string `json:"path"`
	} `json:"sourceInfo"`
}

func parsePiCommands(stdout string) ([]piRPCCommand, bool) {
	scanner := bufio.NewScanner(strings.NewReader(stdout))
	// Skill descriptions can be long; raise the default token limit.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line[0] != '{' {
			continue
		}
		var resp piRPCResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			continue
		}
		if resp.Type != "response" || resp.Command != "get_commands" {
			continue
		}
		if !resp.Success || resp.Data == nil {
			return nil, false
		}
		return resp.Data.Commands, true
	}
	return nil, false
}

func piCommandsListSkill(commands []piRPCCommand, folder string) bool {
	want := "skill:" + folder
	for _, cmd := range commands {
		if cmd.Source != "" && cmd.Source != "skill" {
			continue
		}
		if cmd.Name == want || cmd.Name == folder {
			return true
		}
		if cmd.SourceInfo != nil {
			path := filepath.ToSlash(cmd.SourceInfo.Path)
			if strings.Contains(path, "/"+folder+"/SKILL.md") || strings.HasSuffix(path, "/"+folder) {
				return true
			}
		}
	}
	return false
}

func piSkillDiagnostics(stderr, folder string) []lint.Diagnostic {
	var findings []lint.Diagnostic
	for _, line := range strings.Split(stderr, "\n") {
		trim := strings.TrimSpace(stripANSI(line))
		if trim == "" || piNoiseLine(trim) {
			continue
		}
		lower := strings.ToLower(trim)
		if strings.Contains(lower, "skill") || strings.Contains(lower, "description") || strings.Contains(lower, "frontmatter") || strings.Contains(lower, strings.ToLower(folder)) {
			findings = append(findings, lint.Diagnostic{Msg: trim})
		}
	}
	return findings
}

func piUsefulStderr(stderr string) string {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		trim := strings.TrimSpace(stripANSI(line))
		if trim == "" || piNoiseLine(trim) {
			continue
		}
		lines = append(lines, trim)
	}
	return strings.Join(lines, " ")
}

func piNoiseLine(line string) bool {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "no models available"):
		return true
	case strings.Contains(lower, "use /login"):
		return true
	case strings.Contains(lower, "docs/providers.md"):
		return true
	case strings.Contains(lower, "docs/models.md"):
		return true
	case strings.HasPrefix(lower, "warning: no models"):
		return true
	}
	return false
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < '@' || s[i] > '~') {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func livePiSession(bin string, ws *isolatedWorkspace, env []string, flags piFlags, folder string) []lint.Diagnostic {
	if !piHasAuth(env) && !piHasModels(bin, ws, env, flags) {
		return []lint.Diagnostic{{Msg: "--live needs a Pi provider API key in the environment. Default verify does not start a model session, and isolation hides saved Pi logins in the real home directory"}}
	}
	args := []string{
		"--print",
		"--no-session",
		"--offline",
		"--no-extensions",
		"--no-prompt-templates",
		"--no-themes",
		"--no-context-files",
	}
	if flags.agentDir {
		args = append(args, "--agent-dir", ws.ConfigDir)
	}
	if flags.noMCP {
		args = append(args, "--no-mcp")
	}
	if flags.approve {
		args = append(args, "--approve")
	}
	args = append(args, "List the skills you can use. Reply with only the skill names, one per line.")
	stdout, stderr, code, err := runPi(bin, ws, env, nil, args...)
	combined := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "live Pi session failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "live Pi session failed"
		if combined != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", combined))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	if !strings.Contains(strings.ToLower(combined), strings.ToLower(folder)) &&
		!strings.Contains(strings.ToLower(combined), strings.ToLower("skill:"+folder)) {
		return []lint.Diagnostic{{Msg: fmt.Sprintf("live Pi session did not mention skill %q", folder)}}
	}
	return nil
}

func piHasAuth(env []string) bool {
	for _, key := range piAPIKeyEnv {
		if envHasValue(env, key) {
			return true
		}
	}
	return false
}

func piHasModels(bin string, ws *isolatedWorkspace, env []string, flags piFlags) bool {
	args := []string{"--offline", "--list-models"}
	if flags.agentDir {
		args = append(args, "--agent-dir", ws.ConfigDir)
	}
	stdout, stderr, _, err := runPi(bin, ws, env, nil, args...)
	if err != nil {
		return false
	}
	out := strings.ToLower(stdout + "\n" + stderr)
	if strings.Contains(out, "no models available") {
		return false
	}
	return strings.TrimSpace(stdout) != ""
}

func rewritePiFindings(skillDir string, findings []lint.Diagnostic) []lint.Diagnostic {
	skillFile := filepath.Join(skillDir, lint.SkillFileName)
	seen := map[string]struct{}{}
	out := make([]lint.Diagnostic, 0, len(findings))
	for _, d := range findings {
		if d.Path != "" && (strings.HasSuffix(d.Path, lint.SkillFileName) || strings.Contains(d.Path, string(os.PathSeparator)+"skills"+string(os.PathSeparator))) {
			d.Path = skillFile
		} else if d.Path != "" && strings.Contains(d.Path, "sk-lint-pi-") {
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

func runPi(bin string, ws *isolatedWorkspace, env []string, stdin io.Reader, args ...string) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), piCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = ws.WorkDir
	cmd.Env = env
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), stderr.String(), -1, fmt.Errorf("timed out after %s", piCmdTimeout)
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
