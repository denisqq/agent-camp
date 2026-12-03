package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLedgerKeepsExactCheckpointOnResume(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.md")
	os.WriteFile(plan, []byte("# Plan\n"), 0600)
	ledger := filepath.Join(dir, "progress.md")
	req := RecordRequest{Ledger: ledger, Plan: plan, Type: "task.started", Task: "1", Base: "abc", TestExit: 0}
	first, err := PrepareRecord(req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := PrepareRecord(req)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := first.Hash()
	b, _ := again.Hash()
	if a != b {
		t.Fatal("resume changed event identity")
	}
	if err := CheckCleanup(ledger); err == nil {
		t.Fatal("cleanup allowed while unsaved")
	}
	if err := MarkSaved(ledger, first.Event.EventID); err != nil {
		t.Fatal(err)
	}
	if err := CheckCleanup(ledger); err != nil {
		t.Fatal(err)
	}
}
func TestFailedTestCannotRecordVerified(t *testing.T) {
	if _, err := PrepareRecord(RecordRequest{Type: "task.verified", TestExit: 1}); err == nil {
		t.Fatal("failed verification recorded")
	}
}
func TestResumeDetectsChangedApprovedArtifact(t *testing.T) {
	p := filepath.Join(t.TempDir(), "plan.md")
	os.WriteFile(p, []byte("first"), 0600)
	ref, err := SnapshotArtifact("repo", p)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("changed"), 0600)
	if CheckResume([]SourceRef{ref}) == nil {
		t.Fatal("changed source accepted")
	}
}
func TestApprovalDoesNotSurviveLaterUnapprovedSnapshot(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "plan.md")
	l := filepath.Join(dir, "progress.md")
	os.WriteFile(p, []byte("first"), 0600)
	_, err := PrepareRecord(RecordRequest{Ledger: l, Plan: p, Artifact: p, Type: "plan.approved", ApprovedBy: "user", Scope: "implementation"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("edited"), 0600)
	_, err = PrepareRecord(RecordRequest{Ledger: l, Plan: p, Artifact: p, Type: "plan.recorded"})
	if err != nil {
		t.Fatal(err)
	}
	if ValidateResume(l, p) == nil {
		t.Fatal("new draft inherited old approval")
	}
}
func TestWorkerCannotUpdateCoordinatorBrief(t *testing.T) {
	cp := sampleCheckpoint()
	cp.Event.Actor = "worker-1"
	cp.Brief = &BriefUpdate{Create: true, Text: "take over"}
	if cp.Validate() == nil {
		t.Fatal("worker can update aggregate brief")
	}
}
func TestLedgerSeparatesWorktrees(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "plan.md")
	os.WriteFile(p, []byte("plan"), 0600)
	a, _ := PrepareRecord(RecordRequest{Ledger: filepath.Join(dir, "a"), Plan: p, RepoID: "repo-a", Type: "task.started"})
	b, _ := PrepareRecord(RecordRequest{Ledger: filepath.Join(dir, "b"), Plan: p, RepoID: "repo-b", Type: "task.started"})
	if a.Event.TaskRef.TaskKey == b.Event.TaskRef.TaskKey {
		t.Fatal("worktrees mixed")
	}
}
func TestCleanupRejectsMissingLedger(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing.md")
	if CheckCleanup(p) == nil {
		t.Fatal("cleanup allowed missing ledger")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("read check created ledger")
	}
}
func TestResumeRejectsWrongPlan(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.md")
	b := filepath.Join(dir, "b.md")
	l := filepath.Join(dir, "progress.md")
	os.WriteFile(a, []byte("A"), 0600)
	os.WriteFile(b, []byte("B"), 0600)
	if _, err := PrepareRecord(RecordRequest{Ledger: l, Plan: a, Type: "task.started"}); err != nil {
		t.Fatal(err)
	}
	if ValidateResume(l, b) == nil {
		t.Fatal("wrong plan accepted")
	}
}
func TestVerifiedRequiresEvidence(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "plan.md")
	os.WriteFile(p, []byte("plan"), 0600)
	if _, err := PrepareRecord(RecordRequest{Ledger: filepath.Join(dir, "progress.md"), Plan: p, Type: "task.verified", TestExit: 0}); err == nil {
		t.Fatal("verified without test evidence")
	}
}
func TestDesignApprovalPlanExecutionContinuity(t *testing.T) {
	dir := t.TempDir()
	design := filepath.Join(dir, "design.md")
	plan := filepath.Join(dir, "plan.md")
	dledger := filepath.Join(dir, "design-progress.md")
	pledger := filepath.Join(dir, "plan-progress.md")
	os.WriteFile(design, []byte("approved design"), 0600)
	os.WriteFile(plan, []byte("plan from design"), 0600)
	d, err := PrepareRecord(RecordRequest{Ledger: dledger, Plan: design, Artifact: design, Type: "design.approved", ApprovedBy: "user", Scope: "design"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareRecord(RecordRequest{Ledger: pledger, Plan: plan, Artifact: plan, Type: "plan.recorded", InheritLedger: dledger})
	if err != nil {
		t.Fatal(err)
	}
	if p.Event.TaskRef != d.Event.TaskRef || len(p.Event.Inputs) < 3 {
		t.Fatal("design identity/inputs lost")
	}
	a, err := PrepareRecord(RecordRequest{Ledger: pledger, Plan: plan, Artifact: plan, Type: "plan.approved", ApprovedBy: "user", Scope: "implementation"})
	if err != nil {
		t.Fatal(err)
	}
	e, err := PrepareRecord(RecordRequest{Ledger: pledger, Plan: plan, Type: "execution.started"})
	if err != nil || e.Event.TaskRef != a.Event.TaskRef {
		t.Fatalf("execution lost identity %v", err)
	}
}
func TestLedgerRejectsWrongBindingBeforeReplay(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.md")
	l := filepath.Join(dir, "progress.md")
	os.WriteFile(plan, []byte("plan"), 0600)
	b := Binding{Version: 1, ServerID: "s", RepoID: "repo", SpaceID: "space", RootPath: "/", Enabled: true}
	_, err := PrepareRecord(RecordRequest{Ledger: l, Plan: plan, Repo: dir, Binding: b, Type: "task.started"})
	if err != nil {
		t.Fatal(err)
	}
	b.SpaceID = "other"
	if ValidateLedgerOwner(l, dir, plan, b) == nil {
		t.Fatal("wrong space can replay")
	}
}
func TestVerifiedRecordsCommandAndDirtyCode(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v %s", err, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".superpowers/\n"), 0600)
	plan := filepath.Join(dir, "plan.md")
	os.WriteFile(plan, []byte("plan"), 0600)
	source := filepath.Join(dir, "source.go")
	os.WriteFile(source, []byte("original"), 0600)
	git("add", ".")
	git("-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-qm", "initial")
	os.WriteFile(source, []byte("dirty tested code"), 0600)
	scratch := filepath.Join(dir, ".superpowers")
	os.MkdirAll(scratch, 0700)
	command := filepath.Join(scratch, "command")
	log := filepath.Join(scratch, "output")
	os.WriteFile(command, []byte("go test ./..."), 0600)
	os.WriteFile(log, []byte("ok fixture"), 0600)
	req := RecordRequest{Ledger: filepath.Join(scratch, "progress.md"), Plan: plan, Type: "task.verified", VerificationCommandFile: command, VerificationLog: log}
	first, err := PrepareRecord(req)
	if err != nil {
		t.Fatal(err)
	}
	v := first.Event.Payload["verification"].(map[string]any)
	code := v["tested_code"].(map[string]any)
	if v["command"] != "go test ./..." || code["dirty"] != true || len(v["output_sha256"].(string)) != 64 {
		t.Fatalf("evidence lost %+v", v)
	}
	same, err := PrepareRecord(req)
	if err != nil || same.Event.EventID != first.Event.EventID {
		t.Fatalf("replay changed %v", err)
	}
	os.WriteFile(command, []byte("go test -race ./..."), 0600)
	next, err := PrepareRecord(req)
	if err != nil || next.Event.EventID == first.Event.EventID {
		t.Fatalf("different command collapsed %v", err)
	}
}
func TestTaskStartRejectsChangedApproval(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "plan.md")
	l := filepath.Join(dir, "progress.md")
	os.WriteFile(p, []byte("approved"), 0600)
	_, err := PrepareRecord(RecordRequest{Ledger: l, Plan: p, Artifact: p, Type: "plan.approved", ApprovedBy: "user", Scope: "execution"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("edited"), 0600)
	if _, err := PrepareRecord(RecordRequest{Ledger: l, Plan: p, Type: "task.started"}); err == nil {
		t.Fatal("started changed plan without renewed approval")
	}
}

func TestRecordRejectsInvalidArtifactText(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "design.md")
	if err := os.WriteFile(p, []byte{0xff}, 0600); err != nil {
		t.Fatal(err)
	}
	_, err := PrepareRecord(RecordRequest{Ledger: filepath.Join(dir, "progress.md"), Plan: p, Artifact: p, Type: "design.recorded"})
	if err != ErrInvalid {
		t.Fatalf("got %v, want invalid artifact", err)
	}
}

func TestFreshLedgerAtReusedPathHasNoDestination(t *testing.T) {
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	plan := filepath.Join(repo, "plan.md")
	ledger := filepath.Join(repo, "progress")
	if err := os.WriteFile(plan, []byte("plan"), 0600); err != nil {
		t.Fatal(err)
	}
	d := Destination{Repo: repo, Plan: plan, Profile: "fixture", Binding: Binding{Version: 1, ServerID: "server", RepoID: "repo", SpaceID: "space", RootPath: "/", Enabled: true}}
	if err := SaveWorkflowDestination(ledger, d, "/bin/camp"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ledger); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := WorkflowDestination(ledger, repo, plan); ok || err != nil {
		t.Fatalf("fresh work reused old destination: %v", err)
	}
}
