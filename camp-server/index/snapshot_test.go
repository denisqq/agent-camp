package index

import (
	"context"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/testdb"
	"github.com/denisqq/agent-camp/camp-server/teststore"
)

func TestPostgresPageKeepsWatermarkAndRowsInOneSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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
	writer, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	// Stop the result SELECT after the page has read its watermark. Then publish
	// a new projection while that SELECT waits. No production test hooks needed.
	if _, err = writer.ExecContext(ctx, "LOCK TABLE camp_index.documents IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	type result struct {
		page camp.SearchPage
		err  error
	}
	done := make(chan result, 1)
	go func() {
		page, err := idx.QueryPage(ctx, "alice", "grep", "original", 0, 10, "")
		done <- result{page, err}
	}()
	for {
		var waiting int
		err = idx.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE 'SELECT id,%' AND query LIKE '%camp_index.documents%'`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		select {
		case r := <-done:
			t.Fatalf("page did not wait for concurrent writer: %+v", r)
		case <-ctx.Done():
			t.Fatal("page never reached result SELECT")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if _, err = writer.ExecContext(ctx, "UPDATE camp_index.documents SET content='new content',revision='r2'"); err != nil {
		t.Fatal(err)
	}
	if _, err = writer.ExecContext(ctx, "UPDATE camp_index.checkpoint SET commit_id='next'"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Commit(); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || r.page.Watermark != snap.Commit || len(r.page.Hits) != 1 || r.page.Hits[0].Revision != "r1" {
		t.Fatalf("mixed database snapshots: %+v %v", r.page, r.err)
	}
}
