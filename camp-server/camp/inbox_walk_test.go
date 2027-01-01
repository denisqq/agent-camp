package camp

import (
	"context"
	"errors"
	"github.com/denisqq/agent-camp/camp-server/objectstore"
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

func TestInboxReviewBudgetCases(t *testing.T) {
	f := newInboxFixture(t)
	// One early request, then twenty of 151 x in one Finish; limit 20 and 50.
	var ids []string
	f.commit(t, func(e *Execution) {
		out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "x", "to_subject": "bob"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, out.(map[string]any)["id"].(string))
	})
	f.commit(t, func(e *Execution) {
		for i := 0; i < 20; i++ {
			out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": strings.Repeat("x", 151), "to_subject": "bob"})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, out.(map[string]any)["id"].(string))
		}
	})
	all := ids
	for _, limit := range []int{20, 50} {
		got, _, pages := f.inboxPages(t, f.bob, "initial", limit)
		if len(unique(got)) != 21 || !sameSet(got, all) {
			t.Fatalf("limit %d: got %d unique %d", limit, len(got), len(unique(got)))
		}
		for _, p := range pages {
			if n := runnerJSONSize(mustJSON(p)); n > readResultBudget {
				t.Fatalf("limit %d: page %d over budget", limit, n)
			}
		}
	}
	// Twenty of 155 x in one Finish at limit 20: every page inside the budget, all IDs once.
	f2 := newInboxFixture(t)
	var ids2 []string
	f2.commit(t, func(e *Execution) {
		for i := 0; i < 20; i++ {
			out, err := f2.b.Call(f2.ctx, e, "comment", map[string]any{"path": f2.docPath, "text": strings.Repeat("x", 155), "to_subject": "bob"})
			if err != nil {
				t.Fatal(err)
			}
			ids2 = append(ids2, out.(map[string]any)["id"].(string))
		}
	})
	for _, limit := range []int{6, 20} {
		body := strings.Repeat("x", 1795)
		if limit == 20 {
			body = strings.Repeat("x", 155)
		}
		got, _, pages := f2.inboxPages(t, f2.bob, "initial", limit)
		_ = body
		if len(unique(got)) != 20 {
			t.Fatalf("155x limit %d: got %d unique %d", limit, len(got), len(unique(got)))
		}
		for _, p := range pages {
			if n := runnerJSONSize(mustJSON(p)); n > readResultBudget {
				t.Fatalf("155x limit %d: page %d over budget", limit, n)
			}
		}
	}
	// Six of 1795 x in one Finish at limit 6.
	f3 := newInboxFixture(t)
	f3.commit(t, func(e *Execution) {
		for i := 0; i < 6; i++ {
			if _, err := f3.b.Call(f3.ctx, e, "comment", map[string]any{"path": f3.docPath, "text": strings.Repeat("x", 1795), "to_subject": "bob"}); err != nil {
				t.Fatal(err)
			}
		}
	})
	if got, _, _ := f3.inboxPages(t, f3.bob, "initial", 6); len(unique(got)) != 6 {
		t.Fatalf("1795x: %d", len(unique(got)))
	}
	// Nine unrelated records of 1 MB: a page stops at the byte threshold and the walk still reaches every request.
	f4 := newInboxFixture(t)
	f4.commit(t, func(e *Execution) {
		if _, err := f4.b.Call(f4.ctx, e, "comment", map[string]any{"path": f4.docPath, "text": "early", "to_subject": "bob"}); err != nil {
			t.Fatal(err)
		}
	})
	big := strings.Repeat("x", 1000000)
	for i := 0; i < 9; i++ {
		f4.commit(t, func(e *Execution) {
			if _, err := f4.b.Call(f4.ctx, e, "write", map[string]any{"path": "/project/long", "content": big + string(rune('a'+i))}); err != nil {
				t.Fatal(err)
			}
		})
	}
	e, _ := f4.b.Begin(f4.ctx, f4.bob, "alice")
	out, err := f4.b.Call(f4.ctx, e, "inbox", map[string]any{"cursor": "initial", "limit": 50})
	if err != nil {
		t.Fatal(err)
	}
	page := out.(map[string]any)
	if page["scanned"].(map[string]int)["bytes"] > inboxPageBytes+2*1024*1024 {
		t.Fatalf("page read %d bytes", page["scanned"].(map[string]int)["bytes"])
	}
	got, _, _ := f4.inboxPages(t, f4.bob, "initial", 50)
	if len(unique(got)) != 1 {
		t.Fatalf("long records: %v", got)
	}
}

