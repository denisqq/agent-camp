package camp

import "maps"

// sessionReads holds the last explicit primary-space read of each record.
// Unlike execution dependencies it does not include implicit lookups by
// write, patch or navigation. It lives only in the control plane.
type sessionReads map[string]readVersion

type readVersion struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
}

func (reads sessionReads) clone() sessionReads {
	if reads == nil {
		return make(sessionReads)
	}
	return maps.Clone(reads)
}

func (e *Execution) rememberRead(rec Record, rev Revision) {
	seen := readVersion{Path: rec.Path, Revision: rev.ID}
	if _, staged := e.Staged[rec.ID]; !staged {
		e.reads[rec.ID] = seen
	} else if e.stagedReads != nil {
		// Looking at staging cannot validate its original parent. Track
		// this read for subsequent runs only if the write is accepted.
		e.stagedReads[rec.ID] = seen
	}
}

// A snapshot can advance past an unseen edit on refresh or on a disjoint
// commit. Compare against the original parent, even for multiple stages.
func (reads sessionReads) conflicts(staged map[string]Revision) bool {
	unreadPaths := make(map[string]bool)
	for id, change := range staged {
		seen, ok := reads[id]
		if ok && seen.Revision != change.Parent {
			return true
		}
		if !ok || seen.Path != change.Path {
			unreadPaths[change.Path] = true
		}
	}
	// A different record may now occupy a previously read path. Moving
	// the original away ourselves in this changeset is still allowed.
	for id, seen := range reads {
		if _, changing := staged[id]; !changing && unreadPaths[seen.Path] {
			return true
		}
	}
	return false
}

func (e *Execution) acceptReads() {
	maps.Copy(e.reads, e.stagedReads)
	for id, change := range e.Staged {
		if _, tracked := e.reads[id]; !tracked {
			continue
		}
		if change.Deleted {
			delete(e.reads, id)
		} else {
			e.reads[id] = readVersion{Path: change.Path, Revision: change.ID}
		}
	}
}
