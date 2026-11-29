package index

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/teststore"
	"github.com/doug-martin/goqu/v9"
)

func TestSQLiteUpgradeKeepsFTSRowsStable(t *testing.T) {
	for _, version := range []int{0, 1} {
		t.Run(fmt.Sprint(version), func(t *testing.T) { checkSQLiteUpgrade(t, version) })
	}
}

func checkSQLiteUpgrade(t *testing.T, version int) {
	ctx := context.Background()
	path := t.TempDir() + "/index.sqlite"
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// A legacy projection with independently assigned FTS rowids, including holes.
	_, err = old.Exec(`CREATE TABLE checkpoint(space TEXT PRIMARY KEY,commit_id TEXT NOT NULL);
 CREATE TABLE documents(space TEXT NOT NULL,id TEXT NOT NULL,revision TEXT NOT NULL,path TEXT NOT NULL,content TEXT NOT NULL,PRIMARY KEY(space,id));
 CREATE INDEX documents_path ON documents(space,path);
 CREATE VIRTUAL TABLE text_index USING fts5(space UNINDEXED,id UNINDEXED,content,tokenize='unicode61');
 INSERT INTO checkpoint VALUES('s','snapshot');
 INSERT INTO documents(rowid,space,id,revision,path,content) VALUES(7,'s','one','r1','/one','oldterm'),(20,'s','two','r2','/two','retained');
 INSERT INTO text_index(rowid,space,id,content) VALUES(100,'s','one','oldterm'),(200,'s','two','retained');`)
	if err != nil {
		t.Fatal(err)
	}
	if version == 1 {
		if _, err = old.Exec(`CREATE TABLE camp_schema_version(id INTEGER PRIMARY KEY,version INTEGER NOT NULL); INSERT INTO camp_schema_version VALUES(1,1)`); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	idx, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	if _, err = idx.db.ExecContext(ctx, "VACUUM"); err != nil {
		t.Fatal(err)
	}
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = idx.apply(ctx, tx, "s", []camp.Revision{{ID: "new", RecordID: "one", Path: "/renamed", Content: "newterm"}}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"oldterm": 0, "newterm": 1, "retained": 1} {
		hits, water, err := idx.Query(ctx, "s", "search", query, 10)
		if err != nil || len(hits) != want || water != "snapshot" {
			t.Fatalf("%s: %+v %s %v", query, hits, water, err)
		}
	}
	if err = idx.Close(); err != nil {
		t.Fatal(err)
	}
	idx, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()
	hits, _, err := idx.Query(ctx, "s", "search", "newterm", 10)
	if err != nil || len(hits) != 1 {
		t.Fatal(hits, err)
	}
}

func TestBatchAppliesOnlyFinalRecordState(t *testing.T) {
	runIndexBackends(t, func(t *testing.T, open func(string) (*Index, error)) {
		ctx := context.Background()
		idx, err := open(t.TempDir() + "/index.sqlite")
		if err != nil {
			t.Fatal(err)
		}
		defer idx.Close()
		tx, err := idx.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		revisions := []camp.Revision{{ID: "r1", RecordID: "a", Path: "/a", Content: "old"}, {RecordID: "a", Deleted: true}, {ID: "r2", RecordID: "a", Path: "/b", Content: "final"}, {ID: "r3", RecordID: "gone", Path: "/gone", Content: "remove"}, {RecordID: "gone", Deleted: true}}
		if err = idx.apply(ctx, tx, "s", revisions); err != nil {
			t.Fatal(err)
		}
		var content string
		q, args, err := idx.db.From("documents").Select("content").ToSQL()
		if err != nil {
			t.Fatal(err)
		}
		if err = tx.QueryRowContext(ctx, q, args...).Scan(&content); err != nil || content != "final" {
			t.Fatal(content, err)
		}
		var count int
		q, args, err = idx.db.From("documents").Select(goqu.COUNT("*")).ToSQL()
		if err != nil {
			t.Fatal(err)
		}
		if err = tx.QueryRowContext(ctx, q, args...).Scan(&count); err != nil || count != 1 {
			t.Fatal(count, err)
		}
	})
}

func TestSyncCrossesRowAndByteBatchBoundaries(t *testing.T) {
	runIndexBackends(t, func(t *testing.T, open func(string) (*Index, error)) {
		ctx := context.Background()
		idx, err := open(t.TempDir() + "/index.sqlite")
		if err != nil {
			t.Fatal(err)
		}
		defer idx.Close()
		store := camp.NewStore(teststore.New())
		snap, err := store.CreateSpace(ctx, camp.Space{ID: "s", Kind: "personal", Owner: "owner"})
		if err != nil {
			t.Fatal(err)
		}
		revisions := make([]camp.Revision, 0, 130)
		for n := 0; n < 130; n++ {
			revisions = append(revisions, camp.Revision{ID: fmt.Sprint("r", n), RecordID: fmt.Sprint(n), Path: fmt.Sprintf("/%03d", n), Content: "original"})
		}
		revisions[0].Content = strings.Repeat("word ", 210000) + " original"
		snap, err = store.Commit(ctx, snap, revisions, "seed", camp.Receipt{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = idx.Sync(ctx, store, "s"); err != nil {
			t.Fatal(err)
		}
		hits, water, err := idx.Query(ctx, "s", "search", "original", 200)
		if err != nil || len(hits) != 130 || water != snap.Commit {
			t.Fatal(len(hits), water, err)
		}
		for n := range revisions {
			revisions[n].Parent = revisions[n].ID
			revisions[n].ID = fmt.Sprint("new", n)
			revisions[n].Content = "changed"
		}
		revisions[0].Content = strings.Repeat("word ", 210000) + " changed"
		snap, err = store.Commit(ctx, snap, revisions, "change", camp.Receipt{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = idx.Sync(ctx, store, "s"); err != nil {
			t.Fatal(err)
		}
		hits, water, err = idx.Query(ctx, "s", "search", "changed", 200)
		if err != nil || len(hits) != 130 || water != snap.Commit {
			t.Fatal(len(hits), water, err)
		}
		hits, _, err = idx.Query(ctx, "s", "search", "original", 200)
		if err != nil || len(hits) != 0 {
			t.Fatal("stale batch", len(hits), err)
		}
	})
}
