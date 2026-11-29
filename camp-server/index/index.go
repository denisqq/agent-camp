// Package index maintains a rebuildable SQL search projection.
package index

import (
	"context"
	"database/sql"
	"errors"
	"sync"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/sqldb"
	"github.com/doug-martin/goqu/v9"
)

type Index struct {
	db *sqldb.DB
	mu sync.Mutex
}

func Open(path string) (*Index, error) {
	return open(context.Background(), "sqlite", path)
}
func OpenPostgres(ctx context.Context, dsn string) (*Index, error) { return open(ctx, "postgres", dsn) }
func open(ctx context.Context, driver, source string) (*Index, error) {
	db, err := sqldb.Open(ctx, driver, source, "camp_index")
	if err != nil {
		return nil, err
	}
	ddl := `CREATE TABLE IF NOT EXISTS checkpoint(space TEXT PRIMARY KEY,commit_id TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS documents(space TEXT NOT NULL,id TEXT NOT NULL,revision TEXT NOT NULL,path TEXT NOT NULL,content TEXT NOT NULL,PRIMARY KEY(space,id));
CREATE INDEX IF NOT EXISTS documents_path ON documents(space,path);`
	if driver == "sqlite" {
		ddl += `CREATE VIRTUAL TABLE IF NOT EXISTS text_index USING fts5(space UNINDEXED,id UNINDEXED,content,tokenize='unicode61');`
	} else {
		ddl += `ALTER TABLE documents ADD COLUMN search_vector tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, content)) STORED;
CREATE INDEX documents_search ON documents USING GIN(search_vector);`
	}
	migration := postgresIndexMigration
	if driver == "sqlite" {
		migration = sqliteIndexMigration
	}
	if err = db.Init(ctx, ddl, migration); err != nil {
		db.Close()
		return nil, err
	}
	return &Index{db: db}, nil
}
func (i *Index) Close() error { return i.db.Close() }
func (i *Index) Sync(ctx context.Context, s *camp.Store, space string) error {
	// SQLite has one writer; PostgreSQL serializes each space via its checkpoint
	// row, allowing unrelated spaces to sync concurrently.
	if i.db.Driver == "sqlite" {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	// The first write obtains the SQLite writer lock; PostgreSQL additionally
	// locks the checkpoint row. Select HEAD only after serialization so an older
	// sync cannot overwrite a newer projection.
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return sqldb.SafeError(err)
	}
	defer tx.Rollback()
	if _, err = sqldb.Exec(ctx, tx, i.db.Insert("checkpoint").Rows(goqu.Record{"space": space, "commit_id": ""}).OnConflict(goqu.DoNothing())); err != nil {
		return err
	}
	q := i.db.From("checkpoint").Select("commit_id").Where(goqu.C("space").Eq(space))
	if i.db.Driver == "postgres" {
		q = q.ForUpdate(goqu.Wait)
	}
	var watermark string
	if err = sqldb.QueryRow(ctx, tx, q).Scan(&watermark); err != nil {
		return err
	}
	head, err := s.Load(ctx, space)
	if err != nil {
		return err
	}
	if watermark == head.Commit {
		return sqldb.SafeError(tx.Commit())
	}
	full := watermark == ""
	chain := []camp.Snapshot{}
	if !full {
		at := head
		for at.Commit != watermark {
			chain = append(chain, at)
			if at.Parent == "" || len(chain) > 10000 {
				full = true
				break
			}
			at, err = s.At(ctx, space, at.Parent)
			if err != nil {
				return err
			}
		}
	}
	if full {
		if i.db.Driver == "sqlite" {
			if _, err = tx.ExecContext(ctx, "DELETE FROM text_index WHERE rowid IN (SELECT doc_rowid FROM documents WHERE space=?)", space); err != nil {
				return err
			}
		}
		if _, err = sqldb.Exec(ctx, tx, i.db.Delete("documents").Where(goqu.C("space").Eq(space))); err != nil {
			return err
		}
		cursor := ""
		for {
			records, next, err := s.List(ctx, head, "/", cursor, 128)
			if err != nil {
				return err
			}
			revisions := make([]camp.Revision, 0, len(records))
			bytes := 0
			for _, rec := range records {
				rev, err := s.ReadRevision(ctx, space, rec.Revision)
				if err != nil {
					return err
				}
				revisions = append(revisions, rev)
				bytes += len(rev.Content)
				if bytes >= 1<<20 {
					if err = i.apply(ctx, tx, space, revisions); err != nil {
						return err
					}
					clear(revisions)
					revisions = revisions[:0]
					bytes = 0
				}
			}
			if err = i.apply(ctx, tx, space, revisions); err != nil {
				return err
			}
			if next == "" {
				break
			}
			cursor = next
		}
	} else {
		batch := make([]camp.Revision, 0, 128)
		bytes := 0
		for n := len(chain) - 1; n >= 0; n-- {
			for _, id := range chain[n].Changes {
				rev, err := s.ReadRevision(ctx, space, id)
				if err != nil {
					return err
				}
				batch = append(batch, rev)
				bytes += len(rev.Content)
				if len(batch) >= 128 || bytes >= 1<<20 {
					if err = i.apply(ctx, tx, space, batch); err != nil {
						return err
					}
					clear(batch)
					batch = batch[:0]
					bytes = 0
				}
			}
		}
		if err = i.apply(ctx, tx, space, batch); err != nil {
			return err
		}
	}
	if _, err = sqldb.Exec(ctx, tx, i.db.Update("checkpoint").Set(goqu.Record{"commit_id": head.Commit}).Where(goqu.C("space").Eq(space))); err != nil {
		return err
	}
	return sqldb.SafeError(tx.Commit())
}
func (i *Index) apply(ctx context.Context, tx *sql.Tx, space string, revisions []camp.Revision) error {
	if len(revisions) == 0 {
		return nil
	}
	if i.db.Driver == "postgres" {
		return i.applyPostgres(ctx, tx, space, revisions)
	}
	return applySQLite(ctx, tx, space, revisions)
}

