package verify

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func useFakePi(t *testing.T) {
	t.Helper()
	t.Setenv("SK_LINT_PI", os.Args[0])
	t.Setenv("SK_LINT_FAKE_PI", "1")
	for _, key := range piAPIKeyEnv {
		t.Setenv(key, "")
	}
}

func TestVerifyMissingPi(t *testing.T) {
	t.Setenv("SK_LINT_PI", filepath.Join(t.TempDir(), "missing-pi"))
	t.Setenv("SK_LINT_FAKE_PI", "")
	dir := skillDir(t, "needs-pi", basicMD("needs-pi", "Needs the Pi CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "pi", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("lint should still pass: stdout=%q", stdout)
	}
	if !strings.Contains(stderr, "pi executable not found") || !strings.Contains(stderr, "SK_LINT_PI") {
		t.Fatalf("stderr %q", stderr)
	}
	if !strings.Contains(stderr, "https://github.com/earendil-works/pi") {
		t.Fatalf("missing install hint: %q", stderr)
	}
}

func TestVerifyPiSuccess(t *testing.T) {
	useFakePi(t)
	dir := skillDir(t, "good-skill", basicMD("good-skill", "A skill Pi can load."))
	stdout, stderr, code := runVerify(t, "--harness=pi", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, mustAbs(t, dir)+": ok") {
		t.Fatalf("stdout %q", stdout)
	}
	if !strings.Contains(stdout, "pi 1.10.0: loaded") {
		t.Fatalf("missing harness status: %q", stdout)
	}
}

func TestVerifyPiFailureCapturesDiagnostics(t *testing.T) {
	useFakePi(t)
	dir := skillDir(t, "bad-skill", "no frontmatter\nPI_VALIDATE_FAIL\n")
	stdout, stderr, code := runVerify(t, "--harness", "pi", dir)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "missing YAML frontmatter") {
		t.Fatalf("lint diagnostic missing: %q", stderr)
	}
	if !strings.Contains(stderr, "pi") || !strings.Contains(stderr, "failed") {
		t.Fatalf("harness failure missing: %q", stderr)
	}
	if !strings.Contains(stderr, "forced skill load failure") && !strings.Contains(stderr, "did not discover skill") && !strings.Contains(stderr, "description is required") {
		t.Fatalf("pi diagnostic missing: %q", stderr)
	}
}

func TestVerifyPiDiscoverFailure(t *testing.T) {
	useFakePi(t)
	t.Setenv("SK_LINT_FAKE_PI_DISCOVER", "fail")
	dir := skillDir(t, "detail-skill", basicMD("detail-skill", "Discovery should fail."))
	stdout, stderr, code := runVerify(t, "--harness", "pi", dir)
	if code != 1 || !strings.Contains(stderr, "did not discover skill") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVerifyPiIsolationLeavesUserHomeAlone(t *testing.T) {
	useFakePi(t)
	logPath := filepath.Join(t.TempDir(), "pi-calls.jsonl")
	t.Setenv("SK_LINT_FAKE_PI_LOG", logPath)

	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	realPi := filepath.Join(realHome, ".pi")
	before, beforeErr := os.Stat(realPi)
	beforeList := dirListing(t, realPi)

	dir := skillDir(t, "iso-skill", basicMD("iso-skill", "Must stay inside a temp workspace."))
	stdout, stderr, code := runVerify(t, "--harness", "pi", dir)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("fake pi was not invoked")
	}
	var isolatedRoots []string
	for _, line := range lines {
		var rec struct {
			Home             string `json:"home"`
			UserProfile      string `json:"userprofile"`
			PiCodingAgentDir string `json:"pi_coding_agent_dir"`
			Cwd              string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.Home == "" || rec.PiCodingAgentDir == "" {
			t.Fatalf("missing isolation env: %s", line)
		}
		if samePath(rec.Home, realHome) {
			t.Fatalf("pi ran with the real home directory: %s", line)
		}
		if rec.UserProfile != "" && samePath(rec.UserProfile, realHome) {
			t.Fatalf("pi ran with the real USERPROFILE: %s", line)
		}
		if strings.Contains(rec.PiCodingAgentDir, realPi) && samePath(filepath.Dir(rec.PiCodingAgentDir), realHome) {
			t.Fatalf("PI_CODING_AGENT_DIR pointed at the real config: %s", line)
		}
		if rec.Cwd != "" && (samePath(rec.Cwd, realHome) || samePath(rec.Cwd, dir)) {
			t.Fatalf("pi cwd was not the isolated workspace: %s", line)
		}
		isolatedRoots = append(isolatedRoots, rec.PiCodingAgentDir, rec.Home, rec.Cwd)
	}
	for _, path := range isolatedRoots {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("isolated path still exists after verify: %s", path)
		}
	}

	after, afterErr := os.Stat(realPi)
	if (beforeErr == nil) != (afterErr == nil) {
		t.Fatalf("real ~/.pi existence changed")
	}
	if beforeErr == nil && afterErr == nil && !before.ModTime().Equal(after.ModTime()) && beforeList != dirListing(t, realPi) {
		t.Fatalf("real ~/.pi changed during verify")
	}
	if beforeList != dirListing(t, realPi) {
		t.Fatalf("real ~/.pi listing changed")
	}
}

func TestVerifyPiLiveRequiresAuth(t *testing.T) {
	useFakePi(t)
	dir := skillDir(t, "live-skill", basicMD("live-skill", "Live check needs auth."))
	_, stderr, code := runVerify(t, "--harness", "pi", "--live", dir)
	if code != 1 || !strings.Contains(stderr, "--live needs a Pi provider API key") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestVerifyPiLiveSuccess(t *testing.T) {
	useFakePi(t)
	t.Setenv("SK_LINT_FAKE_PI_AUTH", "1")
	dir := skillDir(t, "live-ok", basicMD("live-ok", "Live check with fake auth."))
	stdout, stderr, code := runVerify(t, "--harness", "pi", "--live", dir)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "pi 1.10.0: loaded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestPiRealCLI(t *testing.T) {
	bin := realPiBin()
	if bin == "" {
		t.Skip("pi CLI is not installed")
	}
	t.Setenv("SK_LINT_PI", bin)
	t.Setenv("SK_LINT_FAKE_PI", "")

	good := skillDir(t, "real-good", basicMD("real-good", "A valid skill for the real Pi CLI."))
	stdout, stderr, code := runVerify(t, "--harness", "pi", good)
	if code != 0 || stderr != "" {
		t.Fatalf("valid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "pi ") || !strings.Contains(stdout, ": loaded") {
		t.Fatalf("stdout %q", stdout)
	}

	bad := skillDir(t, "real-bad", "---\n- not a mapping\n---\n# bad\n")
	stdout, stderr, code = runVerify(t, "--harness", "pi", bad)
	if code != 1 {
		t.Fatalf("invalid skill code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "pi") {
		t.Fatalf("expected Pi diagnostics, stderr=%q", stderr)
	}
}

func realPiBin() string {
	if p := strings.TrimSpace(os.Getenv("SK_LINT_REAL_PI")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("pi"); err == nil {
		return p
	}
	for _, p := range []string{
		"/tmp/pi-install/node_modules/.bin/pi",
		"/tmp/pi-old/node_modules/.bin/pi",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
