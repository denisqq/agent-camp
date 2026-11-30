package index

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/testdb"
	"github.com/denisqq/agent-camp/camp-server/teststore"
)

func TestPostgresSearchContract(t *testing.T) {
	dsn := testdb.Postgres(t)
	ctx := context.Background()
	idx, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	s := camp.NewStore(teststore.New())
	snap, err := s.CreateSpace(ctx, camp.Space{ID: "alice", Kind: "personal", Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	snap, err = s.Commit(ctx, snap, []camp.Revision{{ID: "r1", RecordID: "a", Path: "/a", Content: "Я и неудача. Граница\nследующей строки. 100%_literal"}, {ID: "r2", RecordID: "b", Path: "/b", Content: "я и неудача"}}, "first", camp.Receipt{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = idx.Sync(ctx, s, "alice"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, query string
		n           int
	}{{"search", "я", 2}, {"search", "и неудача", 2}, {"search", "неудача я", 0}, {"search", "граница следующей", 1}, {"grep", "Граница\nследующей", 1}, {"grep", "100%_literal", 1}, {"search", "' | ! &", 0}} {
		hits, water, err := idx.Query(ctx, "alice", tc.mode, tc.query, 10)
		if err != nil || len(hits) != tc.n || water != snap.Commit {
			t.Fatalf("%+v: %+v %q %v", tc, hits, water, err)
		}
	}
	first, err := idx.QueryPage(ctx, "alice", "search", "я", 0, 1, "")
	if err != nil || !first.More {
		t.Fatal(first, err)
	}
	second, err := idx.QueryPage(ctx, "alice", "search", "я", first.Next, 1, first.Watermark)
	if err != nil || second.More || len(second.Hits) != 1 || second.Hits[0].RecordID == first.Hits[0].RecordID {
		t.Fatal(second, err)
	}
	other, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var wg sync.WaitGroup
	for _, i := range []*Index{idx, other} {
		wg.Add(1)
		go func(i *Index) {
			defer wg.Done()
			if err := i.Sync(ctx, s, "alice"); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if _, err = s.Commit(ctx, snap, []camp.Revision{{ID: "r3", RecordID: "a", Parent: "r1", Path: "/a", Content: "changed"}}, "second", camp.Receipt{}, nil); err != nil {
		t.Fatal(err)
	}
	if err = other.Sync(ctx, s, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err = idx.QueryPage(ctx, "alice", "search", "я", 1, 1, first.Watermark); err != camp.ErrConflict {
		t.Fatalf("stale cursor accepted: %v", err)
	}
}

func TestPostgresSyncFailurePreservesPublishedProjection(t *testing.T) {
	ctx := context.Background()
	idx, err := OpenPostgres(ctx, testdb.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	s := camp.NewStore(teststore.New())
	snap, err := s.CreateSpace(ctx, camp.Space{ID: "alice", Owner: "alice", Kind: "personal"})
	if err != nil {
		t.Fatal(err)
	}
	snap, err = s.Commit(ctx, snap, []camp.Revision{{ID: "r1", RecordID: "a", Path: "/a", Content: "original"}}, "first", camp.Receipt{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = idx.Sync(ctx, s, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err = idx.db.ExecContext(ctx, `ALTER TABLE camp_index.documents ADD CONSTRAINT reject_content CHECK(content <> 'rejected')`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Commit(ctx, snap, []camp.Revision{{ID: "r2", RecordID: "a", Parent: "r1", Path: "/a", Content: "rejected"}}, "second", camp.Receipt{}, nil); err != nil {
		t.Fatal(err)
	}
	if err = idx.Sync(ctx, s, "alice"); err == nil {
		t.Fatal("invalid projection published")
	}
	hits, water, err := idx.Query(ctx, "alice", "search", "original", 10)
	if err != nil || len(hits) != 1 || water != snap.Commit {
		t.Fatal(hits, water, err)
	}
}

func TestPostgresUpgradeUsesOrderedGrepIndex(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.Postgres(t)
	idx, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	// Restore the previous PR schema and exercise its actual upgrade path.
	if _, err = idx.db.ExecContext(ctx, `DROP INDEX camp_index.documents_path; CREATE INDEX documents_path ON camp_index.documents(space,path); UPDATE camp_index.camp_schema_version SET version=1`); err != nil {
		idx.Close()
		t.Fatal(err)
	}
	idx.Close()
	idx, err = OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Make the index candidate visible even on this tiny empty fixture. The test
	// checks whether ordering can be satisfied, not the planner's size estimates.
	if _, err = tx.ExecContext(ctx, `SET LOCAL enable_seqscan=off; SET LOCAL enable_bitmapscan=off`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(ctx, "EXPLAIN "+postgresGrepSQL, "s", "needle", 21, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan += line + "\n"
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "Index Scan using documents_path") || strings.Contains(plan, "Sort") {
		t.Fatal(plan)
	}
}
