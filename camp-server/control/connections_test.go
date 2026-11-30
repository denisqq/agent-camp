package control

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/testdb"
)

func TestConnectionStoreContract(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			var s *Store
			var err error
			ctx := context.Background()
			if driver == "postgres" {
				s, err = OpenPostgres(ctx, testdb.Postgres(t))
			} else {
				s, err = Open(filepath.Join(t.TempDir(), "control.sqlite"))
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			owner := camp.User{ID: camp.OwnerUserID}
			must(s.CreateUser(ctx, owner))
			issuer := camp.Principal{TokenHash: strings.Repeat("a", 64), Role: "admin", Spaces: []string{"*"}, Scopes: []string{"*"}, Expires: time.Now().Add(time.Hour)}
			must(s.SavePrincipal(ctx, issuer))
			invite := camp.Invitation{ID: "invite", OwnerID: owner.ID, Workspace: "workspace", IssuerHash: issuer.TokenHash, Expires: time.Now().Add(time.Minute), SecretHash: "secret-hash"}
			must(s.CreateInvitation(ctx, invite))
			claim := camp.ConnectionClaim{ID: "claim", Fingerprint: "fingerprint", CredentialHash: strings.Repeat("b", 64), Mode: "invitation", InvitationID: invite.ID, IssuerHash: issuer.TokenHash, Workspace: "workspace", User: owner, Agent: camp.Agent{ID: "new-agent", OwnerUserID: owner.ID, Status: camp.AgentPending}, Expires: invite.Expires}
			reserved, err := s.ReserveClaim(ctx, claim)
			must(err)
			again := claim
			again.Agent.ID = "discarded-agent"
			replay, err := s.ReserveClaim(ctx, again)
			must(err)
			if replay.Agent.ID != reserved.Agent.ID {
				t.Fatal("replay changed identity")
			}
			changed := claim
			changed.Fingerprint = "changed"
			if _, err = s.ReserveClaim(ctx, changed); err == nil {
				t.Fatal("accepted changed claim")
			}
			other := claim
			other.ID = "other"
			if _, err = s.ReserveClaim(ctx, other); err == nil {
				t.Fatal("invitation used twice")
			}
			principal := camp.Principal{Subject: reserved.Agent.ID, AgentID: reserved.Agent.ID, TokenHash: reserved.CredentialHash, ParentHash: issuer.TokenHash, Role: "writer", Spaces: []string{"workspace"}, Scopes: []string{"read", "write", "propose"}, Expires: time.Now().Add(time.Hour)}
			must(s.FinalizeClaim(ctx, reserved, principal, nil))
			must(s.FinalizeClaim(ctx, reserved, principal, nil))
			completed, err := s.Claim(ctx, claim.ID)
			must(err)
			if !completed.Completed {
				t.Fatal("receipt incomplete")
			}
			a, err := s.Agent(ctx, claim.Agent.ID)
			must(err)
			if a.Status != camp.AgentActive {
				t.Fatal(a)
			}
			must(s.RevokeInvitation(ctx, invite.ID))
			if err = s.FinalizeClaim(ctx, reserved, principal, nil); err == nil {
				t.Fatal("revoked invite replayed")
			}
		})
	}
}

