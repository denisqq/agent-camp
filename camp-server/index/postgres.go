package index

import (
	"context"
	"database/sql"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/sqldb"
	"github.com/doug-martin/goqu/v9"
)

// PostgreSQL FTS uses a language-neutral dictionary to preserve short words and
// mixed-language documents. It is phrase search, like the SQLite FTS5 API;
// tokenization and relevance ranking are database-specific.
func postgresQuery(ctx context.Context, tx *sql.Tx, space, mode, query string, offset, limit int) (*sql.Rows, error) {
	if mode == "grep" {
		return tx.QueryContext(ctx, postgresGrepSQL, space, query, limit+1, offset)
	}
	return tx.QueryContext(ctx, `WITH page AS MATERIALIZED (
SELECT id,revision,path,content,ts_rank(search_vector,phraseto_tsquery('simple',$2)) AS rank
FROM camp_index.documents
WHERE space=$1 AND search_vector @@ phraseto_tsquery('simple',$2)
ORDER BY rank DESC,path COLLATE "C",id COLLATE "C" LIMIT $3 OFFSET $4)
SELECT id,revision,path,ts_headline('simple',content,phraseto_tsquery('simple',$2),'StartSel="", StopSel="", MaxWords=32, MinWords=16, ShortWord=0')
FROM page ORDER BY rank DESC,path COLLATE "C",id COLLATE "C"`, space, query, limit+1, offset)
}

// Match the query's bytewise order, including its deterministic ID tie-break.
const postgresIndexMigration = `DROP INDEX documents_path;
CREATE INDEX documents_path ON documents(space,path COLLATE "C",id COLLATE "C");`

func (i *Index) applyPostgres(ctx context.Context, tx *sql.Tx, space string, revisions []camp.Revision) error {
	// A changeset chain can update the same record repeatedly. Only its final
	// state belongs in the projection; duplicate upsert keys would also fail PG.
	latest := make(map[string]camp.Revision, len(revisions))
	for _, rev := range revisions {
		latest[rev.RecordID] = rev
	}
	rows := make([]goqu.Record, 0, len(latest))
	deleted := make([]string, 0)
	for _, rev := range revisions {
		if _, ok := latest[rev.RecordID]; !ok {
			continue
		}
		final := latest[rev.RecordID]
		delete(latest, rev.RecordID)
		if final.Deleted {
			deleted = append(deleted, final.RecordID)
			continue
		}
		rows = append(rows, goqu.Record{"space": space, "id": final.RecordID, "revision": final.ID, "path": final.Path, "content": final.Content})
	}
	if len(deleted) > 0 {
		if _, err := sqldb.Exec(ctx, tx, i.db.Delete("documents").Where(goqu.C("space").Eq(space), goqu.C("id").In(deleted))); err != nil {
			return err
		}
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := sqldb.Exec(ctx, tx, i.db.Insert("documents").Rows(rows).OnConflict(goqu.DoUpdate("space,id", goqu.Record{
		"revision": goqu.I("excluded.revision"), "path": goqu.I("excluded.path"), "content": goqu.I("excluded.content"),
	})))
	return err
}

const postgresGrepSQL = `SELECT id,revision,path,substr(content,greatest(1,strpos(content,$2)-80),240)
FROM camp_index.documents WHERE space=$1 AND strpos(content,$2)>0
ORDER BY path COLLATE "C",id COLLATE "C" LIMIT $3 OFFSET $4`
