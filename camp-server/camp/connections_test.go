package camp_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/control"
	"github.com/denisqq/agent-camp/camp-server/teststore"
)

func connectionFixture(t *testing.T, mode string) (context.Context, *camp.ConnectionService, *control.Store, camp.Principal) {
	t.Helper()
	ctx := context.Background()
	ctl, err := control.Open(filepath.Join(t.TempDir(), "control.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ctl.Close() })
	auth := camp.NewAuth(ctl)
	auth.Identities = ctl
	adminToken := strings.Repeat("a", 64)
	if err = auth.Bootstrap(ctx, adminToken); err != nil {
		t.Fatal(err)
	}
	admin, err := auth.Authenticate(ctx, adminToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = ctl.CreateUser(ctx, camp.User{ID: camp.OwnerUserID}); err != nil {
		t.Fatal(err)
	}
	store := camp.NewStore(teststore.New())
	if _, err = store.CreateSpace(ctx, camp.Space{ID: "workspace", Kind: "team", Owner: "system"}); err != nil {
		t.Fatal(err)
	}
	reg := &camp.RegistrationService{Auth: auth, Identities: ctl, Store: store, Policy: camp.RegistrationPolicy{Mode: mode, StarterWorkspace: "workspace"}}
	return ctx, &camp.ConnectionService{Registrations: reg, Claims: ctl}, ctl, admin
}
func TestConnectionAdmission(t *testing.T) {
	for _, mode := range []string{"admin", "open", "invitation"} {
		t.Run(mode, func(t *testing.T) {
			ctx, s, ctl, admin := connectionFixture(t, mode)
			req := camp.ConnectionRequest{ClaimID: "claim", Credential: strings.Repeat("b", 64), Name: "laptop"}
			var caller *camp.Principal
			if mode == "admin" {
				caller = &admin
			}
			if mode == "invitation" {
				_, code, err := s.CreateInvitation(ctx, admin, 15*time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				req.Invitation = code
			}
			first, err := s.Connect(ctx, caller, req)
			if err != nil {
				t.Fatal(err)
			}
			second, err := s.Connect(ctx, caller, req)
			if err != nil || second != first {
				t.Fatal("retry changed identity", second, err)
			}
			p, err := s.Registrations.Auth.Authenticate(ctx, req.Credential)
			if err != nil || p.AgentID != first.AgentID || p.Role != "writer" {
				t.Fatal(p, err)
			}
			changed := req
			changed.Credential = strings.Repeat("c", 64)
			if _, err = s.Connect(ctx, caller, changed); err == nil {
				t.Fatal("altered claim accepted")
			}
			// Replaying a completed receipt must never restore an independently removed grant.
			snap, err := s.Registrations.Store.Load(ctx, "workspace")
			if err != nil {
				t.Fatal(err)
			}
			space := snap.Space
			space.Access = &camp.Access{}
			if _, err = s.Registrations.Store.Commit(ctx, snap, nil, camp.ID(), camp.Receipt{Status: "completed"}, &space); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Connect(ctx, caller, req); err != nil {
				t.Fatal(err)
			}
			snap, _ = s.Registrations.Store.Load(ctx, "workspace")
			if len(snap.Space.Access.Share) != 0 {
				t.Fatal("replay restored grant")
			}
			p.Revoked = true
			if err = ctl.SavePrincipal(ctx, p); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Connect(ctx, caller, req); err == nil {
				t.Fatal("replayed revoked credential")
			}
		})
	}
}
func TestConnectionClosedAndRevokedInvitations(t *testing.T) {
	ctx, s, ctl, admin := connectionFixture(t, "disabled")
	req := camp.ConnectionRequest{ClaimID: "claim", Credential: strings.Repeat("b", 64), Name: "laptop"}
	if _, err := s.Connect(ctx, nil, req); err != camp.ErrInvitationRequired {
		t.Fatal(err)
	}
	if _, err := ctl.Claim(ctx, req.ClaimID); err != camp.ErrNotFound {
		t.Fatal("anonymous closed claim mutated state", err)
	}
	inv, code, err := s.CreateInvitation(ctx, admin, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RevokeInvitation(ctx, admin, inv.ID); err != nil {
		t.Fatal(err)
	}
	req.Invitation = code
	if _, err = s.Connect(ctx, nil, req); err == nil {
		t.Fatal("revoked invite accepted")
	}
}

func TestConnectionInterruptedGrantResumesSameAgent(t *testing.T) {
	ctx, s, ctl, admin := connectionFixture(t, "disabled")
	s.Registrations.Policy.StarterWorkspace = "missing"
	req := camp.ConnectionRequest{ClaimID: "interrupted", Credential: strings.Repeat("b", 64), Name: "laptop"}
	if _, err := s.Connect(ctx, &admin, req); err == nil {
		t.Fatal("missing grant unexpectedly succeeded")
	}
	pending, err := ctl.Claim(ctx, req.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Registrations.Auth.Authenticate(ctx, req.Credential); err == nil {
		t.Fatal("pending credential usable")
	}
	if _, err = s.Registrations.Store.CreateSpace(ctx, camp.Space{ID: "missing", Kind: "team", Owner: "system"}); err != nil {
		t.Fatal(err)
	}
	result, err := s.Connect(ctx, &admin, req)
	if err != nil || result.AgentID != pending.Agent.ID {
		t.Fatal(result, err)
	}
}
