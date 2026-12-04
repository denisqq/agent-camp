package superpowers_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/api"
	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/runner"
	"github.com/denisqq/agent-camp/camp-server/teststore"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/denisqq/agent-camp/internal/credstore"
)

func liveClient(t *testing.T, dropReply ...bool) (*workspace.Client, *camp.Store, workspace.Binding) {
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
	handler := api.New(camp.NewSessions(camp.NewBroker(store, auth), pool))
	var dropped atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(dropReply) > 0 && dropReply[0] && r.Method == "POST" {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if strings.Contains(string(body), `"name":"run"`) && !dropped.Swap(true) {
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, r)
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					conn.Close()
				}
				return
			}
		}
		handler.ServeHTTP(w, r)
	}))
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
	return workspace.Checkpoint{Event: workspace.Event{SchemaVersion: 1, EventID: id, TaskRef: workspace.TaskRef{TaskKey: "task", Integration: "superpowers", ExecutionID: "exec"}, Type: "task.started", At: "2026-12-02T00:00:00Z", Actor: "coordinator", Payload: map[string]any{"test_exit": 0, "text": "\"\nraise Exception('injected')\n"}}}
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
func TestReadResolvesMovedID(t *testing.T) {
	c, store, b := liveClient(t)
	ctx := t.Context()
	snap, _ := store.Load(ctx, b.SpaceID)
	_, err := store.Commit(ctx, snap, []camp.Revision{{ID: "root-moved", RecordID: b.RootDocumentID, Parent: "root-rev", Path: "/moved", Kind: "section", Content: "moved"}}, "move", camp.Receipt{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Read(ctx, workspace.ReadRequest{Space: b.SpaceID, DocumentID: b.RootDocumentID, Path: "/work", Limit: 1})
	if err != nil || page["content"] != "moved" {
		t.Fatalf("%v %v", page, err)
	}
}
func TestCheckpointDetectsEditedEvent(t *testing.T) {
	c, store, b := liveClient(t)
	cp := event("tamper")
	first, err := c.SaveCheckpoint(t.Context(), b, cp)
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := store.Load(t.Context(), b.SpaceID)
	rec, _ := store.RecordByPath(t.Context(), snap, "/work/integrations/tasks/task/superpowers/events/tamper")
	_, err = store.Commit(t.Context(), snap, []camp.Revision{{ID: "edited-event", RecordID: first.DocumentID, Parent: rec.Revision, Path: rec.Path, Kind: rec.Kind, Metadata: rec.Metadata, Content: "different"}}, "edit", camp.Receipt{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.SaveCheckpoint(t.Context(), b, cp); !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("edited content accepted: %v", err)
	}
}
func TestSpaceRootBinding(t *testing.T) {
	c, _, b := liveClient(t)
	b.RootPath = "/"
	b.RootDocumentID = ""
	r, err := c.SaveCheckpoint(t.Context(), b, event("root"))
	if err != nil || r.Status != "accepted" {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestCLIConfigureOfflineRecovery(t *testing.T) {
	binary := os.Getenv("CAMP_TEST_CLI")
	if binary == "" {
		t.Skip("CAMP_TEST_CLI required")
	}
	_, _, b := liveClient(t)
	repo := t.TempDir()
	plan := filepath.Join(repo, "plan.md")
	ledger := filepath.Join(repo, "progress.md")
	os.WriteFile(plan, []byte("# Plan\n"), 0600)
	ps := profiles.Store{Dir: profiles.DefaultDir()}
	profile, _ := ps.Load("fixture")
	profile.Launcher = binary
	ps.Save(profile)
	run := func(want int, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"workspace"}, args...)...)
		out, err := cmd.CombinedOutput()
		got := 0
		if err != nil {
			if e, ok := err.(*exec.ExitError); ok {
				got = e.ExitCode()
			} else {
				t.Fatal(err)
			}
		}
		if got != want {
			t.Fatalf("exit %d want %d: %s", got, want, out)
		}
		return out
	}
	configure := []string{"configure", "--repo", repo, "--profile", "fixture", "--space", b.SpaceID, "--root-id", b.RootDocumentID, "--root-path", b.RootPath, "--server-id", b.ServerID, "--repo-id", b.RepoID, "--json"}
	run(0, configure...)
	if _, err := os.Stat(filepath.Join(repo, ".camp/workspace.json")); !os.IsNotExist(err) {
		t.Fatal("preview wrote binding")
	}
	run(0, append(configure, "--apply")...)
	run(0, "check", "--repo", repo, "--json")
	originalURL := profile.ServerURL
	profile.ServerURL = "http://127.0.0.1:1"
	ps.Save(profile)
	run(0, "bootstrap", "--repo", repo, "--json")
	run(4, "record", "--repo", repo, "--ledger", ledger, "--plan", plan, "--type", "task.started", "--task", "1", "--test-exit", "0", "--json")
	if workspace.CheckCleanup(ledger) == nil {
		t.Fatal("unsaved evidence can be deleted")
	}
	profile.ServerURL = originalURL
	ps.Save(profile)
	run(0, "resume", "--repo", repo, "--ledger", ledger, "--plan", plan, "--json")
	run(0, "cleanup-check", "--repo", repo, "--ledger", ledger, "--plan", plan, "--json")
}

func TestLostReceiptNewSession(t *testing.T) {
	c, store, b := liveClient(t, true)
	var commits atomic.Int32
	store.OnCommit = func(string) { commits.Add(1) }
	cp := event("lost")
	r, err := c.SaveCheckpoint(t.Context(), b, cp)
	if err == nil || r.Status != "unsaved" {
		t.Fatalf("lost reply %+v %v", r, err)
	}
	next, err := workspace.Open(t.Context(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	r, err = next.SaveCheckpoint(t.Context(), b, cp)
	if err != nil || r.Status != "accepted" || commits.Load() != 1 {
		t.Fatalf("recovery %+v %v commits %d", r, err, commits.Load())
	}
}
func TestNativeHelpersWithRealCLI(t *testing.T) {
	binary := os.Getenv("CAMP_TEST_CLI")
	source := os.Getenv("CAMP_TEST_SUPERPOWERS")
	if binary == "" || source == "" {
		t.Skip("CAMP_TEST_CLI and CAMP_TEST_SUPERPOWERS required")
	}
	_, _, b := liveClient(t)
	repo := t.TempDir()
	plan := filepath.Join(repo, "plan.md")
	os.WriteFile(plan, []byte("# Plan\n## Task 1: smoke\n- [ ] Verify smoke.\n"), 0600)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v %s", err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-qm", "fixture")
	if err := workspace.SaveBinding(repo, b, workspace.LocalBinding{Profile: "fixture", Launcher: binary}); err != nil {
		t.Fatal(err)
	}
	run := func(script string, args ...string) {
		t.Helper()
		cmd := exec.Command("bash", append([]string{filepath.Join(source, "skills/executing-plans/scripts", script)}, args...)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v %s", script, err, out)
		}
	}
	run("task-start", "plan.md", "1")
	head := exec.Command("git", "-C", repo, "rev-parse", "HEAD")
	base, _ := head.Output()
	run("task-done", "plan.md", "1", strings.TrimSpace(string(base)), "--", "bash", "-c", "printf 'ok smoke\\n'")
	ledger := filepath.Join(repo, ".superpowers/sdd/plan/progress.md")
	if err := workspace.CheckCleanup(ledger); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	verified := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "Camp checkpoint: ") {
			var cp workspace.Checkpoint
			if workspace.Decode([]byte(strings.TrimPrefix(line, "Camp checkpoint: ")), &cp) != nil {
				t.Fatal("bad checkpoint")
			}
			if cp.Event.Type == "task.verified" {
				v := cp.Event.Payload["verification"].(map[string]any)
				verified = strings.Contains(v["command"].(string), "ok smoke")
			}
		}
	}
	if !verified {
		t.Fatal("native verification evidence not saved")
	}
}

func TestWorkflowDestinationWithoutFolder(t *testing.T) {
	binary := os.Getenv("CAMP_TEST_CLI")
	if binary == "" {
		t.Skip("requires compiled CLI")
	}
	_, store, b := liveClient(t)
	if _, err := store.CreateSpace(t.Context(), camp.Space{ID: "second", Kind: "personal", Owner: "system"}); err != nil {
		t.Fatal(err)
	}
	ps := profiles.Store{Dir: profiles.DefaultDir()}
	p, err := ps.Load("fixture")
	if err != nil {
		t.Fatal(err)
	}
	p.Launcher = binary
	if err := ps.Save(p); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	run := func(file string, args ...string) {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"workspace", "record", "--repo", repo, "--ledger", filepath.Join(repo, file+".progress"), "--plan", filepath.Join(repo, file), "--artifact", filepath.Join(repo, file), "--json"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("accepted")) {
			t.Fatalf("%v %s", err, out)
		}
	}
	for _, file := range []string{"design", "plan", "other"} {
		if err := os.WriteFile(filepath.Join(repo, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("design", "--type", "design.approved", "--approved-by", "user", "--scope", "design", "--profile", "fixture", "--space", b.SpaceID, "--root-id", b.RootDocumentID, "--root-path", b.RootPath)
	run("plan", "--type", "plan.recorded", "--inherit-ledger", filepath.Join(repo, "design.progress"))
	run("plan", "--type", "task.started")
	// A worker uses a separate ledger but shares the execution and destination.
	planLedger := filepath.Join(repo, "plan.progress")
	refs, err := workspace.LedgerRefs(planLedger)
	if err != nil {
		t.Fatal(err)
	}
	task := refs["task"].(workspace.TaskRef)
	worker := filepath.Join(repo, "worker.progress")
	cmd := exec.Command(binary, "workspace", "record", "--json", "--repo", repo,
		"--ledger", worker, "--plan", filepath.Join(repo, "plan"), "--type", "review.recorded",
		"--actor", "worker", "--task-key", task.TaskKey, "--execution-id", task.ExecutionID,
		"--destination-ledger", planLedger)
	if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte(`"status":"accepted"`)) {
		t.Fatalf("worker record: %v %s", err, out)
	}
	d, ok, err := workspace.WorkflowDestination(worker, repo, filepath.Join(repo, "plan"))
	if err != nil || !ok || d.Binding.RootPath != "/work" {
		t.Fatal(d, ok, err)
	}

	// A malformed first request must leave the ledger free to choose a destination.
	bad := exec.Command(binary, "workspace", "record", "--json", "--repo", repo,
		"--ledger", filepath.Join(repo, "other.progress"), "--plan", filepath.Join(repo, "other"),
		"--type", "design.approved", "--space", "fixture")
	if out, err := bad.CombinedOutput(); err == nil {
		t.Fatalf("invalid approval accepted: %s", out)
	}

	run("other", "--type", "plan.recorded", "--space", "second")
	for file, root := range map[string]string{"design": "/work", "plan": "/work", "other": "/"} {
		d, ok, err := workspace.WorkflowDestination(filepath.Join(repo, file+".progress"), repo, filepath.Join(repo, file))
		if err != nil || !ok || d.Binding.RootPath != root || (file == "other" && d.Binding.SpaceID != "second") {
			t.Fatal(file, d, err)
		}
		cmd := exec.Command(binary, "workspace", "resume", "--repo", repo, "--ledger", filepath.Join(repo, file+".progress"), "--plan", filepath.Join(repo, file), "--json")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	source := os.Getenv("CAMP_TEST_SUPERPOWERS")
	if source != "" {
		cmd := exec.Command("git", "init", "-q", repo)
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command("git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-qm", "fixture")
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		plan := filepath.Join(repo, "native.md")
		if err := os.WriteFile(plan, []byte("# Plan\n## Task 1: smoke\nVerify smoke.\n"), 0600); err != nil {
			t.Fatal(err)
		}
		export := exec.Command("bash", filepath.Join(source, "skills/subagent-driven-development/scripts/task-brief"), "native.md", "1", filepath.Join(t.TempDir(), "brief.md"))
		export.Dir = repo
		if out, err := export.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		if _, err := os.Stat(filepath.Join(repo, ".superpowers")); !os.IsNotExist(err) {
			t.Fatal("explicit brief export created scratch", err)
		}
		ledger := filepath.Join(repo, ".superpowers/sdd/native/progress.md")
		cmd = exec.Command(binary, "workspace", "record", "--repo", repo, "--ledger", ledger, "--plan", plan, "--artifact", plan, "--type", "plan.recorded", "--profile", "fixture", "--space", "fixture", "--json")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
		for _, args := range [][]string{{"task-start", "native.md", "1"}, {"task-done", "native.md", "1", "HEAD", "--", "true"}} {
			cmd = exec.Command("bash", append([]string{filepath.Join(source, "skills/executing-plans/scripts", args[0])}, args[1:]...)...)
			cmd.Dir = repo
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
		}
		raw, err := os.ReadFile(ledger)
		if err != nil || !bytes.Contains(raw, []byte(`"type":"task.verified"`)) || workspace.CheckCleanup(ledger) != nil {
			t.Fatal("unbound native helpers failed", err, string(raw))
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".camp")); !os.IsNotExist(err) {
		t.Fatal("unexpected folder binding", err)
	}

	run("other", "--type", "plan.recorded", "--space", "second", "--remember-folder")
	folder, err := workspace.LoadBinding(repo)
	if err != nil || folder.SpaceID != "second" {
		t.Fatal("remember folder failed", folder, err)
	}
	// Pin a plan that starts using the folder default, then change that default.
	if err := os.WriteFile(filepath.Join(repo, "default"), []byte("plan"), 0600); err != nil {
		t.Fatal(err)
	}
	run("default", "--type", "plan.recorded")
	if err := os.WriteFile(filepath.Join(repo, "change"), []byte("plan"), 0600); err != nil {
		t.Fatal(err)
	}
	run("change", "--type", "plan.recorded", "--space", "fixture", "--remember-folder")
	run("default", "--type", "task.started")
	pinned, ok, err := workspace.WorkflowDestination(filepath.Join(repo, "default.progress"), repo, filepath.Join(repo, "default"))
	if err != nil || !ok || pinned.Binding.SpaceID != "second" {
		t.Fatal(pinned, ok, err)
	}
	run("plan", "--type", "task.started", "--task", "2")
}

func TestFirstWorkflowRecordSurvivesUnavailableCamp(t *testing.T) {
	binary := os.Getenv("CAMP_TEST_CLI")
	if binary == "" {
		t.Skip("requires compiled CLI")
	}
	liveClient(t)
	ps := profiles.Store{Dir: profiles.DefaultDir()}
	p, err := ps.Load("fixture")
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(p.ServerURL)
	if err != nil {
		t.Fatal(err)
	}
	var online atomic.Bool
	proxy := httputil.NewSingleHostReverseProxy(target)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !online.Load() {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	p.ServerURL = server.URL
	p.Launcher = binary
	if err := ps.Save(p); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	plan := filepath.Join(repo, "plan.md")
	ledger := filepath.Join(repo, "progress.md")
	if err := os.WriteFile(plan, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--json", "--repo", repo, "--ledger", ledger, "--plan", plan}
	cmd := exec.Command(binary, append([]string{"workspace", "record"}, append(args, "--type", "plan.recorded", "--artifact", plan, "--space", "fixture")...)...)
	out, err := cmd.CombinedOutput()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 4 {
		t.Fatalf("expected offline error: %v %s", err, out)
	}
	pending, err := workspace.Unsaved(ledger)
	if err != nil || len(pending) != 1 || pending[0].Event.Payload["artifact_text"] != "original" {
		t.Fatal(pending, err)
	}
	online.Store(true)
	cmd = exec.Command(binary, append([]string{"workspace", "resume"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte(`"status":"accepted"`)) {
		t.Fatalf("resume: %v %s", err, out)
	}
	if err := workspace.CheckCleanup(ledger); err != nil {
		t.Fatal(err)
	}
}
