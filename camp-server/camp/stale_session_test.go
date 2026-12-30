package camp

import (
	"context"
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
