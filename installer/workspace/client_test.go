package workspace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testClient(t *testing.T, call func(string, map[string]any) (map[string]any, bool)) *Client {
	t.Helper()
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	for _, name := range []string{"map", "start", "run"} {
		mcp.AddTool(s, &mcp.Tool{Name: name}, func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, map[string]any, error) {
			out, denied := call(name, in)
			if denied {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "access denied private-secret"}}}, nil, nil
			}
			return nil, out, nil
		})
	}
	server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server { return s }, nil))
	t.Cleanup(server.Close)
	if err := (profiles.Store{Dir: profiles.DefaultDir()}).Save(profiles.Profile{Name: "fixture", ServerURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	c, err := Open(t.Context(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func TestMapPreservesCoverage(t *testing.T) {
	c := testClient(t, func(name string, args map[string]any) (map[string]any, bool) {
		return map[string]any{"coverage": "truncated", "cursor": "continue", "snapshot": "snap"}, false
	})
	p, err := c.Map(t.Context(), MapRequest{Space: "space", Path: "/"})
	if err != nil || p["cursor"] != "continue" || p["coverage"] != "truncated" {
		t.Fatalf("%v %v", p, err)
	}
}
func TestRevokedProfileDenied(t *testing.T) {
	c := testClient(t, func(string, map[string]any) (map[string]any, bool) { return nil, true })
	_, err := c.Map(t.Context(), MapRequest{})
	if err != ErrDenied {
		t.Fatalf("unsafe error %v", err)
	}
}
func TestNoSecretsInErrors(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private-secret", http.StatusUnauthorized) }))
	defer server.Close()
	(profiles.Store{Dir: profiles.DefaultDir()}).Save(profiles.Profile{Name: "denied", ServerURL: server.URL})
	_, err := Open(t.Context(), "denied")
	if err != ErrDenied {
		t.Fatalf("want denied, got %v", err)
	}
}
func TestUnavailableReturnsUnsaved(t *testing.T) {
	c := testClient(t, func(name string, args map[string]any) (map[string]any, bool) {
		if name == "start" {
			return map[string]any{"session_id": "new"}, false
		}
		return nil, false
	})
	c.Close()
	r, err := c.SaveCheckpoint(t.Context(), Binding{Version: 1, ServerID: "s", RepoID: "r", SpaceID: "space", RootPath: "/", RootDocumentID: "root", Enabled: true}, sampleCheckpoint())
	if err == nil || r.Status != "unsaved" {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestExistingProfileNameWithCaseAndUnderscore(t *testing.T) {
	c := testClient(t, func(string, map[string]any) (map[string]any, bool) {
		return map[string]any{"coverage": "complete", "spaces": []any{}}, false
	})
	_ = c
	s := profiles.Store{Dir: profiles.DefaultDir()}
	p, err := s.Load("fixture")
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Remote_Work"
	if s.Save(p) != nil {
		t.Fatal("profile save")
	}
	other, err := Open(t.Context(), p.Name)
	if err != nil {
		t.Fatal("existing profile alias rejected", err)
	}
	other.Close()
}
