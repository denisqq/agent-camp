package index

import (
	"context"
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
