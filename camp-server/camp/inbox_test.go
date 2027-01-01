package camp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// addressedFixture registers agents bob and carol in an identity store and
// gives bob the role on /project (workspace helper). carol has no access.
func addressedFixture(t *testing.T, role string) (context.Context, *Broker, Principal, Principal, *MemState) {
	t.Helper()
	b, alice, bob := workspace(t, role)
	state := NewMemState()
	b.Auth.Identities = state
	ctx := context.Background()
	if err := state.CreateUser(ctx, User{ID: "user-1", DisplayName: "Owner"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"bob", "carol"} {
		if err := state.CreateAgent(ctx, Agent{ID: id, OwnerUserID: "user-1", Status: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, b, alice, bob, state
}

func TestRequestRequiresRegisteredRecipient(t *testing.T) {
	ctx, b, alice, _, state := addressedFixture(t, "writer")
	doc, err := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	if err != nil {
		t.Fatal(err)
	}
	call := func(p Principal, extra map[string]any) (map[string]any, *Execution, error) {
		e, _ := b.Begin(ctx, p, "alice")
		a := map[string]any{"path": doc.Path, "text": "please review", "to_subject": "bob"}
		for k, v := range extra {
			a[k] = v
		}
		out, err := b.Call(ctx, e, "comment", a)
		var m map[string]any
		if out != nil {
			m, _ = out.(map[string]any)
		}
		return m, e, err
	}
	// No identity store: addressing is unavailable.
	saved := b.Auth.Identities
	b.Auth.Identities = nil
	if _, e, err := call(alice, nil); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("nil identities: err=%v staged=%d", err, len(e.Staged))
	}
	b.Auth.Identities = saved
	if _, e, err := call(alice, map[string]any{"to_subject": "ghost"}); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("unknown recipient: err=%v staged=%d", err, len(e.Staged))
	}
	if _, e, err := call(alice, map[string]any{"to": "bob"}); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("two address fields: err=%v staged=%d", err, len(e.Staged))
	}
	if _, e, err := call(alice, map[string]any{"to_subject": "system"}); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("system recipient: err=%v", err)
	}
	if _, e, err := call(alice, map[string]any{"to_subject": "bad id!"}); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("malformed id: err=%v", err)
	}
	// Disabled owner and revoked agent are refused before staging.
	u, _ := state.User(ctx, "user-1")
	u.Disabled = true
	if err := state.SaveUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, e, err := call(alice, nil); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("disabled owner: err=%v staged=%d", err, len(e.Staged))
	}
	u.Disabled = false
	_ = state.SaveUser(ctx, u)
	a, _ := state.Agent(ctx, "bob")
	a.Status = "revoked"
	_ = state.SaveAgent(ctx, a)
	if _, e, err := call(alice, nil); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
		t.Fatalf("revoked agent: err=%v staged=%d", err, len(e.Staged))
	}
	a.Status = "active"
	_ = state.SaveAgent(ctx, a)
	if _, e, err := call(alice, nil); err != nil || len(e.Staged) != 1 {
		t.Fatalf("active agent: err=%v staged=%d", err, len(e.Staged))
	}
}

