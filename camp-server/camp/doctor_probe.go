package camp

import (
	"context"
	"regexp"
)

// doctorGuard binds the broker's write probe to a single, unpublished revision.
// It never comes from document metadata or persists in the revision log.
type doctorGuard struct {
	path, recordID, revisionID string
	authorize                  func(context.Context, Snapshot) error
}

func (s *Store) checkDoctorTarget(ctx context.Context, snap Snapshot, g *doctorGuard) error {
	if g == nil || g.authorize == nil {
		return ErrInvalid
	}
	if err := g.authorize(ctx, snap); err != nil {
		return err
	}
	// A moved or deleted path still has a key. Page also distinguishes an
	// absent key from a missing index node, which must fail the probe.
	tree := s.tree(snap.Space.ID)
	for _, index := range [...]struct{ root, key string }{{snap.Paths, g.path}, {snap.Records, g.recordID}} {
		rows, err := tree.Page(ctx, index.root, index.key, "", 1)
		if err != nil {
			return err
		}
		if len(rows) > 0 && rows[0].Key == index.key {
			return ErrConflict
		}
	}
	return nil
}

var doctorProbeID = regexp.MustCompile("^[0-9a-f]{32}$")

// Once a program attempts a probe, only one successful callback may commit.
// Check after execution too, since the program can catch callback errors.
func (e *Execution) invalidProbe() bool {
	return e.probeAttempted && (e.Calls != 1 || e.probe == nil || len(e.Staged) != 1)
}

func (b *Broker) doctorProbe(ctx context.Context, e *Execution, a map[string]any) (any, error) {
	id := str(a, "probe_id")
	if len(a) != 1 || !doctorProbeID.MatchString(id) || len(e.Staged) != 0 {
		return nil, ErrInvalid
	}
	path := "/doctor/installation-check-" + id
	principal := e.Principal
	guard := &doctorGuard{path: path, recordID: ID()}
	guard.authorize = func(ctx context.Context, snap Snapshot) error {
		current, err := b.Auth.Current(ctx, principal)
		if err != nil {
			return err
		}
		if err := b.AuthorizePath(ctx, current, snap, path, "read"); err != nil {
			return err
		}
		return b.AuthorizePath(ctx, current, snap, path, "write")
	}
	// Check current access before revealing whether the path existed at start.
	current, err := b.Store.Load(ctx, e.Primary)
	if err != nil {
		return nil, err
	}
	if err := guard.authorize(ctx, current); err != nil {
		return nil, err
	}
	if err := b.Store.checkDoctorTarget(ctx, e.Snapshots[e.Primary], guard); err != nil {
		return nil, err
	}

	r := Revision{RecordID: guard.recordID, Path: path, Kind: "doctor-probe", Content: "camp doctor " + id}
	if err := b.stage(ctx, e, r); err != nil {
		return nil, err
	}
	r.ID = e.Staged[r.RecordID].ID
	if err := b.deleteDoctorStage(ctx, e, r); err != nil {
		delete(e.Staged, r.RecordID)
		return nil, err
	}
	guard.revisionID = e.Staged[r.RecordID].ID
	e.probe = guard
	return map[string]any{"probe_id": id, "path": path, "space": e.Primary, "checked": true}, nil
}

func (b *Broker) deleteDoctorStage(ctx context.Context, e *Execution, want Revision) error {
	rec, rev, err := b.resolve(ctx, e, e.Primary, want.Path, "")
	if err != nil {
		return err
	}
	if rec.ID != want.RecordID || rev.RecordID != want.RecordID || rev.ID != want.ID || rev.Path != want.Path || rev.Content != want.Content {
		return ErrConflict
	}
	_, err = b.mutate(ctx, e, "delete", rec, rev, nil)
	return err
}
