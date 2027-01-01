package setup

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/denisqq/agent-camp/internal/config"
	"github.com/denisqq/agent-camp/internal/credstore"
)

// DatabaseSource reads a connection string without putting a password in argv.
func DatabaseSource(stdin io.Reader, readStdin bool) (string, error) {
	if !readStdin {
		return os.Getenv("CAMP_DATABASE_URL"), nil
	}
	b, err := io.ReadAll(io.LimitReader(stdin, 65537))
	if err != nil {
		return "", errors.New("cannot read database connection settings")
	}
	if len(b) > 65536 {
		return "", errors.New("database connection settings exceed 64 KiB")
	}
	source := strings.TrimSpace(string(b))
	if source == "" {
		return "", errors.New("database connection settings are empty")
	}
	return source, nil
}

// ConfigureDatabase persists a backend choice and stores the entire PostgreSQL
// URL in private credential storage. A fresh reference avoids changing the old
// connection if saving the configuration fails.
func ConfigureDatabase(path, driver, source string) error {
	return configureDatabase(path, driver, source, false)
}

// ConfigureMigratedDatabase selects a backend after the operator has completed
// an offline migration. Ordinary setup never bootstraps a replacement database
// for an installation with existing control state.
func ConfigureMigratedDatabase(path, driver, source string) error {
	return configureDatabase(path, driver, source, true)
}

// CheckDatabasePaths checks local setup before integrations or runtime
// preparation. hasURL conveys a driver hint without consuming credential input.
func CheckDatabasePaths(path, driver string, hasURL bool) error {
	cfg, previous, err := databaseSelection(path, driver, hasURL)
	if err != nil {
		return err
	}
	// After setup saves the requested choice, the runtime reloads the file
	// without CLI overrides. An environment override can reselect SQLite.
	if cfg.Database.Driver == "postgres" && os.Getenv("CAMP_DATABASE_DRIVER") == "sqlite" {
		if err := cfg.CheckSQLitePaths(true); err != nil {
			return err
		}
	}
	return checkDatabaseSwitch(previous, cfg.ControlPath, cfg.Database.Driver)
}

// LoadForLocalSave checks both the saved and effective database before
// storage or runtime setup. Only database setup may persist a driver switch.
func LoadForLocalSave(path string) (config.Config, error) {
	cfg, previous, err := databaseSelection(path, "", false)
	if err != nil {
		return config.Config{}, err
	}
	cfg.Database.Driver = previous
	return cfg, nil
}

func databaseSelection(path, driver string, hasURL bool) (config.Config, string, error) {
	if driver == "" {
		driver = os.Getenv("CAMP_DATABASE_DRIVER")
		if driver == "" && hasURL {
			driver = "postgres"
		}
	}
	cfg, err := config.Load(path, config.Overrides{DatabaseDriver: driver})
	if err != nil {
		return config.Config{}, "", err
	}
	previous, err := savedDatabaseDriver(path)
	if err != nil {
		return config.Config{}, "", err
	}
	return cfg, previous, cfg.CheckSQLitePaths(previous == "sqlite")
}

func configureDatabase(path, driver, source string, migrated bool) error {
	cfg, previous, err := databaseSelection(path, driver, source != "")
	if err != nil {
		return err
	}
	driver = cfg.Database.Driver
	if !migrated {
		if err := checkDatabaseSwitch(previous, cfg.ControlPath, driver); err != nil {
			return err
		}
	}
	cfg.Database.Driver = driver
	if driver == "sqlite" {
		cfg.Database.CredentialsRef = ""
		cfg.Database.URL = ""
		return config.Save(path, cfg)
	}
	if source == "" {
		source = cfg.Database.URL
	}
	if source == "" {
		if _, err := credstore.DatabaseURL(cfg.Database); err != nil {
			return err
		}
		return config.Save(path, cfg)
	}
	u, err := url.Parse(source)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.New("database connection must be a postgres:// or postgresql:// URL")
	}
	store := credstore.Store{Dir: credstore.DefaultDir()}
	if cfg.Database.CredentialsRef != "" {
		if existing, err := store.Load(cfg.Database.CredentialsRef); err == nil && existing == source {
			cfg.Database.URL = ""
			return config.Save(path, cfg)
		}
	}
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	ref := "database-" + hex.EncodeToString(nonce[:])
	if err = store.Save(ref, source); err != nil {
		return err
	}
	cfg.Database.CredentialsRef = ref
	cfg.Database.URL = ""
	if err = config.Save(path, cfg); err != nil {
		_ = os.Remove(filepath.Join(store.Dir, ref+".json"))
		return err
	}
	return nil
}

// checkDatabaseSwitch prevents setup from bootstrapping a replacement for
// existing control state before an offline migration has completed.
func checkDatabaseSwitch(previous, controlPath, driver string) error {
	if previous == driver {
		return nil
	}
	initialized := previous == "postgres"
	if previous == "sqlite" {
		info, err := os.Stat(controlPath)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		initialized = err == nil && info.Size() > 0
	}
	if initialized {
		return errors.New("existing control database must be migrated first; after offline migration use camp setup database --migrated --driver " + driver)
	}
	return nil
}

// Read the saved choice without environment overrides: a migration's temporary
// CAMP_DATABASE_DRIVER must not hide the installation's current backend.
func savedDatabaseDriver(path string) (string, error) {
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "sqlite", nil
	}
	if err != nil {
		return "", err
	}
	var saved struct {
		Database config.Database `json:"database"`
	}
	if err = json.Unmarshal(body, &saved); err != nil {
		return "", err
	}
	if saved.Database.Driver == "" {
		return "sqlite", nil
	}
	return saved.Database.Driver, nil
}
