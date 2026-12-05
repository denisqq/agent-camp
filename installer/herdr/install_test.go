package herdr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallAndPreserveUserEdits(t *testing.T) {
	home := t.TempDir()
	cfg := Connection{Launcher: filepath.Join(home, "camp"), Profile: "saved", Server: "https://camp.example"}
	path, err := Install(home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(home, cfg); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "main.js")
	if err := os.WriteFile(file, []byte("my edits"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(home, cfg); err == nil {
		t.Fatal("installer overwrote edited mod")
	}
	body, err := os.ReadFile(file)
	if err != nil || string(body) != "my edits" {
		t.Fatalf("edited file changed: %q, %v", body, err)
	}
}

func TestUpdateUninstallAndReinstall(t *testing.T) {
	home := t.TempDir()
	cfg := Connection{Launcher: filepath.Join(home, "camp"), Profile: "saved", Server: "https://camp.example"}
	path, err := Install(home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(path, "jsconfig.json")
	if err := os.WriteFile(meta, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Profile = "new-profile"
	if _, err := Install(home, cfg); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(home); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, "main.js")); !os.IsNotExist(err) {
		t.Fatalf("managed mod remains: %v", err)
	}
	if _, err := os.Stat(meta); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(home, cfg); err != nil {
		t.Fatal(err)
	}
}
