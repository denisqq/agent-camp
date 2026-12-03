package superpowers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Change struct {
	Path       string `json:"path"`
	Detail     string `json:"detail"`
	before     []byte
	beforeLink string
	missing    bool
	after      []byte
	target     string
}
type Plan struct {
	Source   string   `json:"source"`
	Changes  []Change `json:"changes"`
	Switches []string `json:"source_switches,omitempty"`
}

func readFile(p string) ([]byte, bool, error) {
	info, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, false, ErrConflict
	}
	b, err := os.ReadFile(p)
	return b, false, err
}
func object(doc map[string]any, key string) (map[string]any, error) {
	if value, ok := doc[key]; ok {
		m, ok := value.(map[string]any)
		if !ok {
			return nil, ErrConflict
		}
		return m, nil
	}
	m := map[string]any{}
	doc[key] = m
	return m, nil
}
func Preview(keys []string) (Plan, error) {
	p := Plan{Source: SourceDir()}
	if _, err := os.Lstat(p.Source); err == nil {
		if err := verifySource(p.Source); err != nil {
			return p, err
		}
	} else if !os.IsNotExist(err) {
		return p, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p, err
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		switch key {
		case "claude-code":
			dir := filepath.Join(home, ".claude")
			if custom := os.Getenv("CLAUDE_CONFIG_DIR"); custom != "" {
				if !filepath.IsAbs(custom) {
					return p, ErrConflict
				}
				dir = custom
			}
			filename := filepath.Join(dir, "settings.json")
			before, missing, err := readFile(filename)
			if err != nil {
				return p, err
			}
			doc := map[string]any{}
			if !missing {
				decoder := json.NewDecoder(bytes.NewReader(before))
				decoder.UseNumber()
				if !json.Valid(before) || decoder.Decode(&doc) != nil || doc == nil {
					return p, ErrConflict
				}
			}
			plugins, err := object(doc, "enabledPlugins")
			if err != nil {
				return p, err
			}
			marketplaces, err := object(doc, "extraKnownMarketplaces")
			if err != nil {
				return p, err
			}
			const market = "camp-superpowers"
			if existing, ok := marketplaces[market]; ok {
				entry, _ := existing.(map[string]any)
				source, _ := entry["source"].(map[string]any)
				oldPath, _ := source["path"].(string)
				if entry["autoUpdate"] != false || source["source"] != "directory" || oldPath == "" {
					return p, fmt.Errorf("%w: %s marketplace settings changed", ErrConflict, market)
				}
				if oldPath != p.Source {
					if filepath.Dir(oldPath) != filepath.Dir(p.Source) || verifyManifest(oldPath, false) != nil {
						return p, fmt.Errorf("%w: %s marketplace source is unmanaged or edited", ErrConflict, market)
					}
					p.Switches = append(p.Switches, "Camp-managed Superpowers source: "+oldPath)
					source["path"] = p.Source
				}
			} else {
				marketplaces[market] = map[string]any{"source": map[string]any{"source": "directory", "path": p.Source}, "autoUpdate": false}
			}
			for name, enabled := range plugins {
				if strings.HasPrefix(name, "superpowers@") && name != "superpowers@camp-superpowers" && enabled == true {
					plugins[name] = false
					p.Switches = append(p.Switches, name)
				}
			}
			plugins["superpowers@camp-superpowers"] = true
			after, _ := json.MarshalIndent(doc, "", "  ")
			p.Changes = append(p.Changes, Change{Path: filename, Detail: "Enable local Camp-compatible Superpowers marketplace; preserve other settings", before: before, missing: missing, after: append(after, '\n')})
		case "codex":
			filename := filepath.Join(home, ".agents", "skills", "superpowers")
			change := Change{Path: filename, Detail: "Point native skills to managed Camp-compatible source", target: filepath.Join(p.Source, "skills")}
			info, err := os.Lstat(filename)
			if os.IsNotExist(err) {
				change.missing = true
			} else if err != nil {
				return p, err
			} else if info.Mode()&os.ModeSymlink == 0 {
				return p, fmt.Errorf("%w: %s is a real directory/file; keep it and choose a different installation explicitly", ErrConflict, filename)
			} else {
				change.beforeLink, err = os.Readlink(filename)
				if err != nil {
					return p, err
				}
				if change.beforeLink != change.target {
					p.Switches = append(p.Switches, "Codex skills: "+change.beforeLink)
				}
			}
			p.Changes = append(p.Changes, change)
		}
	}
	if len(p.Changes) == 0 {
		return p, fmt.Errorf("Superpowers requires Claude Code or Codex")
	}
	sort.Strings(p.Switches)
	return p, nil
}
func unchanged(c Change) bool {
	if c.target != "" {
		info, err := os.Lstat(c.Path)
		if c.missing {
			return os.IsNotExist(err)
		}
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			return false
		}
		link, err := os.Readlink(c.Path)
		return err == nil && link == c.beforeLink
	}
	b, missing, err := readFile(c.Path)
	return err == nil && missing == c.missing && bytes.Equal(b, c.before)
}
func Apply(ctx context.Context, p Plan) error {
	if p.Source != SourceDir() || len(p.Changes) == 0 {
		return ErrConflict
	}
	for _, c := range p.Changes {
		if !unchanged(c) {
			return fmt.Errorf("%w: %s changed after preview", ErrConflict, c.Path)
		}
	}
	if _, err := Prepare(ctx); err != nil {
		return err
	}
	for i, c := range p.Changes {
		if !unchanged(c) {
			return fmt.Errorf("%w: %s changed after preview (%d client changes already applied)", ErrConflict, c.Path, i)
		}
		if err := os.MkdirAll(filepath.Dir(c.Path), 0700); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(c.Path), ".camp-superpowers-*")
		if err != nil {
			return err
		}
		name := tmp.Name()
		if c.target != "" {
			tmp.Close()
			os.Remove(name)
			err = os.Symlink(c.target, name)
		} else {
			if err = tmp.Chmod(0600); err == nil {
				_, err = tmp.Write(c.after)
			}
			if closeErr := tmp.Close(); err == nil {
				err = closeErr
			}
		}
		if err == nil {
			err = os.Rename(name, c.Path)
		}
		os.Remove(name)
		if err != nil {
			return fmt.Errorf("configure Superpowers client (%d changes already applied): %w", i, err)
		}
	}
	return nil
}
