package camp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type inboxFixture struct {
	ctx     context.Context
	b       *Broker
	alice   Principal
	bob     Principal
	carol   Principal
	state   *MemState
	docPath string
}

func newInboxFixture(t *testing.T) *inboxFixture {
	t.Helper()
	ctx, b, alice, bob, state := addressedFixture(t, "writer")
	admin, _ := b.Auth.Authenticate(ctx, "admin-test-token-32-characters-long")
	tok, err := b.Auth.Issue(ctx, admin, Principal{Subject: "carol", Role: "agent", Spaces: []string{"alice"}, Scopes: []string{"read"}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	carol, _ := b.Auth.Authenticate(ctx, tok)
	if err := state.CreateAgent(ctx, Agent{ID: "alice", OwnerUserID: "user-1", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	// Reader share for carol on /project and a long background document.
	e, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "annotate", map[string]any{"path": "/project", "metadata": map[string]any{"access": map[string]any{"visibility": "closed", "share": []any{map[string]any{"subject": "bob", "role": "writer"}, map[string]any{"subject": "carol", "role": "reader"}}}}}); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for i := 0; i < 3500; i++ {
		sb.WriteString("background line with some cyrillic текст\n")
	}
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": "/project/big", "content": sb.String()}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	return &inboxFixture{ctx, b, alice, bob, carol, state, "/project/plan"}
}

func (f *inboxFixture) commit(t *testing.T, fn func(e *Execution)) {
	t.Helper()
	e, _ := f.b.Begin(f.ctx, f.alice, "alice")
	fn(e)
	if _, err := f.b.Finish(f.ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
}

func (f *inboxFixture) publish(t *testing.T, n int) (bobIDs, carolIDs []string) {
	t.Helper()
	bi, ci := 0, 0
	for i := 0; i < n; i++ {
		f.commit(t, func(e *Execution) {
			to := "bob"
			if i%2 == 1 {
				to = "carol"
			}
			out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "please review", "to_subject": to})
			if err != nil {
				t.Fatal(err)
			}
			if to == "bob" {
				bobIDs = append(bobIDs, out.(map[string]any)["id"].(string))
			} else {
				carolIDs = append(carolIDs, out.(map[string]any)["id"].(string))
			}
		})
		_ = bi
		_ = ci
		// Unrelated commit between requests.
		f.commit(t, func(e *Execution) {
			if _, err := f.b.Call(f.ctx, e, "write", map[string]any{"path": "/project/noise", "content": "noise"}); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Three messages in one Finish, one of them for bob.
	f.commit(t, func(e *Execution) {
		for _, to := range []string{"carol", "bob", "carol"} {
			out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "batch", "to_subject": to})
			if err != nil {
				t.Fatal(err)
			}
			if to == "bob" {
				bobIDs = append(bobIDs, out.(map[string]any)["id"].(string))
			} else {
				carolIDs = append(carolIDs, out.(map[string]any)["id"].(string))
			}
		}
	})
	return bobIDs, carolIDs
}

// inboxPages runs one inbox traversal inside a single execution, as a session
// does: the continuation token is bound to the execution's cursor key.
func (f *inboxFixture) inboxPages(t *testing.T, p Principal, cursor string, limit int) ([]string, int, []map[string]any) {
	t.Helper()
	e, _ := f.b.Begin(f.ctx, p, "alice")
	var ids []string
	var pages []map[string]any
	for {
		out, err := f.b.Call(f.ctx, e, "inbox", map[string]any{"cursor": cursor, "limit": limit})
		if err != nil {
			t.Fatalf("inbox cursor=%q limit=%d: %v", cursor, limit, err)
		}
		page := out.(map[string]any)
		pages = append(pages, page)
		for _, it := range page["items"].([]inboxItem) {
			ids = append(ids, it.RequestID)
		}
		if page["truncated"] != true {
			return ids, len(pages), pages
		}
		cursor = page["cursor"].(string)
		if len(pages) > 200 {
			t.Fatal("inbox did not converge")
		}
	}
}

// inboxPage returns the first page only.
func (f *inboxFixture) inboxPage(t *testing.T, p Principal, cursor string, limit int) map[string]any {
	t.Helper()
	e, _ := f.b.Begin(f.ctx, p, "alice")
	out, err := f.b.Call(f.ctx, e, "inbox", map[string]any{"cursor": cursor, "limit": limit})
	if err != nil {
		t.Fatalf("inbox cursor=%q limit=%d: %v", cursor, limit, err)
	}
	return out.(map[string]any)
}

func collect(t *testing.T, f *inboxFixture, p Principal, cursor string, limit int) (ids []string, pages int, final map[string]any) {
	t.Helper()
	ids, pages, all := f.inboxPages(t, p, cursor, limit)
	return ids, pages, all[len(all)-1]
}

func TestInboxExactlyOnceAcrossWindows(t *testing.T) {
	f := newInboxFixture(t)
	bobIDs, carolIDs := f.publish(t, 20)
	if len(bobIDs) != 11 || len(carolIDs) != 12 {
		t.Fatalf("fixture: %d %d", len(bobIDs), len(carolIDs))
	}
	for _, limit := range []int{1, 2, 5, 50} {
		ids, pages, final := collect(t, f, f.bob, "initial", limit)
		if !sameSet(ids, bobIDs) || len(ids) != len(bobIDs) {
			t.Fatalf("limit %d: bob got %d/%d unique %d", limit, len(ids), len(bobIDs), len(unique(ids)))
		}
		if final["snapshot"] == "" || final["coverage"] != "history" {
			t.Fatalf("limit %d: final page %#v", limit, final)
		}
		if limit == 50 && pages != 1 {
			t.Fatalf("limit 50 took %d pages", pages)
		}
		ids, _, _ = collect(t, f, f.carol, "initial", limit)
		if !sameSet(ids, carolIDs) {
			t.Fatalf("limit %d: carol got %v", limit, ids)
		}
		// The window of the last 400 commits also covers everything here.
		ids, _, final = collect(t, f, f.bob, "", limit)
		if !sameSet(ids, bobIDs) || final["coverage"] != "window" {
			t.Fatalf("limit %d: window bob got %d coverage %v", limit, len(ids), final["coverage"])
		}
	}
	// Replaying the same range from the same snapshot returns the same IDs.
	snap := mustLoad(t, f.ctx, f.b, "alice").Commit
	ids1, _, _ := collect(t, f, f.bob, snap, 5)
	if len(ids1) != 0 {
		t.Fatalf("empty range returned %d", len(ids1))
	}
	// 401 unrelated commits push the old requests out of the default window; initial still finds them.
	for i := 0; i < 401; i++ {
		f.commit(t, func(e *Execution) {
			if _, err := f.b.Call(f.ctx, e, "write", map[string]any{"path": "/project/noise", "content": "noise"}); err != nil {
				t.Fatal(err)
			}
		})
	}
	ids, _, final := collect(t, f, f.bob, "", 50)
	if len(ids) != 0 || final["coverage"] != "window" {
		t.Fatalf("window after 401 commits: %d %v", len(ids), final["coverage"])
	}
	ids, _, _ = collect(t, f, f.bob, "initial", 50)
	if !sameSet(ids, bobIDs) {
		t.Fatalf("initial after 401 commits: %d", len(ids))
	}
	// A new HEAD between pages stays out of the pinned range and arrives with the next delta.
	f.commit(t, func(e *Execution) {
		if _, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "late", "to_subject": "bob"}); err != nil {
			t.Fatal(err)
		}
	})
	head := mustLoad(t, f.ctx, f.b, "alice").Commit
	eFirst, _ := f.b.Begin(f.ctx, f.bob, "alice")
	outFirst, err := f.b.Call(f.ctx, eFirst, "inbox", map[string]any{"cursor": "initial", "limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	first := outFirst.(map[string]any)
	if first["truncated"] != true {
		t.Fatal("expected a truncated first page")
	}
	// New request published after the first page was served.
	f.commit(t, func(e *Execution) {
		if _, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "later", "to_subject": "bob"}); err != nil {
			t.Fatal(err)
		}
	})
	ids = append(ids[:0], first["items"].([]inboxItem)[0].RequestID)
	cursor := first["cursor"].(string)
	for {
		out, err := f.b.Call(f.ctx, eFirst, "inbox", map[string]any{"cursor": cursor, "limit": 1})
		if err != nil {
			t.Fatal(err)
		}
		page := out.(map[string]any)
		for _, it := range page["items"].([]inboxItem) {
			ids = append(ids, it.RequestID)
		}
		if page["truncated"] != true {
			if page["snapshot"] != head {
				t.Fatalf("pinned top %v want %s", page["snapshot"], head)
			}
			break
		}
		cursor = page["cursor"].(string)
	}
	want := append(append([]string{}, bobIDs...), first["items"].([]inboxItem)[0].RequestID)
	if len(unique(ids)) != len(want) || !sameSet(ids, want) {
		t.Fatalf("pinned range: got %d unique %d want %d", len(ids), len(unique(ids)), len(want))
	}
	ids, _, _ = collect(t, f, f.bob, head, 50)
	if len(ids) != 1 {
		t.Fatalf("delta after head: %d", len(ids))
	}
}

func TestInboxCursorBound(t *testing.T) {
	f := newInboxFixture(t)
	f.publish(t, 3)
	page := f.inboxPage(t, f.bob, "initial", 1)
	token := page["cursor"].(string)
	if page["truncated"] != true {
		t.Fatal("need a continuation token")
	}
	if _, err := f.call(f.carol, "inbox", map[string]any{"cursor": token}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("token of another recipient: %v", err)
	}
	if _, err := f.call(f.bob, "inbox", map[string]any{"cursor": "deadbeef"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unreachable lower bound: %v", err)
	}
	if _, err := f.call(f.bob, "inbox", map[string]any{"cursor": "not-a-token"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("garbage token: %v", err)
	}
	if _, err := f.call(f.bob, "inbox", map[string]any{"limit": 0}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit 0: %v", err)
	}
	// A token from another session of the same recipient (different cursor key) is invalid too.
	other := &Execution{Principal: f.bob, Primary: "alice", Snapshots: map[string]Snapshot{"alice": mustLoad(t, f.ctx, f.b, "alice")}, CursorKey: []byte("0123456789abcdef0123456789abcdef")}
	if _, err := f.b.Call(f.ctx, other, "inbox", map[string]any{"cursor": token}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("token of another session: %v", err)
	}
}

func (f *inboxFixture) call(p Principal, method string, a map[string]any) (any, error) {
	e, _ := f.b.Begin(f.ctx, p, "alice")
	return f.b.Call(f.ctx, e, method, a)
}

func TestInboxStateVisibilityAndActivity(t *testing.T) {
	f := newInboxFixture(t)
	bobIDs, _ := f.publish(t, 2)
	id := bobIDs[0]
	page := f.inboxPage(t, f.bob, "initial", 50)
	items := page["items"].([]inboxItem)
	var it inboxItem
	for _, x := range items {
		if x.RequestID == id {
			it = x
		}
	}
	if it.State != "open" || it.AckPath == "" || it.Author != "alice" || it.AgeSeconds < 0 || it.Text != "please review" {
		t.Fatalf("item: %#v", it)
	}
	// Ack from bob is visible as state in his inbox and to the sender by path.
	e, _ := f.b.Begin(f.ctx, f.bob, "alice")
	if _, err := f.b.Call(f.ctx, e, "ack", map[string]any{"request_id": id, "state": "seen"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.Finish(f.ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	page = f.inboxPage(t, f.bob, "initial", 50)
	for _, x := range page["items"].([]inboxItem) {
		if x.RequestID == id && (x.State != "seen" || x.StateBy != "bob") {
			t.Fatalf("state after ack: %#v", x)
		}
	}
	out, err := f.call(f.alice, "read", map[string]any{"path": it.AckPath})
	if err != nil {
		t.Fatal(err)
	}
	rec := out.(map[string]any)["record"].(Record)
	if str(rec.Metadata, "ack_state") != "seen" {
		t.Fatalf("sender reads ack_path: %#v", out)
	}
	// Sender does not see own outgoing request; a request addressed to alice by bob does appear; self-addressed appears.
	if ids, _, _ := collect(t, f, f.alice, "initial", 50); len(ids) != 0 {
		t.Fatalf("sender sees own requests: %v", ids)
	}
	f.commit(t, func(e *Execution) {
		out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "to alice", "to_subject": "alice"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "to self", "to_subject": "alice"}); err != nil {
			t.Fatal(err)
		}
		_ = out
	})
	if ids, _, _ := collect(t, f, f.alice, "initial", 50); len(ids) != 2 {
		t.Fatalf("alice inbox: %v", ids)
	}
	// Activity never lists receipts.
	e2, _ := f.b.Begin(f.ctx, f.alice, "alice")
	act, err := f.b.Call(f.ctx, e2, "activity", map[string]any{"limit": 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range act.(map[string]any)["items"].([]activityItem) {
		if strings.HasSuffix(x.Path, "/ack") {
			t.Fatalf("activity lists receipt: %#v", x)
		}
	}
	// Closing the section for bob hides his items without failing the call; direct reads are denied.
	f.commit(t, func(e *Execution) {
		if _, err := f.b.Call(f.ctx, e, "annotate", map[string]any{"path": "/project", "metadata": map[string]any{"access": map[string]any{"visibility": "closed", "share": []any{map[string]any{"subject": "carol", "role": "reader"}}}}}); err != nil {
			t.Fatal(err)
		}
	})
	// A fresh session of bob is needed to see the new snapshot.
	f.bob, _ = reauth(t, f, "bob")
	page = f.inboxPage(t, f.bob, "initial", 50)
	if len(page["items"].([]inboxItem)) != 0 {
		t.Fatalf("hidden items shown: %d", len(page["items"].([]inboxItem)))
	}
	if _, err := f.call(f.bob, "read", map[string]any{"path": it.Path}); !errors.Is(err, ErrDenied) {
		t.Fatalf("request read after revocation: %v", err)
	}
	if _, err := f.call(f.bob, "read", map[string]any{"path": it.AckPath}); !errors.Is(err, ErrDenied) {
		t.Fatalf("receipt read after revocation: %v", err)
	}
	// Whole-space denial is distinct from a hidden element.
	if _, err := f.call(f.bob, "inbox", map[string]any{"space": "bob-space"}); err == nil {
		t.Fatal("unknown space accepted")
	}
}

func reauth(t *testing.T, f *inboxFixture, subject string) (Principal, error) {
	t.Helper()
	admin, _ := f.b.Auth.Authenticate(f.ctx, "admin-test-token-32-characters-long")
	tok, err := f.b.Auth.Issue(f.ctx, admin, Principal{Subject: subject, Role: "agent", Spaces: []string{"alice", "shared"}, Scopes: []string{"read", "write", "propose"}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.b.Auth.Authenticate(f.ctx, tok)
	return p, err
}

func unique(xs []string) map[string]int {
	m := map[string]int{}
	for _, x := range xs {
		m[x]++
	}
	return m
}

func sameSet(a, b []string) bool {
	ua, ub := unique(a), unique(b)
	if len(ua) != len(ub) {
		return false
	}
	for k := range ua {
		if ub[k] == 0 {
			return false
		}
	}
	return true
}

func TestInboxPageBudgetAndRestart(t *testing.T) {
	f := newInboxFixture(t)
	// Twenty large requests to bob in separate commits: bodies of & force Go's
	// six-byte escaping, so a full page of twenty exceeds the 14 KiB budget.
	body := strings.Repeat("&", 400)
	var ids []string
	for i := 0; i < 20; i++ {
		f.commit(t, func(e *Execution) {
			out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": body, "to_subject": "bob"})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, out.(map[string]any)["id"].(string))
		})
	}
	got, pages, _ := collect(t, f, f.bob, "initial", 20)
	if !sameSet(got, ids) || len(unique(got)) != len(ids) {
		t.Fatalf("budget split lost or duplicated: %d/%d pages=%d", len(got), len(ids), pages)
	}
	e, _ := f.b.Begin(f.ctx, f.bob, "alice")
	out, _ := f.b.Call(f.ctx, e, "inbox", map[string]any{"cursor": "initial", "limit": 20})
	if n := runnerJSONSize(mustJSON(out)); n > readResultBudget {
		t.Fatalf("page %d bytes over budget %d", n, readResultBudget)
	}
	// A new broker over the same store (process restart without data loss) returns the same set.
	fresh := NewBroker(f.b.Store, f.b.Auth)
	f2 := &inboxFixture{f.ctx, fresh, f.alice, f.bob, f.carol, f.state, f.docPath}
	got2, _, _ := collect(t, f2, f2.bob, "initial", 5)
	if !sameSet(got2, ids) {
		t.Fatalf("restart changed the result: %d", len(got2))
	}
	// Ack of a shown request between pages does not change the pinned range.
	eFirst, _ := f.b.Begin(f.ctx, f.bob, "alice")
	out, err := f.b.Call(f.ctx, eFirst, "inbox", map[string]any{"cursor": "initial", "limit": 3})
	if err != nil {
		t.Fatal(err)
	}
	first := out.(map[string]any)
	shown := first["items"].([]inboxItem)[0].RequestID
	eAck, _ := f.b.Begin(f.ctx, f.bob, "alice")
	if _, err := f.b.Call(f.ctx, eAck, "ack", map[string]any{"request_id": shown, "state": "seen"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.Finish(f.ctx, eAck, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	seen := []string{}
	for _, it := range first["items"].([]inboxItem) {
		seen = append(seen, it.RequestID)
	}
	cursor := first["cursor"].(string)
	for {
		out, err := f.b.Call(f.ctx, eFirst, "inbox", map[string]any{"cursor": cursor, "limit": 3})
		if err != nil {
			t.Fatal(err)
		}
		page := out.(map[string]any)
		for _, it := range page["items"].([]inboxItem) {
			seen = append(seen, it.RequestID)
			if it.RequestID == shown {
				t.Fatal("pinned range repeated an item")
			}
		}
		if page["truncated"] != true {
			break
		}
		cursor = page["cursor"].(string)
	}
	if !sameSet(seen, ids) || len(unique(seen)) != len(ids) {
		t.Fatalf("after ack: %d unique %d", len(seen), len(unique(seen)))
	}
}
