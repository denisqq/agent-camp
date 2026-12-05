package sqldb

import (
	"context"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/testdb"
)

func TestPostgresPoolSettings(t *testing.T) {
	t.Setenv("CAMP_DATABASE_MAX_OPEN_CONNS", "1")
	t.Setenv("CAMP_DATABASE_MAX_IDLE_CONNS", "")
	t.Setenv("CAMP_DATABASE_CONN_MAX_LIFETIME", "90s")
	t.Setenv("CAMP_DATABASE_CONN_MAX_IDLE_TIME", "15s")
	settings, err := postgresPoolSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings != (poolSettings{maxOpen: 1, maxIdle: 1, maxLifetime: 90 * time.Second, maxIdleTime: 15 * time.Second}) {
		t.Fatalf("unexpected pool settings: %+v", settings)
	}
	t.Setenv("CAMP_DATABASE_MAX_IDLE_CONNS", "2")
	if _, err := postgresPoolSettings(); err == nil {
		t.Fatal("accepted idle limit higher than open limit")
	}
}

func TestPostgresPoolAppliesOpenLimit(t *testing.T) {
	t.Setenv("CAMP_DATABASE_MAX_OPEN_CONNS", "3")
	t.Setenv("CAMP_DATABASE_MAX_IDLE_CONNS", "0")
	dsn := testdb.Postgres(t)
	t.Setenv("PGOPTIONS", "-c lock_timeout=1350ms")
	db, err := Open(context.Background(), "postgres", dsn, "camp_control")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var lockTimeout string
	if err := db.QueryRow("SHOW lock_timeout").Scan(&lockTimeout); err != nil || lockTimeout != "1350ms" {
		t.Fatalf("lock_timeout = %q, want 1350ms (err %v)", lockTimeout, err)
	}
	stats := db.Stats()
	if stats.MaxOpenConnections != 3 || stats.Idle != 0 {
		t.Fatalf("pool did not apply connection limits: %+v", stats)
	}
}
