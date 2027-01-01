package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

// SQLitePathConflict describes one path that would silently switch databases.
type SQLitePathConflict struct {
	Variable string `json:"variable"`
	Config   string `json:"config"`
	Previous string `json:"previous"`
	Explicit string `json:"explicit"`
}

// SQLitePathError reports conflicts in control, index order.
type SQLitePathError struct {
	Code      string               `json:"code"`
	Conflicts []SQLitePathConflict `json:"conflicts"`
}

func (e *SQLitePathError) Error() string {
	var b strings.Builder
	b.WriteString(e.Code)
	for _, p := range e.Conflicts {
		fmt.Fprintf(&b, ": %s (config %q, previous %q, explicit %q)", p.Variable, p.Config, p.Previous, p.Explicit)
	}
	b.WriteString(". Check both database paths with camp config. After verifying the data, set each path to the previous absolute path or a confirmed path relative to camp.json.")
	return b.String()
}

// CheckSQLitePaths refuses ambiguous selections before local state is
// touched. sourceSQLite also checks a SQLite source during a driver change.
func (c Config) CheckSQLitePaths(sourceSQLite bool) error {
	if c.Database.Driver == "postgres" && !sourceSQLite {
		return nil
	}
	var conflicts []SQLitePathConflict
	check := func(variable, previous, explicit string) {
		if explicit == "" {
			return
		}
		if !filepath.IsAbs(explicit) {
			explicit = filepath.Join(c.Base, explicit)
		}
		if previous == explicit {
			return
		}
		// Only a successful resolution of both complete paths proves equality.
		// Keep using the previous name and check again on every invocation.
		a, errA := filepath.EvalSymlinks(previous)
		b, errB := filepath.EvalSymlinks(explicit)
		if errA == nil && errB == nil && a == b {
			return
		}
		conflicts = append(conflicts, SQLitePathConflict{Variable: variable, Config: c.Path, Previous: previous, Explicit: explicit})
	}
	check("CAMP_CONTROL_PATH", c.ControlPath, c.explicitControl)
	check("CAMP_INDEX_PATH", c.IndexPath, c.explicitIndex)
	if len(conflicts) == 0 {
		return nil
	}
	return &SQLitePathError{Code: "sqlite_path_conflict", Conflicts: conflicts}
}