func TestInboxVisibilityOnCurrentSnapshot(t *testing.T) {
	f := newInboxFixture(t)
	// A second document in another closed section where bob is writer.
	f.commit(t, func(e *Execution) {
		for _, a := range []map[string]any{
			{"path": "/other", "kind": "section", "content": "Other", "metadata": map[string]any{"access": map[string]any{"visibility": "closed", "share": []any{map[string]any{"subject": "bob", "role": "writer"}, map[string]any{"subject": "carol", "role": "reader"}}}}},
			{"path": "/other/plan", "content": "other"},
		} {
			if _, err := f.b.Call(f.ctx, e, "write", a); err != nil {
				t.Fatal(err)
			}
		}
	})
	var both []string
	f.commit(t, func(e *Execution) {
		for _, p := range []string{f.docPath, "/other/plan"} {
			out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": p, "text": "both", "to_subject": "bob"})
			if err != nil {
				t.Fatal(err)
			}
			both = append(both, out.(map[string]any)["id"].(string))
		}
	})
	// A session opened before the revocation.
	old, _ := f.b.Begin(f.ctx, f.bob, "alice")
	if _, err := f.b.Call(f.ctx, old, "inbox", map[string]any{"cursor": "initial"}); err != nil {
		t.Fatal(err)
	}
	f.commit(t, func(e *Execution) {
		if _, err := f.b.Call(f.ctx, e, "annotate", map[string]any{"path": "/project", "metadata": map[string]any{"access": map[string]any{"visibility": "closed", "share": []any{map[string]any{"subject": "carol", "role": "reader"}}}}}); err != nil {
			t.Fatal(err)
		}
	})
	// A new operation in the old session filters by current rights instead of denying the whole call.
	out, err := f.b.Call(f.ctx, old, "inbox", map[string]any{"cursor": "initial"})
	if err != nil {
		t.Fatalf("old session after revocation: %v", err)
	}
	got := idsOf(out.(map[string]any)["items"].([]inboxItem))
	if len(got) != 1 || got[0] != both[1] {
		t.Fatalf("old session: %v want %s", got, both[1])
	}
	// Continuing a page from the old session with a refreshed snapshot keeps top and shows the accessible one.
	out, err = f.b.Call(f.ctx, old, "refresh", nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err = f.b.Call(f.ctx, old, "inbox", map[string]any{"cursor": "initial"})
	if err != nil || len(idsOf(out.(map[string]any)["items"].([]inboxItem))) != 1 {
		t.Fatalf("after refresh: %v %v", out, err)
	}
	// A fresh session sees the same.
	fresh, _ := f.b.Begin(f.ctx, f.bob, "alice")
	out, _ = f.b.Call(f.ctx, fresh, "inbox", map[string]any{"cursor": "initial"})
	if got := idsOf(out.(map[string]any)["items"].([]inboxItem)); len(got) != 1 || got[0] != both[1] {
		t.Fatalf("fresh session: %v", got)
	}
	// Path in the item is the request's own path; reading it works while access remains.
	e, _ := f.b.Begin(f.ctx, f.bob, "alice")
	out, _ = f.b.Call(f.ctx, e, "inbox", map[string]any{"cursor": "initial"})
	it := out.(map[string]any)["items"].([]inboxItem)[0]
	if !strings.HasPrefix(it.Path, reviewPrefix) || it.AckPath != it.Path+"/ack" {
		t.Fatalf("item path: %#v", it)
	}
	if _, err := f.b.Call(f.ctx, e, "read", map[string]any{"path": it.Path}); err != nil {
		t.Fatalf("read request by path: %v", err)
	}
}

func idsOf(items []inboxItem) []string {
	var ids []string
	for _, it := range items {
		ids = append(ids, it.RequestID)
	}
	return ids
}

func TestActivityKeepsUserAckRecords(t *testing.T) {
	f := newInboxFixture(t)
	f.commit(t, func(e *Execution) {
		if _, err := f.b.Call(f.ctx, e, "write", map[string]any{"path": "/project/local", "content": "a", "kind": "ack"}); err != nil {
			t.Fatal(err)
		}
	})
	e, _ := f.b.Begin(f.ctx, f.alice, "alice")
	out, err := f.b.Call(f.ctx, e, "activity", map[string]any{"limit": 50})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range out.(map[string]any)["items"].([]activityItem) {
		if x.Path == "/project/local" {
			found = true
		}
	}
	if !found {
		t.Fatal("user ack-kind record hidden from activity")
	}
}

func TestInboxClosingPageWithSnapshotAndRawBytes(t *testing.T) {
	// 19 requests of 109 x in one Finish from a base; limit 20: the closing
	// page must fit together with its snapshot, or hand the last item back.
	for _, tc := range []struct {
		n, size, limit int
	}{{19, 109, 20}, {20, 72, 50}} {
		f := newInboxFixture(t)
		base := mustLoad(t, f.ctx, f.b, "alice").Commit
		var ids []string
		f.commit(t, func(e *Execution) {
			for i := 0; i < tc.n; i++ {
				out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": strings.Repeat("x", tc.size), "to_subject": "bob"})
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, out.(map[string]any)["id"].(string))
			}
		})
		got, _, pages := f.inboxPages(t, f.bob, base, tc.limit)
		if len(unique(got)) != tc.n || !sameSet(got, ids) {
			t.Fatalf("%dx%d limit %d: got %d unique %d", tc.n, tc.size, tc.limit, len(got), len(unique(got)))
		}
		for i, p := range pages {
			if n := runnerJSONSize(mustJSON(p)); n > readResultBudget {
				t.Fatalf("%dx%d limit %d: page %d is %d bytes", tc.n, tc.size, tc.limit, i, n)
			}
		}
		if pages[len(pages)-1]["snapshot"] != mustLoad(t, f.ctx, f.b, "alice").Commit {
			t.Fatalf("%dx%d limit %d: closing page has no snapshot", tc.n, tc.size, tc.limit)
		}
	}
	// Raw bytes: three 800k '&' revisions are 4.8 MB each as stored JSON; the
	// page stops after the second one and the walk still completes.
	f := newInboxFixture(t)
	base := mustLoad(t, f.ctx, f.b, "alice").Commit
	for i := 0; i < 3; i++ {
		f.commit(t, func(e *Execution) {
			if _, err := f.b.Call(f.ctx, e, "write", map[string]any{"path": "/project/long", "content": strings.Repeat("&", 800000)}); err != nil {
				t.Fatal(err)
			}
		})
	}
	e, _ := f.b.Begin(f.ctx, f.bob, "alice")
	out, err := f.b.Call(f.ctx, e, "inbox", map[string]any{"cursor": base, "limit": 50})
	if err != nil {
		t.Fatal(err)
	}
	page := out.(map[string]any)
	if s := page["scanned"].(map[string]int); s["revisions"] > 2 || s["bytes"] <= inboxPageBytes {
		t.Fatalf("raw bytes: scanned %v want stop after the second object", s)
	}
}