func TestConnectionFinalizeRejectsPrincipalCollisionAndRevocation(t *testing.T) {
	for _, scenario := range []string{"collision", "issuer-revoked", "owner-disabled", "invite-expired", "issuer-scopes", "issuer-spaces"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			s, err := Open(filepath.Join(t.TempDir(), "control.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			owner := camp.User{ID: camp.OwnerUserID}
			s.CreateUser(ctx, owner)
			issuer := camp.Principal{TokenHash: strings.Repeat("a", 64), Role: "admin", Spaces: []string{"*"}, Scopes: []string{"*"}, Expires: time.Now().Add(time.Hour)}
			s.SavePrincipal(ctx, issuer)
			inv := camp.Invitation{ID: "invite", OwnerID: owner.ID, Workspace: "workspace", IssuerHash: issuer.TokenHash, Expires: time.Now().Add(time.Hour)}
			s.CreateInvitation(ctx, inv)
			c := camp.ConnectionClaim{ID: "claim", Fingerprint: "same", CredentialHash: strings.Repeat("b", 64), Mode: "invitation", InvitationID: inv.ID, IssuerHash: issuer.TokenHash, Workspace: "workspace", User: owner, Agent: camp.Agent{ID: "pending", OwnerUserID: owner.ID, Status: camp.AgentPending}, Expires: inv.Expires}
			c, err = s.ReserveClaim(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "collision":
				s.SavePrincipal(ctx, camp.Principal{TokenHash: c.CredentialHash, Subject: "existing"})
			case "issuer-revoked":
				issuer.Revoked = true
				s.SavePrincipal(ctx, issuer)
			case "issuer-scopes":
				issuer.Scopes = []string{"read"}
				if err = s.SavePrincipal(ctx, issuer); err != nil {
					t.Fatal(err)
				}
			case "issuer-spaces":
				issuer.Spaces = []string{"other"}
				if err = s.SavePrincipal(ctx, issuer); err != nil {
					t.Fatal(err)
				}
			case "owner-disabled":
				owner.Disabled = true
				s.SaveUser(ctx, owner)
			case "invite-expired":
				_, err = s.db.ExecContext(ctx, "UPDATE invitations SET expires_at = ? WHERE id = ?", time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano), inv.ID)
				if err != nil {
					t.Fatal(err)
				}
			}
			p := camp.Principal{TokenHash: c.CredentialHash, Subject: c.Agent.ID, AgentID: c.Agent.ID, ParentHash: issuer.TokenHash, Expires: time.Now().Add(time.Hour)}
			if err = s.FinalizeClaim(ctx, c, p, nil); err == nil {
				t.Fatal("activated unauthorized credential")
			}
			a, err := s.Agent(ctx, c.Agent.ID)
			if err != nil || a.Status != camp.AgentPending {
				t.Fatal("partial activation", a, err)
			}
			if scenario == "collision" {
				old, _ := s.Principal(ctx, c.CredentialHash)
				if old.Subject != "existing" {
					t.Fatal("overwrote existing credential")
				}
			}
		})
	}
}

func TestConnectionConcurrentInvitationReservation(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			ctx := context.Background()
			var s *Store
			var err error
			if driver == "postgres" {
				s, err = OpenPostgres(ctx, testdb.Postgres(t))
			} else {
				s, err = Open(filepath.Join(t.TempDir(), "control.sqlite"))
			}
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			owner := camp.User{ID: camp.OwnerUserID}
			if err = s.CreateUser(ctx, owner); err != nil {
				t.Fatal(err)
			}
			issuer := camp.Principal{TokenHash: strings.Repeat("a", 64), Role: "admin", Spaces: []string{"*"}, Scopes: []string{"*"}, Expires: time.Now().Add(time.Hour)}
			if err = s.SavePrincipal(ctx, issuer); err != nil {
				t.Fatal(err)
			}
			inv := camp.Invitation{ID: "race", OwnerID: owner.ID, Workspace: "workspace", IssuerHash: issuer.TokenHash, Expires: time.Now().Add(time.Hour)}
			if err = s.CreateInvitation(ctx, inv); err != nil {
				t.Fatal(err)
			}
			ready := make(chan struct{})
			results := make(chan error, 2)
			for _, id := range []string{"one", "two"} {
				go func() {
					<-ready
					_, e := s.ReserveClaim(ctx, camp.ConnectionClaim{ID: id, Fingerprint: id, CredentialHash: id, Mode: "invitation", InvitationID: inv.ID, IssuerHash: issuer.TokenHash, Workspace: "workspace", User: owner, Agent: camp.Agent{ID: id, OwnerUserID: owner.ID, Status: camp.AgentPending}, Expires: inv.Expires})
					results <- e
				}()
			}
			close(ready)
			wins := 0
			for i := 0; i < 2; i++ {
				if <-results == nil {
					wins++
				}
			}
			if wins != 1 {
				t.Fatalf("winners=%d", wins)
			}
		})
	}
}
