package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSQLitePathMatrix(t *testing.T) {
	for _, mode := range []string{"file", "s3"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CAMP_STORE", mode)
			t.Setenv("CAMP_DATABASE_DRIVER", "sqlite")
			t.Setenv("CAMP_DATABASE_URL", "PRIVATE")
			t.Setenv("CAMP_S3_ENDPOINT", "https://example.invalid")
			t.Setenv("CAMP_S3_BUCKET", "example")
			conflicts, allowed := 0, 0
			for _, root := range []string{"default", "sibling", "relative", "absolute", "parent", "env", "absent"} {
				dir := t.TempDir()
				a, b := filepath.Join(dir, "A", "store"), filepath.Join(dir, "B")
				data := filepath.Join(b, "camp-data")
				path := filepath.Join(b, "camp.json")
				t.Setenv("CAMP_ROOT", "")
				var objects string
				moved := false
				switch root {
				case "sibling":
					objects = filepath.Join(data, "other")
				case "relative":
					objects = "camp-data/objects"
				case "absolute":
					objects = filepath.Join(a, "objects")
					moved = true
				case "parent":
					objects = "../A/store/objects"
					moved = true
				case "env", "absent":
					t.Setenv("CAMP_ROOT", a)
					moved = true
				}
				if root != "absent" {
					body, err := json.Marshal(fileFormat{Storage: Storage{Root: objects}})
					if err != nil {
						t.Fatal(err)
					}
					writeFile(t, path, string(body))
				}
				values := func(name string) []string {
					return []string{"unset", "", "camp-data/" + name, filepath.Join(data, name), filepath.Join(dir, "C", name)}
				}
				set := func(key, v string) {
					t.Setenv(key, v)
					if v == "unset" {
						if err := os.Unsetenv(key); err != nil {
							t.Fatal(err)
						}
					}
				}
				for _, ctl := range values("control.sqlite") {
					set("CAMP_CONTROL_PATH", ctl)
					for _, idx := range values("index.sqlite") {
						set("CAMP_INDEX_PATH", idx)
						cfg, err := Load(path, Overrides{})
						if err != nil {
							t.Fatal(err)
						}
						cfg.Storage.SecretKey = "PRIVATE"
						var want []SQLitePathConflict
						if moved && ctl == filepath.Join(data, "control.sqlite") {
							want = append(want, SQLitePathConflict{"CAMP_CONTROL_PATH", path, filepath.Join(a, "control.sqlite"), ctl})
						}
						if moved && idx == filepath.Join(data, "index.sqlite") {
							want = append(want, SQLitePathConflict{"CAMP_INDEX_PATH", path, filepath.Join(a, "index.sqlite"), idx})
						}
						err = cfg.CheckSQLitePaths(false)
						if err == nil {
							allowed++
							if len(want) != 0 && !t.Failed() {
								t.Errorf("%s: missed %v", root, want)
							}
							continue
						}
						conflicts++
						var e *SQLitePathError
						if !errors.As(err, &e) || e.Code != "sqlite_path_conflict" || !slices.Equal(e.Conflicts, want) || len(want) == 0 || strings.Contains(err.Error(), "PRIVATE") {
							t.Fatalf("%s: want %v, got %v", root, want, err)
						}
					}
				}
			}
			if conflicts != 36 || allowed != 139 {
				t.Fatal(conflicts, allowed)
			}
		})
	}
}

func TestSQLitePathAliases(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "A")
	path := filepath.Join(dir, "camp.json")
	b := filepath.Join(dir, "camp-data", "control.sqlite")
	t.Setenv("CAMP_ROOT", a)
	t.Setenv("CAMP_CONTROL_PATH", b)
	t.Setenv("CAMP_INDEX_PATH", "")
	cfg, err := Load(path, Overrides{DatabaseDriver: "sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Dir(b), 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(a, "control.sqlite")
	writeFile(t, old, "source")
	if err = os.Symlink(old, b); err != nil {
		t.Fatal(err)
	}
	if err = cfg.CheckSQLitePaths(false); err != nil || cfg.ControlPath != old {
		t.Fatalf("%s: %v", cfg.ControlPath, err)
	}
	if err = os.Remove(b); err != nil {
		t.Fatal(err)
	}
	next := filepath.Join(dir, "other")
	if err = os.Symlink(next, b); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckSQLitePaths(false) == nil {
		t.Fatal("broken link accepted")
	}
	writeFile(t, next, "other")
	if cfg.CheckSQLitePaths(false) == nil {
		t.Fatal("changed target accepted")
	}
}

func TestSQLitePathOverrides(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "A")
	b := filepath.Join(dir, "B", "camp-data", "control.sqlite")
	t.Setenv("CAMP_ROOT", a)
	t.Setenv("CAMP_INDEX_PATH", "")
	for _, base := range []string{"C", "B"} {
		for _, override := range []bool{false, true} {
			for _, files := range []string{"neither", "A", "B", "AB"} {
				t.Run(base+"/"+files, func(t *testing.T) {
					old := filepath.Join(a, "control.sqlite")
					for _, f := range []struct{ name, path string }{{"A", old}, {"B", b}} {
						if strings.Contains(files, f.name) {
							writeFile(t, f.path, "source")
							defer os.Remove(f.path)
						}
					}
					env, cli := b, old
					if override {
						env, cli = old, b
					}
					t.Setenv("CAMP_CONTROL_PATH", env)
					cfg, err := Load(filepath.Join(dir, base, "camp.json"), Overrides{ControlPath: cli, DatabaseDriver: "postgres"})
					if err != nil {
						t.Fatal(err)
					}
					t.Setenv("CAMP_CONTROL_PATH", "")
					if cfg.CheckSQLitePaths(false) != nil {
						t.Fatal("unused SQLite path blocked PostgreSQL")
					}
					if err = cfg.CheckSQLitePaths(true); (err != nil) != (override && base == "B") {
						t.Fatalf("override %s: %v", cli, err)
					}
				})
			}
		}
	}
}
