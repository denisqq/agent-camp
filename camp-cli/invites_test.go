package campcli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func TestInvitationUsesExplicitProfileAndPrintsOnlyNewCode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer PRIVATE-ADMIN" {
			t.Error("wrong saved authority")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "DELETE" {
			w.Write([]byte(`{"revoked":true}`))
			return
		}
		var req map[string]int
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req["ttl_seconds"] != 900 {
			t.Error(req)
		}
		w.Write([]byte(`{"id":"invite-id","code":"one-time.code","expires":"2027-01-01T00:00:00Z"}`))
	}))
	defer server.Close()
	if err := (credstore.Store{Dir: filepath.Join(dir, "credentials")}).Save("admin", "PRIVATE-ADMIN"); err != nil {
		t.Fatal(err)
	}
	if err := (profiles.Store{Dir: filepath.Join(dir, "profiles")}).Save(profiles.Profile{Name: "admin", ServerURL: server.URL, CredentialRef: "admin"}); err != nil {
		t.Fatal(err)
	}
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"invite", "create", "--profile", "admin", "--public-url", "https://public.example"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "one-time.code") || !strings.Contains(out.String(), "https://public.example") || strings.Contains(out.String(), "PRIVATE-ADMIN") {
		t.Fatal("wrong public output")
	}
	root = NewRoot()
	root.SetOut(&bytes.Buffer{})
	root.SetArgs([]string{"invite", "revoke", "invite-id", "--profile", "admin"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
}
