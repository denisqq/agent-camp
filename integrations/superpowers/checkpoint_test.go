package superpowers_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/api"
	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/runner"
	"github.com/denisqq/agent-camp/camp-server/teststore"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func liveClient(t *testing.T) (*workspace.Client, *camp.Store, workspace.Binding) {
	t.Helper()
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real sandbox")
	}
	ctx := t.Context()
	store := camp.NewStore(teststore.New())
	auth := camp.NewAuth(camp.NewMemState())
	token := "integration-test-token-not-a-real-secret"
	if err := auth.Bootstrap(ctx, token); err != nil {
		t.Fatal(err)
	}
	snap, err := store.CreateSpace(ctx, camp.Space{ID: "fixture", Kind: "personal", Owner: "system"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Commit(ctx, snap, []camp.Revision{{ID: "root-rev", RecordID: "root-id", Path: "/work", Kind: "section", Content: "workspace"}}, "seed", camp.Receipt{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	script, _ := filepath.Abs("../../runner/camp_runner.py")
	pool := runner.New(runner.Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 2})
	t.Cleanup(func() { pool.Close() })
	server := httptest.NewServer(api.New(camp.NewSessions(camp.NewBroker(store, auth), pool)))
	t.Cleanup(server.Close)
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	if err := (credstore.Store{Dir: credstore.DefaultDir()}).Save("fixture", token); err != nil {
		t.Fatal(err)
	}
	if err := (profiles.Store{Dir: profiles.DefaultDir()}).Save(profiles.Profile{Name: "fixture", ServerURL: server.URL, CredentialRef: "fixture"}); err != nil {
		t.Fatal(err)
	}
	client, err := workspace.Open(ctx, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client, store, workspace.Binding{Version: 1, ServerID: "fixture", RepoID: "repo", SpaceID: "fixture", RootPath: "/work", RootDocumentID: "root-id", Enabled: true}
}
func event(id string) workspace.Checkpoint {
	return workspace.Checkpoint{Event: workspace.Event{SchemaVersion: 1, EventID: id, TaskRef: workspace.TaskRef{TaskKey: "task", Integration: "superpowers", ExecutionID: "exec"}, Type: "task.verified", At: "2026-12-02T00:00:00Z", Actor: "coordinator", Payload: map[string]any{"test_exit": 0, "text": "\"\nraise Exception('injected')\n"}}}
}
func TestCheckpointSaveReplayAndAtomicBrief(t *testing.T) {
	c, store, b := liveClient(t)
	cp := event("one")
	cp.Brief = &workspace.BriefUpdate{Create: true, Text: "first"}
	first, err := c.SaveCheckpoint(t.Context(), b, cp)
	if err != nil || first.Status != "accepted" {
		t.Fatalf("first %+v %v", first, err)
	}
	again, err := c.SaveCheckpoint(t.Context(), b, cp)
	if err != nil || again.Revision != first.Revision {
		t.Fatalf("replay %+v %v", again, err)
	}
	cp.Event.Payload["text"] = "changed"
	if _, err = c.SaveCheckpoint(t.Context(), b, cp); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("hash mismatch %v", err)
	}
	snap, _ := store.Load(t.Context(), "fixture")
	brief, _ := store.RecordByPath(t.Context(), snap, "/work/integrations/tasks/task/superpowers/brief")
	next := event("two")
	next.Brief = &workspace.BriefUpdate{DocumentID: brief.ID, ExpectedRevision: "stale", Text: "overwrite"}
	if _, err = c.SaveCheckpoint(t.Context(), b, next); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("stale %v", err)
	}
	snap, _ = store.Load(t.Context(), "fixture")
	if _, err = store.RecordByPath(t.Context(), snap, "/work/integrations/tasks/task/superpowers/events/two"); !errors.Is(err, camp.ErrNotFound) {
		t.Fatalf("partial event visible: %v", err)
	}
	rev, _ := store.ReadRevision(t.Context(), "fixture", brief.Revision)
	if rev.Content != "first" {
		t.Fatal("brief overwritten")
	}
}
func TestConcurrentCheckpoint(t *testing.T) {
	c, _, b := liveClient(t)
	cp := event("race")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := c.SaveCheckpoint(context.Background(), b, cp); errs <- err })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, workspace.ErrConflict) {
			t.Fatal(err)
		}
	}
	r, err := c.SaveCheckpoint(t.Context(), b, cp)
	if err != nil || r.Status != "accepted" {
		t.Fatalf("recovery %+v %v", r, err)
	}
}
