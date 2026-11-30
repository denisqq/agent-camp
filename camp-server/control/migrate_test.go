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

func TestImportSQLitePreservesControlState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.sqlite")
	src, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(src.CreateUser(ctx, camp.User{ID: "owner"}))
	must(src.CreateAgent(ctx, camp.Agent{ID: "agent", OwnerUserID: "owner"}))
	must(src.SavePrincipal(ctx, camp.Principal{Subject: "brain-curator", TokenHash: "hash"}))
	st := camp.SessionState{ID: "session", Primary: "workspace"}
	_, err = src.SaveSession(ctx, &st, "")
	must(err)
	_, err = src.SaveSession(ctx, &st, "1")
	must(err)
	_, err = src.CreateExecution(ctx, "op", camp.ExecutionState{Receipt: camp.Receipt{Status: "completed", Fingerprint: "original"}})
	must(err)
	dst, err := OpenPostgres(ctx, testdb.Postgres(t))
	must(err)
	defer dst.Close()
	must(dst.ImportSQLite(ctx, path))
	_, tag, err := dst.Session(ctx, "session")
	must(err)
	if tag != "2" {
		t.Fatal(tag)
	}
	p, err := dst.Principal(ctx, "hash")
	must(err)
	if p.Subject != "brain-curator" {
		t.Fatal(p)
	}
	x, tag, err := dst.Execution(ctx, "op")
	must(err)
	if tag != "1" || x.Receipt.Fingerprint != "original" {
		t.Fatal(x, tag)
	}
	if err = dst.ImportSQLite(ctx, path); err == nil {
		t.Fatal("nonempty target overwritten")
	}
	_, tag, err = src.Session(ctx, "session")
	must(err)
	if tag != "2" {
		t.Fatal("source altered")
	}
}
func TestImportSQLiteRollsBackPendingRun(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.sqlite")
	src, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err = src.CreateUser(ctx, camp.User{ID: "owner"}); err != nil {
		t.Fatal(err)
	}
	if _, err = src.CreateExecution(ctx, "pending", camp.ExecutionState{Receipt: camp.Receipt{Status: "pending"}}); err != nil {
		t.Fatal(err)
	}
	dst, err := OpenPostgres(ctx, testdb.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if err = dst.ImportSQLite(ctx, path); err == nil {
		t.Fatal("pending run imported")
	}
	if _, err = dst.User(ctx, "owner"); err != camp.ErrNotFound {
		t.Fatal("partial import survived", err)
	}
}

func TestImportSQLitePreservesConnectionClaims(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.sqlite")
	src, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	owner := camp.User{ID: camp.OwnerUserID}
	if err = src.CreateUser(ctx, owner); err != nil {
		t.Fatal(err)
	}
	issuer := camp.Principal{TokenHash: strings.Repeat("a", 64), Role: "admin", Spaces: []string{"*"}, Scopes: []string{"*"}, Expires: time.Now().Add(time.Hour)}
	if err = src.SavePrincipal(ctx, issuer); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"pending", "completed"} {
		inv := camp.Invitation{ID: id, OwnerID: owner.ID, IssuerHash: issuer.TokenHash, Workspace: "workspace", SecretHash: "hash", Expires: time.Now().Add(time.Hour)}
		if err = src.CreateInvitation(ctx, inv); err != nil {
			t.Fatal(err)
		}
		claim := camp.ConnectionClaim{ID: id, Fingerprint: id, CredentialHash: strings.Repeat(id[:1], 64), Mode: "invitation", InvitationID: inv.ID, IssuerHash: issuer.TokenHash, Workspace: inv.Workspace, User: owner, Agent: camp.Agent{ID: id, OwnerUserID: owner.ID, Status: camp.AgentPending}, Expires: inv.Expires}
		claim, err = src.ReserveClaim(ctx, claim)
		if err != nil {
			t.Fatal(err)
		}
		if id == "completed" {
			p := camp.Principal{Subject: id, AgentID: id, TokenHash: claim.CredentialHash, ParentHash: issuer.TokenHash, Expires: issuer.Expires}
			if err = src.FinalizeClaim(ctx, claim, p, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	dst, err := OpenPostgres(ctx, testdb.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if err = dst.ImportSQLite(ctx, path); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"pending", "completed"} {
		got, err := dst.Claim(ctx, id)
		if err != nil || got.Fingerprint != id || got.Completed != (id == "completed") {
			t.Fatal(got, err)
		}
		inv, err := dst.Invitation(ctx, id)
		if err != nil || inv.SecretHash != "hash" {
			t.Fatal(inv, err)
		}
	}
}

func TestImportSQLiteWithoutConnectionSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	src, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err = src.db.ExecContext(ctx, "DROP TABLE connection_claims; DROP TABLE invitations;"); err != nil {
		t.Fatal(err)
	}
	if err = src.CreateUser(ctx, camp.User{ID: "legacy"}); err != nil {
		t.Fatal(err)
	}
	dst, err := OpenPostgres(ctx, testdb.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if err = dst.ImportSQLite(ctx, path); err != nil {
		t.Fatal(err)
	}
	if _, err = dst.User(ctx, "legacy"); err != nil {
		t.Fatal(err)
	}
	if _, err = dst.Claim(ctx, "missing"); err != camp.ErrNotFound {
		t.Fatal(err)
	}
}
