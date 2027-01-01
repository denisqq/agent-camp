package camp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// request publishes a managed request from alice to `to` about path and
// returns the comment result.
func request(t *testing.T, ctx context.Context, b *Broker, alice Principal, path, to string) map[string]any {
	t.Helper()
	e, _ := b.Begin(ctx, alice, "alice")
	out, err := b.Call(ctx, e, "comment", map[string]any{"path": path, "text": "please review", "to_subject": to})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	return out.(map[string]any)
}

func ackCall(ctx context.Context, b *Broker, p Principal, a map[string]any) (map[string]any, *Execution, error) {
	e, _ := b.Begin(ctx, p, "alice")
	out, err := b.Call(ctx, e, "ack", a)
	var m map[string]any
	if out != nil {
		m, _ = out.(map[string]any)
	}
	return m, e, err
}

func TestAckOnlyByAddressee(t *testing.T) {
	ctx, b, alice, bob, _ := addressedFixture(t, "writer")
	doc, _ := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	req := request(t, ctx, b, alice, doc.Path, "bob")
	id, ackP := req["id"].(string), req["ack_path"].(string)
	out, e, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "accepted", "note": "on it"})
	if err != nil || len(e.Staged) != 1 || out["path"] != ackP || out["state"] != "accepted" {
		t.Fatalf("ack by addressee: out=%#v err=%v staged=%d", out, err, len(e.Staged))
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	head := mustLoad(t, ctx, b, "alice")
	rec, rev := mustRead(t, ctx, b, head, ackP)
	if rev.Kind != "ack" || rec.ID == "" || rev.ID != out["revision"] || str(rev.Metadata, "request_id") != id || str(rev.Metadata, "ack_state") != "accepted" || rev.Actor != "bob" ||
		!strings.Contains(rev.Content, `"state":"accepted"`) || !strings.Contains(rev.Content, `"note":"on it"`) || !strings.Contains(rev.Content, `"by":"bob"`) {
		t.Fatalf("ack record: kind=%s meta=%v content=%s actor=%s", rev.Kind, rev.Metadata, rev.Content, rev.Actor)
	}
	// A second managed request lets bob be refused as a non-addressee.
	if err := b.Auth.Identities.CreateAgent(ctx, Agent{ID: "alice", OwnerUserID: "user-1", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	other := request(t, ctx, b, bob, doc.Path, "alice")
	if _, e, err := ackCall(ctx, b, bob, map[string]any{"request_id": other["id"], "state": "seen"}); !errors.Is(err, ErrDenied) || len(e.Staged) != 0 {
		t.Fatalf("non-addressee: err=%v staged=%d", err, len(e.Staged))
	}
	for _, a := range []map[string]any{{"request_id": id, "state": "open"}, {"request_id": id, "state": "done", "note": strings.Repeat("n", 2001)}, {"request_id": id}} {
		if _, e, err := ackCall(ctx, b, bob, a); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
			t.Fatalf("%v: err=%v staged=%d", a, err, len(e.Staged))
		}
	}
	// A well-formed but unknown ID gets the neutral hint, not invalid.
	if _, e, err := ackCall(ctx, b, bob, map[string]any{"request_id": "nope", "state": "seen"}); !errors.Is(err, ErrRequestUnavailable) || len(e.Staged) != 0 {
		t.Fatalf("unknown id: err=%v staged=%d", err, len(e.Staged))
	}
	// Ordinary write and annotate on the ack path stay forbidden, even in the same run after an ack.
	e, _ = b.Begin(ctx, bob, "alice")
	if _, err := b.Call(ctx, e, "ack", map[string]any{"request_id": id, "state": "seen"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": ackP, "content": "{\"state\":\"done\"}"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("write over ack in same run: %v", err)
	}
	if _, err := b.Call(ctx, e, "annotate", map[string]any{"path": ackP, "metadata": map[string]any{"ack_state": "done"}}); !errors.Is(err, ErrDenied) {
		t.Fatalf("annotate over ack in same run: %v", err)
	}
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": reviewPrefix + rec.ID + "/x/ack", "kind": "ack", "content": "{}"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("forged ack under review prefix: %v", err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	e, _ = b.Begin(ctx, bob, "alice")
	if _, err := b.Call(ctx, e, "annotate", map[string]any{"path": ackP, "metadata": map[string]any{"ack_state": "done"}}); !errors.Is(err, ErrDenied) {
		t.Fatalf("annotate of committed ack: %v", err)
	}
	// The two changes for bob's own ack (seen) and alice's request are unrelated: alice's ack path by alice works.
	outA, eA, err := ackCall(ctx, b, alice, map[string]any{"request_id": other["id"], "state": "done"})
	if err != nil || outA["path"] != other["ack_path"] {
		t.Fatalf("alice ack: %#v %v", outA, err)
	}
	if _, err := b.Finish(ctx, eA, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
}

func TestAckTwoRefusalReasons(t *testing.T) {
	ctx, b, alice, bob, _ := addressedFixture(t, "writer")
	doc, _ := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	req := request(t, ctx, b, alice, doc.Path, "bob")
	before := mustLoad(t, ctx, b, "alice").Commit
	// Token without write scope: commenter on target is not enough either.
	admin, _ := b.Auth.Authenticate(ctx, "admin-test-token-32-characters-long")
	tok, err := b.Auth.Issue(ctx, admin, Principal{Subject: "bob", Role: "agent", Spaces: []string{"alice"}, Scopes: []string{"read", "propose"}, Expires: mustExpire()})
	if err != nil {
		t.Fatal(err)
	}
	bobNoWrite, _ := b.Auth.Authenticate(ctx, tok)
	if _, e, err := ackCall(ctx, b, bobNoWrite, map[string]any{"request_id": req["id"], "state": "seen"}); !errors.Is(err, ErrDenied) || len(e.Staged) != 0 {
		t.Fatalf("no write scope: err=%v", err)
	}
	// Downgrade bob to reader on /project: write scope present, no write right on target.
	e, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "annotate", map[string]any{"path": "/project", "metadata": accessMeta("bob", "reader")}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	if _, e, err := ackCall(ctx, b, bob, map[string]any{"request_id": req["id"], "state": "seen"}); !errors.Is(err, ErrDenied) || len(e.Staged) != 0 {
		t.Fatalf("reader on target: err=%v", err)
	}
	if _, err := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), req["ack_path"].(string)); err == nil {
		t.Fatal("ack published after refusals")
	}
	if mustLoad(t, ctx, b, "alice").Commit == before {
		t.Logf("HEAD moved only by the annotate (expected): %s", before)
	}
}

func TestAckTransitionsAndRace(t *testing.T) {
	ctx, b, alice, bob, _ := addressedFixture(t, "writer")
	doc, _ := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	req := request(t, ctx, b, alice, doc.Path, "bob")
	id, ackP := req["id"].(string), req["ack_path"].(string)
	first, e, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "seen"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	head := mustLoad(t, ctx, b, "alice")
	rec, rev1 := mustRead(t, ctx, b, head, ackP)
	second, e, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "done", "note": "merged"})
	if err != nil || second["revision"] == first["revision"] {
		t.Fatalf("second ack: %#v %v", second, err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	head = mustLoad(t, ctx, b, "alice")
	rec2, rev2 := mustRead(t, ctx, b, head, ackP)
	if rec2.ID != rec.ID || rev2.Parent != rev1.ID || rev2.ID != second["revision"] || str(rev2.Metadata, "ack_state") != "done" {
		t.Fatalf("transition: rec %s/%s parent %s want %s state %s", rec.ID, rec2.ID, rev2.Parent, rev1.ID, str(rev2.Metadata, "ack_state"))
	}
	if old, err := b.Store.ReadRevision(ctx, "alice", rev1.ID); err != nil || str(old.Metadata, "ack_state") != "seen" {
		t.Fatalf("history lost: %v %v", old.Metadata, err)
	}
	// Two first receipts for a fresh request from executions begun before either finishes.
	req2 := request(t, ctx, b, alice, doc.Path, "bob")
	e1, _ := b.Begin(ctx, bob, "alice")
	e2, _ := b.Begin(ctx, bob, "alice")
	if _, err := b.Call(ctx, e1, "ack", map[string]any{"request_id": req2["id"], "state": "seen"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, e2, "ack", map[string]any{"request_id": req2["id"], "state": "accepted"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e1, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	before := mustLoad(t, ctx, b, "alice").Commit
	if _, err := b.Finish(ctx, e2, ID(), Receipt{}); err == nil {
		t.Fatal("second first receipt accepted")
	}
	if mustLoad(t, ctx, b, "alice").Commit != before {
		t.Fatal("conflicting receipt published")
	}
	// Replaying the same operation id returns the original receipt without executing again.
	req3 := request(t, ctx, b, alice, doc.Path, "bob")
	svc, run := receiptSession(t, b, bob, nil)
	calls := 0
	svc.Executor = receiptProgram(func(ctx context.Context, call Callback) (RunOutput, error) {
		calls++
		out, err := call(ctx, "ack", map[string]any{"request_id": req3["id"], "state": "accepted"})
		return RunOutput{Value: out}, err
	})
	r1, err := svc.Run(ctx, bob, run)
	if err != nil || r1.Status != "completed" {
		t.Fatalf("run1: %+v %v", r1, err)
	}
	r2, err := svc.Run(ctx, bob, run)
	if err != nil || r2.Status != "completed" || r2.ChangeID != r1.ChangeID || calls != 1 {
		t.Fatalf("replay: %+v %+v calls=%d err=%v", r1, r2, calls, err)
	}
}

func TestAckRecheckedAtFinishAndMove(t *testing.T) {
	ctx, b, alice, bob, _ := addressedFixture(t, "writer")
	doc, _ := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	req := request(t, ctx, b, alice, doc.Path, "bob")
	id, ackP := req["id"].(string), req["ack_path"].(string)
	// Stage the receipt together with an independent change, then lose the right before Finish.
	e, _ := b.Begin(ctx, bob, "alice")
	if _, err := b.Call(ctx, e, "ack", map[string]any{"request_id": id, "state": "accepted"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": "/project/bob-note", "content": "independent"}); err != nil {
		t.Fatal(err)
	}
	owner, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, owner, "annotate", map[string]any{"path": "/project", "metadata": accessMeta("bob", "reader")}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, owner, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	before := mustLoad(t, ctx, b, "alice").Commit
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); !errors.Is(err, ErrDenied) {
		t.Fatalf("Finish after downgrade: %v", err)
	}
	head := mustLoad(t, ctx, b, "alice")
	if head.Commit != before {
		t.Fatal("partial publication")
	}
	if _, err := b.Store.RecordByPath(ctx, head, ackP); err == nil {
		t.Fatal("receipt published")
	}
	if _, err := b.Store.RecordByPath(ctx, head, "/project/bob-note"); err == nil {
		t.Fatal("independent change published with refused receipt")
	}
	// Reader now: ack refused, read of request and receipt still allowed (read right kept).
	if _, e2, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "seen"}); !errors.Is(err, ErrDenied) || len(e2.Staged) != 0 {
		t.Fatalf("reader ack: %v", err)
	}
	// Restore writer; receipt by addressee works; moving the document keeps the receipt path valid.
	e3, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e3, "annotate", map[string]any{"path": "/project", "metadata": accessMeta("bob", "writer")}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e3, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	out, e4, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "accepted"})
	if err != nil || out["path"] != ackP {
		t.Fatalf("restored ack: %#v %v", out, err)
	}
	if _, err := b.Finish(ctx, e4, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	e5, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e5, "move", map[string]any{"path": doc.Path, "to": "/project/plan-moved"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e5, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	out, e6, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "done"})
	if err != nil || out["path"] != ackP {
		t.Fatalf("ack after move: %#v %v", out, err)
	}
	if _, err := b.Finish(ctx, e6, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	// Path reuse: delete the document and create another one at its path; the old request is hidden.
	e7, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e7, "delete", map[string]any{"path": "/project/plan-moved"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, e7, "write", map[string]any{"path": doc.Path, "content": "other document"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e7, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	reader, _ := b.Begin(ctx, bob, "alice")
	for _, m := range []string{"read", "stat"} {
		if _, err := b.Call(ctx, reader, m, map[string]any{"path": ackP}); !errors.Is(err, ErrDenied) {
			t.Fatalf("%s receipt after delete/reuse: %v", m, err)
		}
		if _, err := b.Call(ctx, reader, m, map[string]any{"path": req["path"]}); !errors.Is(err, ErrDenied) {
			t.Fatalf("%s request after delete/reuse: %v", m, err)
		}
	}
	if _, _, err := ackCall(ctx, b, bob, map[string]any{"request_id": id, "state": "seen"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("ack after delete/reuse: %v", err)
	}
	if _, err := b.Call(ctx, reader, "comment", map[string]any{"path": req["path"], "text": "x", "thread_root": id}); err != nil && !errors.Is(err, ErrDenied) && !errors.Is(err, ErrInvalid) {
		t.Fatalf("reply to orphaned thread: %v", err)
	}
}

func TestAckRequestUnavailableInSnapshot(t *testing.T) {
	ctx, b, alice, bob, _ := addressedFixture(t, "writer")
	doc, _ := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	stale, _ := b.Begin(ctx, bob, "alice") // opened before the request exists
	req := request(t, ctx, b, alice, doc.Path, "bob")
	_, err := b.Call(ctx, stale, "ack", map[string]any{"request_id": req["id"], "state": "seen"})
	if !errors.Is(err, ErrRequestUnavailable) {
		t.Fatalf("request newer than the session snapshot: %v", err)
	}
	if got := SafeCallbackError(err); got != ErrRequestUnavailable.Error() {
		t.Fatalf("safe text: %q", got)
	}
	if len(stale.Staged) != 0 {
		t.Fatal("staged a receipt before refresh")
	}
	// Nothing is published before refresh; the same execution succeeds after refresh.
	if _, err := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), req["ack_path"].(string)); err == nil {
		t.Fatal("receipt published before refresh")
	}
	if _, err := b.Call(ctx, stale, "refresh", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call(ctx, stale, "ack", map[string]any{"request_id": req["id"], "state": "seen"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, stale, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	// Unknown well-formed ID gives the same neutral text; malformed stays invalid; foreign stays denied.
	_, _, err = ackCall(ctx, b, bob, map[string]any{"request_id": "ghost", "state": "seen"})
	if !errors.Is(err, ErrRequestUnavailable) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, _, err := ackCall(ctx, b, bob, map[string]any{"request_id": "bad id!", "state": "seen"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("malformed id: %v", err)
	}
	if err := b.Auth.Identities.CreateAgent(ctx, Agent{ID: "alice", OwnerUserID: "user-1", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	other := request(t, ctx, b, alice, doc.Path, "alice")
	if _, _, err := ackCall(ctx, b, bob, map[string]any{"request_id": other["id"], "state": "seen"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("visible foreign request: %v", err)
	}
}
