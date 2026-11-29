package index

import (
	"context"
	"database/sql"
	"strings"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/sqldb"
)

// Explicit INTEGER PRIMARY KEY keeps FTS row identities stable across VACUUM.
// Rebuild only the disposable projection; checkpoint and source objects survive.
const sqliteIndexMigration = `
CREATE TABLE documents_v2(doc_rowid INTEGER PRIMARY KEY,space TEXT NOT NULL,id TEXT NOT NULL,revision TEXT NOT NULL,path TEXT NOT NULL,content TEXT NOT NULL,UNIQUE(space,id));
INSERT INTO documents_v2(space,id,revision,path,content) SELECT space,id,revision,path,content FROM documents;
DROP TABLE documents;
ALTER TABLE documents_v2 RENAME TO documents;
CREATE INDEX documents_path ON documents(space,path,id);
DELETE FROM text_index;
INSERT INTO text_index(rowid,space,id,content) SELECT doc_rowid,space,id,content FROM documents;`

func applySQLite(ctx context.Context, tx *sql.Tx, space string, revisions []camp.Revision) error {
	// Prepared once per batch; each lookup uses UNIQUE(space,id) and FTS rowid.
	remove, err := tx.PrepareContext(ctx, `DELETE FROM text_index WHERE rowid IN (SELECT doc_rowid FROM documents WHERE space=? AND id=?)`)
	if err != nil {
		return sqldb.SafeError(err)
	}
	defer remove.Close()
	upsert, err := tx.PrepareContext(ctx, `INSERT INTO documents(space,id,revision,path,content) VALUES(?,?,?,?,?) ON CONFLICT(space,id) DO UPDATE SET revision=excluded.revision,path=excluded.path,content=excluded.content`)
	if err != nil {
		return sqldb.SafeError(err)
	}
	defer upsert.Close()
	insert, err := tx.PrepareContext(ctx, `INSERT INTO text_index(rowid,space,id,content) SELECT doc_rowid,space,id,content FROM documents WHERE space=? AND id=?`)
	if err != nil {
		return sqldb.SafeError(err)
	}
	defer insert.Close()
	for _, rev := range revisions {
		if _, err = remove.ExecContext(ctx, space, rev.RecordID); err != nil {
			return sqldb.SafeError(err)
		}
		if rev.Deleted {
			if _, err = tx.ExecContext(ctx, `DELETE FROM documents WHERE space=? AND id=?`, space, rev.RecordID); err != nil {
				return sqldb.SafeError(err)
			}
			continue
		}
		if _, err = upsert.ExecContext(ctx, space, rev.RecordID, rev.ID, rev.Path, rev.Content); err != nil {
			return sqldb.SafeError(err)
		}
		if _, err = insert.ExecContext(ctx, space, rev.RecordID); err != nil {
			return sqldb.SafeError(err)
		}
	}
	return nil
}

func sqliteQuery(ctx context.Context, tx *sql.Tx, space, mode, query string, offset, limit int) (*sql.Rows, error) {
	if mode == "grep" {
		return tx.QueryContext(ctx, `SELECT id,revision,path,substr(content,max(1,instr(content,?)-80),240) FROM documents WHERE space=? AND instr(content,?)>0 ORDER BY path,id LIMIT ? OFFSET ?`, query, space, query, limit+1, offset)
	}
	phrase := `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
	return tx.QueryContext(ctx, `SELECT d.id,d.revision,d.path,snippet(text_index,2,'','', ' … ',32) FROM text_index JOIN documents d ON d.doc_rowid=text_index.rowid WHERE text_index MATCH ? AND d.space=? ORDER BY rank,d.path,d.id LIMIT ? OFFSET ?`, phrase, space, limit+1, offset)
}
