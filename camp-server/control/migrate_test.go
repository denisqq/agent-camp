package control

import (
	"context"
	"path/filepath"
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
	inv := camp.Invitation{ID: "invite", SecretHash: "hash", Expires: time.Now().Add(time.Hour)}
	if err = src.CreateInvitation(ctx, inv); err != nil {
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
	got, err := dst.Invitation(ctx, inv.ID)
	if err != nil || got.SecretHash != inv.SecretHash {
		t.Fatal(got, err)
	}
}