// Query is the first-page convenience API for internal callers.
func (i *Index) Query(ctx context.Context, space, mode, query string, limit int) ([]camp.SearchHit, string, error) {
	page, err := i.QueryPage(ctx, space, mode, query, 0, limit, "")
	return page.Hits, page.Watermark, err
}

func (i *Index) QueryPage(ctx context.Context, space, mode, query string, offset, limit int, expected string) (camp.SearchPage, error) {
	page := camp.SearchPage{Hits: []camp.SearchHit{}}
	if query == "" || len(query) > 1024 || limit < 1 || limit > 200 || offset < 0 || (mode != "grep" && mode != "search") {
		return page, camp.ErrInvalid
	}
	// The watermark and result rows must describe the same database snapshot.
	opts := &sql.TxOptions{ReadOnly: true}
	if i.db.Driver == "postgres" {
		opts.Isolation = sql.LevelRepeatableRead
	}
	tx, err := i.db.BeginTx(ctx, opts)
	if err != nil {
		return page, sqldb.SafeError(err)
	}
	defer tx.Rollback()
	checkpoint := i.db.From("checkpoint").Select("commit_id").Where(goqu.C("space").Eq(space))
	err = sqldb.QueryRow(ctx, tx, checkpoint).Scan(&page.Watermark)
	if errors.Is(err, sql.ErrNoRows) {
		if expected != "" {
			return page, camp.ErrConflict
		}
		return page, nil
	}
	if err != nil {
		return page, err
	}
	if expected != "" && expected != page.Watermark {
		return page, camp.ErrConflict
	}
	if page.Watermark == "" {
		return page, nil
	}
	var rows *sql.Rows
	if i.db.Driver == "postgres" {
		rows, err = postgresQuery(ctx, tx, space, mode, query, offset, limit)
	} else {
		rows, err = sqliteQuery(ctx, tx, space, mode, query, offset, limit)
	}
	if err != nil {
		return page, sqldb.SafeError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var hit camp.SearchHit
		if err = rows.Scan(&hit.RecordID, &hit.Revision, &hit.Path, &hit.Snippet); err != nil {
			return page, sqldb.SafeError(err)
		}
		page.Hits = append(page.Hits, hit)
	}
	if err = rows.Err(); err != nil {
		return page, sqldb.SafeError(err)
	}
	if len(page.Hits) > limit {
		page.More = true
		page.Hits = page.Hits[:limit]
		page.Next = offset + limit
	}
	return page, nil
}
