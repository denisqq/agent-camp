package camp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Inbox walks accepted commits backwards from a fixed top snapshot and returns
// the managed requests addressed to the caller. A page either completes its
// range (snapshot = top, store it as the next cursor) or carries an opaque
// continuation token that pins the space, the recipient, the original lower
// bound, the top, the current commit and the first unprocessed change.
const (
	inboxWindowCommits = 400
	inboxPageCommits   = 400
	inboxPageRevisions = 400
	inboxPageBytes     = 8 << 20
)

type inboxState struct {
	Space    string `json:"space"`
	Subject  string `json:"subject"`
	Lower    string `json:"lower"`
	Top      string `json:"top"`
	Commit   string `json:"commit"`
	Index    int    `json:"index"`
	Window   int    `json:"window"` // remaining commits of the "" window; -1 = unbounded
	OpenOnly bool   `json:"open_only,omitempty"`
}

type inboxItem struct {
	RequestID     string `json:"request_id"`
	Path          string `json:"path"`
	About         string `json:"about"`
	AboutRecord   string `json:"about_record"`
	AboutRevision string `json:"about_revision"`
	ThreadRoot    string `json:"thread_root"`
	StartLine     int    `json:"start_line,omitempty"`
	EndLine       int    `json:"end_line,omitempty"`
	Author        string `json:"author"`
	Created       string `json:"created"`
	Commit        string `json:"commit"`
	Text          string `json:"text"`
	Truncated     bool   `json:"truncated,omitempty"`
	AckPath       string `json:"ack_path"`
	State         string `json:"state"`
	StateBy       string `json:"state_by,omitempty"`
	StateAt       string `json:"state_at,omitempty"`
	AgeSeconds    int64  `json:"age_seconds"`
	Oversize      bool   `json:"oversize,omitempty"`
}

func (b *Broker) inbox(ctx context.Context, e *Execution, space string, a map[string]any) (any, error) {
	if space != e.Primary {
		return nil, ErrDenied
	}
	limit := number(a, "limit", 20)
	if limit < 1 || limit > 50 {
		return nil, ErrInvalid
	}
	snap := e.Snapshots[space]
	st := inboxState{Space: space, Subject: e.Principal.Subject, Top: snap.Commit, Window: -1}
	switch c := str(a, "cursor"); {
	case c == "":
		st.Window = inboxWindowCommits
	case c == "initial":
	default:
		// A continuation token, or a commit ID as the lower bound of a range.
		raw, err := cursor(e, c, true)
		cont := inboxState{}
		if err == nil && json.Unmarshal([]byte(raw), &cont) == nil && cont.Top != "" {
			if cont.Space != space || cont.Subject != e.Principal.Subject || (cont.Commit == "" && cont.Lower == "") {
				return nil, ErrInvalid
			}
			if cont.Commit != "" {
				return b.inboxWalk(ctx, e, cont, limit)
			}
			st = cont
			break
		}
		if !safeID.MatchString(c) {
			return nil, ErrInvalid
		}
		st = inboxState{Space: space, Subject: e.Principal.Subject, Top: snap.Commit, Lower: c, Window: -1}
	}
	return b.inboxWalk(ctx, e, st, limit)
}

