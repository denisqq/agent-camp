package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLedgerKeepsExactCheckpointOnResume(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.md")
	os.WriteFile(plan, []byte("# Plan\n"), 0600)
	ledger := filepath.Join(dir, "progress.md")
	req := RecordRequest{Ledger: ledger, Plan: plan, Type: "task.verified", Task: "1", Base: "abc", TestExit: 0}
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
