package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/sqldb"
	"github.com/doug-martin/goqu/v9"
)

// ImportSQLite copies a stopped installation's control data into an empty
// PostgreSQL control schema. It never changes the source or active config.
func (s *Store) ImportSQLite(ctx context.Context, path string) error {
	if s.db.Driver != "postgres" {
		return errors.New("control import requires a PostgreSQL destination")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	uri := (&url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro"}).String()
	source, err := sql.Open("sqlite", uri)
	if err != nil {
		return errors.New("cannot open source SQLite database")
	}
	defer source.Close()
	source.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	read, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return sqldb.SafeError(err)
	}
	defer read.Rollback()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return sqldb.SafeError(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='10s'`); err != nil {
		return sqldb.SafeError(err)
	}
	if _, err = tx.ExecContext(ctx, `LOCK TABLE camp_control.users,camp_control.agents,camp_control.principals,camp_control.sessions,camp_control.executions,camp_control.invitations,camp_control.connection_claims IN ACCESS EXCLUSIVE MODE`); err != nil {
		return sqldb.SafeError(err)
	}
	tables := []struct {
		name    string
		columns []string
	}{
		{"users", []string{"id", "record", "created_at"}},
		{"agents", []string{"id", "owner_user_id", "record", "created_at", "status"}},
		{"principals", []string{"hash", "principal"}},
		{"sessions", []string{"id", "state", "version"}},
		{"executions", []string{"key", "state", "version"}},
		{"invitations", []string{"id", "record", "claim_id", "revoked", "expires_at"}},
		{"connection_claims", []string{"id", "record"}},
	}
	for _, table := range tables {
		var nonempty bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM camp_control."+table.name+")").Scan(&nonempty); err != nil {
			return sqldb.SafeError(err)
		}
		if nonempty {
			return errors.New("destination control database is not empty")
		}
	}
	for _, table := range tables {
		if table.name == "invitations" || table.name == "connection_claims" {
			var present int
			if err = read.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table.name).Scan(&present); err != nil {
				return sqldb.SafeError(err)
			}
			if present == 0 {
				continue
			}
		}
		if err = s.importTable(ctx, read, tx, table.name, table.columns); err != nil {
			return err
		}
	}
	return sqldb.SafeError(tx.Commit())
}
func (s *Store) importTable(ctx context.Context, source, target *sql.Tx, name string, columns []string) error {
	// All identifiers are internal constants, not operator input.
	rows, err := source.QueryContext(ctx, "SELECT "+strings.Join(columns, ",")+" FROM "+name)
	if err != nil {
		return fmt.Errorf("cannot read source %s table", name)
	}
	defer rows.Close()
	var count int64
	batch := make([]goqu.Record, 0, 128)
	batchBytes := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, err := sqldb.Exec(ctx, target, s.db.Insert(name).Rows(batch))
		batch = batch[:0]
		batchBytes = 0
		return err
	}
	for rows.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for n := range values {
			ptrs[n] = &values[n]
		}
		if err = rows.Scan(ptrs...); err != nil {
			return sqldb.SafeError(err)
		}
		record := goqu.Record{}
		for n, column := range columns {
			v := values[n]
			if raw, ok := v.([]byte); ok {
				v = string(raw)
			}
			if text, ok := v.(string); ok {
				batchBytes += len(text)
			}
			record[column] = v
		}
		if err := validateImportState(name, record); err != nil {
			return err
		}
		batch = append(batch, record)
		if len(batch) >= 128 || batchBytes >= 1<<20 {
			if err = flush(); err != nil {
				return err
			}
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return sqldb.SafeError(err)
	}
	if err = flush(); err != nil {
		return err
	}
	var imported int64
	if err = target.QueryRowContext(ctx, "SELECT count(*) FROM camp_control."+name).Scan(&imported); err != nil {
		return sqldb.SafeError(err)
	}
	if imported != count {
		return fmt.Errorf("row count mismatch importing %s", name)
	}
	return nil
}

// Active runs cannot be moved safely: their in-memory execution is not part of
// the control database snapshot.
func validateImportState(table string, record goqu.Record) error {
	if table != "sessions" && table != "executions" {
		return nil
	}
	raw, ok := record["state"].(string)
	if !ok {
		return errors.New("invalid source control state")
	}
	switch table {
	case "sessions":
		var session camp.SessionState
		if json.Unmarshal([]byte(raw), &session) != nil {
			return errors.New("invalid source session")
		}
		if session.Active != "" {
			return errors.New("source has active sessions; stop and settle runs before migration")
		}
	case "executions":
		var execution camp.ExecutionState
		if json.Unmarshal([]byte(raw), &execution) != nil {
			return errors.New("invalid source receipt")
		}
		if execution.Receipt.Status == "pending" {
			return errors.New("source has pending executions; settle runs before migration")
		}
	}
	return nil
}
