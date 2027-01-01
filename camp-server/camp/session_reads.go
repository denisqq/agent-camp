package camp

import (
	"maps"
	"strings"
)

// sessionReads indexes the last explicit primary-space read by both record
// ID and path. IDs cannot contain '/', and canonical paths start with '/'.
// Reading a moved record updates its ID and new path, but tells us nothing
// about a replacement at its old path.
type sessionReads map[string]string

func (reads sessionReads) clone() sessionReads {
	if reads == nil {
		return make(sessionReads)
	}
	return maps.Clone(reads)
}

func (e *Execution) rememberRead(rec Record, rev Revision) {
	reads := e.reads
	if _, staged := e.Staged[rec.ID]; staged {
		// Looking at staging cannot validate its original parent. Track
		// this read for subsequent runs only if the write is accepted.
		reads = e.stagedReads
	}
	if reads != nil {
		reads[rec.ID], reads[rec.Path] = rev.ID, rev.ID
	}
}

// A cursor records the end of a contiguous prefix of one revision. A zero
// cursor means we saw a range without its prefix and must start at line 1.
type readCursor struct {
	Revision string `json:"revision"`
	Line     int    `json:"line"`
	Offset   int    `json:"offset"`
}

// Older sessions recorded revisions but no page boundaries. Require a
// complete reread before replacing those records. Persist even an empty
// map so restoring a session never reinstates guards cleared by a reread.
func (st *SessionState) restoreReadGuards() {
	if st.PartialReads != nil {
		return
	}
	st.PartialReads = make(map[string]readCursor)
	for key := range st.Reads {
		if !strings.HasPrefix(key, "/") {
			st.PartialReads[key] = readCursor{}
		}
	}
}

func (e *Execution) trackPage(rec Record, rev Revision, page map[string]any) {
	start := readCursor{rev.ID, page["start_line"].(int), page["line_offset"].(int)}
	var next readCursor
	if (start.Line == 1 && start.Offset == 0) || e.partialReads[rec.ID] == start {
		if !page["truncated"].(bool) {
			// A full read of temporary dry-run staging or of history
			// over a staged edit cannot clear an existing guard.
			_, staged := e.Staged[rec.ID]
			dryRun := e.reads != nil && e.stagedReads == nil
			if !staged || (!dryRun && rev.ID == rec.Revision) {
				delete(e.partialReads, rec.ID)
			}
			e.trackFullChain(rec, rev, page, staged, dryRun, true)
			return
		}
		next = readCursor{rev.ID, page["next_line"].(int), page["next_offset"].(int)}
		_, staged := e.Staged[rec.ID]
		e.trackFullChain(rec, rev, page, staged, e.reads != nil && e.stagedReads == nil, false)
	}
	if e.partialReads == nil {
		e.partialReads = make(map[string]readCursor)
	}
	e.partialReads[rec.ID] = next
}

// trackFullChain follows a complete read over the stored text in normal
// runs only. A dry-run page, a page of staging or a jump resets the chain;
// the final page of an unbroken normal chain on the record's current
// revision earns the full_reads confirmation. History never does.
func (e *Execution) trackFullChain(rec Record, rev Revision, page map[string]any, staged, dryRun, final bool) {
	if e.fullChain == nil {
		e.fullChain = make(map[string]readCursor)
	}
	if staged || dryRun || rev.ID != rec.Revision {
		delete(e.fullChain, rec.ID)
		return
	}
	start := readCursor{rev.ID, page["start_line"].(int), page["line_offset"].(int)}
	if !((start.Line == 1 && start.Offset == 0) || e.fullChain[rec.ID] == start) {
		delete(e.fullChain, rec.ID)
		return
	}
	if final {
		delete(e.fullChain, rec.ID)
		if e.fullReads == nil {
			e.fullReads = make(map[string]string)
		}
		e.fullReads[rec.ID] = rev.ID
		return
	}
	e.fullChain[rec.ID] = readCursor{rev.ID, page["next_line"].(int), page["next_offset"].(int)}
}

// Advancing an existing cursor needs no early checkpoint. The old
// cursor already blocks replacement until the successful run is saved.
func (e *Execution) hasNewPartialRead(previous map[string]readCursor) bool {
	for id := range e.partialReads {
		if _, ok := previous[id]; !ok {
			return true
		}
	}
	return false
}

func (e *Execution) stagedParents() map[string]bool {
	parents := make(map[string]bool, len(e.Staged))
	for _, change := range e.Staged {
		parents[change.Parent] = true
	}
	return parents
}

// A snapshot can advance past an unseen edit on refresh or on a disjoint
// commit. Compare against the original parent, even for multiple stages.
func (e *Execution) conflictsWithReads() bool {
	if len(e.reads) == 0 {
		return false
	}
	parents := e.stagedParents()
	// The occupant we read must be the one being changed, either in
	// place or by a move/delete vacating the path in this changeset.
	for id, change := range e.Staged {
		if seen, ok := e.reads[id]; ok && seen != change.Parent {
			return true
		}
		if seen, ok := e.reads[change.Path]; ok && !parents[seen] {
			return true
		}
	}
	// A move changes the staged path. The original lookup still names
	// its source, including when a write and move share a single run.
	for _, d := range e.Dependencies {
		change, writing := e.Staged[d.Record]
		if d.Space != e.Primary || !writing || d.Revision != change.Parent {
			continue
		}
		if seen, ok := e.reads[d.Path]; ok && !parents[seen] {
			return true
		}
	}
	return false
}

func (e *Execution) acceptReads(reads sessionReads) {
	// Release old paths before tracking new occupants, regardless of
	// iteration order. Only our own commit can vacate a path this way.
	parents := e.stagedParents()
	for key, seen := range e.reads {
		if strings.HasPrefix(key, "/") && parents[seen] {
			delete(reads, key)
		}
	}
	for id, change := range e.Staged {
		if e.reads[id] == "" && e.stagedReads[id] == "" {
			continue
		}
		if change.Deleted {
			delete(reads, id)
		} else {
			reads[id], reads[change.Path] = change.ID, change.ID
		}
	}
}
