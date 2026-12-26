package verify

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/rdegges/sk-lint/internal/lint"
)

// isolatedWorkspace is a throwaway tree used by Layer 2. Harness processes
// run with HOME, USERPROFILE, and harness config dirs pointing inside Root
// so a verify run never writes the user's real config.
type isolatedWorkspace struct {
	Root      string
	Home      string
	ConfigDir string
	WorkDir   string

	// notes lists the parts of the skill that staging left out.
	notes []lint.Diagnostic
}

func createIsolatedWorkspace(prefix string) (*isolatedWorkspace, error) {
	root, err := os.MkdirTemp("", prefix)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	ws := &isolatedWorkspace{
		Root:      root,
		Home:      filepath.Join(root, "home"),
		ConfigDir: filepath.Join(root, "config"),
		WorkDir:   filepath.Join(root, "work"),
	}
	for _, dir := range []string{
		ws.Home,
		ws.ConfigDir,
		ws.WorkDir,
		filepath.Join(ws.Home, ".config"),
		filepath.Join(ws.Home, ".cache"),
		filepath.Join(ws.Home, ".local", "share"),
		filepath.Join(ws.Home, "AppData", "Roaming"),
		filepath.Join(ws.Home, "AppData", "Local"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			_ = removeAllRetry(root)
			return nil, err
		}
	}
	return ws, nil
}

func (ws *isolatedWorkspace) Close() error {
	if ws == nil || ws.Root == "" {
		return nil
	}
	// Leave the process cwd where it was. Windows cannot delete a directory
	// that is still the current directory or that still has an open handle.
	return removeAllRetry(ws.Root)
}

// isolatedEnv copies the current environment, then overrides home and config
// locations. Extra keys replace any inherited value with the same name.
func isolatedEnv(ws *isolatedWorkspace, extra map[string]string) []string {
	overrides := map[string]string{
		"HOME":            ws.Home,
		"USERPROFILE":     ws.Home,
		"XDG_CONFIG_HOME": filepath.Join(ws.Home, ".config"),
		"XDG_CACHE_HOME":  filepath.Join(ws.Home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(ws.Home, ".local", "share"),
		"APPDATA":         filepath.Join(ws.Home, "AppData", "Roaming"),
		"LOCALAPPDATA":    filepath.Join(ws.Home, "AppData", "Local"),
	}
	for k, v := range extra {
		overrides[k] = v
	}
	env := os.Environ()
	out := make([]string, 0, len(env)+len(overrides))
	seen := map[string]struct{}{}
	for _, kv := range env {
		key, _, ok := splitEnv(kv)
		if !ok {
			out = append(out, kv)
			continue
		}
		canon := envKey(key)
		if val, replace := lookupOverride(overrides, key); replace {
			if _, already := seen[canon]; already {
				continue
			}
			out = append(out, key+"="+val)
			seen[canon] = struct{}{}
			continue
		}
		out = append(out, kv)
	}
	for key, val := range overrides {
		canon := envKey(key)
		if _, ok := seen[canon]; ok {
			continue
		}
		out = append(out, key+"="+val)
		seen[canon] = struct{}{}
	}
	return out
}

func envKey(key string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func lookupOverride(overrides map[string]string, key string) (string, bool) {
	if val, ok := overrides[key]; ok {
		return val, true
	}
	if runtime.GOOS != "windows" {
		return "", false
	}
	for k, val := range overrides {
		if strings.EqualFold(k, key) {
			return val, true
		}
	}
	return "", false
}

func splitEnv(kv string) (string, string, bool) {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i], kv[i+1:], true
		}
	}
	return "", "", false
}

func removeAllRetry(path string) error {
	var err error
	for i := 0; i < 8; i++ {
		err = os.RemoveAll(path)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		if runtime.GOOS != "windows" {
			return err
		}
		time.Sleep(time.Duration(25*(i+1)) * time.Millisecond)
	}
	return err
}

// stageSkill copies the skill folder into dest and records a note for each
// directory symlink that was left out. A harness can stage the same skill in
// several places, so repeated notes are dropped.
func (ws *isolatedWorkspace) stageSkill(skillDir, dest string) error {
	skipped, err := copyDir(skillDir, dest)
	for _, rel := range skipped {
		note := lint.Diagnostic{
			Path: filepath.Join(skillDir, rel),
			Msg:  "directory symlink was not copied into the isolated workspace, so its contents were not checked",
		}
		if !slices.Contains(ws.notes, note) {
			ws.notes = append(ws.notes, note)
		}
	}
	return err
}

// copyDir copies a skill folder into dest. The source path is resolved so a
// skill folder that is itself a symlink is staged as real files. Nested
// directory symlinks are skipped: Claude Code's plugin validator does not
// follow them, and copying the target could escape the skill folder. The
// skipped links are returned as paths relative to src.
//
// File permissions are kept, so bundled scripts stay executable. Directories
// are always 0755, because a read-only one could not be filled or deleted.
func copyDir(src, dest string) (skipped []string, err error) {
	resolved, err := filepath.EvalSymlinks(src)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", src)
	}
	err = filepath.Walk(resolved, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(resolved, path)
		if err != nil {
			return err
		}
		target := dest
		if rel != "." {
			target = filepath.Join(dest, rel)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			followed, err := os.Stat(path)
			if err != nil {
				return err
			}
			if followed.IsDir() {
				// Walk does not descend into symlinks. SkipDir here would
				// skip the rest of the parent directory instead.
				skipped = append(skipped, rel)
				return nil
			}
			fi = followed
		}
		if fi.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFile(path, target, fi.Mode().Perm())
	})
	return skipped, err
}

func copyFile(src, dest string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	// The mode passed to OpenFile is filtered by the umask.
	return os.Chmod(dest, perm)
}
