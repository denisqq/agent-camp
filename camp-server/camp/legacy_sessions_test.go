package camp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// legacySession models a session that ran on a server storing no page
// boundaries: it has executed (row version > 1) and its raw state lacks the
// partial_reads key. The facts are injected into the in-memory store.
func legacySession(t *testing.T, ctx context.Context, svc *Sessions, _ *MemState, p Principal, used bool) string {
	t.Helper()
	state := svc.State.(*MemState) // the principals/sessions store, not the identities store
	view, err := svc.Start(ctx, p, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	if used {
		svc.Executor = receiptProgram(func(ctx context.Context, call Callback) (RunOutput, error) {
			return RunOutput{Value: 1}, nil
		})
		if _, err := svc.Run(ctx, p, RunRequest{SessionID: view.ID, OperationID: ID(), Code: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, facts, _ := state.SessionWithFacts(ctx, view.ID)
	state.SetSessionFacts(view.ID, SessionFacts{Version: facts.Version, HasPartialReads: false})
	return view.ID
}

type legacyFixture struct {
	t     *testing.T
	ctx   context.Context
	b     *Broker
	alice Principal
	bob   Principal
	svc   *Sessions
	state *MemState
	sid   string
	y     Record
}

func newLegacyFixture(t *testing.T) *legacyFixture {
	t.Helper()
	ctx, b, alice, bob, state := addressedFixture(t, "writer")
	e, _ := b.Begin(ctx, alice, "alice")
	if _, err := b.Call(ctx, e, "write", map[string]any{"path": "/project/y", "content": "head\npeer\ntail"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Finish(ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	y, _ := b.Store.RecordByPath(ctx, mustLoad(t, ctx, b, "alice"), "/project/y")
	svc, _ := receiptSession(t, b, bob, nil)
	// receiptSession opened a session already; use a fresh one with facts.
	sid := legacySession(t, ctx, svc, state, bob, true)
	return &legacyFixture{t, ctx, b, alice, bob, svc, state, sid, y}
}

func (f *legacyFixture) run(op string, prog receiptProgram) Receipt {
	f.svc.Executor = prog
	r, err := f.svc.Run(f.ctx, f.bob, RunRequest{SessionID: f.sid, OperationID: op, Code: "run"})
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func fullRead(path, revision string) receiptProgram {
	return func(ctx context.Context, call Callback) (RunOutput, error) {
		pageOf := func(line, off int) (map[string]any, error) {
			a := map[string]any{"path": path, "limit": 1, "start_line": line, "line_offset": off}
			if revision != "" {
				a["revision"] = revision
			}
			out, err := call(ctx, "read", a)
			if err != nil {
				return nil, err
			}
			return out.(map[string]any), nil
		}
		p, err := pageOf(1, 0)
		if err != nil {
			return RunOutput{}, err
		}
		text := p["content"].(string)
		for p["truncated"].(bool) {
			p, err = pageOf(p["next_line"].(int), p["next_offset"].(int))
			if err != nil {
				return RunOutput{}, err
			}
			text += p["content"].(string)
		}
		return RunOutput{Value: text}, nil
	}
}

func writeY(content string) receiptProgram {
	return func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "write", map[string]any{"path": "/project/y", "content": content})
		return RunOutput{}, err
	}
}

func (f *legacyFixture) yText() string {
	return readContent(f.t, f.ctx, f.b, mustLoad(f.t, f.ctx, f.b, "alice"), "/project/y")
}

func TestLegacySessionClassification(t *testing.T) {
	ctx, b, _, bob, _ := addressedFixture(t, "writer")
	svc, _ := receiptSession(t, b, bob, nil)
	state := svc.State.(*MemState)
	// Version 1 without the key: never executed, prior behaviour.
	fresh := legacySession(t, ctx, svc, state, bob, false)
	st, _, _ := svc.load(ctx, bob, fresh)
	if st.LegacyCoverage {
		t.Fatal("unused session classified as legacy")
	}
	// Executed row without the key: legacy.
	used := legacySession(t, ctx, svc, state, bob, true)
	st, _, _ = svc.load(ctx, bob, used)
	if !st.LegacyCoverage {
		t.Fatal("used legacy row not classified")
	}
	// Executed row with the key: new format.
	view, err := svc.Start(ctx, bob, StartRequest{Space: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	st, _, _ = svc.load(ctx, bob, view.ID)
	if st.LegacyCoverage {
		t.Fatal("new session classified as legacy")
	}
	// The flag survives a save by this server even after the key appears.
	st.LegacyCoverage = true
	st.PartialReads = map[string]readCursor{}
	tag, _ := state.SessionWithFactsTag(ctx, view.ID)
	if _, err := state.SaveSession(ctx, &st, tag); err != nil {
		t.Fatal(err)
	}
	state.SetSessionFacts(view.ID, SessionFacts{Version: 5, HasPartialReads: true})
	st, _, _ = svc.load(ctx, bob, view.ID)
	if !st.LegacyCoverage {
		t.Fatal("flag cleared by the first new save")
	}
}

func (m *MemState) SessionWithFactsTag(ctx context.Context, id string) (string, SessionFacts) {
	_, tag, f, _ := m.SessionWithFacts(ctx, id)
	return tag, f
}

func TestLegacyReplacementRequiresFullRead(t *testing.T) {
	f := newLegacyFixture(t)
	before := f.yText()
	// No read on this server: refused before staging, safe text, HEAD unchanged.
	r := f.run("legacy-a", writeY("head\npatched\ntail\nNEW"))
	if r.Status != "failed" {
		t.Fatalf("no read: %+v", r)
	}
	// The refusal carries a safe text at the broker level.
	eb, _ := f.b.Begin(f.ctx, f.bob, "alice")
	eb.legacy = true
	_, err := f.b.Call(f.ctx, eb, "write", map[string]any{"path": "/project/y", "content": "x"})
	if !errors.Is(err, ErrLegacyCoverage) || SafeCallbackError(err) != ErrLegacyCoverage.Error() {
		t.Fatalf("safe text: %v", err)
	}
	if f.yText() != before {
		t.Fatal("replacement published without a full read")
	}
	// Metadata-only update of the same text and a new record are allowed.
	if r := f.run("legacy-meta", func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "write", map[string]any{"path": "/project/y", "content": before, "metadata": map[string]any{"note": "x"}})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("metadata-only update: %+v", r)
	}
	if r := f.run("legacy-new", func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "write", map[string]any{"path": "/project/new", "content": "n"})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("new record: %+v", r)
	}
	// Patch stays available.
	if r := f.run("legacy-patch", func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "head", "new": "patched"})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("patch: %+v", r)
	}
	// A full read of the current revision in a normal run, then a replacement keeps peer.
	if r := f.run("legacy-full", fullRead("/project/y", "")); r.Status != "no_changes" {
		t.Fatalf("full read: %+v", r)
	}
	if r := f.run("legacy-write", writeY(f.yText()+"\nAFTER")); r.Status != "completed" {
		t.Fatalf("write after full read: %+v", r)
	}
	if got := f.yText(); !strings.Contains(got, "peer") || !strings.Contains(got, "AFTER") {
		t.Fatalf("text after replacement: %q", got)
	}
	// Confirmation is per revision: the next replacement needs a new full read.
	if r := f.run("legacy-again", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("write after own replacement must need a new read: %+v", r)
	}
}

func TestLegacySequencesFromReview(t *testing.T) {
	// (a) partial read on the old server, then patch + read R0, then a replacement based on R0: refused, peer intact.
	f := newLegacyFixture(t)
	r0 := f.y.Revision
	if r := f.run("s-a1", fullRead("/project/y", r0)); r.Status != "no_changes" {
		t.Fatalf("read R0: %+v", r)
	}
	if r := f.run("s-a2", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "head", "new": "patched"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "read", map[string]any{"path": "/project/y", "revision": r0, "limit": 1})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("patch + read R0: %+v", r)
	}
	if r := f.run("s-a3", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("replacement based on R0: %+v", r)
	}
	if got := f.yText(); !strings.Contains(got, "peer") || !strings.Contains(got, "patched") {
		t.Fatalf("peer lost: %q", got)
	}
	// (b) partial read after patch keeps the refusal.
	if r := f.run("s-b1", func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "read", map[string]any{"path": "/project/y", "limit": 1})
		return RunOutput{}, err
	}); r.Status != "no_changes" {
		t.Fatalf("partial: %+v", r)
	}
	if r := f.run("s-b2", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("partial read then write: %+v", r)
	}
	// Positive control: read the final revision in full, resume the session, replace with peer kept.
	if r := f.run("s-c1", fullRead("/project/y", "")); r.Status != "no_changes" {
		t.Fatalf("full: %+v", r)
	}
	if r := f.run("s-c2", writeY(f.yText()+"\nKEEP")); r.Status != "completed" {
		t.Fatalf("write after full read in resumed session: %+v", r)
	}
	if got := f.yText(); !strings.Contains(got, "peer") || !strings.Contains(got, "KEEP") {
		t.Fatalf("control: %q", got)
	}
	// (c) patch -> full read -> patch: the confirmation is not carried to the latest edit.
	if r := f.run("s-d1", fullRead("/project/y", "")); r.Status != "no_changes" {
		t.Fatalf("full 2: %+v", r)
	}
	if r := f.run("s-d2", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "patched", "new": "patched2"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "KEEP", "new": "KEEP2"})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("two patches: %+v", r)
	}
	if r := f.run("s-d3", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("confirmation carried over to a later edit: %+v", r)
	}
}

