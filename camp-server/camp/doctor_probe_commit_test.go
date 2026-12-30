package camp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/objectstore"
)

const probeTestPath = "/doctor/installation-check-0123456789abcdef0123456789abcdef"

func probeRevision(path string) Revision {
	r := Revision{ID: ID(), RecordID: ID(), Path: path, Kind: "doctor-probe", Deleted: true}
	r.probe = &doctorGuard{path: path, recordID: r.RecordID, revisionID: r.ID, authorize: func(context.Context, Snapshot) error { return nil }}
	return r
}

func doctorHead(t *testing.T, s *Store) Snapshot {
	t.Helper()
	snap, err := s.Load(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// Use an ordinary writer to keep the expected history independent of the probe.
func occupyDoctorPath(t *testing.T, s *Store, path, mode string) Snapshot {
	t.Helper()
	ctx := t.Context()
	snap := doctorHead(t, s)
	write := func(r Revision) {
		var err error
		snap, err = s.Commit(ctx, snap, []Revision{r}, "", Receipt{}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := Revision{ID: ID(), RecordID: ID(), Path: path, Content: "original", Metadata: map[string]any{"owner": "user"}}
	write(r)
	if mode == "deleted" || mode == "moved" {
		r.Parent, r.ID = r.ID, ID()
		if mode == "deleted" {
			r.Deleted = true
		} else {
			r.Path = "/moved"
		}
		write(r)
	}
	return snap
}

func TestDoctorProbeTarget(t *testing.T) {
	for _, mode := range []string{"live", "deleted", "moved", "sibling", "recordID"} {
		t.Run(mode, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			s := b.Store
			path := probeTestPath
			if mode == "sibling" || mode == "recordID" {
				path += "-next"
			}
			base := occupyDoctorPath(t, s, path, mode)
			r := probeRevision(probeTestPath)
			if mode == "recordID" {
				rec, err := s.RecordByPath(ctx, base, path)
				if err != nil {
					t.Fatal(err)
				}
				r.RecordID, r.probe.recordID = rec.ID, rec.ID
			}
			err := s.checkDoctorTarget(ctx, base, r.probe)
			if mode == "sibling" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err = s.Commit(ctx, base, []Revision{r}, "", Receipt{}, nil); err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, ErrConflict) {
				t.Errorf("original snapshot accepted occupied %s: %v", mode, err)
			}
			if _, err = s.Commit(ctx, base, []Revision{r}, "", Receipt{}, nil); !errors.Is(err, ErrConflict) {
				t.Errorf("commit on occupied %s: %v", mode, err)
			}
			if doctorHead(t, s).Commit != base.Commit {
				t.Fatal("probe changed HEAD")
			}
			if mode == "deleted" {
				rec, err := s.RecordByPath(ctx, base, path, true)
				if err != nil {
					t.Fatal(err)
				}
				deleted, err := s.ReadRevision(ctx, "alice", rec.Revision)
				if err != nil {
					t.Fatal(err)
				}
				e, err := b.Begin(ctx, p, "alice")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = b.Call(ctx, e, "revert", map[string]any{"path": path, "revision": deleted.Parent}); err != nil {
					t.Fatal(err)
				}
				restored, err := b.Finish(ctx, e, ID(), Receipt{})
				if err != nil {
					t.Fatal(err)
				}
				after, err := s.RecordByPath(ctx, restored, path)
				if err != nil || after.ID != rec.ID {
					t.Fatalf("restored wrong record: %+v %v", after, err)
				}
				v, err := s.ReadRevision(ctx, "alice", after.Revision)
				if err != nil || v.Content != "original" || v.Parent != rec.Revision || v.Metadata["owner"] != "user" {
					t.Fatalf("lost history: %+v %v", v, err)
				}
			}
		})
	}
	t.Run("broken index", func(t *testing.T) {
		ctx, b, _, _ := setupBroker(t)
		snap := doctorHead(t, b.Store)
		r := probeRevision(probeTestPath)
		for _, root := range []*string{&snap.Paths, &snap.Records} {
			*root = "missing"
			if err := b.Store.checkDoctorTarget(ctx, snap, r.probe); err == nil {
				t.Fatal("missing node treated as empty")
			}
			*root = ID()
			if _, err := b.Store.Objects.Put(ctx, prefix("alice")+"nodes/"+*root, []byte("broken"), "*"); err != nil {
				t.Fatal(err)
			}
			if err := b.Store.checkDoctorTarget(ctx, snap, r.probe); err == nil {
				t.Fatal("broken node treated as empty")
			}
			*root = ""
		}
	})
	t.Run("private binding", func(t *testing.T) {
		ctx, b, _, _ := setupBroker(t)
		snap := occupyDoctorPath(t, b.Store, probeTestPath, "deleted")
		r := probeRevision(probeTestPath)
		before, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		r.probe = nil
		after, err := json.Marshal(r)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("guard serialized: %s %v", before, err)
		}
		r.Deleted = false
		r.Metadata = map[string]any{"probe": true}
		if _, err := b.Store.Commit(ctx, snap, []Revision{r}, "", Receipt{}, nil); err != nil {
			t.Fatal("ordinary reuse changed", err)
		}
	})
}

type beforeDoctorHEAD struct {
	objectstore.Store
	before func()
}

func (s *beforeDoctorHEAD) Put(ctx context.Context, key string, data []byte, expected string) (string, error) {
	if f := s.before; f != nil && strings.HasSuffix(key, "/HEAD") {
		s.before = nil
		f()
	}
	return s.Store.Put(ctx, key, data, expected)
}

func TestDoctorProbeCommitRace(t *testing.T) {
	for _, when := range []string{"before commit", "before HEAD"} {
		for _, mode := range []string{"live", "deleted", "moved", "acl", "revocation", "neighbor"} {
			t.Run(when+"/"+mode, func(t *testing.T) {
				ctx, b, p, _ := setupBroker(t)
				s := b.Store
				base := doctorHead(t, s)
				var peer Snapshot
				var authorized string
				r := probeRevision(probeTestPath)
				r.probe.authorize = func(ctx context.Context, target Snapshot) error {
					authorized = target.Commit
					_, err := b.Auth.Current(ctx, p)
					return err
				}
				compete := func() {
					switch mode {
					case "acl":
						_, err := s.Commit(ctx, base, []Revision{{ID: ID(), RecordID: ID(), Path: "/doctor", Kind: "section", Metadata: map[string]any{"access": map[string]any{"visibility": "closed"}}}}, "", Receipt{}, nil)
						if err != nil {
							t.Fatal(err)
						}
					case "revocation", "neighbor":
						occupyDoctorPath(t, s, "/another", "live")
						if mode == "revocation" {
							if err := b.Auth.Revoke(ctx, p, p.TokenHash); err != nil {
								t.Fatal(err)
							}
						}
					default:
						occupyDoctorPath(t, s, probeTestPath, mode)
					}
					peer = doctorHead(t, s)
				}
				if when == "before HEAD" {
					s.Objects = &beforeDoctorHEAD{Store: s.Objects, before: compete}
				} else {
					compete()
				}
				accepted, err := s.Commit(ctx, base, []Revision{r}, "probe", Receipt{Status: "completed"}, nil)
				if peer.Commit == "" {
					t.Fatal("competitor did not run")
				}
				if mode == "neighbor" {
					if err != nil || authorized != peer.Commit || accepted.Parent != peer.Commit {
						t.Fatalf("did not authorize and rebase on current head: %s %v", authorized, err)
					}
					replay, err := s.Commit(ctx, base, []Revision{r}, "probe", Receipt{Status: "completed"}, nil)
					if err != nil || replay.Commit != accepted.Commit {
						t.Fatalf("replayed probe: %v", err)
					}
					return
				}
				want := ErrConflict
				if mode == "revocation" {
					want = ErrDenied
				}
				if !errors.Is(err, want) || doctorHead(t, s).Commit != peer.Commit {
					t.Fatalf("competitor not protected: %v, want %v", err, want)
				}
			})
		}
	}
	for _, same := range []bool{false, true} {
		name := "different paths"
		if same {
			name = "same path"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			_, b, _, _ := setupBroker(t)
			s := b.Store
			base := doctorHead(t, s)
			s.Objects = &racingHeads{Store: s.Objects, release: make(chan struct{})}
			results := make(chan error, 2)
			for n := range 2 {
				path := probeTestPath
				if !same && n == 1 {
					path = probeTestPath[:len(probeTestPath)-1] + "0"
				}
				go func() {
					_, err := s.Commit(ctx, base, []Revision{probeRevision(path)}, ID(), Receipt{}, nil)
					results <- err
				}()
			}
			wins := 0
			for range 2 {
				if err := <-results; err == nil {
					wins++
				} else if !errors.Is(err, ErrConflict) {
					t.Error(err)
				}
			}
			if same && wins != 1 || !same && wins != 2 {
				t.Errorf("unexpected winners: %d", wins)
			}
		})
	}
	t.Run("invalid binding", func(t *testing.T) {
		ctx, b, _, _ := setupBroker(t)
		for _, field := range []string{"path", "record", "revision", "live", "parent", "extra", "authorize", "admin"} {
			r := probeRevision(probeTestPath)
			base := doctorHead(t, b.Store)
			var admin *Space
			var extra []Revision
			switch field {
			case "path":
				r.Path = "/wrong"
			case "record":
				r.RecordID = ID()
			case "revision":
				r.ID = ID()
			case "live":
				r.Deleted = false
			case "parent":
				r.Parent = ID()
			case "extra":
				extra = []Revision{{ID: ID(), RecordID: ID(), Path: "/other"}}
			case "authorize":
				r.probe.authorize = nil
			case "admin":
				admin = &base.Space
			}
			if _, err := b.Store.Commit(ctx, base, append(extra, r), "", Receipt{}, admin); err == nil || doctorHead(t, b.Store).Commit != base.Commit {
				t.Errorf("accepted invalid %s", field)
			}
		}
	})
}
