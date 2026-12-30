package campcli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
)

func workspaceJSONCommand(t *testing.T, code int, args ...string) []byte {
	t.Helper()
	root := NewRoot()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(append([]string{"workspace"}, args...))
	err := root.Execute()
	var exit workspaceExit
	if (code == 0 && err != nil) || (code != 0 && (!errors.As(err, &exit) || exit.code != code)) || stderr.Len() != 0 {
		t.Fatalf("want exit %d and empty stderr, got exit %d, err %v, stderr %q", code, exit.code, err, stderr.String())
	}
	return stdout.Bytes()
}

func workspaceJSONProfile(t *testing.T, name, url string) {
	t.Helper()
	if err := (profiles.Store{Dir: profiles.DefaultDir()}).Save(profiles.Profile{Name: name, ServerURL: url}); err != nil {
		t.Fatal(err)
	}
}

// Exercise the real MCP client, including HTTP failures before and after start.
func workspaceJSONPage(t *testing.T, command, failure string, page map[string]any, code int) []byte {
	t.Helper()
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct {
				ProtocolVersion, Name string
				Arguments             map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		switch req.Method {
		case "initialize":
			if failure == "initialize" {
				http.Error(w, "private-secret", 503)
				return
			}
			reply["result"] = map[string]any{"protocolVersion": req.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "tools/call":
			name := req.Params.Name
			if name == "map" && req.Params.Arguments["space"] != "demo" || name == "start" && req.Params.Arguments["primary_space"] != "demo" {
				t.Error("wrong space")
			}
			if failure == "first-tool" || failure == "run" && name == "run" {
				http.Error(w, "private-secret", 503)
				return
			}
			result := map[string]any{"content": []any{}}
			switch failure {
			case "access denied", "invalid", "conflict":
				result["isError"] = true
				result["content"] = []map[string]string{{"type": "text", "text": failure + " private-secret"}}
			default:
				switch name {
				case "start":
					result["structuredContent"] = map[string]string{"session_id": "fixture"}
				case "map":
					result["structuredContent"] = page
				case "run":
					result["structuredContent"] = map[string]any{"status": "no_changes", "result": page}
				default:
					t.Errorf("unexpected tool %q", name)
				}
			}
			reply["result"] = result
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	if failure != "missing" {
		workspaceJSONProfile(t, "fixture", server.URL)
	}
	args := []string{command, "--json", "--profile", "fixture", "--space", "demo"}
	if command == "read" {
		args = append(args, "--document", "doc-1")
	}
	if failure == "endpoint" {
		args = append(args, "--expect-server", server.URL+"/other")
	}
	return workspaceJSONCommand(t, code, args...)
}

func checkWorkspaceJSONError(t *testing.T, got []byte, code int) {
	t.Helper()
	want := map[int]workspace.Result{
		2: {SchemaVersion: 1, Status: "failed", ErrorCode: "invalid", Message: workspace.ErrInvalid.Error()},
		3: {SchemaVersion: 1, Status: "denied", ErrorCode: "denied", Message: workspace.ErrDenied.Error()},
		4: {SchemaVersion: 1, Status: "unsaved", ErrorCode: "unavailable", Message: workspace.ErrUnavailable.Error()},
		5: {SchemaVersion: 1, Status: "failed", ErrorCode: "conflict", Message: workspace.ErrConflict.Error()},
	}[code]
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var result workspace.Result
	if json.Unmarshal(got, &result) != nil || !reflect.DeepEqual(result, want) || !bytes.Equal(got, append(data, '\n')) {
		t.Fatalf("exit %d: want %s and LF, got %q", code, data, got)
	}
}

func TestWorkspaceJSONPageErrors(t *testing.T) {
	for _, cmd := range []string{"map", "read", "activity"} {
		for _, tc := range []struct {
			name string
			code int
		}{
			{"access denied", 3}, {"invalid", 2}, {"conflict", 5}, {"initialize", 4}, {"first-tool", 4},
			{"run", 4}, {"unresolved", 2}, {"missing", 2}, {"endpoint", 5},
		} {
			if tc.name == "run" && cmd == "map" || tc.name == "unresolved" && cmd != "read" {
				continue
			}
			t.Run(cmd+"/"+tc.name, func(t *testing.T) {
				got := workspaceJSONPage(t, cmd, tc.name, map[string]any{"error": "unresolved_id"}, tc.code)
				checkWorkspaceJSONError(t, got, tc.code)
			})
		}
	}
}

func TestWorkspaceJSONPageSuccess(t *testing.T) {
	for cmd, page := range map[string]map[string]any{
		"map":      {"coverage": "truncated", "cursor": "more", "snapshot": "snap"},
		"read":     {"content": "first", "revision": "rev", "truncated": true, "next_line": 2, "next_offset": 3, "next_separator": "\n"},
		"activity": {"items": []any{map[string]any{"id": "change"}}, "truncated": false},
	} {
		t.Run(cmd, func(t *testing.T) {
			data := workspaceJSONPage(t, cmd, "", page, 0)
			expected, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			var got, want map[string]any
			if json.Unmarshal(data, &got) != nil || json.Unmarshal(expected, &want) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("want %s, got %s", expected, data)
			}
		})
	}
}

func TestWorkspaceJSONOtherResults(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	checkWorkspaceJSONError(t, workspaceJSONCommand(t, 2, "check", "--json", "--repo", repo), 2)
	for _, name := range []string{"alpha", "beta"} {
		workspaceJSONProfile(t, name, "http://127.0.0.1:1")
	}
	plan, ledger := filepath.Join(repo, "plan.md"), filepath.Join(repo, "ledger")
	if err := os.WriteFile(plan, []byte("plan"), 0600); err != nil {
		t.Fatal(err)
	}
	data := workspaceJSONCommand(t, 2, "record", "--json", "--repo", repo, "--space", "demo", "--ledger", ledger, "--plan", plan, "--type", "task.started")
	var got map[string]any
	want := map[string]any{"status": "profile_required", "profiles": []any{"alpha", "beta"}}
	if json.Unmarshal(data, &got) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected choice: %s", data)
	}
	if _, err := os.Stat(ledger); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no ledger, got %v", err)
	}
}
