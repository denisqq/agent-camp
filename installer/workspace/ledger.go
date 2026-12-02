package workspace

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const checkpointPrefix = "Camp checkpoint: "
const savedPrefix = "Camp saved: "

type RecordRequest struct {
	Ledger, Plan, Type, Task, Base, Actor, Artifact, ApprovedBy, Scope, RepoID, TaskKey, ExecutionID string
	TestExit                                                                                         int
}

func fileHash(filename string) (string, error) {
	b, err := os.ReadFile(filename)
	if err != nil {
		return "", ErrInvalid
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}
func gitValue(dir string, args ...string) string {
	b, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func SnapshotArtifact(repoID, filename string) (SourceRef, error) {
	abs, err := filepath.Abs(filename)
	if err != nil {
		return SourceRef{}, ErrInvalid
	}
	hash, err := fileHash(abs)
	if err != nil {
		return SourceRef{}, err
	}
	dir := filepath.Dir(abs)
	commit := gitValue(dir, "rev-parse", "HEAD")
	root := gitValue(dir, "rev-parse", "--show-toplevel")
	p := abs
	if root != "" {
		p, err = filepath.Rel(root, abs)
		if err != nil {
			return SourceRef{}, ErrInvalid
		}
	}
	return SourceRef{RepoID: repoID, Path: p, Commit: commit, SHA256: hash, Dirty: commit == "" || gitValue(dir, "status", "--porcelain", "--", abs) != ""}, nil
}

// CheckResume reads current local sources; it never infers approval from a receipt.
// Relative paths are resolved by the caller's repository working directory.
func CheckResume(inputs []SourceRef) error {
	for _, r := range inputs {
		if r.DocumentID != "" {
			return ErrInvalid
		} // Camp refs must be re-read through MCP.
		hash, err := fileHash(r.Path)
		if err != nil || hash != r.SHA256 {
			return ErrConflict
		}
		if r.Commit != "" {
			if gitValue(filepath.Dir(r.Path), "cat-file", "-t", r.Commit) != "commit" {
				return ErrConflict
			}
		}
	}
	return nil
}
func ledgerLines(f *os.File) ([]Checkpoint, map[string]bool, error) {
	if _, err := f.Seek(0, 0); err != nil {
		return nil, nil, err
	}
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 4096), MaxCheckpointBytes+4096)
	var cps []Checkpoint
	saved := map[string]bool{}
	for s.Scan() {
		line := s.Text()
		if strings.HasPrefix(line, checkpointPrefix) {
			var cp Checkpoint
			if Decode([]byte(strings.TrimPrefix(line, checkpointPrefix)), &cp) != nil {
				return nil, nil, ErrInvalid
			}
			cps = append(cps, cp)
		}
		if strings.HasPrefix(line, savedPrefix) {
			saved[strings.TrimPrefix(line, savedPrefix)] = true
		}
	}
	return cps, saved, s.Err()
}
func withLedger(filename string, fn func(*os.File) error) error {
	if filename == "" {
		return ErrInvalid
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return ErrInvalid
	}
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return ErrInvalid
	}
	defer f.Close()
	if lockLedger(f) != nil {
		return ErrInvalid
	}
	defer unlockLedger(f)
	if err = fn(f); err != nil {
		return err
	}
	return f.Sync()
}
func PrepareRecord(r RecordRequest) (Checkpoint, error) {
	var out Checkpoint
	if r.Type == "task.verified" && r.TestExit != 0 {
		return out, ErrInvalid
	}
	abs, err := filepath.Abs(r.Plan)
	if err != nil {
		return out, ErrInvalid
	}
	input, err := SnapshotArtifact(r.RepoID, abs)
	if err != nil {
		return out, err
	}
	// An absolute path in the local ledger pins recovery to its source host.
	// Persisted events keep a repository-relative path when one exists.
	task := sha256.Sum256([]byte(r.RepoID + ":" + input.Path))
	taskKey := hex.EncodeToString(task[:16])
	if r.TaskKey != "" {
		if !validSegment(r.TaskKey) {
			return out, ErrInvalid
		}
		taskKey = r.TaskKey
	}
	if r.ExecutionID != "" && !validSegment(r.ExecutionID) {
		return out, ErrInvalid
	}
	actor := r.Actor
	if actor == "" {
		actor = "coordinator"
	}
	payload := map[string]any{"plan_hash": input.SHA256, "task_number": r.Task, "base": r.Base, "commit": input.Commit}
	if r.Type == "task.verified" {
		payload["test_exit"] = 0
	}
	inputs := []SourceRef{input}
	if r.Artifact != "" {
		artifact, err := SnapshotArtifact(r.RepoID, r.Artifact)
		if err != nil {
			return out, err
		}
		content, err := os.ReadFile(r.Artifact)
		if err != nil || len(content) > 24000 {
			return out, ErrInvalid
		}
		inputs = append(inputs, artifact)
		payload["artifact_text"] = string(content)
		payload["content_hash"] = artifact.SHA256
	}
	if r.Type == "design.approved" || r.Type == "plan.approved" {
		if r.ApprovedBy == "" || r.Scope == "" || r.Artifact == "" {
			return out, ErrInvalid
		}
		payload["approved_by"] = r.ApprovedBy
		payload["scope"] = r.Scope
	}
	// Identity excludes timestamp. On resume the original full envelope, including
	// its timestamp, is reused from the ledger rather than reconstructed.
	identity, _ := json.Marshal(map[string]any{"type": r.Type, "task": r.Task, "actor": actor, "inputs": inputs, "payload": payload})
	key := sha256.Sum256(identity)
	err = withLedger(r.Ledger, func(f *os.File) error {
		cps, _, err := ledgerLines(f)
		if err != nil {
			return err
		}
		if len(cps) > 0 && cps[0].Event.TaskRef.TaskKey != taskKey {
			return ErrConflict
		}
		execution := r.ExecutionID
		if len(cps) > 0 {
			if r.ExecutionID != "" && r.ExecutionID != cps[0].Event.TaskRef.ExecutionID {
				return ErrConflict
			}
			execution = cps[0].Event.TaskRef.ExecutionID
		}
		if execution == "" {
			buf := make([]byte, 16)
			if _, err := rand.Read(buf); err != nil {
				return err
			}
			execution = hex.EncodeToString(buf)
		}
		if r.Type == "execution.started" {
			for _, cp := range cps {
				if cp.Event.Type == "execution.started" {
					out = cp
					return nil
				}
			}
		}
		eventHash := sha256.Sum256(append([]byte(execution), key[:]...))
		eventID := hex.EncodeToString(eventHash[:16])
		for _, cp := range cps {
			if cp.Event.EventID == eventID {
				out = cp
				return nil
			}
		}
		at := time.Now().UTC().Format(time.RFC3339)
		if r.Type == "design.approved" || r.Type == "plan.approved" {
			payload["approved_at"] = at
		}
		out = Checkpoint{Event: Event{SchemaVersion: 1, EventID: eventID, TaskRef: TaskRef{TaskKey: taskKey, Integration: "superpowers", ExecutionID: execution}, Type: r.Type, At: at, Actor: actor, Inputs: inputs, Payload: payload}}
		if _, err := checkpointCode(Binding{RootPath: "/"}, out); err != nil {
			return err
		}
		if out.Validate() != nil {
			return ErrInvalid
		}
		data, _ := json.Marshal(out)
		_, err = fmt.Fprintf(f, "\n%s%s\n", checkpointPrefix, data)
		return err
	})
	return out, err
}
func MarkSaved(ledger, eventID string) error {
	if !validSegment(eventID) {
		return ErrInvalid
	}
	return withLedger(ledger, func(f *os.File) error {
		cps, saved, err := ledgerLines(f)
		if err != nil {
			return err
		}
		if saved[eventID] {
			return nil
		}
		found := false
		for _, cp := range cps {
			if cp.Event.EventID == eventID {
				found = true
			}
		}
		if !found {
			return ErrInvalid
		}
		_, err = fmt.Fprintf(f, "%s%s\n", savedPrefix, eventID)
		return err
	})
}
func Unsaved(ledger string) ([]Checkpoint, error) {
	var pending []Checkpoint
	err := withLedger(ledger, func(f *os.File) error {
		cps, saved, err := ledgerLines(f)
		if err != nil {
			return err
		}
		for _, cp := range cps {
			if !saved[cp.Event.EventID] {
				pending = append(pending, cp)
			}
		}
		return nil
	})
	return pending, err
}
func CheckCleanup(ledger string) error {
	cps, err := Unsaved(ledger)
	if err != nil {
		return err
	}
	if len(cps) > 0 {
		return ErrUnavailable
	}
	return nil
}