func TestLegacyDryRunAndReplay(t *testing.T) {
	// Dry-run finishing page does not prove coverage; a normal run finishing the chain does.
	f := newLegacyFixture(t)
	page := func(line, off int) receiptProgram {
		return func(ctx context.Context, call Callback) (RunOutput, error) {
			out, err := call(ctx, "read", map[string]any{"path": "/project/y", "limit": 1, "start_line": line, "line_offset": off})
			return RunOutput{Value: out}, err
		}
	}
	if r := f.run("dr-1", page(1, 0)); r.Status != "no_changes" {
		t.Fatalf("page 1: %+v", r)
	}
	// A dry-run page in the middle of the chain resets it: the normal run
	// that finishes the chain earns nothing. Only an unbroken normal chain does.
	f.svc.Executor = page(2, 0)
	if r, err := f.svc.Run(f.ctx, f.bob, RunRequest{SessionID: f.sid, OperationID: "dr-2", DryRun: true, Code: "run"}); err != nil || r.Status != "no_changes" {
		t.Fatalf("dry-run page: %+v %v", r, err)
	}
	f.svc.Executor = nil
	if r := f.run("dr-3", page(3, 0)); r.Status != "no_changes" {
		t.Fatalf("page 3 normal: %+v", r)
	}
	if r := f.run("dr-4", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("a chain with a dry-run page must not prove coverage: %+v", r)
	}
	// The same chain read again entirely in normal runs, across separate runs, proves it.
	if r := f.run("dr-5", page(1, 0)); r.Status != "no_changes" {
		t.Fatalf("restart page 1: %+v", r)
	}
	if r := f.run("dr-6", page(2, 0)); r.Status != "no_changes" {
		t.Fatalf("page 2 normal: %+v", r)
	}
	if r := f.run("dr-7", page(3, 0)); r.Status != "no_changes" {
		t.Fatalf("page 3 normal: %+v", r)
	}
	if r := f.run("dr-8", writeY("edited\ntail")); r.Status != "completed" {
		t.Fatalf("unbroken normal chain should prove coverage: %+v", r)
	}
	// Reverse order: a dry-run that finishes the chain proves nothing.
	h := newLegacyFixture(t)
	if r := h.run("rv-1", page(1, 0)); r.Status != "no_changes" {
		t.Fatalf("rv page 1: %+v", r)
	}
	if r := h.run("rv-2", page(2, 0)); r.Status != "no_changes" {
		t.Fatalf("rv page 2: %+v", r)
	}
	h.svc.Executor = page(3, 0)
	if r, err := h.svc.Run(h.ctx, h.bob, RunRequest{SessionID: h.sid, OperationID: "rv-3", DryRun: true, Code: "run"}); err != nil || r.Status != "no_changes" {
		t.Fatalf("rv dry-run: %+v %v", r, err)
	}
	if r := h.run("rv-4", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("dry-run completion must not prove coverage: %+v", r)
	}
	// Replay of an old partial read never adds confirmation: fresh legacy session.
	g := newLegacyFixture(t)
	first := g.run("rp-1", page(1, 0))
	if first.Status != "no_changes" {
		t.Fatalf("rp page: %+v", first)
	}
	again := g.run("rp-1", page(1, 0))
	if again.Status != first.Status || again.ChangeID != first.ChangeID {
		t.Fatalf("replay changed receipt: %+v vs %+v", again, first)
	}
	if r := g.run("rp-2", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("replay credited a full read: %+v", r)
	}
}

