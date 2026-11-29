package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/testdb"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func TestPostgresEngineUsesPrivateConnection(t *testing.T) {
	dsn := testdb.Postgres(t)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	if err := (credstore.Store{Dir: credstore.DefaultDir()}).Save("database-test", dsn); err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults(t.TempDir())
	cfg.Database = config.Database{Driver: "postgres", CredentialsRef: "database-test"}
	e, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err = e.Bootstrap(context.Background(), "test-admin-token-with-32-characters", true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cfg.ControlPath, cfg.IndexPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("PostgreSQL engine created SQLite file", p, err)
		}
	}
}
func TestPostgresConfigurationFailsClosed(t *testing.T) {
	cfg := config.Defaults(t.TempDir())
	cfg.Database = config.Database{Driver: "postgres"}
	e, err := Open(context.Background(), cfg)
	if e != nil {
		e.Close()
	}
	if err == nil {
		t.Fatal("missing PostgreSQL credentials silently used SQLite")
	}
	cfg.Database.URL = "postgres://user:SECRET@bad:%/camp"
	e, err = Open(context.Background(), cfg)
	if e != nil {
		e.Close()
	}
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal("invalid settings not safely rejected", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataRoot, "control.sqlite")); !os.IsNotExist(err) {
		t.Fatal("created SQLite control file")
	}
}
