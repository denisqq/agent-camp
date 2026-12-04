// Package superpowers installs Camp's pinned native Superpowers source without
// changing an upstream checkout or an installed plugin cache.
package superpowers

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	bundle "github.com/denisqq/agent-camp/integrations/superpowers"
	"github.com/denisqq/agent-camp/internal/config"
)

const Version = "7.0.2"

const Pin = "22f0b463e7a5e579904dd6211a520321035526f7"
const archiveSHA = "5f15e6bfa1b628ebabc84f88508b9652f5c7b8cb4529731e266006ba8f798976"
const archiveURL = "https://codeload.github.com/obra/superpowers/tar.gz/" + Pin
const manifestName = ".camp-source.json"

var ErrConflict = errors.New("Superpowers installation conflicts with existing user changes")

func bundleHash() string {
	h := sha256.New()
	fmt.Fprintf(h, "camp-managed-source-v1:%s:%s\n", Version, Pin)
	entries, _ := bundle.Bundle.ReadDir("patches")
	for _, e := range entries {
		data, _ := bundle.Bundle.ReadFile("patches/" + e.Name())
		fmt.Fprint(h, e.Name())
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))
}
func SourceDir() string {
	return filepath.Join(config.ClientDir(), "integrations", "superpowers", Pin+"-"+bundleHash()[:12])
}
func Prepare(ctx context.Context) (string, error) {
	if _, err := os.Stat(SourceDir()); err == nil {
		if err := verifySource(SourceDir()); err != nil {
			return "", err
		}
		return SourceDir(), nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if _, err := exec.LookPath("git"); err != nil {
		return "", fmt.Errorf("Git is required to prepare Superpowers source")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > 3 {
			return errors.New("unsafe source redirect")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download pinned Superpowers source failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("source download returned HTTP %d", resp.StatusCode)
	}
	return prepareSource(ctx, resp.Body)
}
func prepareSource(ctx context.Context, r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, (16<<20)+1))
	if err != nil || len(data) > 16<<20 {
		return "", errors.New("source archive exceeds download limit")
	}
	h := sha256.Sum256(data)
	if hex.EncodeToString(h[:]) != archiveSHA {
		return "", errors.New("Superpowers archive checksum mismatch")
	}
	dest := SourceDir()
	if _, err := os.Stat(dest); err == nil {
		if err := verifySource(dest); err != nil {
			return "", err
		}
		return dest, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(filepath.Dir(dest), ".prepare-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	if err := extractArchive(bytes.NewReader(data), staging, "superpowers-"+Pin); err != nil {
		return "", err
	}
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = staging
		if err := cmd.Run(); err != nil {
			return errors.New("could not apply pinned Superpowers source patches")
		}
		return nil
	}
	if err := run("init", "-q"); err != nil {
		return "", err
	}
	entries, _ := bundle.Bundle.ReadDir("patches")
	for _, entry := range entries {
		patch, _ := bundle.Bundle.ReadFile("patches/" + entry.Name())
		cmd := exec.CommandContext(ctx, "git", "apply", "--check", "-")
		cmd.Dir = staging
		cmd.Stdin = bytes.NewReader(patch)
		if cmd.Run() != nil {
			return "", errors.New("Superpowers patch compatibility check failed")
		}
		cmd = exec.CommandContext(ctx, "git", "apply", "-")
		cmd.Dir = staging
		cmd.Stdin = bytes.NewReader(patch)
		if cmd.Run() != nil {
			return "", errors.New("Superpowers patch apply failed")
		}
	}
	if err := os.RemoveAll(filepath.Join(staging, ".git")); err != nil {
		return "", err
	}
	// Register a distinct local marketplace so normal upstream updates cannot
	// replace the managed source. Keep original plugin name/attribution/license.
	for _, name := range []string{"marketplace.json", "plugin.json"} {
		p := filepath.Join(staging, ".claude-plugin", name)
		b, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		var doc map[string]any
		if json.Unmarshal(b, &doc) != nil {
			return "", ErrConflict
		}
		if name == "marketplace.json" {
			doc["name"] = "camp-superpowers"
			entries, ok := doc["plugins"].([]any)
			if !ok || len(entries) != 1 {
				return "", ErrConflict
			}
			entry, ok := entries[0].(map[string]any)
			if !ok {
				return "", ErrConflict
			}
			entry["version"] = Version + "-camp." + bundleHash()[:12]
		} else {
			doc["version"] = Version + "-camp." + bundleHash()[:12]
		}
		b, _ = json.MarshalIndent(doc, "", "  ")
		if err := os.WriteFile(p, b, 0600); err != nil {
			return "", err
		}
	}
	if err := saveManifest(staging); err != nil {
		return "", err
	}
	if err := os.Rename(staging, dest); err != nil {
		if verifySource(dest) == nil {
			return dest, nil
		}
		return "", err
	}
	return dest, nil
}
func extractArchive(r io.Reader, dest, prefix string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	count := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// GitHub archives carry a global PAX metadata header, not a file.
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		count++
		if count > 10000 {
			return errors.New("too many source entries")
		}
		name := strings.TrimSuffix(h.Name, "/")
		if name == prefix && h.Typeflag == tar.TypeDir {
			continue
		}
		if !strings.HasPrefix(name, prefix+"/") {
			return errors.New("unexpected archive root")
		}
		name = strings.TrimPrefix(name, prefix+"/")
		if name == "" || path.IsAbs(name) || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\\x00") {
			return errors.New("unsafe archive path")
		}
		filename := filepath.Join(dest, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(filename, 0700); err != nil {
				return err
			}
		case tar.TypeReg:
			total += h.Size
			if h.Size < 0 || h.Size > 8<<20 || total > 64<<20 {
				return errors.New("expanded source exceeds limit")
			}
			if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
				return err
			}
			mode := os.FileMode(0600)
			if h.Mode&0111 != 0 {
				mode = 0700
			}
			f, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.CopyN(f, tr, h.Size)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return errors.New("source links and special files are not allowed")
		}
	}
}

type sourceManifest struct {
	Version int               `json:"version"`
	Pin     string            `json:"pin"`
	Bundle  string            `json:"bundle"`
	Files   map[string]string `json:"files"`
}

func sourceFiles(dir string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel == manifestName {
			return nil
		}
		if !e.Type().IsRegular() {
			return ErrConflict
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = hex.EncodeToString(h.Sum(nil))
		return nil
	})
	return files, err
}
func saveManifest(dir string) error {
	files, err := sourceFiles(dir)
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(sourceManifest{1, Pin, bundleHash(), files}, "", "  ")
	return os.WriteFile(filepath.Join(dir, manifestName), data, 0600)
}
func verifySource(dir string) error { return verifyManifest(dir, true) }

func verifyManifest(dir string, current bool) error {
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return ErrConflict
	}
	var m sourceManifest
	if json.Unmarshal(data, &m) != nil || m.Version != 1 || m.Pin == "" || m.Bundle == "" || (current && (m.Pin != Pin || m.Bundle != bundleHash())) {
		return ErrConflict
	}
	actual, err := sourceFiles(dir)
	if err != nil || len(actual) != len(m.Files) {
		return ErrConflict
	}
	for p, h := range actual {
		if m.Files[p] != h {
			return ErrConflict
		}
	}
	return nil
}
