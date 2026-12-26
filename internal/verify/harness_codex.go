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
	codexHarnessName = "codex"
	codexBinEnv      = "SK_LINT_CODEX"
	codexCmdTimeout  = 45 * time.Second
	codexLiveTimeout = 90 * time.Second
	codexInstallDocs = "https://developers.openai.com/codex/cli"
)

func init() {
	registerHarness(codexHarness{})
}

// codexHarness verifies a skill with the real Codex CLI.
//
// Default checks, none of which need a login or a model call:
//   - codex --version
//   - stage the skill at .agents/skills/<name> in an isolated workspace
//   - Codex app-server skills/list, which loads repo skills and reports parse errors
//   - Codex debug prompt-input, which renders the model-visible skill list
//
// Docs:
//
//	https://developers.openai.com/codex/skills
//	https://developers.openai.com/codex/cli/reference
//	https://github.com/openai/codex
type codexHarness struct{}

func (codexHarness) Name() string { return codexHarnessName }

func (codexHarness) Verify(skillDir string, opt verifyOpts) (result verifyResult) {
	bin, err := lookCodex()
	if err != nil {
		return notInstalledResult(codexHarnessName, err.Error())
	}

	ws, err := createIsolatedWorkspace("sk-lint-codex-")
	if err != nil {
		return failResult(codexHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	defer ws.Close()
	defer func() { result.Notes = ws.notes }()

	if err := writeCodexHomeConfig(ws.ConfigDir); err != nil {
		return failResult(codexHarnessName, "", "cannot prepare isolated Codex home: "+err.Error())
	}

	env := isolatedEnv(ws, map[string]string{
		"CODEX_HOME":        ws.ConfigDir,
		"CODEX_SQLITE_HOME": ws.ConfigDir,
	})
	// Default verification must not spend a key or start a billed session.
	if !opt.live {
		env = dropEnv(env, "OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN")
	}

	version, verOut, err := codexVersion(bin, ws, env)
	if err != nil {
		msg := "cannot run codex --version: " + err.Error()
		if strings.TrimSpace(verOut) != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", verOut))
		}
		return failResult(codexHarnessName, version, msg)
	}

	folder := skillFolderName(skillDir)
	staged, err := stageCodexSkill(ws, skillDir, folder)
	if err != nil {
		return failFindings(codexHarnessName, version, []lint.Diagnostic{{
			Path: skillDir,
			Msg:  "cannot stage skill for Codex: " + err.Error(),
		}})
	}

	var findings []lint.Diagnostic
	listFindings, listed, listOK := listCodexSkills(bin, ws, env, staged)
	promptFindings, promptListed, promptOK := promptCodexSkills(bin, ws, env, staged)

	if listOK {
		findings = append(findings, listFindings...)
		if !listed && len(listFindings) == 0 {
			findings = append(findings, lint.Diagnostic{
				Path: staged.skillFile,
				Msg:  fmt.Sprintf("Codex skills/list did not load skill %q from the isolated workspace", folder),
			})
		}
	}
	if promptOK {
		findings = append(findings, promptFindings...)
		if !promptListed && len(promptFindings) == 0 && (listed || !listOK) {
			findings = append(findings, lint.Diagnostic{
				Path: staged.skillFile,
				Msg:  fmt.Sprintf("Codex debug prompt-input did not list skill %q", folder),
			})
		}
	}
	if !listOK && !promptOK {
		findings = append(findings, listFindings...)
		findings = append(findings, promptFindings...)
		findings = append(findings, lint.Diagnostic{
			Msg: "Codex did not expose a local skill listing. Need app-server skills/list or debug prompt-input",
		})
	} else if !listOK && !(promptOK && promptListed) {
		findings = append(findings, listFindings...)
	}

	if opt.live {
		findings = append(findings, liveCodexSession(bin, ws, env, folder)...)
	}

	findings = rewriteCodexFindings(skillDir, findings)
	if len(findings) > 0 {
		return failFindings(codexHarnessName, version, findings)
	}
	return verifyResult{Harness: codexHarnessName, Status: statusLoaded, Version: version}
}

type codexStage struct {
	skillDir  string
	skillFile string
	folder    string
}

func lookCodex() (string, error) {
	if override := strings.TrimSpace(os.Getenv(codexBinEnv)); override != "" {
		if filepath.IsAbs(override) || strings.ContainsAny(override, `/\`) {
			if _, err := os.Stat(override); err != nil {
				return "", fmt.Errorf("codex executable not found at %s (%s is set). Install Codex CLI from %s, or point %s at the codex binary", override, codexBinEnv, codexInstallDocs, codexBinEnv)
			}
			return override, nil
		}
		path, err := exec.LookPath(override)
		if err != nil {
			return "", fmt.Errorf("codex executable %q not found (%s is set). Install Codex CLI from %s, or point %s at the codex binary", override, codexBinEnv, codexInstallDocs, codexBinEnv)
		}
		return path, nil
	}
	path, err := exec.LookPath("codex")
	if err != nil {
		return "", fmt.Errorf("codex executable not found. Install Codex CLI from %s, or set %s to the codex binary", codexInstallDocs, codexBinEnv)
	}
	return path, nil
}

func writeCodexHomeConfig(codexHome string) error {
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		return err
	}
	// Keep verification local: no analytics, file-backed auth in the temp home,
	// and no dependency on the user's real ~/.codex/config.toml.
	cfg := strings.Join([]string{
		"cli_auth_credentials_store = \"file\"",
		"",
		"[analytics]",
		"enabled = false",
		"",
	}, "\n")
	return os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(cfg), 0o644)
}

func stageCodexSkill(ws *isolatedWorkspace, skillDir, folder string) (codexStage, error) {
	dest := filepath.Join(ws.WorkDir, ".agents", "skills", folder)
	if err := ws.stageSkill(skillDir, dest); err != nil {
		return codexStage{}, err
	}
	return codexStage{
		skillDir:  dest,
		skillFile: filepath.Join(dest, lint.SkillFileName),
		folder:    folder,
	}, nil
}

func codexVersion(bin string, ws *isolatedWorkspace, env []string) (string, string, error) {
	stdout, stderr, code, err := runCodex(bin, ws, env, codexCmdTimeout, "--version")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return "", out, err
	}
	if code != 0 {
		return "", out, fmt.Errorf("exit %d", code)
	}
	return parseCodexVersion(stdout + "\n" + stderr), out, nil
}

func parseCodexVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "WARNING:") {
			continue
		}
		fields := strings.Fields(line)
		for _, field := range fields {
			if looksLikeVersion(field) {
				return field
			}
		}
		if len(fields) > 0 {
			return fields[len(fields)-1]
		}
	}
	return ""
}

func looksLikeVersion(s string) bool {
	if s == "" {
		return false
	}
	dots := 0
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.':
			dots++
		default:
			return false
		}
	}
	return digits > 0 && dots > 0
}

func listCodexSkills(bin string, ws *isolatedWorkspace, env []string, staged codexStage) ([]lint.Diagnostic, bool, bool) {
	result, err := runCodexSkillsList(bin, ws, env)
	if err != nil {
		return []lint.Diagnostic{{Msg: "codex skills/list failed: " + err.Error()}}, false, false
	}
	var findings []lint.Diagnostic
	listed := false
	for _, entry := range result.Data {
		for _, skill := range entry.Skills {
			if codexPathMatches(skill.Path, staged) {
				listed = true
			}
		}
		for _, issue := range entry.Errors {
			if !codexPathMatches(issue.Path, staged) && issue.Path != "" {
				continue
			}
			msg := strings.TrimSpace(issue.Message)
			if msg == "" {
				msg = "Codex failed to load the staged skill"
			}
			findings = append(findings, lint.Diagnostic{Path: issue.Path, Msg: msg})
		}
	}
	return findings, listed, true
}

type codexSkillsListResult struct {
	Data []codexSkillsListEntry `json:"data"`
}

type codexSkillsListEntry struct {
	Cwd    string             `json:"cwd"`
	Skills []codexLoadedSkill `json:"skills"`
	Errors []codexSkillError  `json:"errors"`
}

type codexLoadedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Scope       string `json:"scope"`
	Enabled     *bool  `json:"enabled"`
}

type codexSkillError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func runCodexSkillsList(bin string, ws *isolatedWorkspace, env []string) (codexSkillsListResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), codexCmdTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, "app-server", "--stdio")
	cmd.Dir = ws.WorkDir
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return codexSkillsListResult{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return codexSkillsListResult{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return codexSkillsListResult{}, err
	}
	defer stopCodexProcess(cmd)

	reader := bufio.NewReaderSize(stdout, 64*1024)
	if err := writeCodexRPC(stdin, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"clientInfo":   map[string]string{"name": "sk-lint", "version": "0.0.0"},
			"capabilities": map[string]any{"experimentalApi": true},
		},
	}); err != nil {
		return codexSkillsListResult{}, wrapCodexRPCError(err, stderr.String(), ctx)
	}
	if _, err := readCodexRPCResult(ctx, reader, 1); err != nil {
		return codexSkillsListResult{}, wrapCodexRPCError(err, stderr.String(), ctx)
	}
	if err := writeCodexRPC(stdin, map[string]any{
		"jsonrpc": "2.0",
		"method":  "initialized",
		"params":  map[string]any{},
	}); err != nil {
		return codexSkillsListResult{}, wrapCodexRPCError(err, stderr.String(), ctx)
	}
	if err := writeCodexRPC(stdin, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "skills/list",
		"params":  map[string]any{"cwd": ws.WorkDir},
	}); err != nil {
		return codexSkillsListResult{}, wrapCodexRPCError(err, stderr.String(), ctx)
	}
	raw, err := readCodexRPCResult(ctx, reader, 2)
	if err != nil {
		return codexSkillsListResult{}, wrapCodexRPCError(err, stderr.String(), ctx)
	}
	_ = stdin.Close()

	var result codexSkillsListResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return codexSkillsListResult{}, fmt.Errorf("cannot parse skills/list result: %w", err)
	}
	if len(result.Data) == 0 {
		// Some builds may return the entry object at the top level.
		var entry codexSkillsListEntry
		if err := json.Unmarshal(raw, &entry); err == nil && (len(entry.Skills) > 0 || len(entry.Errors) > 0 || entry.Cwd != "") {
			result.Data = []codexSkillsListEntry{entry}
		}
	}
	return result, nil
}

func writeCodexRPC(w io.Writer, msg map[string]any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

func readCodexRPCResult(ctx context.Context, reader *bufio.Reader, wantID int) (json.RawMessage, error) {
	type outcome struct {
		raw json.RawMessage
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				if len(bytes.TrimSpace(line)) == 0 {
					ch <- outcome{err: err}
					return
				}
			}
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				if err != nil {
					ch <- outcome{err: err}
					return
				}
				continue
			}
			var envelope struct {
				ID     json.RawMessage `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if jsonErr := json.Unmarshal(line, &envelope); jsonErr != nil {
				if err != nil {
					ch <- outcome{err: err}
					return
				}
				continue
			}
			if len(envelope.ID) == 0 {
				if err != nil {
					ch <- outcome{err: io.ErrUnexpectedEOF}
					return
				}
				continue
			}
			var id int
			if jsonErr := json.Unmarshal(envelope.ID, &id); jsonErr != nil || id != wantID {
				if err != nil {
					ch <- outcome{err: err}
					return
				}
				continue
			}
			if envelope.Error != nil {
				msg := envelope.Error.Message
				if msg == "" {
					msg = fmt.Sprintf("rpc error %d", envelope.Error.Code)
				}
				ch <- outcome{err: errors.New(msg)}
				return
			}
			ch <- outcome{raw: envelope.Result}
			return
		}
	}()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("timed out after %s", codexCmdTimeout)
	case got := <-ch:
		return got.raw, got.err
	}
}

