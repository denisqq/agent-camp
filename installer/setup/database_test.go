package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func TestConfigureDatabasePersistsPrivateConnection(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "camp.json")
	source := "postgres://user:PRIVATE@localhost/camp?sslmode=require"
	if err := ConfigureDatabase(path, "postgres", source); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := (credstore.Store{Dir: credstore.DefaultDir()}).Load(cfg.Database.CredentialsRef)
	if err != nil || got != source {
		t.Fatal("private credential not persisted", err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "PRIVATE") {
		t.Fatal("secret leaked")
	}
	ref := cfg.Database.CredentialsRef
	if err := ConfigureDatabase(path, "postgres", ""); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path, config.Overrides{})
	if err != nil || cfg.Database.CredentialsRef != ref {
		t.Fatal("rerun changed credentials", err)
	}
	if err := ConfigureDatabase(path, "bad", source); err == nil {
		t.Fatal("invalid driver accepted")
	}
	after, _ := os.ReadFile(path)
	if string(b) != string(after) {
		t.Fatal("failed setup changed config")
	}
	if err := ConfigureMigratedDatabase(path, "sqlite", ""); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path, config.Overrides{})
	if err != nil || cfg.Database.Driver != "sqlite" {
		t.Fatal(err)
	}
}
func TestConfigurePostgresRequiresConnection(t *testing.T) {
	t.Setenv("CAMP_DATABASE_URL", "")
	if err := ConfigureDatabase(filepath.Join(t.TempDir(), "camp.json"), "postgres", ""); err == nil {
		t.Fatal("missing source accepted")
	}
}

func TestDatabaseURLSelectsPostgresWhenDriverOmitted(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "camp.json")
	if err := ConfigureDatabase(path, "", "postgres://user:secret@localhost/camp"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil || cfg.Database.Driver != "postgres" || cfg.Database.CredentialsRef == "" {
		t.Fatal("URL silently discarded", cfg.Database.Driver, err)
	}
}
func TestDatabaseSwitchRequiresMigrationBeforeChangingConfig(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	path := filepath.Join(dir, "camp.json")
	cfg := config.Defaults(dir)
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.ControlPath, []byte("existing control state"), 0600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if err := ConfigureDatabase(path, "postgres", "postgres://user:secret@localhost/camp"); err == nil {
		t.Fatal("existing installation switched before migration")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("failed switch changed config")
	}
	if err := ConfigureMigratedDatabase(path, "postgres", "postgres://user:secret@localhost/camp"); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseSetupReusesUnchangedPrivateURL(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "camp.json")
	source := "postgres://user:private@localhost/camp"
	if err := ConfigureDatabase(path, "postgres", source); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if err := ConfigureDatabase(path, "postgres", source); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("rerun replaced unchanged credential reference")
	}
}
