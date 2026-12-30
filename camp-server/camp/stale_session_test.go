package camp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// scriptedExecutor runs a fixed list of SDK calls inside one run and returns
// the collected results as the run output.
type scriptedExecutor struct {
	steps []string
	out   map[string]any
}

func (x *scriptedExecutor) Execute(ctx context.Context, code string, cb Callback) (RunOutput, error) {
	x.out = map[string]any{}
	for _, s := range x.steps {
		switch s {
		case "read-target":
			r, err := cb(ctx, "read", map[string]any{"path": "/target"})
			if err != nil {
				return RunOutput{}, err
			}
			x.out["target_rev"] = r.(map[string]any)["revision"]
		case "read-other":
			r, err := cb(ctx, "read", map[string]any{"path": "/other"})
			if err != nil {
				return RunOutput{}, err
			}
			x.out["other_rev"] = r.(map[string]any)["revision"]
		case "read-moved", "write-moved":
			method := strings.TrimSuffix(s, "-moved")
			if _, err := cb(ctx, method, map[string]any{"path": "/moved", "content": "T1"}); err != nil {
				return RunOutput{}, err
			}
		case "move-target":
			if _, err := cb(ctx, "move", map[string]any{"path": "/target", "to": "/other"}); err != nil {
				return RunOutput{}, err
			}
		case "delete-target":
			if _, err := cb(ctx, "delete", map[string]any{"path": "/target"}); err != nil {
				return RunOutput{}, err
			}
		case "refresh":
			if _, err := cb(ctx, "refresh", map[string]any{}); err != nil {
				return RunOutput{}, err
			}
		case "patch-short", "patch-section":
			old, next := "n=1", "n=2"
			if s == "patch-section" {
				old, next = "[X]\nn=1\n", "[X]\nn=2\n"
			}
			if _, err := cb(ctx, "patch", map[string]any{"path": "/target", "old": old, "new": next}); err != nil {
				return RunOutput{}, err
			}
		case "write-other":
			if _, err := cb(ctx, "write", map[string]any{"path": "/other", "content": "O1"}); err != nil {
				return RunOutput{}, err
			}
		case "write-target":
			if _, err := cb(ctx, "write", map[string]any{"path": "/target", "content": "T1"}); err != nil {
				return RunOutput{}, err
			}
		}
	}
	return RunOutput{Value: x.out}, nil
}

