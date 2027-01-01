package control

import (
	"context"
	"errors"
	"github.com/doug-martin/goqu/v9"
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

func checkSessionFacts(t *testing.T, open func(string) (*Store, error)) {
	ctx := context.Background()
	s := setup(t, open)
	st := camp.SessionState{ID: "sess", Principal: "hash", Primary: "workspace"}
	if _, err := s.SaveSession(ctx, &st, ""); err != nil {
		t.Fatal(err)
	}
	_, tag, facts, err := s.SessionWithFacts(ctx, "sess")
	if err != nil || facts.Version != 1 || !facts.HasPartialReads {
		t.Fatalf("new row facts: %+v %v", facts, err)
	}
	// A row written by a server without the key (v0.4.3 / f716225 format).
	if _, err := s.db.Exec(ctx, s.db.Update("sessions").Set(goqu.Record{"state": `{"id":"sess","principal":"hash","primary":"workspace","sdk_version":"v1"}`}).Where(goqu.C("id").Eq("sess"))); err != nil {
		t.Fatal(err)
	}
	_, tag, facts, err = s.SessionWithFacts(ctx, "sess")
	if err != nil || facts.HasPartialReads {
		t.Fatalf("row without key: %+v %v", facts, err)
	}
	// null counts as present (6754eea at start).
	if _, err := s.db.Exec(ctx, s.db.Update("sessions").Set(goqu.Record{"state": `{"id":"sess","principal":"hash","primary":"workspace","sdk_version":"v1","partial_reads":null}`}).Where(goqu.C("id").Eq("sess"))); err != nil {
		t.Fatal(err)
	}
	_, _, facts, err = s.SessionWithFacts(ctx, "sess")
	if err != nil || !facts.HasPartialReads {
		t.Fatalf("null key: %+v %v", facts, err)
	}
	// The version comes from the same row as the state and tag.
	st.Active = "op"
	if next, err := s.SaveSession(ctx, &st, tag); err != nil || next != "2" {
		t.Fatal(next, err)
	}
	_, tag2, facts, err := s.SessionWithFacts(ctx, "sess")
	if err != nil || facts.Version != 2 || tag2 != "2" {
		t.Fatalf("after save: %+v %v %v", facts, err, tag2)
	}
}

func TestSessionFacts(t *testing.T) { runControlBackends(t, checkSessionFacts) }
