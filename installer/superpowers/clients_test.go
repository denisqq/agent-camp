package superpowers

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", filepath.Join(home, "private"))
	return home
}
func seedSource(t *testing.T) {
	t.Helper()
	os.MkdirAll(filepath.Join(SourceDir(), "skills"), 0700)
	os.WriteFile(filepath.Join(SourceDir(), "skills/test.md"), []byte("fixture"), 0600)
	if err := saveManifest(SourceDir()); err != nil {
		t.Fatal(err)
	}
}
func TestPreviewSwitchesSourcesWithoutWriting(t *testing.T) {
	home := isolatedHome(t)
	settings := filepath.Join(home, ".claude/settings.json")
	os.MkdirAll(filepath.Dir(settings), 0700)
	old := []byte(`{"theme":"dark","enabledPlugins":{"superpowers@official":true,"other@official":true}}`)
	os.WriteFile(settings, old, 0600)
	p, err := Preview([]string{"claude-code", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Switches) != 1 {
		t.Fatal("source switch omitted")
	}
	now, _ := os.ReadFile(settings)
	if string(now) != string(old) {
		t.Fatal("preview changed settings")
	}
	if _, err := os.Stat(SourceDir()); !os.IsNotExist(err) {
		t.Fatal("preview installed source")
	}
}
func TestNativeInstallPreservesSettings(t *testing.T) {
	home := isolatedHome(t)
	seedSource(t)
	settings := filepath.Join(home, ".claude/settings.json")
	os.MkdirAll(filepath.Dir(settings), 0700)
	os.WriteFile(settings, []byte(`{"externalId":9007199254740993,"theme":"dark","enabledPlugins":{"superpowers@official":true,"other@official":true}}`), 0600)
	p, err := Preview([]string{"claude-code", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	b, _ := os.ReadFile(settings)
	if !bytes.Contains(b, []byte("9007199254740993")) {
		t.Fatal("unrelated numeric setting lost precision")
	}
	json.Unmarshal(b, &doc)
	plugins := doc["enabledPlugins"].(map[string]any)
	if doc["theme"] != "dark" || plugins["other@official"] != true || plugins["superpowers@official"] != false || plugins["superpowers@camp-superpowers"] != true {
		t.Fatal("settings lost", doc)
	}
	link, err := os.Readlink(filepath.Join(home, ".agents/skills/superpowers"))
	if err != nil || link != filepath.Join(SourceDir(), "skills") {
		t.Fatal("native skills missing", err)
	}
	again, err := Preview([]string{"claude-code", "codex"})
	if err != nil || Apply(context.Background(), again) != nil {
		t.Fatal("repeat install failed", err)
	}
}
func TestClientEditsAndRealDirectoryFailClosed(t *testing.T) {
	home := isolatedHome(t)
	seedSource(t)
	p, err := Preview([]string{"claude-code"})
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0700)
	os.WriteFile(filepath.Join(home, ".claude/settings.json"), []byte(`{"edited":true}`), 0600)
	if Apply(context.Background(), p) == nil {
		t.Fatal("overwrote changed settings")
	}
	os.MkdirAll(filepath.Join(home, ".agents/skills/superpowers"), 0700)
	if _, err := Preview([]string{"codex"}); err == nil {
		t.Fatal("overwrote real skill directory")
	}
}
func TestManagedMarketplaceUpgradePreservesOriginal(t *testing.T) {
	home := isolatedHome(t)
	old := filepath.Join(filepath.Dir(SourceDir()), "previous-managed-source")
	os.MkdirAll(old, 0700)
	os.WriteFile(filepath.Join(old, "skill.md"), []byte("old source"), 0600)
	if err := saveManifest(old); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(home, ".claude/settings.json")
	os.MkdirAll(filepath.Dir(settings), 0700)
	doc := map[string]any{"extraKnownMarketplaces": map[string]any{"camp-superpowers": map[string]any{"source": map[string]any{"source": "directory", "path": old}, "autoUpdate": false, "custom": "keep"}}}
	b, _ := json.Marshal(doc)
	os.WriteFile(settings, b, 0600)
	seedSource(t)
	p, err := Preview([]string{"claude-code"})
	if err != nil {
		t.Fatal("managed upgrade rejected", err)
	}
	if Apply(context.Background(), p) != nil {
		t.Fatal("upgrade failed")
	}
	b, err = os.ReadFile(settings)
	if err != nil || !bytes.Contains(b, []byte(`"custom": "keep"`)) {
		t.Fatal("upgrade discarded marketplace settings", err)
	}
	b, _ = os.ReadFile(filepath.Join(old, "skill.md"))
	if string(b) != "old source" {
		t.Fatal("original source removed")
	}
}