func TestLegacyHistoricalReadConflicts(t *testing.T) {
	f := newLegacyFixture(t)
	r0 := f.y.Revision
	// A peer edit after the legacy session's snapshot: the stored revision moves on.
	e, _ := f.b.Begin(f.ctx, f.alice, "alice")
	if _, err := f.b.Call(f.ctx, e, "patch", map[string]any{"path": "/project/y", "old": "peer", "new": "PEER2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.Finish(f.ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	if r := f.run("h-1", fullRead("/project/y", r0)); r.Status != "no_changes" {
		t.Fatalf("historical read: %+v", r)
	}
	if r := f.run("h-2", writeY("edited\ntail")); r.Status != "conflict" {
		t.Fatalf("historical full read must end in conflict: %+v", r)
	}
	if got := f.yText(); !strings.Contains(got, "PEER2") {
		t.Fatalf("peer edit lost: %q", got)
	}
	// After refresh and a full read of the current text, the replacement is accepted.
	if r := f.run("h-3", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "refresh", nil); err != nil {
			return RunOutput{}, err
		}
		return fullRead("/project/y", "")(ctx, call)
	}); r.Status != "no_changes" {
		t.Fatalf("refresh + full: %+v", r)
	}
	if r := f.run("h-4", writeY(f.yText()+"\nOK")); r.Status != "completed" {
		t.Fatalf("write after refresh and full read: %+v", r)
	}
}

