package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/control"
	"github.com/denisqq/agent-camp/camp-server/teststore"
)

func TestConnectionHTTP(t *testing.T) {
	ctx := context.Background()
	ctl, err := control.Open(filepath.Join(t.TempDir(), "control.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer ctl.Close()
	auth := camp.NewAuth(ctl)
	auth.Identities = ctl
	admin := strings.Repeat("a", 64)
	if err = auth.Bootstrap(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if err = ctl.CreateUser(ctx, camp.User{ID: camp.OwnerUserID}); err != nil {
		t.Fatal(err)
	}
	store := camp.NewStore(teststore.New())
	if _, err = store.CreateSpace(ctx, camp.Space{ID: "workspace", Kind: "team", Owner: "system"}); err != nil {
		t.Fatal(err)
	}
	reg := &camp.RegistrationService{Auth: auth, Identities: ctl, Store: store, Policy: camp.RegistrationPolicy{StarterWorkspace: "workspace"}}
	server := httptest.NewServer(New(camp.NewSessions(camp.NewBroker(store, auth), executor{}), reg))
	defer server.Close()
	r := post(t, server.URL+"/v1/admin/invitations", `{"ttl_seconds":900}`, admin)
	defer r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("create: %d", r.StatusCode)
	}
	var inv struct{ ID, Code string }
	if err = json.NewDecoder(r.Body).Decode(&inv); err != nil {
		t.Fatal(err)
	}
	if inv.Code == "" || inv.ID == "" {
		t.Fatal("missing one-time code")
	}
	request := `{"claim_id":"device","credential":"` + strings.Repeat("b", 64) + `","name":"laptop","invitation":"` + inv.Code + `"}`
	for i := 0; i < 2; i++ {
		r = post(t, server.URL+"/v1/connections", request, "")
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatalf("redeem %d: %s", r.StatusCode, body)
		}
		if strings.Contains(string(body), inv.Code) || strings.Contains(string(body), strings.Repeat("b", 64)) {
			t.Fatal("secret in result")
		}
	}
	r = post(t, server.URL+"/v1/connections", strings.TrimSuffix(request, "}")+`,"role":"admin"}`, "")
	r.Body.Close()
	if r.StatusCode != 400 {
		t.Fatal("accepted unexpected fields", r.StatusCode)
	}
	reg.Policy.Mode = "open"
	r = post(t, server.URL+"/v1/connections", request, "invalid-token")
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("invalid auth downgraded", r.StatusCode)
	}
	r = post(t, server.URL+"/v1/admin/invitations", `{}`, strings.Repeat("b", 64))
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("writer created invitation", r.StatusCode)
	}
	req, _ := http.NewRequest("DELETE", server.URL+"/v1/admin/invitations/"+inv.ID, nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	r, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	r = post(t, server.URL+"/v1/connections", request, "")
	r.Body.Close()
	if r.StatusCode != 403 {
		t.Fatal("revoked invitation replayed", r.StatusCode)
	}
}
