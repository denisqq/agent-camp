package camp

import (
	"errors"
	"testing"
)

func TestReviewAnchorReplyAndMove(t *testing.T) {
	ctx, b, alice, _ := setupBroker(t)
	e, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": "/doc", "content": "first\nsecond"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, "seed-review", Receipt{}); err != nil {
		t.Fatal(err)
	}
	e, _ = b.Begin(ctx, alice, "alice")
	rec, err := b.Store.RecordByPath(ctx, e.Snapshots["alice"], "/doc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, e, "comment", map[string]any{"path": "/doc", "revision": rec.Revision, "text": "invalid", "start_line": 2, "end_line": 3}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("range accepted: %v", err)
	}
	result, err := b.Call(ctx, e, "comment", map[string]any{"path": "/doc", "revision": rec.Revision, "text": "check this", "start_line": 2, "end_line": 2})
	if err != nil {
		t.Fatal(err)
	}
	root := result.(map[string]any)["id"].(string)
	if _, err := b.Finish(ctx, e, "add-review", Receipt{}); err != nil {
		t.Fatal(err)
	}
	e, _ = b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "move", map[string]any{"path": "/doc", "to": "/moved"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, "move-reviewed", Receipt{}); err != nil {
		t.Fatal(err)
	}
	e, _ = b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "comment", map[string]any{"path": "/moved", "text": "done", "thread_root": root}); err != nil {
		t.Fatal(err)
	}
	got, err := b.Call(ctx, e, "review", map[string]any{"path": "/moved"})
	if err != nil {
		t.Fatal(err)
	}
	items := got.(map[string]any)["items"].([]reviewMessage)
	if len(items) != 2 {
		t.Fatalf("got %d review messages", len(items))
	}
	for _, item := range items {
		if item.Revision != rec.Revision || item.StartLine != 2 || item.EndLine != 2 || item.ThreadRoot != root {
			t.Fatalf("lost anchor: %+v", item)
		}
	}
}

func TestReviewRespectsTargetACLOnReadAndReceipt(t *testing.T) {
	b, alice, bob := workspace(t, "commenter")
	ctx := t.Context()
	e, _ := b.Begin(ctx, bob, "alice")
	doc, err := b.Store.RecordByPath(ctx, e.Snapshots["alice"], "/project/plan")
	if err != nil {
		t.Fatal(err)
	}
	out, err := b.Call(ctx, e, "comment", map[string]any{"path": doc.Path, "revision": doc.Revision, "text": "protected comment"})
	if err != nil {
		t.Fatal(err)
	}
	message := out.(map[string]any)["path"].(string)
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	owner, _ := b.Begin(ctx, alice, "alice")
	reading, _ := b.Begin(ctx, bob, "alice")
	if _, err := b.Call(ctx, reading, "read", map[string]any{"path": message}); err != nil {
		t.Fatal(err)
	}
	closed := map[string]any{"access": map[string]any{"visibility": "closed"}}
	if _, err := b.Call(ctx, owner, "annotate", map[string]any{"path": "/project", "metadata": closed}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, owner, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	for _, req := range []struct{ method, path string }{{"read", message}, {"review", doc.Path}} {
		if _, err := b.Call(ctx, reading, req.method, map[string]any{"path": req.path}); !errors.Is(err, ErrDenied) {
			t.Fatalf("%s exposed revoked data: %v", req.method, err)
		}
	}
	if err := b.CheckDependencies(ctx, bob, reading.Dependencies); !errors.Is(err, ErrDenied) {
		t.Fatalf("cached receipt exposed revoked data: %v", err)
	}
}
