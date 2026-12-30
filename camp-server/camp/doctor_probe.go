package camp

import "context"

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
