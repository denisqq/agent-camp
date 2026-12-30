package campcli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func TestDoctorWriteCommand(t *testing.T) {
	if mode := os.Getenv("CAMP_TEST_DOCTOR_CHILD"); mode != "" {
		if mode == "partial" {
			doctorReadDir = func(dir string) ([]os.DirEntry, error) { list, _ := os.ReadDir(dir); return list, os.ErrPermission }
		}
		os.Args = append([]string{os.Args[0]}, os.Args[3:]...)
		Execute()
		os.Exit(0)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var starts, runs atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&body)
		}
		switch r.URL.Path {
		case "/v1/identity":
			ioBody := doctorIdentity
			if r.Header.Get("Authorization") == "Bearer other" {
				ioBody = `{"user_id":"private-marker"}`
			}
			fmt.Fprint(w, ioBody)
		case "/v1/sessions/start":
			starts.Add(1)
			fmt.Fprint(w, strings.ReplaceAll(doctorSession, "team", body["primary_space"]))
		case "/v1/sessions/sess-1/run":
			runs.Add(1)
			switch r.Header.Get("Authorization") {
			case "Bearer denied":
				fmt.Fprint(w, `{"status":"failed","error":"access denied"}`)
			case "Bearer lost":
				fmt.Fprint(w, `{"status":"failed","error":"private-marker"}`)
			default:
				space := "team"
				if r.Header.Get("Authorization") == "Bearer beta" {
					space = "project"
				}
				fmt.Fprint(w, completedDoctorReceipt(strings.TrimPrefix(body["operation_id"], "doctor-"), space))
			}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, first, second, selector, want string
		calls                               int
	}{
		{"empty", "", "", "", "not_attempted", 0},
		{"explicit empty", "ok", "", "--profile=", "not_attempted", 0},
		{"unknown", "ok", "", "--profile=missing", "not_attempted", 0},
		{"partial", "ok", "ok", "", "not_attempted", 0},
		{"unreadable", "broken", "", "", "not_attempted", 0},
		{"duplicate", "duplicate", "", "", "not_attempted", 0},
		{"name mismatch", "wrong", "", "", "not_attempted", 0},
		{"no credential", "missing", "", "", "not_attempted", 0},
		{"duplicate token", "dup-token", "", "", "not_attempted", 0},
		{"path ref", "path", "", "", "not_attempted", 0},
		{"other identity", "other", "", "", "not_attempted", 0},
		{"ambiguous", "lost", "", "", "unconfirmed", 1},
		{"select", "ok", "denied", "--profile=a", "passed", 1},
		{"same target", "ok", "ok", "", "passed passed", 2},
		{"different targets", "ok", "beta", "", "passed passed", 2},
		{"denied first", "denied", "ok", "", "failed passed", 2},
		{"denied second", "ok", "denied", "", "passed failed", 2},
		{"partial profile", "broken", "ok", "", "not_attempted passed", 1},
		{"readonly", "ok", "", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			ps := profiles.Store{Dir: filepath.Join(home, "profiles")}
			cs := credstore.Store{Dir: filepath.Join(home, "credentials")}
			for name, kind := range map[string]string{"a": tc.first, "b": tc.second} {
				if kind == "" {
					continue
				}
				p := profiles.Profile{Name: name, ServerURL: server.URL, Workspace: "team", CredentialRef: name, UserID: "u", AgentID: "a"}
				if kind == "beta" {
					p.Workspace = "project"
				}
				if kind == "path" {
					p.CredentialRef = "../private-marker"
				}
				if err := ps.Save(p); err != nil {
					t.Fatal(err)
				}
				if kind != "missing" {
					if err := cs.Save(name, kind); err != nil {
						t.Fatal(err)
					}
				}
				path := filepath.Join(ps.Dir, "profile-"+name+".json")
				data, _ := os.ReadFile(path)
				switch kind {
				case "broken":
					data = []byte("private-marker")
				case "duplicate":
					data = append([]byte(`{"Workspace":"private-marker",`), data[1:]...)
				case "wrong":
					data = bytes.Replace(data, []byte(`"name": "a"`), []byte(`"name":"private-marker"`), 1)
				case "dup-token":
					path = filepath.Join(cs.Dir, name+".json")
					data = []byte(`{"token":"private-marker","token":"ok"}`)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, client := range []bool{false, true} {
				for _, machine := range []bool{false, true} {
					starts.Store(0)
					runs.Store(0)
					args := []string{"-test.run=^TestDoctorWriteCommand$", "--"}
					if client {
						args = append(args, "client")
					}
					args = append(args, "doctor")
					if tc.want != "" {
						args = append(args, "--write")
					}
					if machine {
						args = append(args, "--json")
					}
					if tc.selector != "" {
						args = append(args, tc.selector)
					}
					cmd := exec.CommandContext(t.Context(), exe, args...)
					cmd.Dir = home
					cmd.Env = append(os.Environ(), "CAMP_TEST_DOCTOR_CHILD="+tc.name, "CAMP_CLIENT_CONFIG_DIR="+home, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+home, "CODEX_HOME="+filepath.Join(home, "codex"))
					var out, stderr bytes.Buffer
					cmd.Stdout = &out
					cmd.Stderr = &stderr
					err := cmd.Run()
					if cmd.ProcessState == nil {
						t.Fatal(err)
					}
					wantCode := 0
					if tc.want != "" && strings.TrimSpace(strings.ReplaceAll(tc.want, "passed", "")) != "" {
						wantCode = 1
					}
					if cmd.ProcessState.ExitCode() != wantCode || stderr.Len() != 0 || strings.Contains(out.String(), "private-marker") || strings.Count(out.String(), clients.CodexDoctorHint) > 1 || runs.Load() != int32(tc.calls) || starts.Load() != int32(tc.calls) {
						t.Fatalf("client=%t json=%t exit %d starts=%d runs=%d, stdout=%s stderr=%s", client, machine, cmd.ProcessState.ExitCode(), starts.Load(), runs.Load(), out.String(), stderr.String())
					}
					if machine {
						var rows []map[string]any
						if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
							t.Fatal(err)
						}
						want := strings.Split(tc.want, " ")
						if len(rows) != len(want) {
							t.Fatalf("wrong row count: %s", out.String())
						}
						for i, row := range rows {
							if tc.want == "" {
								if row["write_status"] != nil || row["state"] != "reachable+authorized" {
									t.Error(row)
								}
								continue
							}
							if row["write_status"] != want[i] || row["detail"] == nil || (row["change_id"] != nil) != (want[i] == "passed") || (row["probe_path"] != nil) != (want[i] == "passed") || tc.name == "other identity" && row["agent_id"] != nil {
								t.Errorf("wrong fields: %+v", row)
							}
						}
					} else if tc.want != "" {
						if strings.Count(out.String(), "write/read check passed") != strings.Count(tc.want, "passed") {
							t.Error(out.String())
						}
						for _, status := range strings.Fields(tc.want) {
							if !strings.Contains(out.String(), "write_status: "+status) {
								t.Error(out.String())
							}
						}
					}
				}
			}
		})
	}
}
