package camp

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/objectstore"
)

const doctorTestID = "0123456789abcdef0123456789abcdef"

func probeArgs() map[string]any { return map[string]any{"probe_id": doctorTestID} }
func probeResult() map[string]any {
	return map[string]any{"probe_id": doctorTestID, "path": probeTestPath, "space": "alice", "checked": true}
}

func beginProbe(t *testing.T, b *Broker, p Principal) *Execution {
	t.Helper()
	e, err := b.Begin(t.Context(), p, "alice")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestDoctorProbeBroker(t *testing.T) {
	t.Run("single tombstone", func(t *testing.T) {
		ctx, b, p, _ := setupBroker(t)
		e := beginProbe(t, b, p)
		got, err := b.Call(ctx, e, "doctor_probe", probeArgs())
		if err != nil || !reflect.DeepEqual(got, probeResult()) {
			t.Fatalf("probe result: %v %v", got, err)
		}
		if len(e.Staged) != 1 || len(e.Dependencies) != 0 || e.Calls != 1 {
			t.Fatalf("unexpected execution: %d staged, %d dependencies, %d calls", len(e.Staged), len(e.Dependencies), e.Calls)
		}
		other := beginProbe(t, b, p)
		if _, err := b.Call(ctx, other, "read", map[string]any{"path": probeTestPath}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("probe visible before finish: %v", err)
		}
		for id, r := range e.Staged {
			if id == "" || id != r.RecordID || r.ID == "" || !r.Deleted || r.Parent != "" || r.Path != probeTestPath || r.Kind != "doctor-probe" || r.Content != "camp doctor "+doctorTestID || r.probe != nil {
				t.Fatalf("bad staged revision: %+v", r)
			}
			snap, err := b.Finish(ctx, e, ID(), Receipt{})
			if err != nil {
				t.Fatal(err)
			}
			rec, err := b.Store.RecordByPath(ctx, snap, probeTestPath, true)
			if err != nil || !rec.Deleted || rec.ID != id || rec.Revision != r.ID || len(snap.Changes) != 1 {
				t.Fatalf("wrong commit: %+v %v", rec, err)
			}
		}
	})
	t.Run("argument validation", func(t *testing.T) {
		ctx, b, p, _ := setupBroker(t)
		for _, args := range []map[string]any{nil, {"probe_id": doctorTestID[:31]}, {"probe_id": doctorTestID + "0"}, {"probe_id": strings.ToUpper(doctorTestID)}, {"probe_id": strings.Repeat("g", 32)}, {"probe_id": 42}, {"probe_id": doctorTestID, "space": "alice"}, {"probe_id": doctorTestID, "extra": false}} {
			e := beginProbe(t, b, p)
			if _, err := b.Call(ctx, e, "doctor_probe", args); !errors.Is(err, ErrInvalid) || len(e.Staged) != 0 {
				t.Errorf("%v: %v", args, err)
			}
			if _, err := b.Finish(ctx, e, ID(), Receipt{}); err == nil {
				t.Fatal("committed after rejected arguments")
			}
		}
	})
	for _, scope := range []string{"none", "reader"} {
		t.Run(scope, func(t *testing.T) {
			b, alice, bob := workspace(t, "reader")
			ctx := t.Context()
			if scope == "reader" {
				applyReceiptChange(t, b, alice, "write", map[string]any{"path": "/doctor", "kind": "section", "content": "diagnostics", "metadata": accessMeta("bob", "reader")})
				if err := b.AuthorizePath(ctx, bob, doctorHead(t, b.Store), probeTestPath, "read"); err != nil {
					t.Fatal(err)
				}
			}
			for _, occupied := range []bool{false, true} {
				if occupied {
					occupyDoctorPath(t, b.Store, probeTestPath, "live")
				}
				e := beginProbe(t, b, bob)
				if _, err := b.Call(ctx, e, "doctor_probe", probeArgs()); err != ErrDenied || len(e.Staged) != 0 {
					t.Fatalf("occupied=%t disclosed state: %v", occupied, err)
				}
			}
		})
	}
	for _, mode := range []string{"live", "moved", "deleted"} {
		t.Run(mode, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			head := occupyDoctorPath(t, b.Store, probeTestPath, mode)
			e := beginProbe(t, b, p)
			if _, err := b.Call(ctx, e, "doctor_probe", probeArgs()); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
			if _, err := b.Finish(ctx, e, ID(), Receipt{}); err == nil || doctorHead(t, b.Store).Commit != head.Commit {
				t.Fatal("accepted occupied probe")
			}
		})
	}
}

