package credstore

import (
	"errors"

	"github.com/denisqq/agent-camp/internal/config"
)

// DatabaseURL resolves PostgreSQL connection settings without exposing secrets
// or credential file contents in errors.
func DatabaseURL(cfg config.Database) (string, error) {
	if cfg.URL != "" {
		return cfg.URL, nil
	}
	if cfg.CredentialsRef == "" {
		return "", errors.New("PostgreSQL requires database.credentials_ref or CAMP_DATABASE_URL")
	}
	source, err := (Store{Dir: DefaultDir()}).Load(cfg.CredentialsRef)
	if err != nil {
		return "", errors.New("cannot read private database credentials; run camp setup database")
	}
	return source, nil
}
