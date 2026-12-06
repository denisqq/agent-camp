package campserver

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/testdb"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func TestSetupURLSelectsPostgresWithoutDriverFlag(t *testing.T) {
	dsn := testdb.Postgres(t)
	path := filepath.Join(t.TempDir(), "camp.json")
	t.Setenv("CAMP_CONFIG", path)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	cmd := NewRoot()
	cmd.SetArgs([]string{"setup", "--database-url-stdin"})
	cmd.SetIn(strings.NewReader(dsn))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil || cfg.Database.Driver != "postgres" || cfg.Database.CredentialsRef == "" {
		t.Fatal("URL discarded", cfg.Database.Driver, err)
	}
}

func TestSetupEnvironmentCannotSwitchExistingDatabaseBeforeMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "camp.json")
	cfg := config.Defaults(t.TempDir())
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.ControlPath, []byte("existing control state"), 0600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	t.Setenv("CAMP_CONFIG", path)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	t.Setenv("CAMP_DATABASE_DRIVER", "postgres")
	t.Setenv("CAMP_DATABASE_URL", "postgres://user:secret@127.0.0.1:1/camp?connect_timeout=1&sslmode=disable")
	cmd := NewRoot()
	cmd.SetArgs([]string{"setup"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("existing control database switched")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("environment switch changed config before migration")
	}
}

func TestSetupReusesAdminOnRetry(t *testing.T) {
	t.Setenv("CAMP_CONFIG", filepath.Join(t.TempDir(), "camp.json"))
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	run := func() {
		t.Helper()
		cmd := NewRoot()
		cmd.SetArgs([]string{"setup"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	run()
	store := credstore.Store{Dir: credstore.DefaultDir()}
	initial, err := store.Load("server-admin")
	if err != nil {
		t.Fatal(err)
	}
	run()
	current, err := store.Load("server-admin")
	if err != nil || current != initial {
		t.Fatal("server setup replaced the admin credential")
	}
}

func TestSetupAndReopenPostgresWithSeparateEnvironment(t *testing.T) {
	dsn, err := url.Parse(testdb.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	password, _ := dsn.User.Password()
	path := filepath.Join(t.TempDir(), "camp.json")
	t.Setenv("CAMP_CONFIG", path)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	t.Setenv("CAMP_DATABASE_DRIVER", "postgres")
	t.Setenv("CAMP_DATABASE_URL", "")
	t.Setenv("PGHOST", dsn.Hostname())
	t.Setenv("PGPORT", dsn.Port())
	t.Setenv("PGDATABASE", strings.TrimPrefix(dsn.Path, "/"))
	t.Setenv("PGUSER", dsn.User.Username())
	t.Setenv("PGPASSWORD", password)
	t.Setenv("PGSSLMODE", dsn.Query().Get("sslmode"))
	t.Setenv("PGAPPNAME", "camp-split-env-test")
	cmd := NewRoot()
	cmd.SetArgs([]string{"setup"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAMP_DATABASE_DRIVER", "")
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Driver != "postgres" || cfg.Database.CredentialsRef != "" {
		t.Fatalf("unexpected saved database config: driver=%q, credential ref=%q", cfg.Database.Driver, cfg.Database.CredentialsRef)
	}
	cmd = NewRoot()
	cmd.SetArgs([]string{"index"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}
