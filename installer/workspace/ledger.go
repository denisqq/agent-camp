package workspace

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const checkpointPrefix = "Camp checkpoint: "
const savedPrefix = "Camp saved: "
const destinationPrefix = "Camp destination key: "
const ownerPrefix = "Camp owner: "

type RecordRequest struct {
	Ledger, Plan, Type, Task, Base, Actor, Artifact, ApprovedBy, Scope, RepoID, TaskKey, ExecutionID string
	Repo, InheritLedger, VerificationCommandFile, VerificationLog                                    string
	Binding                                                                                          Binding
	TestExit                                                                                         int
	Preview                                                                                          bool
}
type ledgerOwner struct {
	Version     int     `json:"version"`
	Repo        string  `json:"repo"`
	Plan        string  `json:"plan"`
	Binding     Binding `json:"binding"`
	TaskKey     string  `json:"task_key"`
	ExecutionID string  `json:"execution_id"`
}
type ledgerState struct {
	DestinationKey string
	Owner          *ledgerOwner
	Checkpoints    []Checkpoint
	Saved          map[string]bool
}

func canonical(p string) (string, error) {
	a, err := filepath.Abs(p)
	if err != nil {
		return "", ErrInvalid
	}
	resolved, err := filepath.EvalSymlinks(a)
	if err != nil {
		return "", ErrInvalid
	}
	return resolved, nil
}
func fileHash(filename string) (string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return "", ErrInvalid
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", ErrInvalid
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func gitValue(dir string, args ...string) string {
	b, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
func SnapshotArtifact(repoID, filename string) (SourceRef, error) {
	abs, err := canonical(filename)
	if err != nil {
		return SourceRef{}, err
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
func CheckResume(inputs []SourceRef) error {
	for _, r := range inputs {
		if r.DocumentID != "" {
			return ErrInvalid
		}
		hash, err := fileHash(r.Path)
		if err != nil || hash != r.SHA256 {
			return ErrConflict
		}
		if r.Commit != "" && gitValue(filepath.Dir(r.Path), "cat-file", "-t", r.Commit) != "commit" {
			return ErrConflict
		}
	}
	return nil
}
func readLedger(f *os.File) (ledgerState, error) {
	st := ledgerState{Saved: map[string]bool{}}
	if _, err := f.Seek(0, 0); err != nil {
		return st, err
	}
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 4096), MaxCheckpointBytes+4096)
	for s.Scan() {
		line := s.Text()
		switch {
		case strings.HasPrefix(line, destinationPrefix):
			key := strings.TrimPrefix(line, destinationPrefix)
			if _, err := hex.DecodeString(key); err != nil || len(key) != 32 || st.DestinationKey != "" {
				return st, ErrInvalid
			}
			st.DestinationKey = key
		case strings.HasPrefix(line, ownerPrefix):
			if st.Owner != nil {
				return st, ErrInvalid
			}
			var owner ledgerOwner
			if Decode([]byte(strings.TrimPrefix(line, ownerPrefix)), &owner) != nil || owner.Version != 1 || !filepath.IsAbs(owner.Plan) || !filepath.IsAbs(owner.Repo) || !validSegment(owner.TaskKey) || !validSegment(owner.ExecutionID) {
				return st, ErrInvalid
			}
			st.Owner = &owner
		case strings.HasPrefix(line, checkpointPrefix):
			var cp Checkpoint
			if Decode([]byte(strings.TrimPrefix(line, checkpointPrefix)), &cp) != nil || cp.Validate() != nil {
				return st, ErrInvalid
			}
			st.Checkpoints = append(st.Checkpoints, cp)
		case strings.HasPrefix(line, savedPrefix):
			st.Saved[strings.TrimPrefix(line, savedPrefix)] = true
		}
	}
	if err := s.Err(); err != nil {
		return st, ErrInvalid
	}
	if len(st.Checkpoints) > 0 && st.Owner == nil {
		return st, ErrInvalid
	}
	for _, cp := range st.Checkpoints {
		if cp.Event.TaskRef.TaskKey != st.Owner.TaskKey || cp.Event.TaskRef.ExecutionID != st.Owner.ExecutionID {
			return st, ErrInvalid
		}
	}
	return st, nil
}
func withLedger(filename string, create bool, fn func(*os.File) error) error {
	if filename == "" {
		return ErrInvalid
	}
	flags := os.O_RDWR | os.O_APPEND
	if create {
		flags |= os.O_CREATE
		if os.MkdirAll(filepath.Dir(filename), 0700) != nil {
			return ErrInvalid
		}
	}
	f, err := os.OpenFile(filename, flags, 0600)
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
	if create {
		return f.Sync()
	}
	return nil
}
func existingLedger(filename string) (ledgerState, error) {
	var st ledgerState
	err := withLedger(filename, false, func(f *os.File) error {
		var err error
		st, err = readLedger(f)
		if err != nil {
			return err
		}
		if st.Owner == nil || len(st.Checkpoints) == 0 {
			return ErrInvalid
		}
		return nil
	})
	return st, err
}
func sameBinding(a, b Binding) bool { return a == b }
func ValidateLedgerOwner(ledger, repo, plan string, b Binding) error {
	st, err := existingLedger(ledger)
	if err != nil {
		return err
	}
	r, err := canonical(repo)
	if err != nil {
		return err
	}
	p := st.Owner.Plan
	if plan != "" {
		p, err = canonical(plan)
		if err != nil {
			return err
		}
	}
	if st.Owner.Repo != r || st.Owner.Plan != p || !sameBinding(st.Owner.Binding, b) {
		return ErrConflict
	}
	return nil
}
func verification(r RecordRequest, repo string) (map[string]any, error) {
	if r.VerificationCommandFile == "" || r.VerificationLog == "" {
		return nil, ErrInvalid
	}
	f, err := os.Open(r.VerificationCommandFile)
	if err != nil {
		return nil, ErrInvalid
	}
	command, err := io.ReadAll(io.LimitReader(f, 4097))
	f.Close()
	if err != nil || len(command) > 4096 || strings.TrimSpace(string(command)) == "" {
		return nil, ErrInvalid
	}
	digest, err := fileHash(r.VerificationLog)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(r.VerificationLog)
	if err != nil {
		return nil, ErrInvalid
	}
	code, err := testedCode(repo)
	if err != nil {
		return nil, err
	}
	return map[string]any{"command": strings.TrimSpace(string(command)), "output_sha256": digest, "output_bytes": info.Size(), "test_exit": 0, "tested_code": code}, nil
}

// Hash tested code without placing raw source, paths or logs in shared payloads.
func testedCode(repo string) (map[string]any, error) {
	head := gitValue(repo, "rev-parse", "HEAD")
	if head == "" {
		return nil, ErrInvalid
	}
	status, err := exec.Command("git", "-C", repo, "status", "--porcelain", "--untracked-files=all").Output()
	if err != nil {
		return nil, ErrInvalid
	}
	diff := sha256.New()
	cmd := exec.Command("git", "-C", repo, "diff", "--binary", "HEAD")
	cmd.Stdout = diff
	if cmd.Run() != nil {
		return nil, ErrInvalid
	}
	files, err := exec.Command("git", "-C", repo, "ls-files", "--others", "--exclude-standard", "-z").Output()
	if err != nil {
		return nil, ErrInvalid
	}
	for _, p := range strings.Split(string(files), "\x00") {
		if p == "" {
			continue
		}
		filename := filepath.Join(repo, p)
		info, err := os.Lstat(filename)
		if err != nil {
			return nil, ErrInvalid
		}
		var hash string
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(filename)
			if err != nil {
				return nil, ErrInvalid
			}
			h := sha256.Sum256([]byte(target))
			hash = hex.EncodeToString(h[:])
		} else if info.Mode().IsRegular() {
			hash, err = fileHash(filename)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, ErrInvalid
		}
		fmt.Fprintf(diff, "\x00%s\x00%s", p, hash)
	}
	stHash := sha256.Sum256(status)
	return map[string]any{"head": head, "dirty": len(status) > 0, "state_sha256": hex.EncodeToString(diff.Sum(nil)), "status_sha256": hex.EncodeToString(stHash[:])}, nil
}
func PrepareRecord(r RecordRequest) (Checkpoint, error) {
	var out Checkpoint
	if r.Type == "task.verified" && r.TestExit != 0 {
		return out, ErrInvalid
	}
	plan, err := canonical(r.Plan)
	if err != nil {
		return out, err
	}
	repo := r.Repo
	if repo == "" {
		repo = gitValue(filepath.Dir(plan), "rev-parse", "--show-toplevel")
		if repo == "" {
			repo = filepath.Dir(plan)
		}
	}
	repo, err = canonical(repo)
	if err != nil {
		return out, err
	}
	if r.Binding.Enabled {
		r.RepoID = r.Binding.RepoID
	}
	if r.Type == "execution.started" || r.Type == "task.started" || r.Type == "task.verified" {
		if _, err := os.Stat(r.Ledger); err == nil {
			var prior ledgerState
			if err := withLedger(r.Ledger, false, func(f *os.File) error { var err error; prior, err = readLedger(f); return err }); err != nil {
				return out, err
			}
			if prior.Owner != nil {
				if err := ValidateLedgerOwner(r.Ledger, repo, plan, r.Binding); err != nil {
					return out, err
				}
				if err := ValidateResume(r.Ledger, plan); err != nil {
					return out, err
				}
			}
		} else if !os.IsNotExist(err) {
			return out, ErrInvalid
		}
	}
	input, err := SnapshotArtifact(r.RepoID, plan)
	if err != nil {
		return out, err
	}
	actor := r.Actor
	if actor == "" {
		actor = "coordinator"
	}
	payload := map[string]any{"plan_hash": input.SHA256, "task_number": r.Task, "base": r.Base, "commit": input.Commit}
	inputs := []SourceRef{input}
	if r.Type == "task.verified" {
		v, err := verification(r, repo)
		if err != nil {
			return out, err
		}
		payload["verification"] = v
		payload["test_exit"] = 0
	}
	if r.Artifact != "" {
		artifact, err := SnapshotArtifact(r.RepoID, r.Artifact)
		if err != nil {
			return out, err
		}
		f, err := os.Open(r.Artifact)
		if err != nil {
			return out, ErrInvalid
		}
		content, err := io.ReadAll(io.LimitReader(f, 24001))
		f.Close()
		if err != nil || len(content) > 24000 || !utf8.Valid(content) {
			return out, ErrInvalid
		}
		digest := sha256.Sum256(content)
		if hex.EncodeToString(digest[:]) != artifact.SHA256 {
			return out, ErrConflict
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
	var inherited *ledgerOwner
	if r.InheritLedger != "" {
		st, err := existingLedger(r.InheritLedger)
		if err != nil {
			return out, err
		}
		if st.Owner.Repo != repo || !sameBinding(st.Owner.Binding, r.Binding) {
			return out, ErrConflict
		}
		if ValidateResume(r.InheritLedger, st.Owner.Plan) != nil {
			return out, ErrConflict
		}
		inherited = st.Owner
		latest := map[string]Event{}
		for _, cp := range st.Checkpoints {
			if cp.Event.Type == "design.approved" {
				for _, ref := range cp.Event.Inputs {
					if ref.SHA256 == cp.Event.Payload["content_hash"] {
						latest[ref.Path] = cp.Event
					}
				}
			}
		}
		if len(latest) == 0 {
			return out, ErrInvalid
		}
		keys := slices.Sorted(maps.Keys(latest))
		var approvals []map[string]any
		for _, k := range keys {
			e := latest[k]
			inputs = append(inputs, e.Inputs...)
			approvals = append(approvals, map[string]any{"event_id": e.EventID, "task": e.TaskRef, "content_hash": e.Payload["content_hash"], "approved_by": e.Payload["approved_by"], "approved_at": e.Payload["approved_at"], "scope": e.Payload["scope"]})
		}
		payload["design_approvals"] = approvals
	}
	prepare := func(f *os.File) error {
		var st ledgerState
		if f != nil {
			var err error
			st, err = readLedger(f)
			if err != nil {
				return err
			}
		}
		owner := st.Owner
		if owner == nil {
			taskHash := sha256.Sum256([]byte(r.RepoID + ":" + input.Path))
			taskKey := hex.EncodeToString(taskHash[:16])
			buf := make([]byte, 16)
			if _, err := rand.Read(buf); err != nil {
				return err
			}
			execution := hex.EncodeToString(buf)
			if inherited != nil {
				taskKey = inherited.TaskKey
				execution = inherited.ExecutionID
			}
			if r.TaskKey != "" {
				taskKey = r.TaskKey
			}
			if r.ExecutionID != "" {
				execution = r.ExecutionID
			}
			if !validSegment(taskKey) || !validSegment(execution) {
				return ErrInvalid
			}
			owner = &ledgerOwner{Version: 1, Repo: repo, Plan: plan, Binding: r.Binding, TaskKey: taskKey, ExecutionID: execution}
		} else if owner.Repo != repo || owner.Plan != plan || !sameBinding(owner.Binding, r.Binding) {
			return ErrConflict
		}
		if r.TaskKey != "" && r.TaskKey != owner.TaskKey || r.ExecutionID != "" && r.ExecutionID != owner.ExecutionID {
			return ErrConflict
		}
		if r.Type == "execution.started" {
			for _, cp := range st.Checkpoints {
				if cp.Event.Type == r.Type {
					out = cp
					return nil
				}
			}
		}
		identity, _ := json.Marshal(map[string]any{"type": r.Type, "task": r.Task, "actor": actor, "inputs": inputs, "payload": payload})
		key := sha256.Sum256(append([]byte(owner.ExecutionID), identity...))
		eventID := hex.EncodeToString(key[:16])
		for _, cp := range st.Checkpoints {
			if cp.Event.EventID == eventID {
				out = cp
				return nil
			}
		}
		at := time.Now().UTC().Format(time.RFC3339)
		if r.Type == "design.approved" || r.Type == "plan.approved" {
			payload["approved_at"] = at
		}
		out = Checkpoint{Event: Event{SchemaVersion: 1, EventID: eventID, TaskRef: TaskRef{TaskKey: owner.TaskKey, Integration: "superpowers", ExecutionID: owner.ExecutionID}, Type: r.Type, At: at, Actor: actor, Inputs: inputs, Payload: payload}}
		if _, err := checkpointCode(r.Binding, out); err != nil {
			return err
		}
		if r.Preview {
			return nil
		}
		data, _ := json.Marshal(out)
		prefix := ""
		if st.Owner == nil {
			o, _ := json.Marshal(owner)
			prefix = "\n" + ownerPrefix + string(o) + "\n"
		}
		_, err = fmt.Fprintf(f, "%s\n%s%s\n", prefix, checkpointPrefix, data)
		return err
	}
	if r.Preview {
		if _, err := os.Stat(r.Ledger); os.IsNotExist(err) {
			err = prepare(nil)
			return out, err
		}
		err = withLedger(r.Ledger, false, prepare)
		return out, err
	}
	err = withLedger(r.Ledger, true, prepare)
	return out, err
}
func MarkSaved(ledger, eventID string) error {
	if !validSegment(eventID) {
		return ErrInvalid
	}
	return withLedger(ledger, false, func(f *os.File) error {
		st, err := readLedger(f)
		if err != nil || st.Owner == nil {
			return ErrInvalid
		}
		if st.Saved[eventID] {
			return nil
		}
		found := false
		for _, cp := range st.Checkpoints {
			if cp.Event.EventID == eventID {
				found = true
			}
		}
		if !found {
			return ErrInvalid
		}
		if _, err = fmt.Fprintf(f, "%s%s\n", savedPrefix, eventID); err != nil {
			return err
		}
		return f.Sync()
	})
}
func Unsaved(ledger string) ([]Checkpoint, error) {
	st, err := existingLedger(ledger)
	if err != nil {
		return nil, err
	}
	var out []Checkpoint
	for _, cp := range st.Checkpoints {
		if !st.Saved[cp.Event.EventID] {
			out = append(out, cp)
		}
	}
	return out, nil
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
	st, err := existingLedger(ledger)
	if err != nil {
		return err
	}
	p, err := canonical(plan)
	if err != nil {
		return err
	}
	if st.Owner.Plan != p {
		return ErrConflict
	}
	latest := map[string]SourceRef{}
	approved := map[string]SourceRef{}
	for _, cp := range st.Checkpoints {
		for _, ref := range cp.Event.Inputs {
			latest[ref.Path] = ref
			if cp.Event.Type == "design.approved" || cp.Event.Type == "plan.approved" {
				if ref.SHA256 == cp.Event.Payload["content_hash"] {
					approved[ref.Path] = ref
				}
			}
		}
	}
	for p, ref := range approved {
		latest[p] = ref
	}
	for _, ref := range latest {
		if !filepath.IsAbs(ref.Path) {
			ref.Path = filepath.Join(st.Owner.Repo, ref.Path)
		}
		if err := CheckResume([]SourceRef{ref}); err != nil {
			return err
		}
	}
	return nil
}
func LedgerRefs(ledger string) (map[string]any, error) {
	st, err := existingLedger(ledger)
	if err != nil {
		return nil, err
	}
	latest := map[string]SourceRef{}
	var approvals []map[string]any
	for _, cp := range st.Checkpoints {
		for _, ref := range cp.Event.Inputs {
			latest[ref.Path] = ref
		}
		if cp.Event.Type == "design.approved" || cp.Event.Type == "plan.approved" {
			approvals = append(approvals, map[string]any{"event_id": cp.Event.EventID, "type": cp.Event.Type, "content_hash": cp.Event.Payload["content_hash"]})
		}
	}
	keys := slices.Sorted(maps.Keys(latest))
	inputs := make([]SourceRef, 0, len(keys))
	for _, k := range keys {
		inputs = append(inputs, latest[k])
	}
	return map[string]any{"task": st.Checkpoints[len(st.Checkpoints)-1].Event.TaskRef, "inputs": inputs, "approvals": approvals}, nil
}

func HasCheckpointLedger(ledger string) (bool, error) {
	if _, err := os.Stat(ledger); os.IsNotExist(err) {
		return false, nil
	}
	var found bool
	err := withLedger(ledger, false, func(f *os.File) error {
		st, err := readLedger(f)
		found = len(st.Checkpoints) > 0
		return err
	})
	return found, err
}
