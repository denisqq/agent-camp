package sqldb

import (
	"context"
	"testing"
)

func TestFailedMigrationPreservesPreviousVersion(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite", t.TempDir()+"/database.sqlite", "camp_index")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	initial := `CREATE TABLE original(value TEXT); INSERT INTO original VALUES('kept');`
	if err = db.Init(ctx, initial); err != nil {
		t.Fatal(err)
	}
	if err = db.Init(ctx, initial, `CREATE TABLE partial(value TEXT); SELECT * FROM missing_table;`); err == nil {
		t.Fatal("invalid migration succeeded")
	}
	var version int
	if err = db.QueryRowContext(ctx, `SELECT version FROM camp_schema_version`).Scan(&version); err != nil || version != 1 {
		t.Fatal(version, err)
	}
	var count int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name='partial'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial schema survived", count, err)
	}
	if err = db.Init(ctx, initial, `CREATE TABLE complete(value TEXT);`); err != nil {
		t.Fatal(err)
	}
	var value string
	if err = db.QueryRowContext(ctx, `SELECT value FROM original`).Scan(&value); err != nil || value != "kept" {
		t.Fatal(value, err)
	}
}
