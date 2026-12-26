package verify

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/rdegges/sk-lint/internal/lint"
)

const (
	opencodeHarnessName = "opencode"
	opencodeBinEnv      = "SK_LINT_OPENCODE"
	opencodeCmdTimeout  = 45 * time.Second
	opencodeSkillWait   = 20 * time.Second
	opencodeLiveTimeout = 90 * time.Second
	opencodeInstallURL  = "https://opencode.ai/docs/"
)

func init() {
	registerHarness(opencodeHarness{})
}

// opencodeHarness verifies a skill with the real OpenCode CLI.
//
// Default checks, none of which need a login or a model call:
//   - opencode --version
//   - opencode debug paths, which must stay inside the isolated workspace
//   - stage the skill at .opencode/skills/<name>/SKILL.md in that workspace
//   - start a private opencode serve and poll GET /api/skill until discovery finishes
//   - confirm the staged skill is listed and that SKILL.md can be read back
//
// `opencode --standalone api skill.list` is not used: on OpenCode 2.6 that
// one-shot call often returns before plugins finish loading, so the list is
// empty even when the skill is valid.
//
// Docs:
//
//	https://opencode.ai/docs/skills
//	https://opencode.ai/docs/cli
//	https://opencode.ai/docs/cli/commands
type opencodeHarness struct{}

func (opencodeHarness) Name() string { return opencodeHarnessName }