func wrapCodexRPCError(err error, stderr string, ctx context.Context) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("timed out after %s", codexCmdTimeout)
	}
	msg := err.Error()
	if extra := strings.TrimSpace(stderr); extra != "" {
		msg += ": " + oneLine(fmt.Errorf("%s", extra))
	}
	return errors.New(msg)
}

func stopCodexProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
}

func promptCodexSkills(bin string, ws *isolatedWorkspace, env []string, staged codexStage) ([]lint.Diagnostic, bool, bool) {
	stdout, stderr, code, err := runCodex(bin, ws, env, codexCmdTimeout, "debug", "prompt-input")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "codex debug prompt-input failed: " + err.Error()}}, false, false
	}
	if code != 0 {
		// Older Codex builds may not ship debug prompt-input. skills/list is
		// enough on its own when that command is missing.
		if strings.Contains(strings.ToLower(out), "unrecognized") || strings.Contains(strings.ToLower(out), "unknown") {
			return nil, false, false
		}
		msg := "codex debug prompt-input failed"
		if out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		} else {
			msg += fmt.Sprintf(" (exit %d)", code)
		}
		return []lint.Diagnostic{{Msg: msg}}, false, true
	}
	return nil, codexPromptListsSkill(stdout, staged), true
}

func codexPromptListsSkill(out string, staged codexStage) bool {
	text := slashPathText(codexPromptText(out))
	slashFile := slashPathText(staged.skillFile)
	if slashFile != "" && strings.Contains(text, slashFile) {
		return true
	}
	if strings.Contains(text, "/.agents/skills/"+staged.folder+"/SKILL.md") {
		return true
	}
	// Codex 0.176+ prompt-input abbreviates skill roots:
	//   `r1` = `/tmp/.../work/.agents/skills`
	//   - real-good: (file: r1/real-good/SKILL.md)
	// Windows JSON escapes backslashes, so matching has to happen on the
	// decoded prompt text with separators normalized to '/'.
	if strings.Contains(text, "/.agents/skills") && strings.Contains(text, "/"+staged.folder+"/SKILL.md") {
		return true
	}
	return strings.Contains(text, "- "+staged.folder+":") && strings.Contains(text, staged.folder+"/SKILL.md")
}

