package camp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ackStates = map[string]bool{"seen": true, "accepted": true, "done": true, "declined": true}

// managedRequest reports whether rec is a request created by the server with
// to_subject. Ordinary writes cannot create records under the review prefix,
// so the prefix is the marker of a managed message.
func managedRequest(rec Record, rev Revision) bool {
	return rec.Kind == "message" && strings.HasPrefix(rec.Path, reviewPrefix) && rev.Metadata["addressed"] == true && str(rev.Metadata, "to_subject") != ""
}

// writeAck stages the receipt of a managed request. Only its addressee may
// write it, and only through this path: ordinary write and annotate stay
// forbidden under the review prefix. The receipt is re-validated at Finish.
func (b *Broker) writeAck(ctx context.Context, e *Execution, a map[string]any) (any, error) {
	id, state, note := str(a, "request_id"), str(a, "state"), str(a, "note")
	if !safeID.MatchString(id) || !ackStates[state] || utf8.RuneCountInString(note) > 2000 {
		return nil, ErrInvalid
	}
	snap := e.Snapshots[e.Primary]
	rec, err := b.Store.Record(ctx, snap, id)
	if errors.Is(err, ErrNotFound) {
		// A well-formed ID absent from the session snapshot: unknown, or
		// published after the snapshot. Neither can be told apart here, and
		// neither reveals foreign data, so both get the same neutral hint.
		return nil, ErrRequestUnavailable
	}
	if err != nil {
		return nil, err
	}
	rev, err := b.Store.ReadRevision(ctx, snap.Space.ID, rec.Revision)
	if err != nil {
		return nil, err
	}
	if !managedRequest(rec, rev) || str(rev.Metadata, "to_subject") != e.Principal.Subject {
		return nil, ErrDenied
	}
	path := ackPath(rec.Path)
	body, err := json.Marshal(map[string]string{"state": state, "note": note, "by": e.Principal.Subject, "at": time.Now().UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return nil, err
	}
	receipt := Revision{Path: path, Kind: "ack", Content: string(body), Metadata: map[string]any{
		"request_id": rec.ID, "about": str(rev.Metadata, "about"), "about_record": str(rev.Metadata, "about_record"),
		"about_revision": str(rev.Metadata, "about_revision"), "ack_state": state}}
	if prior, err := b.Store.RecordByPath(ctx, snap, path); err == nil {
		receipt.RecordID, receipt.Parent = prior.ID, prior.Revision
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	} else {
		receipt.RecordID = ID()
	}
	if err := b.allow(ctx, e, e.Primary, path, "write"); err != nil {
		return nil, err
	}
	e.ackPending = &receipt
	err = b.stage(ctx, e, receipt)
	e.ackPending = nil
	if err != nil {
		return nil, err
	}
	e.ackStaged[receipt.RecordID] = e.Staged[receipt.RecordID].ID
	return map[string]any{"request_id": rec.ID, "path": path, "state": state, "revision": e.Staged[receipt.RecordID].ID, "staged": true}, nil
}

// validateAck re-checks a staged receipt at Finish against the current
// rights: the request must still exist, still be addressed to the caller,
// and the caller must still be allowed to write the target.
func (b *Broker) validateAck(ctx context.Context, e *Execution, rev Revision) error {
	if rev.Kind != "ack" || !strings.HasPrefix(rev.Path, reviewPrefix) || !ackStates[str(rev.Metadata, "ack_state")] {
		return ErrDenied
	}
	snap := e.Snapshots[e.Primary]
	rec, err := b.Store.Record(ctx, snap, str(rev.Metadata, "request_id"))
	if err != nil {
		return err
	}
	origin, err := b.Store.ReadRevision(ctx, snap.Space.ID, rec.Revision)
	if err != nil {
		return err
	}
	if !managedRequest(rec, origin) || str(origin.Metadata, "to_subject") != e.Principal.Subject || ackPath(rec.Path) != rev.Path {
		return ErrDenied
	}
	return b.allow(ctx, e, e.Primary, rev.Path, "write")
}

func sameRevision(a, b Revision) bool {
	return a.RecordID == b.RecordID && a.Path == b.Path && a.Kind == b.Kind && a.Content == b.Content && a.Parent == b.Parent && a.Deleted == b.Deleted
}