// Interrupt a real read after stage and before the delete.
type probeReadFault struct {
	objectstore.Store
	execution *Execution
	fired     bool
}

func (f *probeReadFault) Get(ctx context.Context, key string) ([]byte, string, error) {
	for _, r := range f.execution.Staged {
		if !f.fired && !r.Deleted {
			f.fired = true
			return nil, "", errors.New("probe read interrupted")
		}
	}
	return f.Store.Get(ctx, key)
}

func TestDoctorProbeIsolation(t *testing.T) {
	for _, methods := range [][]string{{"help", "doctor_probe"}, {"doctor_probe", "help"}, {"doctor_probe", "refresh"}, {"refresh", "doctor_probe"}, {"write", "doctor_probe"}, {"doctor_probe", "write"}, {"doctor_probe", "doctor_probe"}, {"bad", "doctor_probe"}, {"bad", "write"}, {"write", "bad"}, {"missing", "doctor_probe"}} {
		t.Run(strings.Join(methods, "-"), func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			e := beginProbe(t, b, p)
			for i, method := range methods {
				args := probeArgs()
				bad := method == "bad" || method == "missing"
				if method == "bad" {
					method = "doctor_probe"
					args = nil
				}
				if method == "write" {
					args = map[string]any{"path": "/normal", "content": "ordinary"}
				}
				_, err := b.Call(ctx, e, method, args)
				if (i == 1 || bad) != (err != nil) {
					t.Fatalf("call %d %s: %v", i, method, err)
				}
			}
			if _, err := b.Finish(ctx, e, ID(), Receipt{}); err == nil || doctorHead(t, b.Store).Commit != e.Snapshots["alice"].Commit {
				t.Fatal("committed mixed program")
			}
		})
	}
	t.Run("read failure", func(t *testing.T) {
		ctx, b, p, _ := setupBroker(t)
		e := beginProbe(t, b, p)
		f := &probeReadFault{Store: b.Store.Objects, execution: e}
		b.Store.Objects = f
		if _, err := b.Call(ctx, e, "doctor_probe", probeArgs()); !f.fired || err == nil || len(e.Staged) != 0 {
			t.Fatalf("partial stage after read error: %+v %v", e.Staged, err)
		}
		if _, err := b.Finish(ctx, e, ID(), Receipt{}); err == nil || doctorHead(t, b.Store).Commit != e.Snapshots["alice"].Commit {
			t.Fatal("committed partial probe")
		}
	})
	for _, change := range []string{"acl", "revocation", "competitor", "extra", "revision"} {
		t.Run(change, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			e := beginProbe(t, b, p)
			if _, err := b.Call(ctx, e, "doctor_probe", probeArgs()); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "acl":
				applyReceiptChange(t, b, p, "write", map[string]any{"path": "/doctor", "kind": "section", "content": "diagnostics", "metadata": accessMeta("bob", "reader")})
			case "revocation":
				if err := b.Auth.Revoke(ctx, p, p.TokenHash); err != nil {
					t.Fatal(err)
				}
			case "competitor":
				occupyDoctorPath(t, b.Store, probeTestPath, "deleted")
			case "extra":
				if err := b.stage(ctx, e, Revision{Path: "/extra", RecordID: ID()}); err != nil {
					t.Fatal(err)
				}
			case "revision":
				for id, r := range e.Staged {
					r.ID = ID()
					e.Staged[id] = r
				}
			}
			head := doctorHead(t, b.Store)
			if _, err := b.Finish(ctx, e, ID(), Receipt{}); err == nil || doctorHead(t, b.Store).Commit != head.Commit {
				t.Fatalf("accepted after %s", change)
			}
		})
	}
}

func TestDoctorProbeIsolationReadback(t *testing.T) {
	for _, field := range []string{"record", "revision", "text", "path"} {
		t.Run(field, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			e := beginProbe(t, b, p)
			want := Revision{ID: ID(), RecordID: ID(), Path: probeTestPath, Content: "camp doctor " + doctorTestID}
			actual := want
			switch field {
			case "record":
				actual.RecordID = ID()
			case "revision":
				actual.ID = ID()
			case "text":
				actual.Content += "x"
			case "path":
				actual.Path = "/other"
			}
			e.Staged[actual.RecordID] = actual
			if err := b.deleteDoctorStage(ctx, e, want); err == nil {
				t.Fatal("deleted mismatched stage")
			}
		})
	}
}
