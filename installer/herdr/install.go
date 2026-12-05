// Package herdr installs the Camp workspace mod into a Herdr Desktop profile.
package herdr

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

//go:embed mod/*.js mod/*.json
var assets embed.FS

type Connection struct {
	Launcher string `json:"launcher"`
	Profile  string `json:"profile"`
	Server   string `json:"server"`
}

func Home() (string, error) {
	if root := os.Getenv("HERDR_APP_HOME"); root != "" {
		return filepath.Abs(root)
	}
	if root := os.Getenv("XDG_CONFIG_HOME"); root != "" {
		return filepath.Abs(filepath.Join(root, "herdr-app"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "herdr-app"), nil
}

// Install publishes a complete mod directory. Repeated installs of the
// identical bundle are harmless. Updates preserve user edits and Herdr metadata.
func DraftDir(home string) string { return filepath.Join(home, "data", "camp-review-drafts") }

func Install(home string, cfg Connection) (string, error) {
	if !filepath.IsAbs(cfg.Launcher) || cfg.Profile == "" || cfg.Server == "" {
		return "", errors.New("Herdr needs an absolute Camp launcher and a saved profile")
	}
	if err := os.MkdirAll(DraftDir(home), 0700); err != nil {
		return "", err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	modDir := filepath.Join(home, "mods")
	target := filepath.Join(modDir, "camp-workspace")
	files := map[string][]byte{"connection.js": append([]byte("export default "), append(data, '\n')...)}
	for _, name := range []string{"main.js", "mod.json"} {
		body, err := assets.ReadFile("mod/" + name)
		if err != nil {
			return "", err
		}
		files[name] = body
	}
	unlock, err := lockMods(modDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	manifest, err := json.Marshal(hashes(files))
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(target); err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("Herdr mod path is not a directory: %s", target)
		}
		return target, update(target, files, manifest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	files[manifestName] = manifest
	stage, err := os.MkdirTemp(modDir, ".camp-workspace-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(stage, name), content, 0600); err != nil {
			return "", err
		}
	}
	return target, os.Rename(stage, target)
}

const manifestName = ".camp-managed.json"

func lockMods(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".camp-install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func hashes(files map[string][]byte) map[string]string {
	out := make(map[string]string, len(files))
	for name, content := range files {
		out[name] = fileHash(content)
	}
	return out
}

func fileHash(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

func manifestAt(dir string) (map[string]string, error) {
	body, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, err
	}
	var files map[string]string
	if err := json.Unmarshal(body, &files); err != nil {
		return nil, err
	}
	if len(files) != 3 || files["main.js"] == "" || files["mod.json"] == "" || files["connection.js"] == "" {
		return nil, fmt.Errorf("invalid Camp mod manifest")
	}
	return files, nil
}

func update(dir string, files map[string][]byte, manifest []byte) error {
	saved, err := manifestAt(dir)
	if err != nil {
		return fmt.Errorf("could not identify an existing Camp installation at %s: %w", dir, err)
	}
	var missing int
	for name, next := range files {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			missing++
			continue
		}
		if err != nil || (fileHash(body) != saved[name] && fileHash(body) != fileHash(next)) {
			return fmt.Errorf("Camp mod file %s was changed", name)
		}
	}
	if missing != 0 && missing != len(files) {
		return fmt.Errorf("the installed Camp mod has missing files")
	}
	for name, body := range files {
		if err := replaceFile(dir, name, body); err != nil {
			return err
		}
	}
	return replaceFile(dir, manifestName, manifest)
}

func replaceFile(dir, name string, body []byte) error {
	file, err := os.CreateTemp(dir, ".camp-update-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}

// Uninstall removes only managed, unmodified files. Retaining a changed
// installation as a unit keeps the user's remaining mod functional.
func Uninstall(home string) error {
	mods := filepath.Join(home, "mods")
	unlock, err := lockMods(mods)
	if err != nil {
		return err
	}
	defer unlock()
	dir := filepath.Join(mods, "camp-workspace")
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("Herdr mod path is not a directory: %s", dir)
	}
	files, err := manifestAt(dir)
	if err != nil {
		return err
	}
	for name, hash := range files {
		body, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || fileHash(body) != hash {
			return fmt.Errorf("Camp mod file %s was changed", name)
		}
	}
	for name := range files {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