func TestLegacyXYAndUnusedSession(t *testing.T) {
	f := newLegacyFixture(t)
	e, _ := f.b.Begin(f.ctx, f.alice, "alice")
	if _, err := f.b.Call(f.ctx, e, "write", map[string]any{"path": "/project/x", "content": "x1\nx2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.Finish(f.ctx, e, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	if r := f.run("xy-1", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "refresh", nil); err != nil {
			return RunOutput{}, err
		}
		return fullRead("/project/x", "")(ctx, call)
	}); r.Status != "no_changes" {
		t.Fatalf("read X: %+v", r)
	}
	if r := f.run("xy-2", writeY("edited\ntail")); r.Status != "failed" {
		t.Fatalf("reading X must not open Y: %+v", r)
	}
	if !strings.Contains(f.yText(), "peer") {
		t.Fatal("Y changed")
	}
	// Unused legacy row (version 1): the first replacement keeps prior behaviour.
	ctx, b, _, bob, _ := addressedFixture(t, "writer")
	svc, _ := receiptSession(t, b, bob, nil)
	sid := legacySession(t, ctx, svc, nil, bob, false)
	svc.Executor = writeY("edited\ntail")
	r, err := svc.Run(ctx, bob, RunRequest{SessionID: sid, OperationID: ID(), Code: "run"})
	if err != nil || r.Status != "completed" {
		t.Fatalf("unused legacy session: %+v %v", r, err)
	}
}