func (b *Broker) inboxWalk(ctx context.Context, e *Execution, st inboxState, limit int) (any, error) {
	top, err := b.Store.At(ctx, st.Space, st.Top)
	if err != nil {
		return nil, err
	}
	commit := st.Commit
	if commit == "" {
		commit = st.Top
	}
	items := []inboxItem{}
	// Position of each collected item inside the walk, newest first.
	type position struct {
		commit string
		index  int
	}
	collected := []position{}
	scanned := struct{ commits, revisions, bytes int }{}
	page := func(truncated bool) map[string]any {
		out := make([]inboxItem, len(items))
		for i, it := range items {
			out[len(items)-1-i] = it
		}
		return map[string]any{"items": out, "truncated": truncated, "coverage": st.coverage(),
			"scanned": map[string]int{"commits": scanned.commits, "revisions": scanned.revisions, "bytes": scanned.bytes}}
	}
	if st.Commit == "" && st.Lower != "" && st.Lower == st.Top {
		res := page(false)
		res["snapshot"] = st.Top
		return res, nil
	}
	// stopped closes a truncated page. The page must fit the result budget
	// together with its token: items that do not fit are handed back to the
	// next page by position, never dropped.
	stopped := func(atCommit string, atIndex, window int) (any, error) {
		next := position{atCommit, atIndex}
		for len(items) > 1 && runnerJSONSize(mustJSON(page(true))) > readResultBudget {
			items = items[:len(items)-1]
			next = collected[len(items)]
		}
		if next.commit == "" {
			return nil, errors.New("inbox page exceeds result budget")
		}
		state := inboxState{Space: st.Space, Subject: st.Subject, Lower: st.Lower, Top: st.Top, Commit: next.commit, Index: next.index, Window: window}
		token, err := cursor(e, state.encode(), false)
		if err != nil {
			return nil, err
		}
		res := page(true)
		res["cursor"] = token
		if runnerJSONSize(mustJSON(res)) > readResultBudget {
			if len(items) == 1 {
				items[0].Text, items[0].Truncated, items[0].Oversize = shorten(items[0].Text, 120), true, true
				res = page(true)
				res["cursor"] = token
			}
			if runnerJSONSize(mustJSON(res)) > readResultBudget {
				return nil, errors.New("inbox page exceeds result budget")
			}
		}
		return res, nil
	}
	for {
		snap, err := b.Store.At(ctx, st.Space, commit)
		if err != nil {
			return nil, err
		}
		scanned.commits++
		for i := st.Index; i < len(snap.Changes); i++ {
			if len(items) == limit || scanned.revisions >= inboxPageRevisions || scanned.bytes >= inboxPageBytes {
				return stopped(commit, i, st.Window)
			}
			scanned.revisions++
			rev, err := b.Store.ReadRevision(ctx, st.Space, snap.Changes[i])
			if err != nil {
				return nil, err
			}
			scanned.bytes += len(rev.Content) + len(rev.Path)
			item, ok, err := b.inboxItem(ctx, e, st, top, commit, rev)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			items = append(items, item)
			collected = append(collected, position{commit, i})
			if len(items) > 1 && runnerJSONSize(mustJSON(page(true))) > readResultBudget {
				// This change does not fit: leave it unprocessed for the next page.
				items, collected = items[:len(items)-1], collected[:len(collected)-1]
				return stopped(commit, i, st.Window)
			}
		}
		if st.Window > 0 {
			st.Window--
		}
		if snap.Parent == "" {
			if st.Lower != "" {
				return nil, ErrInvalid // unreachable lower bound
			}
			break
		}
		if snap.Parent == st.Lower || st.Window == 0 {
			break
		}
		commit, st.Index = snap.Parent, 0
	}
	if len(items) > 1 && runnerJSONSize(mustJSON(page(false))) > readResultBudget {
		// The range is complete but the page is too large: split it like any
		// other page; the remainder is re-walked from the first excluded item.
		return stopped("", 0, st.Window)
	}
	if len(items) == 1 && runnerJSONSize(mustJSON(page(false))) > readResultBudget {
		// One element larger than the page: shorten the text and flag it.
		items[0].Text, items[0].Truncated, items[0].Oversize = shorten(items[0].Text, 120), true, true
	}
	res := page(false)
	if runnerJSONSize(mustJSON(res)) > readResultBudget {
		return nil, errors.New("inbox page exceeds result budget")
	}
	res["snapshot"] = st.Top
	return res, nil
}

func (st inboxState) coverage() string {
	switch {
	case st.Window >= 0:
		return "window"
	case st.Lower != "":
		return "range"
	default:
		return "history"
	}
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

func (b *Broker) inboxItem(ctx context.Context, e *Execution, st inboxState, top Snapshot, commit string, rev Revision) (inboxItem, bool, error) {
	if rev.Kind != "message" || !strings.HasPrefix(rev.Path, reviewPrefix) || rev.Metadata["addressed"] != true || str(rev.Metadata, "to_subject") != e.Principal.Subject {
		return inboxItem{}, false, nil
	}
	item, deps, err := b.activityEntry(ctx, e, top, commit, rev)
	if errors.Is(err, ErrDenied) || errors.Is(err, ErrNotFound) {
		return inboxItem{}, false, nil
	}
	if err != nil {
		return inboxItem{}, false, err
	}
	for _, dep := range deps {
		b.depend(e, top, dep)
	}
	rec, err := b.Store.Record(ctx, top, rev.RecordID)
	if err != nil {
		return inboxItem{}, false, err
	}
	text, trimmed := boundReviewText(rev.Content)
	it := inboxItem{RequestID: rec.ID, Path: item.Path, About: str(rev.Metadata, "about"), AboutRecord: str(rev.Metadata, "about_record"),
		AboutRevision: str(rev.Metadata, "about_revision"), ThreadRoot: str(rev.Metadata, "thread_root"),
		StartLine: number(rev.Metadata, "start_line", 0), EndLine: number(rev.Metadata, "end_line", 0), Author: rev.Actor,
		Created: rev.Time.UTC().Format(time.RFC3339Nano), Commit: commit, Text: text, Truncated: trimmed, AckPath: ackPath(rec.Path),
		State: "open", AgeSeconds: int64(time.Since(rev.Time).Seconds())}
	if receipt, err := b.Store.RecordByPath(ctx, top, it.AckPath); err == nil {
		rr, err := b.Store.ReadRevision(ctx, st.Space, receipt.Revision)
		if err != nil {
			return inboxItem{}, false, err
		}
		var body struct{ State, By, At string }
		_ = json.Unmarshal([]byte(rr.Content), &body)
		it.State, it.StateBy, it.StateAt = firstNonEmpty(str(rr.Metadata, "ack_state"), body.State, "open"), body.By, body.At
	} else if !errors.Is(err, ErrNotFound) {
		return inboxItem{}, false, err
	}
	return it, true, nil
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func (st inboxState) encode() string {
	raw, _ := json.Marshal(st)
	return string(raw)
}

func shorten(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
