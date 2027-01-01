package camp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type activityItem struct {
	Commit     string    `json:"commit"`
	Revision   string    `json:"revision"`
	DocumentID string    `json:"document_id,omitempty"`
	Path       string    `json:"path"`
	Action     string    `json:"action"`
	Actor      string    `json:"actor"`
	Time       time.Time `json:"time"`
}

func (b *Broker) activity(ctx context.Context, e *Execution, space string, limit int) (any, error) {
	if limit < 1 || limit > 50 {
		return nil, ErrInvalid
	}
	snap, err := b.snapshot(ctx, e, space)
	if err != nil {
		return nil, err
	}
	current, err := b.Store.Load(ctx, space)
	if err != nil {
		return nil, err
	}
	items := []activityItem{}
	page := func(truncated bool) map[string]any {
		return map[string]any{"items": items, "snapshot": snap.Commit, "truncated": truncated}
	}
	// Bound work even if the caller cannot see anything in the recent commits.
	const scanLimit = 200
	scanned := 0
	for commit, visited := snap, 0; ; visited++ {
		for _, id := range commit.Changes {
			if len(items) == limit || scanned == scanLimit {
				return page(true), nil
			}
			scanned++
			rev, err := b.Store.ReadRevision(ctx, space, id)
			if err != nil {
				return nil, err
			}
			if rev.Kind == "ack" && strings.HasPrefix(rev.Path, reviewPrefix) {
				// Managed receipts are server bookkeeping, not workspace events.
				continue
			}
			item, deps, err := b.activityEntry(ctx, e, current, commit.Commit, rev)
			if errors.Is(err, ErrDenied) || errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			items = append(items, item)
			raw, err := json.Marshal(page(false))
			if err != nil {
				return nil, err
			}
			if runnerJSONSize(raw) > readResultBudget {
				items = items[:len(items)-1]
				return page(true), nil
			}
			for _, dep := range deps {
				b.depend(e, current, dep)
			}
		}
		if commit.Parent == "" {
			return page(false), nil
		}
		if visited+1 == scanLimit || len(items) == limit {
			return page(true), nil
		}
		commit, err = b.Store.At(ctx, space, commit.Parent)
		if err != nil {
			return nil, err
		}
	}
}

// Use current visibility for both the historical path and the record's latest
// path. Review metadata also depends on the target and its anchored revision.
func (b *Broker) activityEntry(ctx context.Context, e *Execution, current Snapshot, commit string, rev Revision) (activityItem, []Record, error) {
	item := activityItem{Commit: commit, Revision: rev.ID, Path: rev.Path, Actor: rev.Actor, Time: rev.Time}
	latest, err := b.activityAccess(ctx, e, current, rev)
	if err != nil {
		return item, nil, err
	}
	deps := []Record{{ID: rev.RecordID, Revision: rev.ID, Path: rev.Path, Deleted: latest.Deleted}}
	if rev.Path != latest.Path {
		deps = append(deps, Record{ID: rev.RecordID, Revision: rev.ID, Path: latest.Path, Deleted: latest.Deleted})
	}
	item.Path = latest.Path
	if !latest.Deleted {
		item.DocumentID = latest.ID
	}

	target := str(rev.Metadata, "about_record")
	if anchored, protected := reviewTarget(rev.Path); protected && anchored != target {
		return item, nil, ErrDenied
	}
	switch {
	case rev.Kind == "message" && target != "":
		anchor, err := b.Store.ReadRevision(ctx, current.Space.ID, str(rev.Metadata, "about_revision"))
		if err != nil {
			if errors.Is(err, ErrInvalid) {
				return item, nil, ErrDenied
			}
			return item, nil, err
		}
		if anchor.RecordID != target {
			return item, nil, ErrDenied
		}
		doc, err := b.activityAccess(ctx, e, current, anchor)
		if err != nil || doc.Deleted {
			if err == nil {
				err = ErrDenied
			}
			return item, nil, err
		}
		deps = append(deps, Record{ID: doc.ID, Path: doc.Path, Revision: anchor.ID})
		item.DocumentID, item.Path = doc.ID, doc.Path
		item.Action = "commented"
		if root := str(rev.Metadata, "thread_root"); root != "" && root != rev.RecordID {
			item.Action = "replied"
		}
		if rev.Deleted {
			item.Action = "deleted"
		}
	case rev.Deleted:
		item.Action = "deleted"
	case rev.Parent == "":
		item.Action = "created"
	default:
		item.Action = "updated"
		parent, err := b.Store.ReadRevision(ctx, current.Space.ID, rev.Parent)
		if err != nil {
			return item, nil, err
		}
		if parent.Path != rev.Path {
			item.Action = "moved"
		} else if parent.Deleted {
			item.Action = "restored"
		}
	}
	return item, deps, nil
}

func (b *Broker) activityAccess(ctx context.Context, e *Execution, current Snapshot, rev Revision) (Record, error) {
	record, err := b.Store.Record(ctx, current, rev.RecordID)
	if err != nil {
		return record, err
	}
	if err = b.AuthorizePath(ctx, e.Principal, current, rev.Path, "read"); err != nil {
		return record, err
	}
	if rev.Path != record.Path {
		if err = b.AuthorizePath(ctx, e.Principal, current, record.Path, "read"); err != nil {
			return record, err
		}
	}
	return record, b.CheckSources(ctx, rev.Sources)
}
