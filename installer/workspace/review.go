package workspace

import (
	"context"
	"crypto/rand"
	"strings"
)

type ReviewRequest struct {
	Space, Document, Session, Cursor string
	Operation, Revision, ThreadRoot  string
	Text                             string
	StartLine, EndLine               int
}

func (c *Client) StartReview(ctx context.Context, r ReviewRequest) (map[string]any, error) {
	if r.Space == "" || r.Document == "" {
		return nil, ErrInvalid
	}
	page, err := c.call(ctx, "start", map[string]any{"primary_space": r.Space})
	if err != nil {
		return nil, err
	}
	return map[string]any{"session_id": page["session_id"], "snapshot": page["snapshot"]}, nil
}

func (c *Client) Review(ctx context.Context, action string, r ReviewRequest) (map[string]any, error) {
	if r.Space == "" || r.Document == "" || r.Session == "" {
		return nil, ErrInvalid
	}
	session, err := c.call(ctx, "start", map[string]any{"session_id": r.Session, "primary_space": r.Space})
	if err != nil {
		return nil, err
	}
	help, _ := session["help"].(map[string]any)
	if help["primary_space"] != r.Space {
		return nil, ErrInvalid
	}
	input := map[string]any{"document": r.Document}
	call := ""
	switch action {
	case "list":
		input["cursor"] = r.Cursor
		call = `result = camp.review(path, cursor=d["cursor"])`
	case "comment", "reply":
		if r.Operation == "" || strings.TrimSpace(r.Text) == "" || len(r.Text) > 4096 {
			return nil, ErrReviewRejected
		}
		input["text"] = r.Text
		if action == "comment" {
			if r.Revision == "" {
				return nil, ErrInvalid
			}
			input["revision"], input["start"], input["end"] = r.Revision, r.StartLine, r.EndLine
			call = `result = camp.comment(path, d["text"], revision=d["revision"], start_line=d["start"], end_line=d["end"])`
		} else {
			if r.ThreadRoot == "" {
				return nil, ErrInvalid
			}
			input["thread"] = r.ThreadRoot
			call = `result = camp.comment(path, d["text"], thread_root=d["thread"])`
		}
	default:
		return nil, ErrInvalid
	}
	code := dataCode(input) + resolveCode + `
path = resolve(d["document"])
result = {"error": "unresolved_document"}
if path:
    ` + call + "\nresult"
	op := r.Operation
	if action == "list" {
		op = "review-list-" + rand.Text()
	}
	receipt, err := c.runReceipt(ctx, r.Session, op, code)
	if err != nil {
		return nil, err
	}
	if action != "list" && reviewRefused(receipt) {
		return nil, ErrReviewRejected
	}
	out, err := runResult(receipt)
	if err != nil {
		return nil, err
	}
	if out["error"] != nil {
		if action != "list" {
			return nil, ErrReviewRejected
		}
		return nil, ErrDenied
	}
	if action != "list" {
		delete(out, "staged")
		out["status"] = "committed"
	}
	return out, nil
}

// Only terminal receipts that confirm a refusal permit editing a pending post.
// A pending or interrupted operation must be retried with the identical text.
func reviewRefused(receipt map[string]any) bool {
	switch receipt["status"] {
	case "conflict":
		return true
	case "failed":
		switch receipt["error"] {
		case "execution failed", "invalid request", "access denied", "not found", "object not found":
			return true
		}
		return false
	default:
		return false
	}
}