func TestInboxWindowClosingWithoutEmptyPage(t *testing.T) {
	// 400 commits with one small revision each, a few addressed to bob: the
	// window completes in one page; the explicit bound before 401 commits
	// needs a second call because the range exceeds the per-page commit cap.
	for _, tc := range []struct {
		commits, requests int
		cursor            string
		wantPages         int
	}{
		{400, 3, "", 1},      // window of the last 400 commits
		{401, 3, "bound", 2}, // explicit lower bound before 401 commits
	} {
		f := newInboxFixture(t)
		base := mustLoad(t, f.ctx, f.b, "alice").Commit
		var ids []string
		for i := 0; i < tc.commits; i++ {
			f.commit(t, func(e *Execution) { // one revision per commit
				if i%137 == 0 && len(ids) < tc.requests {
					out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": "r", "to_subject": "bob"})
					if err != nil {
						t.Fatal(err)
					}
					ids = append(ids, out.(map[string]any)["id"].(string))
				} else if _, err := f.b.Call(f.ctx, e, "write", map[string]any{"path": "/project/noise", "content": "n"}); err != nil {
					t.Fatal(err)
				}
			})
		}
		cursor := tc.cursor
		if tc.cursor == "bound" {
			cursor = base
		}
		got, pages, all := f.inboxPages(t, f.bob, cursor, 50)
		if len(unique(got)) != len(ids) || !sameSet(got, ids) {
			t.Fatalf("%d commits: got %d unique %d want %d", tc.commits, len(got), len(unique(got)), len(ids))
		}
		if pages != tc.wantPages {
			t.Fatalf("%d commits cursor=%q: %d pages, want %d", tc.commits, tc.cursor, pages, tc.wantPages)
		}
		last := all[len(all)-1]
		if last["snapshot"] == "" || last["truncated"] != false {
			t.Fatalf("%d commits: closing page %#v", tc.commits, last)
		}
	}
	// Mid-commit threshold, deterministic: five requests in one Finish with
	// limit=2 split into pages; every id exactly once and the closing page
	// carries the top commit as snapshot.
	f := newInboxFixture(t)
	var ids []string
	f.commit(t, func(e *Execution) {
		for i := 0; i < 5; i++ {
			out, err := f.b.Call(f.ctx, e, "comment", map[string]any{"path": f.docPath, "text": strings.Repeat("x", 1500), "to_subject": "bob"})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, out.(map[string]any)["id"].(string))
		}
	})
	top := mustLoad(t, f.ctx, f.b, "alice").Commit
	got, pages, all := f.inboxPages(t, f.bob, "initial", 2)
	if pages != 3 || len(got) != 5 || len(unique(got)) != 5 || !sameSet(got, ids) {
		t.Fatalf("mid-commit: pages=%d got=%d unique=%d", pages, len(got), len(unique(got)))
	}
	for i, pg := range all {
		if i < len(all)-1 && (pg["truncated"] != true || pg["snapshot"] != nil) {
			t.Fatalf("page %d: truncated=%v snapshot=%v", i, pg["truncated"], pg["snapshot"])
		}
		if n := runnerJSONSize(mustJSON(pg)); n > readResultBudget {
			t.Fatalf("page %d over budget: %d", i, n)
		}
	}
	if last := all[len(all)-1]; last["snapshot"] != top {
		t.Fatalf("closing snapshot %v want %s", last["snapshot"], top)
	}
	// Unreachable lower bound: exactly 400 parent transitions from HEAD to an
	// empty root; the cap hands over the root, which must not close the range.
	g := newInboxFixture(t)
	snap := mustLoad(t, g.ctx, g.b, "alice")
	transitions := 0
	for c := snap; ; {
		if c.Parent == "" {
			break
		}
		transitions++
		c, _ = g.b.Store.At(g.ctx, "alice", c.Parent)
	}
	for ; transitions < 400; transitions++ {
		out, err := g.b.Store.Commit(g.ctx, snap, nil, ID(), Receipt{}, &snap.Space)
		if err != nil {
			t.Fatal(err)
		}
		snap = out
	}
	e, _ := g.b.Begin(g.ctx, g.bob, "alice")
	first, err := g.b.Call(g.ctx, e, "inbox", map[string]any{"cursor": "deadbeef-0000-4000-8000-000000000000", "limit": 50})
	if err != nil {
		t.Fatal(err)
	}
	page := first.(map[string]any)
	if page["truncated"] != true || page["snapshot"] != nil {
		t.Fatalf("first page must not close an unreachable range: %#v", page)
	}
	if _, err := g.b.Call(g.ctx, e, "inbox", map[string]any{"cursor": page["cursor"], "limit": 50}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unreachable lower bound: %v", err)
	}
}

