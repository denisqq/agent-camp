package camp

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/objectstore"
)

type lostDoctorAck struct {
	objectstore.Store
	published, blockRecovery bool
}

func (s *lostDoctorAck) Put(ctx context.Context, key string, data []byte, expected string) (string, error) {
	tag, err := s.Store.Put(ctx, key, data, expected)
	if err == nil && strings.HasSuffix(key, "/HEAD") {
		s.published = true
		return "", errors.New("lost acknowledgement")
	}
	return tag, err
}
func (s *lostDoctorAck) Get(ctx context.Context, key string) ([]byte, string, error) {
	if s.published && s.blockRecovery && strings.HasSuffix(key, "/HEAD") {
		return nil, "", errors.New("unavailable after publication")
	}
	return s.Store.Get(ctx, key)
}

func TestDoctorProbeReceipt(t *testing.T) {
	for _, mode := range []string{"normal", "lost ack", "unconfirmed", "dry run"} {
		t.Run(mode, func(t *testing.T) {
			ctx, b, p, _ := setupBroker(t)
			before := doctorHead(t, b.Store)
			executions := 0
			svc, req := receiptSession(t, b, p, func(ctx context.Context, call Callback) (RunOutput, error) {
				executions++
				v, err := call(ctx, "doctor_probe", probeArgs())
				return RunOutput{Value: v}, err
			})
			req.DryRun = mode == "dry run"
			fault := &lostDoctorAck{Store: b.Store.Objects, blockRecovery: mode == "unconfirmed"}
			if mode == "lost ack" || fault.blockRecovery {
				b.Store.Objects = fault
			}
			r, err := svc.Run(ctx, p, req)
			b.Store.Objects = fault.Store
			if err != nil {
				t.Fatal(err)
			}
			after := doctorHead(t, b.Store)
			if req.DryRun {
				if !reflect.DeepEqual(r, Receipt{Status: "no_changes"}) || before.Commit != after.Commit {
					t.Fatalf("dry run persisted or returned check: %+v", r)
				}
				return
			}
			if after.Parent != before.Commit || len(after.Changes) != 1 {
				t.Fatalf("expected one publication, got %+v", r)
			}
			rev, err := b.Store.ReadRevision(ctx, "alice", after.Changes[0])
			if err != nil || !rev.Deleted || rev.Parent != "" || rev.Path != probeTestPath {
				t.Fatalf("bad publication: %+v %v", rev, err)
			}
			want := Receipt{Status: "completed", Result: probeResult(), ChangeID: after.Commit}
			if mode == "unconfirmed" {
				if !fault.published || !reflect.DeepEqual(r, Receipt{Status: "failed", Error: "commit not accepted"}) {
					t.Fatalf("unknown outcome: %+v", r)
				}
			} else if !reflect.DeepEqual(r, want) || mode == "lost ack" && !fault.published {
				t.Fatalf("ack: %+v", r)
			}
			again, err := svc.Run(ctx, p, req)
			if err != nil || !reflect.DeepEqual(again, want) || executions != 1 || doctorHead(t, b.Store).Commit != after.Commit {
				t.Fatalf("duplicate: %+v %v, executions=%d", again, err, executions)
			}
			if mode != "normal" {
				return
			}
			changed := req
			changed.Code += " "
			if _, err := svc.Run(ctx, p, changed); !errors.Is(err, ErrConflict) {
				t.Fatalf("different code: %v", err)
			}
			changed = req
			changed.DryRun = true
			if _, err := svc.Run(ctx, p, changed); !errors.Is(err, ErrConflict) {
				t.Fatalf("different dry_run: %v", err)
			}
			applyReceiptChange(t, b, p, "write", map[string]any{"path": "/doctor", "kind": "section", "content": "diagnostics", "metadata": accessMeta("bob", "reader")})
			replacement := occupyDoctorPath(t, b.Store, probeTestPath, "live")
			again, err = svc.Run(ctx, p, req)
			if err != nil || !reflect.DeepEqual(again, want) || executions != 1 || doctorHead(t, b.Store).Commit != replacement.Commit {
				t.Fatalf("changed historical receipt: %+v %v", again, err)
			}
			if err := b.Auth.Revoke(ctx, p, p.TokenHash); err != nil {
				t.Fatal(err)
			}
			denied, err := svc.Run(ctx, p, req)
			checkDeniedReceipt(t, denied, err)
		})
	}
}