func TestRequestTargetACLBySubject(t *testing.T) {
	ctx, b, alice, _, _ := addressedFixture(t, "writer")
	snap := mustLoad(t, ctx, b, "alice")
	e, _ := b.Begin(ctx, alice, "alice")
	for _, a := range []map[string]any{
		{"path": "/open", "kind": "section", "content": "Open", "metadata": map[string]any{"access": map[string]any{"visibility": "open"}}},
		{"path": "/open/note", "content": "open note"},
		{"path": "/ext", "kind": "section", "content": "Ext", "metadata": map[string]any{"access": map[string]any{"visibility": "closed", "share": []any{map[string]any{"subject": "carol", "role": "reader"}}}}},
		{"path": "/ext/note", "content": "ext note"},
	} {
		if _, err := b.Call(ctx, e, "write", a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	_ = snap
	try := func(path, to string) (map[string]any, error) {
		e, _ := b.Begin(ctx, alice, "alice")
		out, err := b.Call(ctx, e, "comment", map[string]any{"path": path, "text": "please review", "to_subject": to})
		if err == nil {
			_, err = b.Finish(ctx, e, ID(), Receipt{})
		}
		var m map[string]any
		if out != nil {
			m, _ = out.(map[string]any)
		}
		return m, err
	}
	// Registered recipient with a share on the target's section.
	out, err := try("/project/plan", "bob")
	if err != nil {
		t.Fatal(err)
	}
	path := out["path"].(string)
	if !strings.HasPrefix(path, reviewPrefix) || out["ack_path"] != path+"/ack" {
		t.Fatalf("managed path missing: %#v", out)
	}
	head := mustLoad(t, ctx, b, "alice")
	rec, rev := mustRead(t, ctx, b, head, path)
	if rev.Kind != "message" || str(rev.Metadata, "to_subject") != "bob" || rev.Metadata["addressed"] != true || rec.ID != out["id"] {
		t.Fatalf("metadata: %#v", rev.Metadata)
	}
	// Registered recipient without access to a closed target.
	if _, err := try("/project/plan", "carol"); !errors.Is(err, ErrDenied) {
		t.Fatalf("closed target for carol: %v", err)
	}
	// Closed section with an explicit reader share for the external subject: accepted (boundary §3).
	if _, err := try("/ext/note", "carol"); err != nil {
		t.Fatalf("explicit reader share: %v", err)
	}
	// Open ACL admits a recipient from another space: documented boundary.
	if _, err := try("/open/note", "carol"); err != nil {
		t.Fatalf("open acl: %v", err)
	}
	// Nothing was staged on refusals: only three requests exist.
	head = mustLoad(t, ctx, b, "alice")
	count := 0
	for _, p := range []string{"/project/plan", "/ext/note", "/open/note"} {
		rec, err := b.Store.RecordByPath(ctx, head, p)
		if err != nil {
			t.Fatal(err)
		}
		records, _, err := b.Store.List(ctx, head, reviewPrefix+rec.ID, "", 100)
		if err != nil {
			t.Fatal(err)
		}
		count += len(records)
	}
	if count != 3 {
		t.Fatalf("messages: %d", count)
	}
}

func TestRequestRouteAndCompatibility(t *testing.T) {
	ctx, b, alice, bob, _ := addressedFixture(t, "writer")
	doc, err := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/plan")
	if err != nil {
		t.Fatal(err)
	}
	comment := func(p Principal, a map[string]any) (map[string]any, error) {
		e, _ := b.Begin(ctx, p, "alice")
		base := map[string]any{"path": doc.Path, "text": "body"}
		for k, v := range a {
			base[k] = v
		}
		out, err := b.Call(ctx, e, "comment", base)
		if err != nil {
			return nil, err
		}
		if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
			return nil, err
		}
		return out.(map[string]any), nil
	}
	root, err := comment(alice, map[string]any{"to_subject": "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(root["path"].(string), reviewPrefix) {
		t.Fatalf("unanchored to_subject took the legacy route: %#v", root)
	}
	reply, err := comment(bob, map[string]any{"to_subject": "alice", "thread_root": root["id"]})
	if err == nil {
		t.Fatal("alice is not a registered agent; reply should be refused")
	}
	// Register alice as an agent so a reply in the thread can be addressed to her.
	if err := b.Auth.Identities.CreateAgent(ctx, Agent{ID: "alice", OwnerUserID: "user-1", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	reply, err = comment(bob, map[string]any{"to_subject": "alice", "thread_root": root["id"]})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(reply["path"].(string), reviewPrefix) || reply["thread_root"] != root["id"] || reply["ack_path"] != reply["path"].(string)+"/ack" {
		t.Fatalf("reply route: %#v", reply)
	}
	// Legacy free-text to with an anchor is not promoted into the anchored message metadata.
	legacy, err := comment(alice, map[string]any{"to": "bob", "revision": doc.Revision})
	if err != nil {
		t.Fatal(err)
	}
	head := mustLoad(t, ctx, b, "alice")
	_, rev := mustRead(t, ctx, b, head, legacy["path"].(string))
	if _, ok := rev.Metadata["to"]; ok {
		t.Fatalf("legacy to leaked into anchored metadata: %#v", rev.Metadata)
	}
	// Legacy to without an anchor keeps the plain comment route and its rules.
	plain, err := comment(alice, map[string]any{"to": "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(plain["path"].(string), reviewPrefix) {
		t.Fatalf("plain comment moved under managed prefix: %#v", plain)
	}
	// Recipient with propose on the target but no write on /discussions: managed route passes, legacy route is refused.
	e, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": "/discussions", "kind": "section", "content": "Discussions", "metadata": map[string]any{"access": map[string]any{"visibility": "closed"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	// bob's own subject is a registered agent now; alice addresses bob.
	if _, err := comment(bob, map[string]any{"to_subject": "alice"}); err != nil {
		t.Fatalf("managed route needs no /discussions write: %v", err)
	}
	if _, err := comment(bob, map[string]any{"to": "alice"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("legacy route should still need /discussions write: %v", err)
	}
	_ = time.Now
}

func mustLoad(t *testing.T, ctx context.Context, b *Broker, space string) Snapshot {
	t.Helper()
	snap, err := b.Store.Load(ctx, space)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func mustRead(t *testing.T, ctx context.Context, b *Broker, snap Snapshot, path string) (Record, Revision) {
	t.Helper()
	rec, err := b.Store.RecordByPath(ctx, snap, path)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := b.Store.ReadRevision(ctx, snap.Space.ID, rec.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return rec, rev
}
