package camp

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// Review messages have a stable path under the target record ID. Authorization
// follows that document even when it moves between sections.
const reviewPrefix = "/discussions/review-v1/"

type reviewMessage struct {
	ID         string `json:"id"`
	ThreadRoot string `json:"thread_root"`
	Revision   string `json:"revision"`
	StartLine  int    `json:"start_line,omitempty"`
	EndLine    int    `json:"end_line,omitempty"`
	CreatedAt  string `json:"created_at"`
	Author     string `json:"author"`
	Text       string `json:"text"`
	Truncated  bool   `json:"truncated,omitempty"`
}

func reviewTarget(path string) (string, bool) {
	target, _, _ := strings.Cut(strings.TrimPrefix(path, reviewPrefix), "/")
	return target, strings.HasPrefix(path, reviewPrefix) && safeID.MatchString(target)
}

func (b *Broker) writeReview(ctx context.Context, e *Execution, rec Record, rev Revision, a map[string]any) (any, error) {
	text := str(a, "text")
	toSubject := str(a, "to_subject")
	if strings.TrimSpace(text) == "" || reviewTextSize(text) > 2700 || strings.HasPrefix(rec.Path, reviewPrefix) {
		return nil, ErrInvalid
	}
	// A request has exactly one address: the server-issued subject. The legacy
	// free-text `to` cannot be combined with it.
	if toSubject != "" && str(a, "to") != "" {
		return nil, ErrInvalid
	}
	if toSubject != "" {
		if err := b.validateRecipient(ctx, e, rec, toSubject); err != nil {
			return nil, err
		}
	}
	start, end := number(a, "start_line", 0), number(a, "end_line", 0)
	root := str(a, "thread_root")
	id := ID()
	anchorRevision := rev.ID
	if root == "" {
		if start != 0 || end != 0 {
			if start < 1 || end < start || end > strings.Count(rev.Content, "\n")+1 {
				return nil, ErrInvalid
			}
		}
		root = id
	} else {
		if !safeID.MatchString(root) || start != 0 || end != 0 || str(a, "revision") != "" {
			return nil, ErrInvalid
		}
		parentPath := reviewPrefix + rec.ID + "/" + root
		snap, err := b.snapshot(ctx, e, e.Primary)
		if err != nil {
			return nil, err
		}
		if stored, err := b.Store.Record(ctx, snap, root); err == nil {
			parentPath = stored.Path
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		_, parent, err := b.resolve(ctx, e, e.Primary, parentPath, "")
		if err != nil {
			return nil, err
		}
		parentRoot := str(parent.Metadata, "thread_root")
		if (parentRoot != "" && parentRoot != root) || parent.Kind != "message" ||
			str(parent.Metadata, "about_record") != rec.ID || !strings.HasPrefix(parent.Path, "/discussions/") {
			return nil, ErrInvalid
		}
		anchorRevision = str(parent.Metadata, "about_revision")
		start, end = number(parent.Metadata, "start_line", 0), number(parent.Metadata, "end_line", 0)
	}
	message := Revision{RecordID: id, Path: reviewPrefix + rec.ID + "/" + id, Kind: "message", Content: text,
		Metadata: map[string]any{"about": rec.Path, "about_record": rec.ID, "about_revision": anchorRevision,
			"thread_root": root, "start_line": start, "end_line": end}}
	if toSubject != "" {
		message.Metadata["to_subject"] = toSubject
		message.Metadata["addressed"] = true
	}
	if e.reviewCreates == nil {
		e.reviewCreates = make(map[string]bool)
	}
	e.reviewCreates[id] = true
	if err := b.stage(ctx, e, message); err != nil {
		delete(e.reviewCreates, id)
		return nil, err
	}
	result := map[string]any{"id": id, "thread_root": root, "path": message.Path, "staged": true}
	if toSubject != "" {
		result["ack_path"] = ackPath(message.Path)
	}
	return result, nil
}

// validateRecipient checks that the addressed subject is a registered, active
// agent whose owner is active, and that the space ACL admits that subject to
// read the target. It does not verify the recipient's token, membership or
// delivery: an open ACL admits agents from other spaces too.
func (b *Broker) validateRecipient(ctx context.Context, e *Execution, rec Record, to string) error {
	if to == "system" || !safeID.MatchString(to) || b.Auth.Identities == nil {
		return ErrInvalid
	}
	agent, err := b.Auth.Identities.Agent(ctx, to)
	if err != nil || agent.Status != "active" {
		return ErrInvalid
	}
	owner, err := b.Auth.Identities.User(ctx, agent.OwnerUserID)
	if err != nil || owner.Disabled {
		return ErrInvalid
	}
	snap := e.Snapshots[e.Primary]
	return b.AuthorizePath(ctx, Principal{Subject: to, Role: "writer", Spaces: []string{snap.Space.ID}, Scopes: []string{"read"}}, snap, rec.Path, "read")
}

func (b *Broker) review(ctx context.Context, e *Execution, space string, doc Record, a map[string]any) (any, error) {
	snap, err := b.snapshot(ctx, e, space)
	if err != nil {
		return nil, err
	}
	state, err := cursor(e, str(a, "cursor"), true)
	if err != nil {
		return nil, err
	}
	const pageSize, scanSize = 4, 64
	target := reviewPrefix + doc.ID
	dir, after := target, ""
	if state != "" {
		scope, position, ok := strings.Cut(state, "\n")
		if !ok || scope != space+"/"+doc.ID {
			return nil, ErrInvalid
		}
		dir, after, ok = strings.Cut(position, "\n")
		if !ok || (dir != target && dir != "/discussions") {
			return nil, ErrInvalid
		}
	}

	var records []Record
	var next string
	ready, err := b.Store.hasReviewIndex(ctx, snap)
	if err != nil {
		return nil, err
	}
	if dir == "/discussions" && ready {
		records, next, err = b.Store.indexedLegacyReviews(ctx, snap, doc.ID, after, scanSize)
	} else {
		records, next, err = b.Store.List(ctx, snap, dir, after, scanSize)
	}
	if err != nil {
		return nil, err
	}
	if space == e.Primary {
		merged := make([]Record, 0, len(records))
		for _, record := range records {
			if _, changed := e.Staged[record.ID]; !changed {
				merged = append(merged, record)
			}
		}
		for _, staged := range e.Staged {
			if !staged.Deleted && staged.Path > after && (next == "" || staged.Path <= next) && pathUnder(staged.Path, dir) &&
				staged.Kind == "message" && str(staged.Metadata, "about_record") == doc.ID {
				merged = append(merged, Record{ID: staged.RecordID, Path: staged.Path, Kind: staged.Kind, Metadata: staged.Metadata})
			}
		}
		sort.Slice(merged, func(i, j int) bool { return merged[i].Path < merged[j].Path })
		records = merged
	}
	messages := []reviewMessage{}
	for _, record := range records {
		if dir == "/discussions" && strings.HasPrefix(record.Path, reviewPrefix) {
			continue
		}
		if record.Kind != "message" || str(record.Metadata, "about_record") != doc.ID {
			continue
		}
		if len(messages) == pageSize {
			next = after
			break
		}
		_, rev, err := b.resolve(ctx, e, space, record.Path, "")
		if errors.Is(err, ErrDenied) || errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		after = record.Path
		root := str(rev.Metadata, "thread_root")
		if root == "" {
			root = record.ID
		}
		text, trimmed := boundReviewText(rev.Content)
		messages = append(messages, reviewMessage{ID: record.ID, ThreadRoot: root, Revision: str(rev.Metadata, "about_revision"),
			StartLine: number(rev.Metadata, "start_line", 0), EndLine: number(rev.Metadata, "end_line", 0),
			Author: rev.Actor, CreatedAt: rev.Time.UTC().Format("2006-01-02T15:04:05.000000000Z"), Text: text, Truncated: trimmed})
	}
	// Fill the first page with legacy comments too when the managed prefix
	// is empty. Limit the fallback to one scan window on each call.
	if next == "" && dir == target {
		dir = "/discussions"
		if len(messages) == 0 {
			token, err := cursor(e, space+"/"+doc.ID+"\n"+dir+"\n", false)
			if err != nil {
				return nil, err
			}
			return b.review(ctx, e, space, doc, map[string]any{"cursor": token})
		}
	} else if next == "" {
		return map[string]any{"items": messages, "cursor": "", "snapshot": snap.Commit, "truncated": false,
			"index_state": "authoritative", "coverage": "complete"}, nil
	}
	token, err := cursor(e, space+"/"+doc.ID+"\n"+dir+"\n"+next, false)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": messages, "cursor": token, "snapshot": snap.Commit, "truncated": true,
		"index_state": "authoritative", "coverage": "partial"}, nil
}

func reviewTextSize(text string) int {
	raw, _ := json.Marshal(text)
	return runnerJSONSize(raw)
}

func boundReviewText(text string) (string, bool) {
	const budget = 2700
	if reviewTextSize(text) <= budget {
		return text, false
	}
	end := 0
	for index := range text {
		if index > budget || reviewTextSize(text[:index]) > budget {
			break
		}
		end = index
	}
	return text[:end], true
}

// ackPath is the deterministic path of the receipt of a managed request.
func ackPath(requestPath string) string { return requestPath + "/ack" }
