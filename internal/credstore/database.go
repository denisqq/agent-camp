package credstore

import (
	"errors"
	"os"

	"github.com/denisqq/agent-camp/internal/config"
)

// DatabaseURL resolves PostgreSQL connection settings without exposing secrets
// or credential file contents in errors.
func DatabaseURL(cfg config.Database) (string, error) {
	if cfg.URL != "" {
		return cfg.URL, nil
	}
	if cfg.CredentialsRef == "" {
		// pgx reads the PG* environment when given an empty connection string.
		// Require an explicit target so a missing configuration cannot connect
		// to a local database through the driver's defaults.
		if os.Getenv("PGHOST") != "" && os.Getenv("PGDATABASE") != "" && os.Getenv("PGUSER") != "" {
			return "", nil
		}
		return "", errors.New("PostgreSQL requires a connection URL, stored credentials, or PGHOST, PGDATABASE and PGUSER")
	}
	source, err := (Store{Dir: DefaultDir()}).Load(cfg.CredentialsRef)
	if err != nil {
		return "", errors.New("cannot read private database credentials; run camp setup database")
	}
	return source, nil
}
