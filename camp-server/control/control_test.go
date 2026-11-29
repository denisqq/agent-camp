package control

import (
	"context"
	"errors"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/camp"
)

func setup(t *testing.T, open func(string) (*Store, error)) *Store {
	t.Helper()
	s, err := open(t.TempDir() + "/control.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func checkPrincipalsRoundTrip(t *testing.T, open func(string) (*Store, error)) {
	ctx := context.Background()
	s := setup(t, open)
	p := camp.Principal{Subject: "agent-one", Role: "author", TokenHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	if _, err := s.Principal(ctx, p.TokenHash); !errors.Is(err, camp.ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.SavePrincipal(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, err := s.Principal(ctx, p.TokenHash)
	if err != nil || got.Subject != "agent-one" {
		t.Fatal(got, err)
	}
}

func checkSessionAndExecutionConcurrencyTags(t *testing.T, open func(string) (*Store, error)) {
	ctx := context.Background()
	s := setup(t, open)
	st := camp.SessionState{ID: "sess", Principal: "hash", Primary: "workspace"}
	tag, err := s.SaveSession(ctx, &st, "")
	if err != nil || tag != "1" {
		t.Fatal(tag, err)
	}
	if _, err = s.SaveSession(ctx, &camp.SessionState{ID: "sess"}, ""); !errors.Is(err, camp.ErrConflict) {
		t.Fatal("duplicate create accepted", err)
	}
	st.Active = "op"
	tag, err = s.SaveSession(ctx, &st, "1")
	if err != nil || tag != "2" {
		t.Fatal(tag, err)
	}
	if _, err = s.SaveSession(ctx, &st, "1"); !errors.Is(err, camp.ErrConflict) {
		t.Fatal("stale tag accepted", err)
	}
	etag, err := s.CreateExecution(ctx, "executions/sess/op", camp.ExecutionState{Receipt: camp.Receipt{Status: "pending"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateExecution(ctx, "executions/sess/op", camp.ExecutionState{}); !errors.Is(err, camp.ErrConflict) {
		t.Fatal("duplicate execution accepted", err)
	}
	if err = s.SaveExecution(ctx, "executions/sess/op", camp.ExecutionState{Receipt: camp.Receipt{Status: "completed"}}, "wrong"); !errors.Is(err, camp.ErrConflict) {
		t.Fatal("stale execution tag accepted", err)
	}
	if err = s.SaveExecution(ctx, "executions/sess/op", camp.ExecutionState{Receipt: camp.Receipt{Status: "completed"}}, etag); err != nil {
		t.Fatal(err)
	}
}

func TestPrincipalsRoundTrip(t *testing.T) { runControlBackends(t, checkPrincipalsRoundTrip) }

func TestSessionAndExecutionConcurrencyTags(t *testing.T) {
	runControlBackends(t, checkSessionAndExecutionConcurrencyTags)
}
