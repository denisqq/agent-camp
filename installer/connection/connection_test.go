package connection

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func connectionHTTPFixture(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	count := 0
	var mu sync.Mutex
	credentials := map[string]string{}
	claims := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/identity" {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			id, ok := credentials[token]
			if !ok {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"user_id": "owner", "agent": map[string]string{"id": id}, "spaces": []string{"workspace"}})
			return
		}
		if r.URL.Path != "/v1/connections" {
			w.WriteHeader(404)
			return
		}
		var req struct{ ClaimID, Credential, Name, Invitation string }
		var raw map[string]string
		json.NewDecoder(r.Body).Decode(&raw)
		req.ClaimID = raw["claim_id"]
		req.Credential = raw["credential"]
		req.Invitation = raw["invitation"]
		if req.Invitation != "invite.code" {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(map[string]string{"error": "invitation_required"})
			return
		}
		id := claims[req.ClaimID]
		if id == "" {
			count++
			id = fmt.Sprintf("agent-%d", count)
			claims[req.ClaimID] = id
			credentials[req.Credential] = id
		}
		json.NewEncoder(w).Encode(map[string]string{"user_id": "owner", "agent_id": id, "workspace": "workspace"})
	}))
	t.Cleanup(server.Close)
	return server, &count
}
func TestConnectionPersistsAndReusesProfile(t *testing.T) {
	server, count := connectionHTTPFixture(t)
	dir := t.TempDir()
	opts := Options{Server: server.URL, Profile: "work", Invitation: "invite.code", AgentName: "laptop", Launcher: "/tmp/camp", ConfigDir: dir}
	p, err := Connect(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Invitation = ""
	again, err := Connect(context.Background(), opts)
	if err != nil || again.AgentID != p.AgentID || *count != 1 {
		t.Fatal(again, *count, err)
	}
	opts.Server = "https://another.example"
	if _, err = Connect(context.Background(), opts); err == nil {
		t.Fatal("overwrote another endpoint")
	}
	saved, err := (profiles.Store{Dir: filepath.Join(dir, "profiles")}).Load("work")
	if err != nil || saved.ServerURL != server.URL {
		t.Fatal(saved, err)
	}
}
func TestConnectionLostProfileWriteResumesIdentity(t *testing.T) {
	server, count := connectionHTTPFixture(t)
	opts := Options{Server: server.URL, Profile: "work", Invitation: "invite.code", AgentName: "laptop", Launcher: "/tmp/camp", ConfigDir: t.TempDir()}
	opts.saveProfile = func(profiles.Profile) error { return fmt.Errorf("disk unavailable") }
	if _, err := Connect(context.Background(), opts); err == nil {
		t.Fatal("write failure hidden")
	}
	opts.saveProfile = nil
	p, err := Connect(context.Background(), opts)
	if err != nil || *count != 1 || p.AgentID != "agent-1" {
		t.Fatal(p, *count, err)
	}
}
func TestConnectionClosedAndSecretTransport(t *testing.T) {
	server, _ := connectionHTTPFixture(t)
	opts := Options{Server: server.URL, Profile: "work", Launcher: "/tmp/camp", ConfigDir: t.TempDir()}
	if _, err := Connect(context.Background(), opts); err != ErrInvitationRequired {
		t.Fatal(err)
	}
	opts.Invitation = "invite.code"
	if _, err := Connect(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	opts.Server = "http://outside.example"
	opts.Profile = "other"
	if _, err := Connect(context.Background(), opts); err == nil || strings.Contains(err.Error(), opts.Invitation) {
		t.Fatal("insecure or leaking error", err)
	}
}

type lostResponse struct {
	HTTP
	lost bool
}

func (t *lostResponse) Provision(ctx context.Context, server, token string, req Request) (Result, error) {
	r, e := t.HTTP.Provision(ctx, server, token, req)
	if e == nil && !t.lost {
		t.lost = true
		return Result{}, fmt.Errorf("response lost")
	}
	return r, e
}
func TestConnectionLostResponseResumesClaim(t *testing.T) {
	server, count := connectionHTTPFixture(t)
	transport := &lostResponse{}
	o := Options{Server: server.URL, Profile: "work", Invitation: "invite.code", Launcher: "/tmp/camp", ConfigDir: t.TempDir(), Transport: transport}
	if _, err := Connect(context.Background(), o); err == nil {
		t.Fatal("response loss hidden")
	}
	p, err := Connect(context.Background(), o)
	if err != nil || p.AgentID != "agent-1" || *count != 1 {
		t.Fatal(p, err, *count)
	}
}
func TestConnectionDoesNotFollowRedirects(t *testing.T) {
	reached := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true; w.WriteHeader(200) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	o := Options{Server: server.URL, Profile: "work", Invitation: "private.code", Launcher: "/tmp/camp", ConfigDir: t.TempDir()}
	if _, err := Connect(context.Background(), o); err == nil || reached {
		t.Fatal("followed secret-bearing redirect", err)
	}
}
func TestConnectionRejectsInvalidServerIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"user_id":"owner","agent_id":"../../escape","workspace":"workspace"}`))
	}))
	defer server.Close()
	o := Options{Server: server.URL, Profile: "work", Invitation: "code", Launcher: "/tmp/camp", ConfigDir: t.TempDir()}
	if _, err := Connect(context.Background(), o); err == nil {
		t.Fatal("accepted path-escaping server identity")
	}
}

func TestConnectionPreservesSafeLegacyProfileNames(t *testing.T) {
	for _, name := range []string{"work.personal", "рабочий профиль"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			endpoint := "https://legacy.example"
			// A legacy credential/profile is verified through the fake transport below.
			p := profiles.Profile{Name: name, ServerURL: endpoint, CredentialRef: "saved", AgentID: "old-agent"}
			if err := (profiles.Store{Dir: filepath.Join(dir, "profiles")}).Save(p); err != nil {
				t.Fatal(err)
			}
			if err := (credstore.Store{Dir: filepath.Join(dir, "credentials")}).Save("saved", "saved-token"); err != nil {
				t.Fatal(err)
			}
			resolved, err := Resolve("", name, dir, false)
			if err != nil || resolved.Name != name {
				t.Fatal("legacy name rejected", err)
			}
			other, err := Resolve("https://other.example", "", dir, false)
			if err != nil || other.ServerURL != "https://other.example" {
				t.Fatal("legacy profile blocked unrelated connection", err)
			}
		})
	}
}

func TestConnectionInvalidLabelsDoNotPoisonPendingState(t *testing.T) {
	for _, name := range []string{"   ", strings.Repeat("n", 65)} {
		t.Run(fmt.Sprint(len(name)), func(t *testing.T) {
			server, _ := connectionHTTPFixture(t)
			dir := t.TempDir()
			o := Options{Server: server.URL, Profile: "work", Invitation: "invite.code", AgentName: name, Launcher: "/tmp/camp", ConfigDir: dir}
			if _, err := Connect(context.Background(), o); err == nil {
				t.Fatal("invalid device name accepted")
			}
			pendingFiles, _ := filepath.Glob(filepath.Join(dir, "profiles", "connection-*.json"))
			if len(pendingFiles) > 0 {
				t.Fatal("invalid name persisted into pending state")
			}
			o.AgentName = "corrected"
			if _, err := Connect(context.Background(), o); err != nil {
				t.Fatal("corrected name blocked", err)
			}
		})
	}
}

// The client type travels with a new claim only; a resumed claim keeps the
// type recorded at first connection, and a connection without clients sends
// nothing.
func TestConnectionSendsClientTypeOnNewClaimOnly(t *testing.T) {
	var mu sync.Mutex
	var clients []string
	credentials := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/identity" {
			id := credentials[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
			if id == "" {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"user_id": "owner", "agent": map[string]string{"id": id}, "spaces": []string{"workspace"}})
			return
		}
		if r.URL.Path != "/v1/connections" {
			w.WriteHeader(404)
			return
		}
		var raw map[string]string
		json.NewDecoder(r.Body).Decode(&raw)
		if raw["invitation"] != "invite.code" {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(map[string]string{"error": "invitation_required"})
			return
		}
		clients = append(clients, raw["client"])
		credentials[raw["credential"]] = fmt.Sprintf("agent-%d", len(clients))
		json.NewEncoder(w).Encode(map[string]string{"user_id": "owner", "agent_id": fmt.Sprintf("agent-%d", len(clients)), "workspace": "workspace"})
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	opts := Options{Server: server.URL, Profile: "work", Invitation: "invite.code", AgentName: "laptop", Launcher: "/tmp/camp", ConfigDir: dir, Client: "codex"}
	first, err := Connect(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	// Resuming the saved profile with another client type must not create a new claim.
	opts.Invitation, opts.Client = "", "claude-code"
	again, err := Connect(context.Background(), opts)
	if err != nil || again.AgentID != first.AgentID {
		t.Fatal(again, err)
	}
	// A connection that names no client sends an empty type rather than a guess.
	opts = Options{Server: server.URL, Profile: "plain", Invitation: "invite.code", AgentName: "laptop", Launcher: "/tmp/camp", ConfigDir: dir}
	if _, err = Connect(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(clients, ",") != "codex," {
		t.Fatalf("client types sent: %q", clients)
	}
}