type countingObjects struct {
	objectstore.Store
	commitGets map[string]int
}

func (c *countingObjects) Get(ctx context.Context, key string) ([]byte, string, error) {
	if strings.Contains(key, "/commits/") {
		c.commitGets[key]++
	}
	return c.Store.Get(ctx, key)
}

func TestInboxPageReadsAtMostInboxPageCommits(t *testing.T) {
	f := newInboxFixture(t)
	counter := &countingObjects{Store: f.b.Store.Objects, commitGets: map[string]int{}}
	store := *f.b.Store
	store.Objects = counter
	cached := NewBroker(&store, f.b.Auth).withReadCache()
	// 401 commits without revisions on top of the fixture.
	for i := 0; i < 401; i++ {
		g := &inboxFixture{f.ctx, &Broker{Store: f.b.Store, Auth: f.b.Auth}, f.alice, f.bob, f.carol, f.state, f.docPath}
		g.commit(t, func(e *Execution) {})
	}
	e, _ := cached.Begin(f.ctx, f.bob, "alice")
	out, err := cached.Call(f.ctx, e, "inbox", map[string]any{"cursor": "initial", "limit": 50})
	if err != nil {
		t.Fatal(err)
	}
	page := out.(map[string]any)
	if n := len(counter.commitGets); n > inboxPageCommits || n != page["scanned"].(map[string]int)["commits"] {
		t.Fatalf("page read %d commit objects, reported %v", n, page["scanned"])
	}
}