func TestLegacyStagedParentAndOwnNewRecord(t *testing.T) {
	// patch then replacement in the same run: refused, the parent was never read in full.
	f := newLegacyFixture(t)
	before := f.yText()
	if r := f.run("sp-1", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "head", "new": "patched"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "write", map[string]any{"path": "/project/y", "content": "edited\ntail"})
		return RunOutput{}, err
	}); r.Status != "failed" {
		t.Fatalf("replacement after patch in one run: %+v", r)
	}
	if f.yText() != before {
		t.Fatal("peer lost after in-run patch and replacement")
	}
	// After a full read of the stored revision, patch + replacement in one run is the agent's own text.
	if r := f.run("sp-2", fullRead("/project/y", "")); r.Status != "no_changes" {
		t.Fatalf("full read: %+v", r)
	}
	if r := f.run("sp-3", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "head", "new": "patched"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "write", map[string]any{"path": "/project/y", "content": "patched\npeer\ntail\nOWN"})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("patch + replacement after full read: %+v", r)
	}
	if got := f.yText(); !strings.Contains(got, "peer") || !strings.Contains(got, "OWN") {
		t.Fatalf("text: %q", got)
	}
	// Two writes to one new path in the same run are the agent's own record: allowed in a legacy session.
	if r := f.run("sp-4", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "write", map[string]any{"path": "/project/fresh", "content": "one"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "write", map[string]any{"path": "/project/fresh", "content": "two"})
		return RunOutput{}, err
	}); r.Status != "completed" {
		t.Fatalf("own new record rewritten: %+v", r)
	}
	head := mustLoad(t, f.ctx, f.b, "alice")
	if got := readContent(t, f.ctx, f.b, head, "/project/fresh"); got != "two" {
		t.Fatalf("fresh: %q", got)
	}
}

func TestLegacyStagedReadDoesNotProveParent(t *testing.T) {
	// Sequence from the P1 review: an old stat, then a run with patch and a
	// full read of the staged text, then a new run with patch + replacement.
	// The read of staging proves nothing about the stored parent.
	f := newLegacyFixture(t)
	if r := f.run("pr-0", func(ctx context.Context, call Callback) (RunOutput, error) {
		_, err := call(ctx, "stat", map[string]any{"path": "/project/y"})
		return RunOutput{}, err
	}); r.Status != "no_changes" {
		t.Fatalf("stat: %+v", r)
	}
	if r := f.run("pr-1", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "head", "new": "edited"}); err != nil {
			return RunOutput{}, err
		}
		out, err := call(ctx, "read", map[string]any{"path": "/project/y"})
		if err != nil {
			return RunOutput{}, err
		}
		return RunOutput{Value: out.(map[string]any)["truncated"]}, err
	}); r.Status != "completed" {
		t.Fatalf("patch + read staged: %+v", r)
	}
	if r := f.run("pr-2", func(ctx context.Context, call Callback) (RunOutput, error) {
		if _, err := call(ctx, "patch", map[string]any{"path": "/project/y", "old": "tail", "new": "end"}); err != nil {
			return RunOutput{}, err
		}
		_, err := call(ctx, "write", map[string]any{"path": "/project/y", "content": "head\nnew"})
		return RunOutput{}, err
	}); r.Status != "failed" {
		t.Fatalf("replacement after a read of staging: %+v", r)
	}
	if got := f.yText(); !strings.Contains(got, "peer") || !strings.Contains(got, "edited") {
		t.Fatalf("peer lost: %q", got)
	}
}
