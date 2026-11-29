package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseSelectionAndSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "camp.json")
	cfg, err := Load(path, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Driver != "sqlite" {
		t.Fatal("default database", cfg.Database.Driver)
	}
	cfg.Database = Database{Driver: "postgres", CredentialsRef: "db-private", URL: "postgres://user:SECRET@localhost/camp"}
	if err = Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "SECRET") {
		t.Fatal("database secret in config")
	}
	b, _ = json.Marshal(cfg.Database)
	if strings.Contains(string(b), "SECRET") {
		t.Fatal("database secret in JSON")
	}
	cfg, err = Load(path, Overrides{})
	if err != nil || cfg.Database.Driver != "postgres" || cfg.Database.CredentialsRef != "db-private" || cfg.Database.URL != "" {
		t.Fatal(cfg.Database.Driver, err)
	}
	t.Setenv("CAMP_DATABASE_DRIVER", "sqlite")
	cfg, err = Load(path, Overrides{})
	if err != nil || cfg.Database.Driver != "sqlite" {
		t.Fatal(err)
	}
	t.Setenv("CAMP_DATABASE_DRIVER", "unknown")
	if _, err = Load(path, Overrides{}); err == nil {
		t.Fatal("unknown driver accepted")
	}
}
func TestDatabaseRejectsUnsafeReference(t *testing.T) {
	cfg := Defaults(t.TempDir())
	cfg.Database = Database{Driver: "postgres", CredentialsRef: "../outside"}
	if err := Save(filepath.Join(t.TempDir(), "camp.json"), cfg); err == nil {
		t.Fatal("unsafe reference accepted")
	}
}
