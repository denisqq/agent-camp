package sqldb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSQLiteSettingsSurviveReconnect(t *testing.T) {
	t.Setenv("CAMP_SQLITE_BUSY_TIMEOUT", "1750ms")
	t.Setenv("CAMP_SQLITE_SYNCHRONOUS", "FULL")
	db, err := Open(context.Background(), "sqlite", filepath.Join(t.TempDir(), "control.sqlite"), "camp_control")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxIdleConns(0)
	for query, want := range map[string]string{
		"PRAGMA busy_timeout": "1750",
		"PRAGMA synchronous":  "2",
		"PRAGMA foreign_keys": "1",
		"PRAGMA journal_mode": "wal",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (err %v)", query, got, want, err)
		}
	}
}

func TestSQLiteRejectsInvalidSettings(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"CAMP_SQLITE_BUSY_TIMEOUT", "0.5ms"},
		{"CAMP_SQLITE_BUSY_TIMEOUT", "-1s"},
		{"CAMP_SQLITE_BUSY_TIMEOUT", "2147483648ms"},
		{"CAMP_SQLITE_SYNCHRONOUS", "typo"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := sqliteSource("control.sqlite"); err == nil {
				t.Fatal("invalid setting accepted")
			}
		})
	}
}
