package index

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/testdb"
)

// Run explicitly with CAMP_PERF_DOCUMENTS=100000 to exercise a large projection
// without the unrelated cost of creating object-store revisions.
func TestLargeProjection(t *testing.T) {
	value := os.Getenv("CAMP_PERF_DOCUMENTS")
	if value == "" {
		t.Skip("set CAMP_PERF_DOCUMENTS to run the scale check")
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < 1 {
		t.Fatal("CAMP_PERF_DOCUMENTS must be a positive integer")
	}
	for _, backend := range []string{"sqlite", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			ctx := context.Background()
			var idx *Index
			var err error
			if backend == "postgres" {
				idx, err = OpenPostgres(ctx, testdb.Postgres(t))
			} else {
				idx, err = Open(t.TempDir() + "/index.sqlite")
			}
			if err != nil {
				t.Fatal(err)
			}
			defer idx.Close()
			tx, err := idx.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			start := time.Now()
			for offset := 0; offset < count; offset += 128 {
				revisions := make([]camp.Revision, 0, 128)
				for n := offset; n < offset+128 && n < count; n++ {
					text := "common content with searchable words"
					if n%10000 == 0 {
						text += " raremarker"
					}
					revisions = append(revisions, camp.Revision{ID: fmt.Sprint("r", n), RecordID: fmt.Sprint(n), Path: fmt.Sprintf("/%06d", n), Content: text})
				}
				if err := idx.apply(ctx, tx, "scale", revisions); err != nil {
					t.Fatal(err)
				}
			}
			if backend == "postgres" {
				_, err = tx.ExecContext(ctx, "INSERT INTO camp_index.checkpoint VALUES('scale','snapshot')")
			} else {
				_, err = tx.ExecContext(ctx, "INSERT INTO checkpoint VALUES('scale','snapshot')")
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			t.Logf("load %d documents: %s", count, time.Since(start))
			if backend == "postgres" {
				_, err = idx.db.ExecContext(ctx, "ANALYZE camp_index.documents")
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, mode := range []string{"search", "grep"} {
				start = time.Now()
				page, err := idx.QueryPage(ctx, "scale", mode, "raremarker", 0, 20, "")
				if err != nil || len(page.Hits) != min(20, (count+9999)/10000) {
					t.Fatalf("%s: %d hits, %v", mode, len(page.Hits), err)
				}
				t.Logf("%s rare: %s", mode, time.Since(start))
				start = time.Now()
				page, err = idx.QueryPage(ctx, "scale", mode, "common", min(1000, count-1), 20, "")
				if err != nil || len(page.Hits) != min(20, count-min(1000, count-1)) {
					t.Fatalf("%s common: %+v %v", mode, page, err)
				}
				t.Logf("%s common offset 1000: %s", mode, time.Since(start))
			}
			start = time.Now()
			tx, err = idx.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if err = idx.apply(ctx, tx, "scale", []camp.Revision{{ID: "updated", RecordID: "50000", Path: "/renamed", Content: "replacement"}, {RecordID: "0", Deleted: true}}); err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			t.Logf("update+delete in %d documents: %s", count, time.Since(start))
			if backend == "sqlite" {
				for _, query := range []string{
					`DELETE FROM text_index WHERE space='scale' AND id='missing'`,
					`DELETE FROM text_index WHERE rowid IN (SELECT doc_rowid FROM documents WHERE space='scale' AND id='missing')`,
				} {
					start := time.Now()
					for n := 0; n < 10; n++ {
						if _, err := idx.db.ExecContext(ctx, query); err != nil {
							t.Fatal(err)
						}
					}
					t.Logf("10 missing-row lookups %s: %s", query, time.Since(start))
				}
			}

		})
	}
}

func TestSQLiteFTSUpdateUsesRowIDLookup(t *testing.T) {
	idx, err := Open(t.TempDir() + "/index.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	rows, err := idx.db.QueryContext(context.Background(), `EXPLAIN QUERY PLAN DELETE FROM text_index WHERE rowid IN (SELECT doc_rowid FROM documents WHERE space=? AND id=?)`, "s", "id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "INDEX") || strings.Contains(plan, "SCAN documents") {
		t.Fatal(plan)
	}
}
