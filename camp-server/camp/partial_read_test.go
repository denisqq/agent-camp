package camp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestPartialReadEdit(t *testing.T) {
	for _, tc := range []struct {
		name, body, reason string
		limit              int
	}{
		{"lines", "heading\npeer\ntail", "line_limit", 1},
		{"unicode", "heading " + strings.Repeat("ж", 9000) + "\ntail", "byte_limit", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			before := commitProbeDoc(t, ctx, b, p, "/target", tc.body)
			svc, req := receiptSession(t, b, p, nil)
			run := func(want string, program receiptProgram) Receipt {
				t.Helper()
				svc.Executor = program
				req.OperationID = ID()
				got, err := svc.Run(ctx, p, req)
				if err != nil || got.Status != want {
					t.Fatalf("want %s, got %s (%s), err=%v", want, got.Status, got.Error, err)
				}
				return got
			}
			read := func(line, offset int) receiptProgram {
				return func(ctx context.Context, call Callback) (RunOutput, error) {
					page, err := call(ctx, "read", map[string]any{"path": "/target", "limit": tc.limit, "start_line": line, "line_offset": offset})
					return RunOutput{Value: page}, err
				}
			}
			write := func(content string) receiptProgram {
				return func(ctx context.Context, call Callback) (RunOutput, error) {
					_, err := call(ctx, "write", map[string]any{"path": "/target", "content": content})
					return RunOutput{}, err
				}
			}
			page := run("no_changes", read(1, 0)).Result.(map[string]any)
			if page["truncation_reason"] != tc.reason {
				t.Fatalf("want %s, got %v", tc.reason, page["truncation_reason"])
			}
			body := page["content"].(string)
			run("failed", write(body+"\nnew"))
			head, err := b.Store.Load(ctx, "alice")
			if err != nil || head.Commit != before.Commit {
				t.Fatalf("partial replacement published: %s %v", head.Commit, err)
			}

			for page["truncated"].(bool) {
				body += page["next_separator"].(string)
				page = run("no_changes", read(page["next_line"].(int), page["next_offset"].(int))).Result.(map[string]any)
				body += page["content"].(string)
			}
			run("completed", write(body+"\nnew"))
			head, err = b.Store.Load(ctx, "alice")
			if err != nil || readContent(t, ctx, b, head, "/target") != tc.body+"\nnew" {
				t.Fatal("complete replacement lost text")
			}
		})
	}
}

func TestPartialReadAfterPeerEdit(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "heading\ntail")
	svc, req := receiptSession(t, b, p, nil)
	sess := SessionView{ID: req.SessionID}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")
	before := commitProbeDoc(t, ctx, b, p, "/target", "heading\npeer\ntail")
	runSteps(t, ctx, svc, p, sess, "no_changes", "refresh")
	svc.Executor = receiptProgram(func(ctx context.Context, call Callback) (RunOutput, error) {
		for _, line := range []int{1, 3} {
			if _, err := call(ctx, "read", map[string]any{"path": "/target", "start_line": line, "limit": 1}); err != nil {
				return RunOutput{}, err
			}
		}
		if _, err := call(ctx, "write", map[string]any{"path": "/other", "content": "unrelated"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "write", map[string]any{"path": "/target", "content": "heading\ntail\nnew"})
		return RunOutput{}, err
	})
	got, err := svc.Run(ctx, p, req)
	if err != nil || got.Status != "failed" {
		t.Fatalf("expected rejection of skipped peer edit, got %+v err=%v", got, err)
	}
	head, err := b.Store.Load(ctx, "alice")
	if err != nil || head.Commit != before.Commit {
		t.Fatal("failed run advanced HEAD")
	}
	svc.Executor = receiptProgram(func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "read", map[string]any{"path": "/target", "limit": 1}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "patch", map[string]any{"path": "/target", "old": "heading", "new": "heading\nnew"})
		return RunOutput{}, err
	})
	req.OperationID = ID()
	got, err = svc.Run(ctx, p, req)
	if err != nil || got.Status != "completed" {
		t.Fatalf("patch: %+v err=%v", got, err)
	}
	head, err = b.Store.Load(ctx, "alice")
	if err != nil || readContent(t, ctx, b, head, "/target") != "heading\nnew\npeer\ntail" {
		t.Fatal("patch lost peer edit")
	}
}

func TestPartialReadProgressIsRevisionBound(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "heading\ntail")
	svc, req := receiptSession(t, b, p, nil)
	sess := SessionView{ID: req.SessionID}
	read := func(line, limit int) error {
		svc.Executor = receiptProgram(func(ctx context.Context, call Callback) (RunOutput, error) {
			page, err := call(ctx, "read", map[string]any{"path": "/target", "start_line": line, "limit": limit})
			return RunOutput{Value: page}, err
		})
		req.OperationID = ID()
		_, err := svc.Run(ctx, p, req)
		return err
	}
	if err := read(1, 1); err != nil {
		t.Fatal(err)
	}
	commitProbeDoc(t, ctx, b, p, "/target", "peer\ntail")
	runSteps(t, ctx, svc, p, sess, "no_changes", "refresh")
	// The position matches but the prefix of this revision was never read.
	if err := read(2, 1); err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "failed", "write-target")
	state := svc.State
	svc.State = failSaveExecution{state}
	if err := read(1, 2); err == nil {
		t.Fatal("unexpected receipt for undelivered reread")
	}
	svc.State = state
	runSteps(t, ctx, svc, p, sess, "completed", "write-other")
	runSteps(t, ctx, svc, p, sess, "failed", "write-target")
	runSteps(t, ctx, svc, p, sess, "completed", "read-target", "write-target")
}

func TestPartialReadOfStaging(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	commitProbeDoc(t, ctx, b, p, "/target", "heading\ntail")
	tx, err := b.Begin(ctx, p, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Call(ctx, tx, "patch", map[string]any{"path": "/target", "old": "heading", "new": "edited"}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Call(ctx, tx, "read", map[string]any{"path": "/target", "limit": 1}); err != nil {
		t.Fatal(err)
	}
	_, err = b.Call(ctx, tx, "write", map[string]any{"path": "/target", "content": "edited"})
	if err == nil || !strings.Contains(SafeCallbackError(err), "camp.patch") {
		t.Fatalf("expected partial read guidance, got %v", err)
	}
}

func TestPartialReadLegacySession(t *testing.T) {
	ctx, b, p, _ := setupBroker(t)
	before := commitProbeDoc(t, ctx, b, p, "/target", "heading\ntail")
	svc, req := receiptSession(t, b, p, nil)
	sess := SessionView{ID: req.SessionID}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")

	// Older servers saved the revision but no page boundaries.
	st, tag, err := svc.State.Session(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	st.PartialReads = nil
	if _, err := svc.State.SaveSession(ctx, &st, tag); err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "no_changes", "refresh")
	runSteps(t, ctx, svc, p, sess, "failed", "write-target")
	head, err := b.Store.Load(ctx, "alice")
	if err != nil || head.Commit != before.Commit {
		t.Fatal("replacement after upgrade advanced HEAD")
	}
	runSteps(t, ctx, svc, p, sess, "no_changes", "read-target")

	// A persisted empty map must remain distinct from legacy state.
	st, tag, err = svc.State.Session(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var restored SessionState
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.State.SaveSession(ctx, &restored, tag); err != nil {
		t.Fatal(err)
	}
	runSteps(t, ctx, svc, p, sess, "completed", "write-target")
}
