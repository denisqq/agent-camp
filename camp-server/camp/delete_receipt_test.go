package camp

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// Execute test programs through the same broker callbacks as the runner.
type receiptProgram func(context.Context, Callback) (RunOutput, error)

func (f receiptProgram) Execute(ctx context.Context, _ string, call Callback) (RunOutput, error) {
	return f(ctx, call)
}

func receiptSession(t *testing.T, b *Broker, p Principal, program receiptProgram) (*Sessions, RunRequest) {
	t.Helper()
	svc := NewSessions(b, program)
	session, err := svc.Start(t.Context(), p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, RunRequest{SessionID: session.ID, OperationID: "op", Code: "run"}
}

func checkDeleteReceipt(t *testing.T, r Receipt, err error, commit string) {
	t.Helper()
	if err != nil || commit == "" || !reflect.DeepEqual(r, Receipt{Status: "completed", ChangeID: commit}) {
		t.Errorf("want only completed and change_id %q, got %+v err=%v", commit, r, err)
	}
}

func checkDeniedReceipt(t *testing.T, r Receipt, err error) {
	t.Helper()
	if !errors.Is(err, ErrDenied) || !reflect.DeepEqual(r, Receipt{}) {
		t.Errorf("expected no receipt after access loss, got %+v err=%v", r, err)
	}
}

func applyReceiptChange(t *testing.T, b *Broker, p Principal, method string, args map[string]any) {
	t.Helper()
	ctx := t.Context()
	tx, err := b.Begin(ctx, p, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Call(ctx, tx, method, args); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, tx, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
}

func TestSessionDeleteReceipt(t *testing.T) {
	for _, tc := range []struct {
		name          string
		read, replace bool
	}{
		{"delete", false, false}, {"replace", false, true},
		{"read-delete", true, false}, {"read-replace", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			b, alice, bob := workspace(t, "writer")
			const path = "/project/plan"
			calls := 0
			svc, req := receiptSession(t, b, bob, func(ctx context.Context, call Callback) (RunOutput, error) {
				calls++
				args := map[string]any{"path": path}
				var output RunOutput
				if tc.read {
					v, err := call(ctx, "read", args)
					if err != nil {
						return RunOutput{}, err
					}
					text := v.(map[string]any)["content"].(string)
					output = RunOutput{Value: text, Stdout: text}
				}
				if _, err := call(ctx, "delete", args); err != nil {
					return RunOutput{}, err
				}
				if tc.replace {
					if _, err := call(ctx, "write", map[string]any{"path": path, "content": "replacement"}); err != nil {
						return RunOutput{}, err
					}
				}
				return output, nil
			})
			before, err := b.Store.Load(ctx, "alice")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := b.Store.RecordByPath(ctx, before, path)
			if err != nil {
				t.Fatal(err)
			}
			r, runErr := svc.Run(ctx, bob, req)
			after, err := b.Store.Load(ctx, "alice")
			if err != nil || after.Parent != before.Commit {
				t.Fatalf("missing accepted change: %v", err)
			}
			removed, err := b.Store.Record(ctx, after, doc.ID)
			if err != nil || !removed.Deleted {
				t.Fatalf("old document still live: %v", err)
			}
			rev, err := b.Store.ReadRevision(ctx, "alice", removed.Revision)
			if err != nil || rev.Parent != doc.Revision || !rev.Deleted {
				t.Fatalf("bad delete history: %v", err)
			}
			if tc.replace {
				if got := readContent(t, ctx, b, after, path); got != "replacement" {
					t.Fatalf("got %q", got)
				}
			} else if _, err = b.Store.RecordByPath(ctx, after, path); !errors.Is(err, ErrNotFound) {
				t.Fatalf("deleted path: %v", err)
			}
			checkDeleteReceipt(t, r, runErr, after.Commit)

			op := digest(req.SessionID + "/" + req.OperationID)
			stored, err := b.Store.Operation(ctx, after, op)
			if err != nil {
				t.Fatal(err)
			}
			execution, _, err := svc.State.Execution(ctx, "executions/"+req.SessionID+"/"+op)
			if err != nil {
				t.Fatal(err)
			}
			for _, saved := range []Receipt{stored, execution.Receipt} {
				if len(saved.Dependencies) == 0 || saved.Fingerprint == "" {
					t.Error("lost dependency or idempotency metadata")
				}
				saved.Dependencies, saved.Fingerprint = nil, ""
				checkDeleteReceipt(t, saved, nil, after.Commit)
			}

			// Retrying after a different change must identify the original commit.
			latest := commitProbeDoc(t, ctx, b, alice, "/other", "unrelated")
			reopened := NewSessions(b, svc.Executor)
			reopened.State = svc.State
			r, err = reopened.Run(ctx, bob, req)
			checkDeleteReceipt(t, r, err, after.Commit)
			now, err := b.Store.Load(ctx, "alice")
			if err != nil || now.Commit != latest.Commit || calls != 1 {
				t.Fatalf("replayed action ran again: %v", err)
			}
			req.Code = "different"
			if _, err = reopened.Run(ctx, bob, req); !errors.Is(err, ErrConflict) {
				t.Fatalf("different code: %v", err)
			}
		})
	}
}

func TestSessionDeleteReceiptPreservesReadGuards(t *testing.T) {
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
	req := runSteps(t, ctx, svc, p, sess, "completed", "refresh", "read-moved", "delete-target")
	head, err := b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	r, err := svc.Run(ctx, p, req)
	checkDeleteReceipt(t, r, err, head.Commit)

	// Our deletion freed /target, but neither reply showed us the new /moved.
	runSteps(t, ctx, svc, p, sess, "completed", "write-target")
	runSteps(t, ctx, svc, p, sess, "conflict", "write-moved")
	head, err = b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if got := readContent(t, ctx, b, head, "/moved"); got != "external edit" {
		t.Fatalf("overwrote a hidden edit: %q", got)
	}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-moved")
	runSteps(t, ctx, svc, p, sess, "completed", "write-moved")
}

func TestSessionDeleteReceiptMultipleRecords(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/one", "first")
	before := commitProbeDoc(t, ctx, b, p, "/two", "second")
	doc, err := b.Store.RecordByPath(ctx, before, "/two")
	if err != nil {
		t.Fatal(err)
	}
	svc, req := receiptSession(t, b, p, func(ctx context.Context, call Callback) (RunOutput, error) {
		for _, path := range []string{"/one", "/two"} {
			if _, err := call(ctx, "delete", map[string]any{"path": path}); err != nil {
				return RunOutput{}, err
			}
		}
		v, err := call(ctx, "write", map[string]any{"path": "/other", "content": "new"})
		return RunOutput{Value: v}, err
	})
	r, runErr := svc.Run(ctx, p, req)
	after, err := b.Store.Load(ctx, "alice")
	if err != nil || after.Parent != before.Commit || len(after.Changes) != 3 {
		t.Fatalf("expected one commit with three changes: %v", err)
	}
	checkDeleteReceipt(t, r, runErr, after.Commit)
	if got := readContent(t, ctx, b, after, "/other"); got != "new" {
		t.Fatal(got)
	}
	applyReceiptChange(t, b, p, "revert", map[string]any{"path": doc.Path, "revision": doc.Revision})
	r, err = svc.Run(ctx, p, req)
	checkDeleteReceipt(t, r, err, after.Commit)
	// A second deletion of just one of the two documents must block replay.
	applyReceiptChange(t, b, p, "delete", map[string]any{"path": doc.Path})
	r, err = svc.Run(ctx, p, req)
	checkDeniedReceipt(t, r, err)
}

func TestSessionDeleteReceiptRechecksAccess(t *testing.T) {
	for _, action := range []string{"grant", "token", "third-party-delete", "restore"} {
		t.Run(action, func(t *testing.T) {
			ctx := t.Context()
			b, alice, bob := workspace(t, "writer")
			const path = "/project/plan"
			before, err := b.Store.Load(ctx, "alice")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := b.Store.RecordByPath(ctx, before, path)
			if err != nil {
				t.Fatal(err)
			}
			svc, req := receiptSession(t, b, bob, func(ctx context.Context, call Callback) (RunOutput, error) {
				args := map[string]any{"path": path}
				v, err := call(ctx, "read", args)
				if err != nil {
					return RunOutput{}, err
				}
				if action != "third-party-delete" {
					_, err = call(ctx, "delete", args)
				}
				return RunOutput{Value: v.(map[string]any)["content"], Stdout: "v1"}, err
			})
			first, err := svc.Run(ctx, bob, req)
			if action == "third-party-delete" {
				if err != nil || first.Status != "no_changes" || first.Result != "v1" || first.Stdout != "v1" {
					t.Fatalf("read: %+v %v", first, err)
				}
			} else {
				checkDeleteReceipt(t, first, err, first.ChangeID)
			}
			switch action {
			case "grant":
				applyReceiptChange(t, b, alice, "annotate", map[string]any{"path": "/project", "metadata": map[string]any{"access": map[string]any{"visibility": "closed"}}})
			case "token":
				if err = b.Auth.Revoke(ctx, bob, bob.TokenHash); err != nil {
					t.Fatal(err)
				}
			case "third-party-delete":
				applyReceiptChange(t, b, alice, "delete", map[string]any{"path": path})
			case "restore":
				applyReceiptChange(t, b, alice, "revert", map[string]any{"path": path, "revision": doc.Revision})
				r, err := svc.Run(ctx, bob, req)
				checkDeleteReceipt(t, r, err, first.ChangeID)
				applyReceiptChange(t, b, alice, "delete", map[string]any{"path": path})
			}
			r, err := svc.Run(ctx, bob, req)
			checkDeniedReceipt(t, r, err)
		})
	}
}

func TestSessionDeleteReceiptChecksOtherSources(t *testing.T) {
	ctx := t.Context()
	b, _, bob := workspace(t, "writer")
	source, err := b.Store.Load(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	grant := source.Space
	grant.Access = &Access{Share: []ShareEntry{{Subject: "brain-curator", Role: "reader"}}}
	source, err = b.Store.Commit(ctx, source, []Revision{{ID: "source-rev", RecordID: "source", Path: "/case", Content: "source"}}, ID(), Receipt{}, &grant)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := b.Store.Load(ctx, "shared")
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Store.Commit(ctx, shared, []Revision{{ID: "view-rev", RecordID: "view", Path: "/practice", Content: "view", Sources: []SourceRef{{Space: "bob", Record: "source", Revision: "source-rev", Policy: source.Space.Policy, Path: "/case"}}}}, ID(), Receipt{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc, req := receiptSession(t, b, bob, func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "delete", map[string]any{"path": "/project/plan"}); err != nil {
			return RunOutput{}, err
		}
		v, err := call(ctx, "read", map[string]any{"path": "/practice", "space": "shared"})
		if err != nil {
			return RunOutput{}, err
		}
		return RunOutput{Value: v.(map[string]any)["content"], Stdout: "view"}, nil
	})
	req.OperationID, req.DryRun = "dry", true
	r, err := svc.Run(ctx, bob, req)
	if err != nil || r.Status != "no_changes" || r.Result != "view" || r.Stdout != "view" || r.ChangeID != "" {
		t.Fatalf("dry run: %+v, %v", r, err)
	}
	req.OperationID = "remove"
	req.DryRun = false
	r, err = svc.Run(ctx, bob, req)
	if err != nil || r.Status != "completed" || r.ChangeID == "" || r.Result != nil || r.Stdout != "" {
		t.Errorf("accepted deletion: %+v %v", r, err)
	}
	grant = source.Space
	grant.Access = nil
	if _, err = b.Store.Commit(ctx, source, nil, ID(), Receipt{}, &grant); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"remove", "dry"} {
		req.OperationID = id
		req.DryRun = id == "dry"
		r, err = svc.Run(ctx, bob, req)
		checkDeniedReceipt(t, r, err)
	}
}

func TestSessionDeleteReceiptExecutionState(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "old")
	svc, req := receiptSession(t, b, p, func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "delete", map[string]any{"path": "/target"})
		return RunOutput{}, err
	})
	first, runErr := svc.Run(ctx, p, req)
	after, err := b.Store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	checkDeleteReceipt(t, first, runErr, after.Commit)
	op := digest(req.SessionID + "/" + req.OperationID)
	saved, err := b.Store.Operation(ctx, after, op)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.CheckDependencies(ctx, p, saved.Dependencies); !errors.Is(err, ErrDenied) {
		t.Fatal("ordinary check accepted deleted dependency", err)
	}
	later := commitProbeDoc(t, ctx, b, p, "/other", "new")
	// Exercise the control-store fallback with no corresponding operation
	// entry. Even a snapshot containing the tombstone isn't proof that its
	// changeset published the deletion.
	for _, name := range []string{"original", "later", "missing", "result", "stdout", "error", "no_changes"} {
		t.Run(name, func(t *testing.T) {
			r := saved
			switch name {
			case "later":
				r.ChangeID = later.Commit
			case "missing":
				r.ChangeID = "missing"
			case "result":
				r.Result = "old"
			case "stdout":
				r.Stdout = "old"
			case "error":
				r.Error = "old"
			case "no_changes":
				r.Status = "no_changes"
			}
			replay := req
			replay.OperationID = name
			key := "executions/" + req.SessionID + "/" + digest(req.SessionID+"/"+name)
			if _, err := svc.State.CreateExecution(ctx, key, ExecutionState{Receipt: r}); err != nil {
				t.Fatal(err)
			}
			got, err := svc.Run(ctx, p, replay)
			if name == "original" {
				checkDeleteReceipt(t, got, err, after.Commit)
			} else {
				checkDeniedReceipt(t, got, err)
			}
		})
	}
}

