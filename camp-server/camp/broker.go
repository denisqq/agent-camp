package camp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Execution struct {
	Principal      Principal
	Primary        string
	Snapshots      map[string]Snapshot
	Staged         map[string]Revision
	Proposals      map[string]string
	Dependencies   []Dependency
	CursorKey      []byte
	Calls          int
	Bytes          int
	Closed         bool
	probeAttempted bool
	probe          *doctorGuard
	reads          sessionReads
	stagedReads    sessionReads
	partialReads   map[string]readCursor
	mapSessionless bool
	reviewCreates  map[string]bool
	// ackPending admits exactly one server-built receipt into stage; the
	// review prefix otherwise rejects every ordinary write.
	ackPending *Revision
	// ackStaged maps a staged receipt record to the revision this run created,
	// so Finish re-validates that revision and nothing else.
	ackStaged map[string]string
	// finishing marks the Finish pass, where staged receipts are re-validated.
	finishing bool
	// fullReads is the per-record proof of a complete read (record ID to the
	// revision read in full); legacy marks a session whose earlier reads
	// predate page boundaries and therefore need that proof to replace text.
	fullReads map[string]string
	fullChain map[string]readCursor
	legacy    bool
}
type Broker struct {
	Store  *Store
	Auth   *Auth
	Search Searcher
	// Status, when set, reports curation job state for a JobKey. Deployments
	// wire it to the control-plane job store.
	Status      func(ctx context.Context, key string) (state string, attempts int, found bool, err error)
	mapCursorMu sync.Mutex
	mapCursors  *mapCursorKeyState
}
type Searcher interface {
	QueryPage(context.Context, string, string, string, int, int, string) (SearchPage, error)
}
type SearchPage struct {
	Hits      []SearchHit
	Watermark string
	Next      int
	More      bool
}

type SearchHit struct {
	RecordID string `json:"record_id"`
	Revision string `json:"revision"`
	Path     string `json:"path"`
	Snippet  string `json:"snippet"`
}

func NewBroker(s *Store, a *Auth) *Broker { return &Broker{Store: s, Auth: a} }
func (b *Broker) Begin(ctx context.Context, p Principal, space string) (*Execution, error) {
	p, err := b.Auth.Current(ctx, p)
	if err != nil {
		return nil, err
	}
	snap, err := b.Store.Load(ctx, space)
	if err != nil {
		return nil, ErrDenied
	}
	if !contains(p.Spaces, space) || !contains(p.Scopes, "read") {
		return nil, ErrDenied
	}
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return nil, err
	}
	return &Execution{Principal: p, Primary: space, Snapshots: map[string]Snapshot{space: snap}, Staged: map[string]Revision{}, CursorKey: key}, nil
}
func cleanPath(p string) (string, error) {
	if !utf8.ValidString(p) || len(p) > 1024 || !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00\r\n") {
		return "", ErrInvalid
	}
	for _, s := range strings.Split(p, "/") {
		if s == ".." || s == "." {
			return "", ErrInvalid
		}
	}
	return path.Clean(p), nil
}