func commitProbeDoc(t *testing.T, ctx context.Context, b *Broker, p Principal, path, content string) Snapshot {
	t.Helper()
	w, err := b.Begin(ctx, p, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Call(ctx, w, "write", map[string]any{"path": path, "content": content}); err != nil {
		t.Fatal(err)
	}
	snap, err := b.Finish(ctx, w, "op-"+ID(), Receipt{})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// A session keeps reading its own snapshot until it commits, and a write to an
// unchanged record rebases over unrelated HEAD advances (invariant 4a at the
// Sessions level, not only at the Store level).
func TestStaleSessionReadsOwnSnapshotAndRebasesUnchangedRecord(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "T0")
	head0 := commitProbeDoc(t, ctx, b, p, "/other", "O0")
	svc := NewSessions(b, &scriptedExecutor{})
	svc.State = NewMemState()
	sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	head1 := commitProbeDoc(t, ctx, b, p, "/other", "O1")
	if head1.Commit == head0.Commit {
		t.Fatal("head did not advance")
	}
	ex := &scriptedExecutor{steps: []string{"read-target", "read-other", "write-target"}}
	svc.Executor = ex
	r, err := svc.Run(ctx, p, RunRequest{SessionID: sess.ID, OperationID: "stale-write", Code: "scripted"})
	if err != nil || r.Status != "completed" || r.ChangeID == "" {
		t.Fatalf("stale session write to unchanged record must rebase: status=%q err=%v", r.Status, err)
	}
	old, err := b.Store.RecordByPath(ctx, head0, "/other")
	if err != nil {
		t.Fatal(err)
	}
	if got := ex.out["other_rev"]; got != old.Revision {
		t.Fatalf("stale session read of changed /other: got %v, want snapshot revision %v", got, old.Revision)
	}
	// The accepted commit is the new HEAD, /target carries the rebased write,
	// and the unrelated O1 edit is preserved.
	snap, err := b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Commit != r.ChangeID {
		t.Fatalf("accepted change %q is not HEAD %q", r.ChangeID, snap.Commit)
	}
	if got := readContent(t, ctx, b, snap, "/target"); got != "T1" {
		t.Fatalf("rebased write not published: /target=%q", got)
	}
	other, err := b.Store.RecordByPath(ctx, snap, "/other")
	if err != nil {
		t.Fatal(err)
	}
	o1, err := b.Store.RecordByPath(ctx, head1, "/other")
	if err != nil {
		t.Fatal(err)
	}
	if other.Revision != o1.Revision || readContent(t, ctx, b, snap, "/other") != "O1" {
		t.Fatalf("unrelated edit lost: /other rev=%q content=%q", other.Revision, readContent(t, ctx, b, snap, "/other"))
	}
}

func readContent(t *testing.T, ctx context.Context, b *Broker, snap Snapshot, path string) string {
	t.Helper()
	rec, err := b.Store.RecordByPath(ctx, snap, path)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := b.Store.ReadRevision(ctx, snap.Space.ID, rec.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return rev.Content
}

// Fencing stays: a write to a record changed after the session snapshot is a conflict.
func TestStaleSessionFencesChangedRecord(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "T0")
	svc := NewSessions(b, &scriptedExecutor{})
	svc.State = NewMemState()
	sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	head := commitProbeDoc(t, ctx, b, p, "/target", "T0-edited-by-other")
	svc.Executor = &scriptedExecutor{steps: []string{"write-target"}}
	r, err := svc.Run(ctx, p, RunRequest{SessionID: sess.ID, OperationID: "stale-write-2", Code: "scripted"})
	// A commit conflict is reported through the receipt, not as a transport error.
	if err != nil || r.Status != "conflict" || r.ChangeID != "" {
		t.Fatalf("stale session write to changed record must conflict: status=%q change=%q err=%v", r.Status, r.ChangeID, err)
	}
	snap, err := b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Commit != head.Commit {
		t.Fatalf("fenced write moved HEAD: %q want %q", snap.Commit, head.Commit)
	}
	if got := readContent(t, ctx, b, snap, "/target"); got != "T0-edited-by-other" {
		t.Fatalf("fenced write changed /target: %q", got)
	}
}

// Each step group runs under a new operation ID unless explicitly replayed.
func runSteps(t *testing.T, ctx context.Context, svc *Sessions, p Principal, sess SessionView, want string, steps ...string) RunRequest {
	t.Helper()
	svc.Executor = &scriptedExecutor{steps: steps}
	req := RunRequest{SessionID: sess.ID, OperationID: ID(), Code: strings.Join(steps, ";")}
	r, err := svc.Run(ctx, p, req)
	if err != nil || r.Status != want {
		t.Errorf("%s: got %+v err=%v, want %s", req.Code, r, err, want)
	}
	if want == "conflict" && (r.ChangeID != "" || r.Result != nil || !strings.Contains(r.Error, "camp.read")) {
		t.Errorf("expected empty conflict with reread instructions: %+v", r)
	}
	return req
}

const initialSections = "[X]\nn=1\n[Y]\nn=9\n"

// Advancing the session snapshot does not mean the caller saw the new text.
// Even a unique patch anchor may now match the wrong section or a prefix.
func TestStaleSessionWriteAfterSnapshotAdvance(t *testing.T) {
	for _, tc := range []struct{ name, concurrent, edit string }{
		{"overwrite", "edited by B", "write-target"},
		{"moved-anchor", "[X]\nn=3\n[Y]\nn=1\n", "patch-short"},
		{"prefix", "[X]\nn=10\n[Y]\nn=9\n", "patch-short"},
	} {
		for _, advance := range []string{"write-other", "refresh"} {
			t.Run(tc.name+"/"+advance, func(t *testing.T) {
				ctx, b, p, _ := setupBroker(t)
				commitProbeDoc(t, ctx, b, p, "/target", initialSections)
				svc := NewSessions(b, nil)
				sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
				if err != nil {
					t.Fatal(err)
				}
				runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")
				commitProbeDoc(t, ctx, b, p, "/target", tc.concurrent)
				if advance == "refresh" {
					runSteps(t, ctx, svc, p, sess, "no_changes", advance)
				} else {
					runSteps(t, ctx, svc, p, sess, "completed", advance)
				}
				before, err := b.Store.Load(ctx, "alice")
				if err != nil {
					t.Fatal(err)
				}
				// Neither inspecting staging nor including an unrelated write can bypass the guard.
				runSteps(t, ctx, svc, p, sess, "conflict", tc.edit, "read-target", "write-other")
				head, err := b.Store.Load(ctx, "alice")
				if err != nil {
					t.Fatal(err)
				}
				if got := readContent(t, ctx, b, head, "/target"); got != tc.concurrent || head.Commit != before.Commit {
					t.Fatalf("conflicting changeset was published: %q", got)
				}
			})
		}
	}
}

func TestStaleSessionRetryAfterReread(t *testing.T) {
	for _, other := range []string{"8", "1", "10"} {
		for _, advance := range []string{"pinned", "write-other", "refresh"} {
			t.Run(advance+"/"+other, func(t *testing.T) {
				ctx, b, p, _ := setupBroker(t)
				commitProbeDoc(t, ctx, b, p, "/target", initialSections)
				svc := NewSessions(b, nil)
				sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
				if err != nil {
					t.Fatal(err)
				}
				run := func(want string, steps ...string) RunRequest {
					t.Helper()
					return runSteps(t, ctx, svc, p, sess, want, steps...)
				}
				run("no_changes", "read-target")
				commitProbeDoc(t, ctx, b, p, "/target", "[X]\nn=1\n[Y]\nn="+other+"\n")
				switch advance {
				case "refresh":
					run("no_changes", advance)
				case "write-other":
					run("completed", advance)
				}
				stale := run("conflict", "patch-section")
				run("completed", "refresh", "read-target", "patch-section")
				// Replay must not execute a second edit or change the session's read version.
				if replay, err := svc.Run(ctx, p, stale); err != nil || replay.Status != "conflict" {
					t.Fatalf("replayed conflict: %+v %v", replay, err)
				}
				head, err := b.Store.Load(ctx, "alice")
				if err != nil {
					t.Fatal(err)
				}
				if got := readContent(t, ctx, b, head, "/target"); got != "[X]\nn=2\n[Y]\nn="+other+"\n" {
					t.Errorf("retry lost an edit: %q", got)
				}
				run("completed", "write-target")
			})
		}
	}
}

func TestStaleSessionMoveAndPathReuse(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "original")
	svc := NewSessions(b, nil)
	sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")
	// Resume from the serialized session, as with the SQL control store.
	st, _, err := svc.State.Session(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var restored SessionState
	if err := json.Unmarshal(body, &restored); err != nil {
		t.Fatal(err)
	}
	svc = NewSessions(b, nil)
	if _, err := svc.State.SaveSession(ctx, &restored, ""); err != nil {
		t.Fatal(err)
	}
	w, err := b.Begin(ctx, p, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, w, "move", map[string]any{"path": "/target", "to": "/moved"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, w, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	commitProbeDoc(t, ctx, b, p, "/target", "replacement")
	runSteps(t, ctx, svc, p, sess, "conflict", "refresh", "write-target")
	runSteps(t, ctx, svc, p, sess, "conflict", "write-moved")
	// Reading the moved record reveals nothing about its replacement.
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-moved")
	runSteps(t, ctx, svc, p, sess, "conflict", "write-target")
	runSteps(t, ctx, svc, p, sess, "conflict", "write-target", "move-target")
	head, err := b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got := readContent(t, ctx, b, head, "/target"); got != "replacement" {
		t.Fatalf("overwrote the unread replacement: %q", got)
	}
	runSteps(t, ctx, svc, p, sess, "completed", "read-target", "write-target")
	runSteps(t, ctx, svc, p, sess, "completed", "write-moved")
}

func TestStaleSessionOwnMoveAllowsPathReuse(t *testing.T) {
	for _, batch := range []bool{false, true} {
		ctx, b, p, _ := setupBroker(t)
		commitProbeDoc(t, ctx, b, p, "/target", "original")
		svc := NewSessions(b, nil)
		sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")
		if batch {
			runSteps(t, ctx, svc, p, sess, "completed", "move-target", "write-target")
		} else {
			runSteps(t, ctx, svc, p, sess, "completed", "move-target")
			runSteps(t, ctx, svc, p, sess, "completed", "write-target")
		}
		head, err := b.Store.Load(ctx, "alice")
		if err != nil {
			t.Fatal(err)
		}
		if readContent(t, ctx, b, head, "/target") != "T1" || readContent(t, ctx, b, head, "/other") != "original" {
			t.Fatalf("incorrect path reuse, same run = %v", batch)
		}
	}
}

type failSaveExecution struct{ RunStateStore }

func (failSaveExecution) SaveExecution(context.Context, string, ExecutionState, string) error {
	return errors.New("receipt unavailable")
}

func TestStaleSessionAcceptedDeleteWithUndeliveredReceipt(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "original")
	commitProbeDoc(t, ctx, b, p, "/moved", "before")
	svc := NewSessions(b, nil)
	sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target", "read-moved")
	commitProbeDoc(t, ctx, b, p, "/moved", "external edit")
	state := svc.State
	svc.State = failSaveExecution{state}
	svc.Executor = &scriptedExecutor{steps: []string{"refresh", "read-moved", "delete-target"}}
	if _, err := svc.Run(ctx, p, RunRequest{SessionID: sess.ID, OperationID: ID(), Code: "delete"}); err == nil {
		t.Fatal("expected receipt storage failure")
	}
	svc.State = state
	head, err := b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Store.RecordByPath(ctx, head, "/target"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete did not commit: %v", err)
	}
	// Our delete freed the path. The concurrent edit we never received
	// still requires a successful reread.
	runSteps(t, ctx, svc, p, sess, "completed", "write-target")
	runSteps(t, ctx, svc, p, sess, "conflict", "write-moved")
}

func TestStaleSessionUndeliveredReadCannotClearGuard(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "original")
	svc := NewSessions(b, nil)
	sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")
	commitProbeDoc(t, ctx, b, p, "/target", "concurrent edit")
	runSteps(t, ctx, svc, p, sess, "no_changes", "refresh")
	state := svc.State
	svc.State = failSaveExecution{state}
	svc.Executor = &scriptedExecutor{steps: []string{"read-target"}}
	if _, err := svc.Run(ctx, p, RunRequest{SessionID: sess.ID, OperationID: ID(), Code: "read-target"}); err == nil {
		t.Fatal("reread unexpectedly returned a receipt")
	}
	svc.State = state
	runSteps(t, ctx, svc, p, sess, "conflict", "write-target")
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")
	runSteps(t, ctx, svc, p, sess, "completed", "write-target")
}

func TestStaleSessionFirstReadOfOwnStaging(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	svc := NewSessions(b, nil)
	sess, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "completed", "write-target", "read-target")
	commitProbeDoc(t, ctx, b, p, "/target", "edited after creation")
	runSteps(t, ctx, svc, p, sess, "conflict", "refresh", "write-target")
}
