package camp

import (
	"context"
	"encoding/json"
	"errors"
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
	if strings.TrimSpace(text) == "" || reviewTextSize(text) > 2700 || strings.HasPrefix(rec.Path, reviewPrefix) {
		return nil, ErrInvalid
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
	if e.reviewCreates == nil {
		e.reviewCreates = make(map[string]bool)
	}
	e.reviewCreates[id] = true
	if err := b.stage(ctx, e, message); err != nil {
		delete(e.reviewCreates, id)
		return nil, err
	}
	return map[string]any{"id": id, "thread_root": root, "path": message.Path, "staged": true}, nil
}

func (b *Broker) review(ctx context.Context, e *Execution, space string, doc Record, a map[string]any) (any, error) {
	page, err := b.list(ctx, e, space, map[string]any{
		"path": "/discussions", "kind": "message", "metadata": map[string]any{"about_record": doc.ID},
		"cursor": str(a, "cursor"), "limit": 4,
	})
	if err != nil {
		return nil, err
	}
	result := page.(map[string]any)
	messages := []reviewMessage{}
	for _, record := range result["items"].([]Record) {
		_, rev, err := b.resolve(ctx, e, space, record.Path, "")
		if err != nil {
			return nil, err
		}
		root := str(rev.Metadata, "thread_root")
		if root == "" {
			root = record.ID
		}
		text, trimmed := boundReviewText(rev.Content)
		messages = append(messages, reviewMessage{ID: record.ID, ThreadRoot: root, Revision: str(rev.Metadata, "about_revision"),
			StartLine: number(rev.Metadata, "start_line", 0), EndLine: number(rev.Metadata, "end_line", 0),
			Author: rev.Actor, Text: text, Truncated: trimmed})
	}
	result["items"] = messages
	result["coverage"] = "complete"
	if result["cursor"] != "" {
		result["coverage"] = "partial"
	}
	return result, nil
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