// pathUnder reports whether p is the directory itself or lives under it.
func pathUnder(p, dir string) bool {
	if dir == "" || dir == "/" {
		return true
	}
	return p == dir || strings.HasPrefix(p, dir+"/")
}
func str(a map[string]any, k string) string { v, _ := a[k].(string); return v }
func number(a map[string]any, k string, def int) int {
	switch v := a[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, e := v.Int64()
		if e == nil {
			return int(n)
		}
	}
	return def
}
func (b *Broker) snapshot(ctx context.Context, e *Execution, space string) (Snapshot, error) {
	current, err := b.Store.Load(ctx, space)
	if errors.Is(err, ErrNotFound) {
		return Snapshot{}, ErrDenied
	}
	if err != nil {
		return Snapshot{}, err
	}
	if !contains(e.Principal.Spaces, space) {
		return Snapshot{}, ErrDenied
	}
	if snap, ok := e.Snapshots[space]; ok {
		return snap, nil
	}
	e.Snapshots[space] = current
	return current, nil
}
func (b *Broker) allow(ctx context.Context, e *Execution, space, path, action string) error {
	current, err := b.Store.Load(ctx, space)
	if errors.Is(err, ErrNotFound) {
		return ErrDenied
	}
	if err != nil {
		return err
	}
	return b.AuthorizePath(ctx, e.Principal, current, path, action)
}
func (b *Broker) depend(e *Execution, snap Snapshot, rec Record) {
	for _, d := range e.Dependencies {
		if d.Space == snap.Space.ID && d.Record == rec.ID && d.Path == rec.Path && d.Revision == rec.Revision && d.AllowDeleted == rec.Deleted {
			return
		}
	}
	e.Dependencies = append(e.Dependencies, Dependency{Space: snap.Space.ID, Record: rec.ID, Path: rec.Path, Policy: snap.Space.Policy, Revision: rec.Revision, AllowDeleted: rec.Deleted})
}
func (b *Broker) resolve(ctx context.Context, e *Execution, space, p, revision string, includeDeleted ...bool) (Record, Revision, error) {
	allowDeleted := len(includeDeleted) > 0 && includeDeleted[0]
	snap, err := b.snapshot(ctx, e, space)
	if err != nil {
		return Record{}, Revision{}, err
	}
	var rec Record
	var rev Revision
	if space == e.Primary {
		for _, v := range e.Staged {
			if v.Path == p && (!v.Deleted || allowDeleted) {
				rec = Record{ID: v.RecordID, Path: v.Path, Revision: v.ID, Kind: v.Kind, Metadata: v.Metadata, Deleted: v.Deleted}
				rev = v
				break
			}
		}
	}
	if rec.ID == "" {
		rec, err = b.Store.RecordByPath(ctx, snap, p, allowDeleted)
		if err != nil {
			return rec, rev, err
		}
		if space == e.Primary {
			if staged, ok := e.Staged[rec.ID]; ok && ((staged.Deleted && !allowDeleted) || staged.Path != p) {
				return rec, rev, ErrNotFound
			}
		}
		rev, err = b.Store.ReadRevision(ctx, space, rec.Revision)
		if err != nil {
			return rec, rev, err
		}
	}
	if err = b.allow(ctx, e, space, rec.Path, "read"); err != nil {
		return Record{}, Revision{}, err
	}
	current, err := b.Store.Load(ctx, space)
	if err != nil {
		return Record{}, Revision{}, err
	}
	latest, err := b.Store.Record(ctx, current, rec.ID)
	if err == nil {
		staged, restoring := e.Staged[rec.ID]
		restoring = space == e.Primary && restoring && !staged.Deleted && staged.Parent == latest.Revision
		if latest.Deleted && !allowDeleted && !restoring {
			return Record{}, Revision{}, ErrNotFound
		}
		if err = b.AuthorizePath(ctx, e.Principal, current, latest.Path, "read"); err != nil {
			return Record{}, Revision{}, err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return Record{}, Revision{}, err
	}
	if revision != "" {
		rev, err = b.Store.ReadRevision(ctx, space, revision)
		if err != nil || rev.RecordID != rec.ID {
			return Record{}, Revision{}, ErrNotFound
		}
		if err = b.allow(ctx, e, space, rev.Path, "read"); err != nil {
			return Record{}, Revision{}, err
		}
	}
	if err = b.CheckSources(ctx, rev.Sources); err != nil {
		return Record{}, Revision{}, err
	}
	dependencyRecord := rec
	dependencyRecord.Revision = rev.ID
	if staged, ok := e.Staged[rec.ID]; space == e.Primary && ok && staged.ID == rev.ID {
		if staged.Parent == "" {
			return rec, rev, nil
		}
		dependencyRecord.Revision = staged.Parent
		dependencyRecord.Deleted = latest.Deleted
	}
	b.depend(e, current, dependencyRecord)
	return rec, rev, nil
}
func (b *Broker) stage(ctx context.Context, e *Execution, rev Revision) error {
	if _, proposal := e.Proposals[rev.RecordID]; proposal {
		if _, exists := e.Staged[rev.RecordID]; exists {
			return ErrDenied
		}
	}
	if err := b.checkWrite(ctx, e, rev); err != nil {
		return err
	}
	size := len(rev.Content)
	meta, err := encode(rev.Metadata)
	if err != nil {
		return ErrInvalid
	}
	size += len(meta)
	if size > 1024*1024 || e.Bytes+size > 8*1024*1024 {
		return errors.New("staging limit exceeded")
	}
	if prior, ok := e.Staged[rev.RecordID]; ok {
		rev.Parent = prior.Parent
	}
	rev.ID = ID()
	rev.Actor = e.Principal.Subject
	rev.Time = time.Now().UTC()
	e.Staged[rev.RecordID] = rev
	e.Bytes += size
	return nil
}
func (b *Broker) Finish(ctx context.Context, e *Execution, operation string, r Receipt) (Snapshot, error) {
	if e.Closed {
		return Snapshot{}, ErrConflict
	}
	defer func() { e.Closed = true }()
	e.finishing = true
	defer func() { e.finishing = false }()
	if e.invalidProbe() {
		return Snapshot{}, ErrInvalid
	}
	if _, err := b.Auth.Current(ctx, e.Principal); err != nil {
		return Snapshot{}, err
	}
	if err := b.CheckDependencies(ctx, e.Principal, e.Dependencies); err != nil {
		return Snapshot{}, err
	}
	revs := make([]Revision, 0, len(e.Staged))
	for _, v := range e.Staged {
		if err := b.checkWrite(ctx, e, v); err != nil {
			return Snapshot{}, err
		}
		v.probe = e.probe
		revs = append(revs, v)
	}
	if e.conflictsWithReads() {
		return Snapshot{}, ErrConflict
	}
	sort.Slice(revs, func(i, j int) bool { return revs[i].RecordID < revs[j].RecordID })
	r.Dependencies = e.Dependencies
	return b.Store.Commit(ctx, e.Snapshots[e.Primary], revs, operation, r, nil)
}

// Only an output-free receipt can acknowledge its own deletion. Load the
// accepted snapshot once, and only if a live dependency is now a tombstone.
type receiptDeletion struct {
	space, commit string
	accepted      *Snapshot
}

func (d *receiptDeletion) matches(ctx context.Context, store *Store, dep Dependency, current Record) bool {
	if d == nil || dep.Space != d.space || current.ID != dep.Record {
		return false
	}
	if d.accepted == nil {
		snap, err := store.At(ctx, d.space, d.commit)
		if err != nil || snap.Space.ID != d.space || snap.Commit != d.commit {
			return false
		}
		d.accepted = &snap
	}
	// A later commit may still contain this tombstone without creating it.
	if !slices.Contains(d.accepted.Changes, current.Revision) {
		return false
	}
	rec, err := store.Record(ctx, *d.accepted, dep.Record)
	return err == nil && rec.ID == dep.Record && rec.Deleted && rec.Revision == current.Revision
}

func (b *Broker) CheckDependencies(ctx context.Context, p Principal, deps []Dependency) error {
	return b.checkDependencies(ctx, p, deps, nil)
}

func (b *Broker) checkDependencies(ctx context.Context, p Principal, deps []Dependency, deletion *receiptDeletion) error {
	for _, d := range deps {
		snap, err := b.Store.Load(ctx, d.Space)
		if err != nil {
			return ErrDenied
		}
		if snap.Space.Policy != d.Policy {
			return ErrDenied
		}
		if err = b.AuthorizePath(ctx, p, snap, d.Path, "read"); err != nil {
			return err
		}
		rec, err := b.Store.Record(ctx, snap, d.Record)
		if err != nil || (rec.Deleted && !d.AllowDeleted && !deletion.matches(ctx, b.Store, d, rec)) {
			return ErrDenied
		}
		if err = b.AuthorizePath(ctx, p, snap, rec.Path, "read"); err != nil {
			return err
		}
		revision, err := b.Store.ReadRevision(ctx, d.Space, d.Revision)
		if err != nil || revision.RecordID != d.Record {
			return ErrDenied
		}
		if err = b.AuthorizePath(ctx, p, snap, revision.Path, "read"); err != nil {
			return err
		}
		if err = b.CheckSources(ctx, revision.Sources); err != nil {
			return err
		}
	}
	return nil
}
func cursor(e *Execution, value string, decode bool) (string, error) {
	block, err := aes.NewCipher(e.CursorKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if decode {
		if value == "" {
			return "", nil
		}
		buf, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil || len(buf) < gcm.NonceSize() {
			return "", ErrInvalid
		}
		data, err := gcm.Open(nil, buf[:gcm.NonceSize()], buf[gcm.NonceSize():], nil)
		if err != nil {
			return "", ErrInvalid
		}
		return string(data), nil
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(value), nil)), nil
}
func (b *Broker) Call(ctx context.Context, e *Execution, method string, a map[string]any) (any, error) {
	// Count even rejected calls so a caught error cannot turn a mixed run
	// into a valid standalone diagnostic.
	e.Calls++
	if method == "doctor_probe" {
		e.probeAttempted = true
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e.Closed {
		return nil, ErrConflict
	}
	if e.Calls > 1000 {
		return nil, errors.New("callback limit exceeded")
	}
	if _, err := b.Auth.Current(ctx, e.Principal); err != nil {
		return nil, err
	}
	if e.probeAttempted {
		if e.Calls != 1 {
			return nil, ErrInvalid
		}
		return b.doctorProbe(ctx, e, a)
	}
	if method == "help" || method == "describe" {
		return SDKHelp(str(a, "topic")), nil
	}
	space := str(a, "space")
	if space == "" {
		space = e.Primary
	}
	if !contains(e.Principal.Spaces, space) {
		return nil, ErrDenied
	}
	switch method {
	case "spaces":
		return b.spaces(ctx, e)
	case "ls", "find":
		return b.list(ctx, e, space, a)
	case "map":
		return b.spaceMap(ctx, e, space, a)
	case "activity":
		return b.activity(ctx, e, space, number(a, "limit", 20))
	case "inbox":
		return b.inbox(ctx, e, space, a)
	case "ack":
		if space != e.Primary {
			return nil, ErrDenied
		}
		if e.ackStaged == nil {
			e.ackStaged = make(map[string]string)
		}
		return b.writeAck(ctx, e, a)
	case "search", "grep":
		return b.search(ctx, e, space, method, a)
	case "refresh":
		if len(e.Staged) > 0 {
			return nil, ErrConflict
		}
		snap, err := b.Store.Load(ctx, space)
		if err != nil {
			return nil, err
		}

		e.Snapshots[space] = snap
		return map[string]any{"snapshot": snap.Commit}, nil
	}
	p, err := cleanPath(str(a, "path"))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(method, "files.") {
		return b.fileCall(ctx, e, space, method, p, a)
	}
	if method == "write" {
		if space != e.Primary {
			return nil, ErrDenied
		}
		return b.write(ctx, e, p, a)
	}
	rec, rev, err := b.resolve(ctx, e, space, p, str(a, "revision"), method == "history" || method == "revert")
	if err != nil {
		return nil, err
	}
	switch method {
	case "read":
		result, err := readDocument(rec, rev, e.Snapshots[space].Commit, number(a, "start_line", 1), number(a, "limit", 200), number(a, "line_offset", 0))
		if err == nil && space == e.Primary {
			e.rememberRead(rec, rev)
			e.trackPage(rec, rev, result)
		}
		return result, err
	case "stat":
		return rec, nil
	case "outline":
		headings, truncated := documentHeadings(rev.Content)
		return map[string]any{"headings": headings, "revision": rev.ID, "truncated": truncated}, nil
	case "history":
		return b.history(ctx, e, space, rev, number(a, "limit", 20))
	case "diff":
		before := rev.Content
		after := before
		if staged, ok := e.Staged[rec.ID]; ok {
			after = staged.Content
			if staged.Parent != "" {
				old, er := b.Store.ReadRevision(ctx, space, staged.Parent)
				if er != nil {
					return nil, er
				}
				before = old.Content
			} else {
				before = ""
			}
		}
		if len(before)+len(after) > 65536 {
			return nil, errors.New("diff too large")
		}
		return map[string]any{"before": before, "after": after}, nil
	case "related":
		return rev.Metadata["relations"], nil
	case "backlinks":
		return b.backlinks(ctx, e, space, rec)
	case "review":
		return b.review(ctx, e, space, rec, a)
	case "comment":
		if space != e.Primary {
			return nil, ErrDenied
		}
		if str(a, "to_subject") != "" || str(a, "revision") != "" || str(a, "thread_root") != "" || a["start_line"] != nil || a["end_line"] != nil {
			return b.writeReview(ctx, e, rec, rev, a)
		}
		return b.comment(ctx, e, rec, a)
	case "proposal_status":
		return b.proposalStatus(ctx, e, space, rev)
	case "move", "delete", "patch", "annotate", "revert", "link", "propose":
		if space != e.Primary {
			return nil, ErrDenied
		}
		return b.mutate(ctx, e, method, rec, rev, a)
	default:
		return nil, fmt.Errorf("%w: unknown SDK method", ErrInvalid)
	}
}