func (opencodeHarness) Verify(skillDir string, opt verifyOpts) (result verifyResult) {
	bin, err := lookOpenCode()
	if err != nil {
		return notInstalledResult(opencodeHarnessName, err.Error())
	}

	ws, err := createIsolatedWorkspace("sk-lint-opencode-")
	if err != nil {
		return failResult(opencodeHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	defer ws.Close()
	defer func() { result.Notes = ws.notes }()

	if err := os.MkdirAll(filepath.Join(ws.Home, ".local", "state"), 0o755); err != nil {
		return failResult(opencodeHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}
	tmpDir := filepath.Join(ws.Root, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return failResult(opencodeHarnessName, "", "cannot create isolated workspace: "+err.Error())
	}

	password, err := randomToken()
	if err != nil {
		return failResult(opencodeHarnessName, "", "cannot create isolated server password: "+err.Error())
	}

	env := opencodeEnv(ws, tmpDir, password, opt.live)

	version, verOut, err := opencodeVersion(bin, ws, env)
	if err != nil {
		msg := "cannot run opencode --version: " + err.Error()
		if strings.TrimSpace(verOut) != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", verOut))
		}
		return failResult(opencodeHarnessName, version, msg)
	}

	var findings []lint.Diagnostic
	findings = append(findings, checkOpenCodeIsolation(bin, ws, env)...)

	folder := skillFolderName(skillDir)
	staged, err := stageOpenCodeSkill(ws, skillDir, folder)
	if err != nil {
		findings = append(findings, lint.Diagnostic{Path: skillDir, Msg: "cannot stage skill for OpenCode: " + err.Error()})
		return failFindings(opencodeHarnessName, version, findings)
	}

	listed, discoverFindings := discoverOpenCodeSkill(bin, ws, env, password, staged, folder)
	findings = append(findings, discoverFindings...)

	if opt.live {
		findings = append(findings, liveOpenCodeSession(bin, ws, env, folder)...)
	}

	findings = rewriteOpenCodeFindings(skillDir, findings)
	if len(findings) > 0 {
		return failFindings(opencodeHarnessName, version, findings)
	}
	if listed == nil {
		return failResult(opencodeHarnessName, version, fmt.Sprintf("OpenCode did not discover skill %q", folder))
	}
	return verifyResult{Harness: opencodeHarnessName, Status: statusLoaded, Version: version}
}

func lookOpenCode() (string, error) {
	if override := strings.TrimSpace(os.Getenv(opencodeBinEnv)); override != "" {
		if filepath.IsAbs(override) || strings.ContainsAny(override, `/\`) {
			if _, err := os.Stat(override); err != nil {
				return "", fmt.Errorf("opencode executable not found at %s (%s is set). Install OpenCode from %s, or point %s at the opencode binary", override, opencodeBinEnv, opencodeInstallURL, opencodeBinEnv)
			}
			return override, nil
		}
		path, err := exec.LookPath(override)
		if err != nil {
			return "", fmt.Errorf("opencode executable %q not found (%s is set). Install OpenCode from %s, or point %s at the opencode binary", override, opencodeBinEnv, opencodeInstallURL, opencodeBinEnv)
		}
		return path, nil
	}
	path, err := exec.LookPath("opencode")
	if err != nil {
		return "", fmt.Errorf("opencode executable not found. Install OpenCode from %s, or set %s to the opencode binary", opencodeInstallURL, opencodeBinEnv)
	}
	return path, nil
}

func opencodeEnv(ws *isolatedWorkspace, tmpDir, password string, live bool) []string {
	env := isolatedEnv(ws, map[string]string{
		"XDG_STATE_HOME":                filepath.Join(ws.Home, ".local", "state"),
		"TMPDIR":                        tmpDir,
		"TMP":                           tmpDir,
		"TEMP":                          tmpDir,
		"OPENCODE_DISABLE_AUTOUPDATE":   "1",
		"OPENCODE_DISABLE_LSP_DOWNLOAD": "1",
		"OPENCODE_SERVER_PASSWORD":      password,
		"OPENCODE_SERVER_USERNAME":      "opencode",
	})
	// User config files and databases must not leak into the isolated run.
	env = dropEnv(env,
		"OPENCODE_CONFIG",
		"OPENCODE_CONFIG_DIR",
		"OPENCODE_CONFIG_CONTENT",
		"OPENCODE_TUI_CONFIG",
		"OPENCODE_DB",
	)
	if !live {
		env = dropEnv(env, "OPENCODE_AUTH_CONTENT", "OPENCODE_API_KEY")
	}
	return env
}

func opencodeVersion(bin string, ws *isolatedWorkspace, env []string) (string, string, error) {
	stdout, stderr, code, err := runOpenCode(bin, ws, env, opencodeCmdTimeout, "--version")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return "", out, err
	}
	if code != 0 {
		return "", out, fmt.Errorf("exit %d", code)
	}
	return parseOpenCodeVersion(stdout + "\n" + stderr), out, nil
}

func parseOpenCodeVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "opencode") {
			return strings.TrimPrefix(fields[1], "v")
		}
		if len(fields) > 0 {
			return strings.TrimPrefix(fields[0], "v")
		}
	}
	return ""
}

func checkOpenCodeIsolation(bin string, ws *isolatedWorkspace, env []string) []lint.Diagnostic {
	stdout, stderr, code, err := runOpenCode(bin, ws, env, opencodeCmdTimeout, "debug", "paths")
	out := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "opencode debug paths failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "opencode debug paths failed"
		if out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	paths := parseOpenCodePaths(stdout)
	if len(paths) == 0 {
		return []lint.Diagnostic{{Msg: "opencode debug paths did not report config locations"}}
	}
	var findings []lint.Diagnostic
	for _, key := range []string{"home", "config", "data", "cache", "state"} {
		path := paths[key]
		if path == "" {
			findings = append(findings, lint.Diagnostic{Msg: fmt.Sprintf("opencode debug paths did not report %s", key)})
			continue
		}
		if !pathInside(ws.Root, path) {
			findings = append(findings, lint.Diagnostic{Msg: fmt.Sprintf("OpenCode %s path %s is outside the isolated workspace", key, path)})
		}
	}
	return findings
}

func parseOpenCodePaths(out string) map[string]string {
	paths := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		paths[strings.ToLower(fields[0])] = fields[1]
	}
	return paths
}

func sameOpenCodePath(a, b string) bool {
	a = normalizeOpenCodePath(a)
	b = normalizeOpenCodePath(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// normalizeOpenCodePath turns a path into a comparable absolute form.
// macOS reports temp dirs as /var/folders/..., which is a symlink to
// /private/var/folders/.... Windows temp dirs can also appear as 8.3 names
// such as RUNNER~1. OpenCode and os.Getwd often return the resolved path,
// so comparison has to follow those links. EvalSymlinks fails when the last
// component does not exist yet, which is normal for OpenCode config/data
// paths, so the existing prefix is resolved and the missing suffix is kept.
func normalizeOpenCodePath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	} else {
		abs = filepath.Clean(abs)
	}
	return evalOpenCodePath(abs)
}

func evalOpenCodePath(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	var missing []string
	cur := path
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return path
		}
		missing = append([]string{filepath.Base(cur)}, missing...)
		cur = parent
		resolved, err = filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{resolved}, missing...)
			return filepath.Join(parts...)
		}
	}
}

func pathInside(root, path string) bool {
	absRoot := normalizeOpenCodePath(root)
	absPath := normalizeOpenCodePath(path)
	if absRoot == "" || absPath == "" {
		return false
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

type opencodeStage struct {
	skillFile string
}

func stageOpenCodeSkill(ws *isolatedWorkspace, skillDir, folder string) (opencodeStage, error) {
	dest := filepath.Join(ws.WorkDir, ".opencode", "skills", folder)
	if err := ws.stageSkill(skillDir, dest); err != nil {
		return opencodeStage{}, err
	}
	return opencodeStage{skillFile: filepath.Join(dest, lint.SkillFileName)}, nil
}

type opencodeSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

type opencodeSkillList struct {
	Data []opencodeSkill `json:"data"`
}

func discoverOpenCodeSkill(bin string, ws *isolatedWorkspace, env []string, password string, staged opencodeStage, folder string) (*opencodeSkill, []lint.Diagnostic) {
	srv, err := startOpenCodeServer(bin, ws, env)
	if err != nil {
		return nil, []lint.Diagnostic{{Msg: "cannot start isolated OpenCode server: " + err.Error()}}
	}
	defer srv.Close()

	found, skills, err := waitOpenCodeSkill(srv.URL, password, folder, staged.skillFile)
	if err != nil {
		msg := "OpenCode skill discovery failed: " + err.Error()
		if log := strings.TrimSpace(srv.Output()); log != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", log))
		}
		return nil, []lint.Diagnostic{{Msg: msg}}
	}
	if found == nil {
		msg := fmt.Sprintf("OpenCode did not discover skill %q from .opencode/skills", folder)
		if len(skills) == 0 {
			msg = "OpenCode skill discovery returned an empty list"
		}
		return nil, []lint.Diagnostic{{
			Path: staged.skillFile,
			Msg:  msg,
		}}
	}

	var findings []lint.Diagnostic
	if strings.TrimSpace(found.Description) == "" {
		findings = append(findings, lint.Diagnostic{
			Path: staged.skillFile,
			Msg:  fmt.Sprintf("OpenCode loaded skill %q but it has no description, so the model will not be offered it", folder),
		})
	}
	if err := readOpenCodeSkillFile(srv.URL, password, folder); err != nil {
		findings = append(findings, lint.Diagnostic{
			Path: staged.skillFile,
			Msg:  "OpenCode could not read the staged SKILL.md: " + err.Error(),
		})
	}
	return found, findings
}

func matchOpenCodeSkill(skills []opencodeSkill, folder, stagedFile string) *opencodeSkill {
	for i := range skills {
		skill := skills[i]
		if skill.ID != folder && skill.Name != folder {
			continue
		}
		if skill.Path == "" || strings.HasPrefix(skill.Path, "skill://") {
			continue
		}
		if sameOpenCodePath(skill.Path, stagedFile) {
			return &skills[i]
		}
	}
	return nil
}

func liveOpenCodeSession(bin string, ws *isolatedWorkspace, env []string, folder string) []lint.Diagnostic {
	prompt := "List the skills you can use. Reply with only the skill IDs, one per line."
	stdout, stderr, code, err := runOpenCode(bin, ws, env, opencodeLiveTimeout,
		"--standalone", "run", "--auto", "--archived", "--format", "json", prompt)
	combined := strings.TrimSpace(stdout + "\n" + stderr)
	if err != nil {
		return []lint.Diagnostic{{Msg: "live OpenCode session failed: " + err.Error()}}
	}
	if code != 0 {
		msg := "live OpenCode session failed"
		if combined != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", combined))
		}
		return []lint.Diagnostic{{Msg: msg}}
	}
	text := openCodeLiveText(stdout)
	if text == "" {
		text = combined
	}
	if !liveReplyListsSkill(text, folder) {
		return []lint.Diagnostic{{Msg: fmt.Sprintf("live OpenCode session did not list skill %q", folder)}}
	}
	return nil
}

func openCodeLiveText(stdout string) string {
	var b strings.Builder
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			if line != "" {
				b.WriteString(line)
				b.WriteByte('\n')
			}
			continue
		}
		var rec struct {
			Type string `json:"type"`
			Part struct {
				Text string `json:"text"`
			} `json:"part"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			b.WriteString(line)
			b.WriteByte('\n')
			continue
		}
		if rec.Part.Text != "" {
			b.WriteString(rec.Part.Text)
			b.WriteByte('\n')
			continue
		}
		if rec.Text != "" {
			b.WriteString(rec.Text)
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

func rewriteOpenCodeFindings(skillDir string, findings []lint.Diagnostic) []lint.Diagnostic {
	skillFile := filepath.Join(skillDir, lint.SkillFileName)
	seen := map[string]struct{}{}
	out := make([]lint.Diagnostic, 0, len(findings))
	for _, d := range findings {
		if d.Path != "" && (strings.HasSuffix(d.Path, lint.SkillFileName) || strings.Contains(d.Path, string(os.PathSeparator)+".opencode"+string(os.PathSeparator))) {
			d.Path = skillFile
		} else if d.Path != "" && strings.Contains(d.Path, "sk-lint-opencode-") {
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

func runOpenCode(bin string, ws *isolatedWorkspace, env []string, timeout time.Duration, args ...string) (string, string, int, error) {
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

type opencodeServer struct {
	cmd    *exec.Cmd
	URL    string
	mu     sync.Mutex
	output bytes.Buffer
}

func startOpenCodeServer(bin string, ws *isolatedWorkspace, env []string) (*opencodeServer, error) {
	cmd := exec.Command(bin, "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir = ws.WorkDir
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	srv := &opencodeServer{cmd: cmd}
	urlCh := make(chan string, 1)
	go srv.capture(stdout, urlCh)
	go srv.capture(stderr, urlCh)

	timer := time.NewTimer(opencodeCmdTimeout)
	defer timer.Stop()
	select {
	case url := <-urlCh:
		srv.URL = url
		return srv, nil
	case <-timer.C:
		srv.Close()
		msg := "timed out waiting for OpenCode to listen"
		if out := strings.TrimSpace(srv.Output()); out != "" {
			msg += ": " + oneLine(fmt.Errorf("%s", out))
		}
		return nil, errors.New(msg)
	}
}

func (s *opencodeServer) capture(r io.Reader, urlCh chan<- string) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		s.mu.Lock()
		s.output.WriteString(line)
		s.output.WriteByte('\n')
		s.mu.Unlock()
		if url := parseOpenCodeListenURL(line); url != "" {
			select {
			case urlCh <- url:
			default:
			}
		}
	}
}

func (s *opencodeServer) Output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.output.String()
}

func (s *opencodeServer) Close() {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return
	}
	_ = s.cmd.Process.Kill()
	done := make(chan struct{})
	go func() {
		_ = s.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func parseOpenCodeListenURL(line string) string {
	line = strings.TrimSpace(line)
	const prefix = "server listening on "
	if !strings.HasPrefix(strings.ToLower(line), prefix) {
		return ""
	}
	url := strings.TrimSpace(line[len(prefix):])
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return strings.TrimRight(url, "/")
	}
	return ""
}

func waitOpenCodeSkill(baseURL, password, folder, stagedFile string) (*opencodeSkill, []opencodeSkill, error) {
	deadline := time.Now().Add(opencodeSkillWait)
	var lastErr error
	var lastSkills []opencodeSkill
	stable := 0
	for time.Now().Before(deadline) {
		skills, err := fetchOpenCodeSkills(baseURL, password)
		if err != nil {
			lastErr = err
			stable = 0
		} else {
			lastSkills = skills
			if found := matchOpenCodeSkill(skills, folder, stagedFile); found != nil {
				return found, skills, nil
			}
			// Built-in skills can appear before project skills. Keep polling
			// until the staged skill shows up, or until a non-empty list stays
			// unchanged long enough that discovery has settled.
			if len(skills) > 0 {
				stable++
				if stable >= 8 {
					return nil, skills, nil
				}
			} else {
				stable = 0
				lastErr = errors.New("skill list is still empty")
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("timed out")
	}
	if len(lastSkills) > 0 {
		return nil, lastSkills, nil
	}
	return nil, lastSkills, lastErr
}

func fetchOpenCodeSkills(baseURL, password string) ([]opencodeSkill, error) {
	body, code, err := openCodeGET(baseURL+"/api/skill", password)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("GET /api/skill returned HTTP %d: %s", code, oneLine(fmt.Errorf("%s", body)))
	}
	var report opencodeSkillList
	if err := json.Unmarshal([]byte(body), &report); err != nil {
		return nil, fmt.Errorf("cannot parse skill list: %w", err)
	}
	return report.Data, nil
}

func readOpenCodeSkillFile(baseURL, password, folder string) error {
	url := baseURL + "/api/experimental/skill/" + folder + "/file/SKILL.md"
	body, code, err := openCodeGET(url, password)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", code, oneLine(fmt.Errorf("%s", body)))
	}
	return nil
}

func openCodeGET(url, password string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	if password != "" {
		req.SetBasicAuth("opencode", password)
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:       nil,
			DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", resp.StatusCode, err
	}
	return string(data), resp.StatusCode, nil
}

func randomToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}
