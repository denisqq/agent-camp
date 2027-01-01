// Package control owns the operational state of an Agent Camp installation:
// credentials, sessions and execution receipts. It is deliberately separate
// from the workspace store: losing this database locks operators out, but
// never loses workspace memory. Curation pipeline state also lives here when
// its plugin is installed.
package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/sqldb"
	"github.com/doug-martin/goqu/v9"
)

type Store struct{ db *sqldb.DB }

func Open(path string) (*Store, error) {
	return open(context.Background(), "sqlite", path)
}
func OpenPostgres(ctx context.Context, dsn string) (*Store, error) {
	return open(ctx, "postgres", dsn)
}
func open(ctx context.Context, driver, source string) (*Store, error) {
	db, err := sqldb.Open(ctx, driver, source, "camp_control")
	if err != nil {
		return nil, err
	}
	err = db.Init(ctx, `CREATE TABLE IF NOT EXISTS principals(hash TEXT PRIMARY KEY, principal TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY, state TEXT NOT NULL, version BIGINT NOT NULL);
CREATE TABLE IF NOT EXISTS executions(key TEXT PRIMARY KEY, state TEXT NOT NULL, version BIGINT NOT NULL);`+identitySchema, connectionSchema)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}
func (s *Store) Close() error { return s.db.Close() }

func affected(result sql.Result, missing error) error {
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return missing
	}
	return nil
}

// Principals implement camp.PrincipalStore.

func (s *Store) Principal(ctx context.Context, key string) (camp.Principal, error) {
	var raw string
	if err := s.db.Row(ctx, s.db.From("principals").Select("principal").Where(goqu.C("hash").Eq(key))).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return camp.Principal{}, camp.ErrNotFound
		}
		return camp.Principal{}, err
	}
	var p camp.Principal
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return camp.Principal{}, err
	}
	return p, nil
}
func (s *Store) SavePrincipal(ctx context.Context, p camp.Principal) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, s.db.Insert("principals").Rows(goqu.Record{"hash": p.TokenHash, "principal": string(raw)}).OnConflict(goqu.DoUpdate("hash", goqu.Record{"principal": goqu.I("excluded.principal")})))
	return err
}

// Sessions and executions implement camp.RunStateStore. Tags are optimistic
// concurrency versions; an empty tag creates, a mismatched tag conflicts.

func (s *Store) Session(ctx context.Context, id string) (camp.SessionState, string, error) {
	st, tag, _, err := s.SessionWithFacts(ctx, id)
	return st, tag, err
}

// SessionWithFacts reads the state, its tag and the row facts from one row:
// the numeric version column and the presence of the partial_reads key in
// the raw JSON (null counts as present), checked before decoding.
func (s *Store) SessionWithFacts(ctx context.Context, id string) (camp.SessionState, string, camp.SessionFacts, error) {
	var raw string
	var version int64
	if err := s.db.Row(ctx, s.db.From("sessions").Select("state", "version").Where(goqu.C("id").Eq(id))).Scan(&raw, &version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return camp.SessionState{}, "", camp.SessionFacts{}, camp.ErrNotFound
		}
		return camp.SessionState{}, "", camp.SessionFacts{}, err
	}
	var st camp.SessionState
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return camp.SessionState{}, "", camp.SessionFacts{}, err
	}
	_ = json.Unmarshal([]byte(raw), &keys)
	_, hasKey := keys["partial_reads"]
	return st, versionTag(version), camp.SessionFacts{Version: version, HasPartialReads: hasKey}, nil
}
func (s *Store) SaveSession(ctx context.Context, st *camp.SessionState, expect string) (string, error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	if expect == "" {
		res, err := s.db.Exec(ctx, s.db.Insert("sessions").Rows(goqu.Record{"id": st.ID, "state": string(raw), "version": 1}).OnConflict(goqu.DoNothing()))
		if err != nil {
			return "", err
		}
		if err := affected(res, camp.ErrConflict); err != nil {
			return "", err
		}
		return versionTag(1), nil
	}
	res, err := s.db.Exec(ctx, s.db.Update("sessions").Set(goqu.Record{"state": string(raw), "version": goqu.L("version + 1")}).Where(goqu.C("id").Eq(st.ID), goqu.C("version").Eq(tagVersion(expect))))
	if err != nil {
		return "", err
	}
	if err := affected(res, camp.ErrConflict); err != nil {
		return "", err
	}
	return versionTag(tagVersion(expect) + 1), nil
}
func (s *Store) Execution(ctx context.Context, key string) (camp.ExecutionState, string, error) {
	var raw string
	var version int64
	if err := s.db.Row(ctx, s.db.From("executions").Select("state", "version").Where(goqu.C("key").Eq(key))).Scan(&raw, &version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return camp.ExecutionState{}, "", camp.ErrNotFound
		}
		return camp.ExecutionState{}, "", err
	}
	var x camp.ExecutionState
	if err := json.Unmarshal([]byte(raw), &x); err != nil {
		return camp.ExecutionState{}, "", err
	}
	return x, versionTag(version), nil
}
func (s *Store) CreateExecution(ctx context.Context, key string, x camp.ExecutionState) (string, error) {
	raw, err := json.Marshal(x)
	if err != nil {
		return "", err
	}
	res, err := s.db.Exec(ctx, s.db.Insert("executions").Rows(goqu.Record{"key": key, "state": string(raw), "version": 1}).OnConflict(goqu.DoNothing()))
	if err != nil {
		return "", err
	}
	if err := affected(res, camp.ErrConflict); err != nil {
		return "", err
	}
	return versionTag(1), nil
}
func (s *Store) SaveExecution(ctx context.Context, key string, x camp.ExecutionState, expect string) error {
	raw, err := json.Marshal(x)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(ctx, s.db.Update("executions").Set(goqu.Record{"state": string(raw), "version": goqu.L("version + 1")}).Where(goqu.C("key").Eq(key), goqu.C("version").Eq(tagVersion(expect))))
	if err != nil {
		return err
	}
	return affected(res, camp.ErrConflict)
}
func versionTag(v int64) string { return strconv.FormatInt(v, 10) }
func tagVersion(tag string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(tag), 10, 64)
	return v
}