func TestSessionDeleteReceiptOtherOutcomes(t *testing.T) {
	for _, tc := range []struct{ action, status string }{
		{"move", "completed"}, {"already-deleted", "completed"}, {"new", "completed"},
		{"conflict", "conflict"}, {"invalid", "failed"}, {"deadline", "timeout"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			seed := commitProbeDoc(t, ctx, b, p, "/target", "old")
			old, err := b.Store.RecordByPath(ctx, seed, "/target")
			if err != nil {
				t.Fatal(err)
			}
			if tc.action == "already-deleted" {
				applyReceiptChange(t, b, p, "delete", map[string]any{"path": "/target"})
			}
			svc, req := receiptSession(t, b, p, func(ctx context.Context, call Callback) (RunOutput, error) {
				out := RunOutput{Value: "ok", Stdout: "printed"}
				path := "/target"
				switch tc.action {
				case "move":
					_, err := call(ctx, "move", map[string]any{"path": path, "to": "/moved"})
					return out, err
				case "already-deleted":
					// Both dependencies permit a tombstone. No live read is lost.
					if _, err := call(ctx, "revert", map[string]any{"path": path, "revision": old.Revision}); err != nil {
						return RunOutput{}, err
					}
				case "new":
					path = "/temporary"
					if _, err := call(ctx, "write", map[string]any{"path": path, "content": "temporary"}); err != nil {
						return RunOutput{}, err
					}
				}
				if _, err := call(ctx, "delete", map[string]any{"path": path}); err != nil {
					return RunOutput{}, err
				}
				if tc.action == "invalid" {
					out.Value = make(chan int)
				}
				if tc.action == "deadline" {
					return out, context.DeadlineExceeded
				}
				return out, nil
			})
			if tc.action == "conflict" {
				commitProbeDoc(t, ctx, b, p, "/target", "external")
			}
			before, err := b.Store.Load(ctx, "alice")
			if err != nil {
				t.Fatal(err)
			}
			got, err := svc.Run(ctx, p, req)
			if err != nil || got.Status != tc.status {
				t.Fatalf("status: %+v %v", got, err)
			}
			if tc.status == "completed" {
				if got.Result != "ok" || got.Stdout != "printed" || got.ChangeID == "" {
					t.Fatalf("lost output: %+v", got)
				}
			} else {
				after, err := b.Store.Load(ctx, "alice")
				if err != nil || after.Commit != before.Commit || got.Result != nil || got.Stdout != "" || got.ChangeID != "" || got.Error == "" {
					t.Fatalf("failed run: %+v %v", got, err)
				}
			}
		})
	}
}
