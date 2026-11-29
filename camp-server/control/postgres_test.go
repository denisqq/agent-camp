package control

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/testdb"
)

func TestPostgresControlContract(t *testing.T) {
	dsn := testdb.Postgres(t)
	ctx := context.Background()
	s, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	p := camp.Principal{TokenHash: "hash", Subject: "brain-curator", Role: "curator"}
	if err := s.SavePrincipal(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, err := other.Principal(ctx, "hash")
	if err != nil || got.Subject != p.Subject {
		t.Fatal(got, err)
	}
	if err := s.CreateUser(ctx, camp.User{ID: "owner"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAgent(ctx, camp.Agent{ID: "agent", OwnerUserID: "owner"}); err != nil {
		t.Fatal(err)
	}
	agents, err := other.AgentsByOwner(ctx, "owner")
	if err != nil || len(agents) != 1 {
		t.Fatal(agents, err)
	}
	if err := s.CreateUser(ctx, camp.User{ID: "owner"}); !errors.Is(err, camp.ErrConflict) {
		t.Fatal(err)
	}
	st := camp.SessionState{ID: "session", Primary: "workspace"}
	if _, err := s.SaveSession(ctx, &st, ""); err != nil {
		t.Fatal(err)
	}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for n := 0; n < 16; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			db := s
			if n%2 == 0 {
				db = other
			}
			_, err := db.SaveSession(ctx, &st, "1")
			if err == nil {
				winners.Add(1)
			} else if !errors.Is(err, camp.ErrConflict) {
				t.Error(err)
			}
		}(n)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("session winners: %d", winners.Load())
	}
	winners.Store(0)
	for n := 0; n < 16; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			db := s
			if n%2 == 0 {
				db = other
			}
			_, err := db.CreateExecution(ctx, "op", camp.ExecutionState{Receipt: camp.Receipt{Status: "completed", Fingerprint: "original"}})
			if err == nil {
				winners.Add(1)
			} else if !errors.Is(err, camp.ErrConflict) {
				t.Error(err)
			}
		}(n)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("execution winners: %d", winners.Load())
	}
	receipt, tag, err := other.Execution(ctx, "op")
	if err != nil || receipt.Receipt.Fingerprint != "original" || tag != "1" {
		t.Fatal(receipt, tag, err)
	}
	if err := s.SaveExecution(ctx, "op", receipt, "bad"); !errors.Is(err, camp.ErrConflict) {
		t.Fatal(err)
	}
}

func runControlBackends(t *testing.T, test func(*testing.T, func(string) (*Store, error))) {
	t.Run("sqlite", func(t *testing.T) { test(t, Open) })
	t.Run("postgres", func(t *testing.T) {
		sources := map[string]string{}
		test(t, func(path string) (*Store, error) {
			dsn := sources[path]
			if dsn == "" {
				dsn = testdb.Postgres(t)
				sources[path] = dsn
			}
			return OpenPostgres(context.Background(), dsn)
		})
	})
}