func codexPromptText(out string) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return ""
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(out), &items); err == nil {
		var b strings.Builder
		for _, item := range items {
			if text, ok := item["text"].(string); ok {
				b.WriteString(text)
				b.WriteByte('\n')
			}
		}
		if b.Len() > 0 {
			return b.String()
		}
	}
	return out
}

func slashPathText(s string) string {
	s = strings.ReplaceAll(s, `\\`, `/`)
	s = strings.ReplaceAll(s, `\`, `/`)
	return s
}

func liveCodexSession(bin string, ws *isolatedWorkspace, env []string, folder string) []lint.Diagnostic {
	stdout, stderr, code, err := runCodex(bin, ws, env, codexCmdTimeout, "login", "status")
	if err != nil {
		return []lint.Diagnostic{{Msg: "codex login status failed: " + err.Error()}}
	}
	statusOut := strings.TrimSpace(stdout + "\n" + stderr)
	loggedIn := code == 0 && !strings.Contains(strings.ToLower(statusOut), "not logged in")
	hasKey := envHasValue(env, "CODEX_API_KEY") || envHasValue(env, "OPENAI_API_KEY") || envHasValue(env, "CODEX_ACCESS_TOKEN")
	if !loggedIn && !hasKey {
		return []lint.Diagnostic{{Msg: "--live needs a Codex login or CODEX_API_KEY. Default verify does not start a model session"}}
	}
	prompt := "List the skills you can use. Reply with only the skill names, one per line."
	out, errOut, code, err := runCodex(bin, ws, env, codexLiveTimeout,
		"exec",
		"--skip-git-repo-check",
		"--ephemeral",
		"--sandbox", "read-only",
		"--color", "never",
		prompt,
	)
	combined := strings.TrimSpace(out + "\n" + errOut)
	if err != nil {
		return []lint.Diagnostic{{Msg: "live Codex session failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "live Codex session failed"
		if combined != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", combined))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	if !liveReplyListsSkill(out, folder) {
		return []lint.Diagnostic{{Msg: fmt.Sprintf("live Codex session did not list skill %q", folder)}}
	}
	return nil
}

func runCodex(bin string, ws *isolatedWorkspace, env []string, timeout time.Duration, args ...string) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = ws.WorkDir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return stdout.String(), stderr.String(), -1, fmt.Errorf("timed out after %s", timeout)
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

func rewriteCodexFindings(skillDir string, findings []lint.Diagnostic) []lint.Diagnostic {
	skillFile := filepath.Join(skillDir, lint.SkillFileName)
	seen := map[string]struct{}{}
	out := make([]lint.Diagnostic, 0, len(findings))
	for _, d := range findings {
		if d.Path != "" && (strings.HasSuffix(d.Path, lint.SkillFileName) || strings.Contains(d.Path, "sk-lint-codex-")) {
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

func codexSamePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return a == b
	}
	return aa == bb
}

func codexPathMatches(path string, staged codexStage) bool {
	if path == "" {
		return false
	}
	clean := filepath.Clean(path)
	if codexSamePath(clean, staged.skillFile) || codexSamePath(clean, staged.skillDir) {
		return true
	}
	slash := filepath.ToSlash(clean)
	return strings.HasSuffix(slash, "/.agents/skills/"+staged.folder+"/SKILL.md") ||
		strings.HasSuffix(slash, "/.agents/skills/"+staged.folder)
}
