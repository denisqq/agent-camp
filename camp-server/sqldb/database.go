// Package sqldb provides connections and a prepared SQL DSL for Camp's SQL stores.
package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/doug-martin/goqu/v9"
	_ "github.com/doug-martin/goqu/v9/dialect/postgres"
	_ "github.com/doug-martin/goqu/v9/dialect/sqlite3"
	"github.com/doug-martin/goqu/v9/exp"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
	Driver  string
	schema  string
	dialect goqu.DialectWrapper
}

func Open(ctx context.Context, driver, source, schema string) (*DB, error) {
	if schema != "camp_control" && schema != "camp_index" {
		return nil, errors.New("invalid Camp database schema")
	}
	connectTimeout := 10 * time.Second
	var db *sql.DB
	var err error
	switch driver {
	case "sqlite":
		dsn, err := sqliteSource(source)
		if err != nil {
			return nil, err
		}
		db, err = sql.Open("sqlite", dsn)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
	case "postgres":
		cfg, e := pgx.ParseConfig(source)
		if e != nil {
			return nil, errors.New("invalid PostgreSQL connection settings")
		}
		if cfg.ConnectTimeout > 0 {
			connectTimeout = cfg.ConnectTimeout
		} else {
			cfg.ConnectTimeout = connectTimeout
		}
		pool, err := postgresPoolSettings()
		if err != nil {
			return nil, err
		}
		db = stdlib.OpenDB(*cfg)
		db.SetMaxOpenConns(pool.maxOpen)
		db.SetMaxIdleConns(pool.maxIdle)
		db.SetConnMaxLifetime(pool.maxLifetime)
		db.SetConnMaxIdleTime(pool.maxIdleTime)
	default:
		return nil, errors.New("database driver must be sqlite or postgres")
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, SafeError(err)
	}
	dialect := driver
	if dialect == "sqlite" {
		dialect = "sqlite3"
	}
	return &DB{DB: db, Driver: driver, schema: schema, dialect: goqu.Dialect(dialect)}, nil
}

// Init applies ordered schema migrations atomically, serialized across PostgreSQL connections.
func (d *DB) Init(ctx context.Context, migrations ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return SafeError(err)
	}
	defer tx.Rollback()
	if d.Driver == "postgres" {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", d.schema); err != nil {
			return SafeError(err)
		}
		if _, err = tx.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS "`+d.schema+`"`); err != nil {
			return SafeError(err)
		}
		if _, err = tx.ExecContext(ctx, `SET LOCAL search_path TO "`+d.schema+`"`); err != nil {
			return SafeError(err)
		}
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS camp_schema_version (id INTEGER PRIMARY KEY, version INTEGER NOT NULL)`); err != nil {
		return SafeError(err)
	}
	var version int
	err = tx.QueryRowContext(ctx, "SELECT version FROM camp_schema_version WHERE id=1").Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SafeError(err)
	}
	if version > len(migrations) {
		return errors.New("database schema requires a newer Camp version")
	}
	for next := version; next < len(migrations); next++ {
		if _, err = tx.ExecContext(ctx, migrations[next]); err != nil {
			return SafeError(err)
		}
		// Both dialects support this parameter-free upsert; only internal
		// migration numbers enter the SQL, never connection or document data.
		if _, err = tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO camp_schema_version(id,version) VALUES(1,%d) ON CONFLICT(id) DO UPDATE SET version=excluded.version", next+1)); err != nil {
			return SafeError(err)
		}
	}
	return SafeError(tx.Commit())
}

func (d *DB) Table(name string) exp.IdentifierExpression {
	if d.Driver == "postgres" {
		return goqu.S(d.schema).Table(name)
	}
	return goqu.T(name)
}
func (d *DB) From(name string) *goqu.SelectDataset {
	return d.dialect.From(d.Table(name)).Prepared(true)
}
func (d *DB) Insert(name string) *goqu.InsertDataset {
	return d.dialect.Insert(d.Table(name)).Prepared(true)
}
func (d *DB) Update(name string) *goqu.UpdateDataset {
	return d.dialect.Update(d.Table(name)).Prepared(true)
}
func (d *DB) Delete(name string) *goqu.DeleteDataset {
	return d.dialect.Delete(d.Table(name)).Prepared(true)
}

type Query interface {
	ToSQL() (string, []interface{}, error)
}
type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func Exec(ctx context.Context, db Executor, q Query) (sql.Result, error) {
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}
	res, err := db.ExecContext(ctx, query, args...)
	return res, SafeError(err)
}
func (d *DB) Exec(ctx context.Context, q Query) (sql.Result, error) { return Exec(ctx, d.DB, q) }
func (d *DB) Query(ctx context.Context, q Query) (*sql.Rows, error) {
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}
	rows, err := d.QueryContext(ctx, query, args...)
	return rows, SafeError(err)
}

type Row struct {
	row *sql.Row
	err error
}

func (r Row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return SafeError(r.row.Scan(dest...))
}

type RowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// QueryRow executes a prepared query on either a connection pool or a transaction.
func QueryRow(ctx context.Context, db RowQuerier, q Query) Row {
	query, args, err := q.ToSQL()
	if err != nil {
		return Row{err: err}
	}
	return Row{row: db.QueryRowContext(ctx, query, args...)}
}

func (d *DB) Row(ctx context.Context, q Query) Row {
	return QueryRow(ctx, d.DB, q)
}

// SafeError deliberately omits driver messages, which can contain credentials,
// private record values or connection parameters. Preserve useful SQLSTATE codes.
func SafeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return fmt.Errorf("database operation failed (SQLSTATE %s)", pg.Code)
	}
	return errors.New("database operation failed; check connection settings and database availability")
}