func ValidateResume(ledger, plan string) error {
	if plan == "" {
		return ErrInvalid
	}
	root := gitValue(filepath.Dir(plan), "rev-parse", "--show-toplevel")
	if root == "" {
		root = filepath.Dir(plan)
	}
	return withLedger(ledger, func(f *os.File) error {
		cps, _, err := ledgerLines(f)
		if err != nil {
			return err
		}
		latest := map[string]SourceRef{}
		approved := map[string]SourceRef{}
		for _, cp := range cps {
			for _, ref := range cp.Event.Inputs {
				latest[ref.Path] = ref
				if cp.Event.Type == "design.approved" || cp.Event.Type == "plan.approved" {
					if ref.SHA256 == cp.Event.Payload["content_hash"] {
						approved[ref.Path] = ref
					}
				}
			}
		}
		for key, ref := range approved {
			latest[key] = ref
		}
		for _, ref := range latest {
			if !filepath.IsAbs(ref.Path) {
				ref.Path = filepath.Join(root, ref.Path)
			}
			if err := CheckResume([]SourceRef{ref}); err != nil {
				return err
			}
		}
		return nil
	})
}

// LedgerRefs returns bounded routing/version references for child agents, never
// the artifact payload or private profile credentials.
func LedgerRefs(ledger string) (map[string]any, error) {
	var out map[string]any
	err := withLedger(ledger, func(f *os.File) error {
		cps, _, err := ledgerLines(f)
		if err != nil {
			return err
		}
		if len(cps) == 0 {
			return ErrInvalid
		}
		last := cps[len(cps)-1].Event
		out = map[string]any{"task": last.TaskRef, "inputs": last.Inputs}
		return nil
	})
	return out, err
}
