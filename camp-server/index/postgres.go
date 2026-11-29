package index

import (
	"context"
	"database/sql"
)

// PostgreSQL FTS uses a language-neutral dictionary to preserve short words and
// mixed-language documents. It is phrase search, like the SQLite FTS5 API;
// tokenization and relevance ranking are database-specific.
func postgresQuery(ctx context.Context, tx *sql.Tx, space, mode, query string, offset, limit int) (*sql.Rows, error) {
	if mode == "grep" {
		return tx.QueryContext(ctx, `SELECT id,revision,path,substr(content,greatest(1,strpos(content,$2)-80),240)
FROM camp_index.documents WHERE space=$1 AND strpos(content,$2)>0
ORDER BY path COLLATE "C",id COLLATE "C" LIMIT $3 OFFSET $4`, space, query, limit+1, offset)
	}
	return tx.QueryContext(ctx, `SELECT id,revision,path,
ts_headline('simple',content,q,'StartSel="", StopSel="", MaxWords=32, MinWords=16, ShortWord=0')
FROM camp_index.documents, phraseto_tsquery('simple',$2) q
WHERE space=$1 AND search_vector @@ q
ORDER BY ts_rank(search_vector,q) DESC,path COLLATE "C",id COLLATE "C" LIMIT $3 OFFSET $4`, space, query, limit+1, offset)
}
