package camp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"
)

type Callback func(context.Context, string, map[string]any) (any, error)
type RunOutput struct {
	Value  any    `json:"result"`
	Stdout string `json:"stdout"`
}
type Executor interface {
	Execute(context.Context, string, Callback) (RunOutput, error)
}

// RunStateStore persists sessions and execution receipts. It is control-plane
// state: durable across restarts for idempotency, but never part of the S3
// memory plane. Tags are optimistic concurrency versions.
type RunStateStore interface {
	Session(ctx context.Context, id string) (SessionState, string, error)
	SaveSession(ctx context.Context, s *SessionState, expect string) (string, error)
	Execution(ctx context.Context, key string) (ExecutionState, string, error)
	CreateExecution(ctx context.Context, key string, x ExecutionState) (string, error)
	SaveExecution(ctx context.Context, key string, x ExecutionState, expect string) error
}

type StartRequest struct {
	Space            string `json:"primary_space"`
	Task             string `json:"task,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
	ExpectedSnapshot string `json:"expected_snapshot,omitempty" jsonschema:"Require the new primary session snapshot to equal this space map snapshot; conflict means remap and retry. Invalid with session_id"`
}
type RunRequest struct {
	SessionID   string `json:"session_id"`
	OperationID string `json:"operation_id"`
	Code        string `json:"code"`
	DryRun      bool   `json:"dry_run,omitempty"`
}
type SessionView struct {
	ID         string         `json:"session_id"`
	Snapshot   string         `json:"snapshot"`
	SDKVersion string         `json:"sdk_version"`
	Help       map[string]any `json:"help"`
}
type SessionState struct {
	ID           string                `json:"id"`
	Principal    string                `json:"principal"`
	Primary      string                `json:"primary"`
	Snapshots    map[string]Snapshot   `json:"snapshots"`
	Reads        sessionReads          `json:"reads,omitempty"`
	PartialReads map[string]readCursor `json:"partial_reads"`
	// FullReads records, per record ID, the revision that the session read
	// in full from line 1 to the end. It is the only proof of coverage for
	// legacy sessions and is never transferred to another revision.
	FullReads map[string]string `json:"full_reads,omitempty"`
	// FullChain is the progress of a complete read whose pages were all read
	// in normal runs; a dry-run page resets it, so only an unbroken normal
	// chain earns FullReads.
	FullChain map[string]readCursor `json:"full_chain,omitempty"`
	// LegacyCoverage marks a session that ran on a server without page
	// boundaries: its earlier reads cannot be trusted as complete.
	LegacyCoverage bool      `json:"legacy_coverage,omitempty"`
	CursorKey      []byte    `json:"cursor_key"`
	Created        time.Time `json:"created"`
	LastUsed       time.Time `json:"last_used"`
	Active         string    `json:"active"`
	Lease          time.Time `json:"lease"`
	SDKVersion     string    `json:"sdk_version"`
}
type ExecutionState struct {
	Receipt  Receipt   `json:"receipt"`
	Deadline time.Time `json:"deadline"`
}
type Sessions struct {
	Broker   *Broker
	Executor Executor
	State    RunStateStore
	Now      func() time.Time
	Timeout  time.Duration
}

func NewSessions(b *Broker, x Executor) *Sessions {
	return &Sessions{Broker: b, Executor: x, State: NewMemState(), Now: time.Now, Timeout: 30 * time.Second}
}

func (s *Sessions) Start(ctx context.Context, p Principal, r StartRequest) (SessionView, error) {
	if r.SessionID != "" {
		if r.ExpectedSnapshot != "" {
			return SessionView{}, fmt.Errorf("%w: expected_snapshot is only valid for new sessions", ErrInvalid)
		}
		st, _, err := s.load(ctx, p, r.SessionID)
		if err != nil {
			return SessionView{}, err
		}
		return sessionView(st), nil
	}
	e, err := s.Broker.Begin(ctx, p, r.Space)
	if err != nil {
		return SessionView{}, err
	}
	if r.ExpectedSnapshot != "" && e.Snapshots[e.Primary].Commit != r.ExpectedSnapshot {
		return SessionView{}, fmt.Errorf("%w: map snapshot changed; map the primary space again before start", ErrConflict)
	}
	now := s.Now()
	st := SessionState{ID: ID(), Principal: p.TokenHash, Primary: r.Space, Snapshots: e.Snapshots, CursorKey: e.CursorKey, Created: now, LastUsed: now, SDKVersion: "v1"}
	if _, err = s.State.SaveSession(ctx, &st, ""); err != nil {
		return SessionView{}, err
	}
	return sessionView(st), nil
}
func sessionView(st SessionState) SessionView {
	help := SDKHelp("")
	help["primary_space"] = st.Primary
	help["doctor_probe_v1"] = true
	help["examples"] = map[string]string{
		"map":      "from camp_sdk import camp\ncamp.map('/')",
		"guidance": "from camp_sdk import camp\ncamp.map('/branch/from/map')",
		"catalog":  "from camp_sdk import camp\ncamp.ls('/', limit=10)",
		"rules":    "from camp_sdk import camp\ncamp.find(kind='constitution', limit=5)",
		"outline":  "from camp_sdk import camp\ncamp.outline('/path/from/map')",
		"read":     "from camp_sdk import camp\ncamp.read('/path/from/map', start_line=1, limit=40)",
		"help":     "from camp_sdk import camp\ncamp.help('navigation')",
	}
	help["workflow"] = "Use run(session_id, operation_id, code). For guidance, replace /branch/from/map with the target's parent branch. Guidance covers the requested branch and its ancestors. camp.map('/') returns guidance for the root only. If only sections are readable, camp.find(kind='section') can list visible sections. Check all pages before choosing a section. Return one map page per run. Keep other map arguments fixed and pass the cursor until empty, even on pages with no nodes. Collect guidance.items and check guidance.complete and coverage. Read applicable instructions and required sources in read-only runs before acting, including relevant shared spaces. Explain gaps or ambiguity and pause dependent work. The rules example only filters by kind across the space. Inspect the outline before bounded reads. Replace /path/from/map with a document path. Continue truncated reads with next_line, next_offset and next_separator. Use a new operation_id for new code and reuse it only for identical retries."
	help["snapshot_handoff"] = "For a new session, pass the primary space map's snapshot as start(primary_space=id, expected_snapshot=page.snapshot). A conflict saves no session: map the primary space again, reconsider the cards, then retry start with the new snapshot. Omission selects the current snapshot. expected_snapshot is invalid with session_id; resume preserves the existing session snapshot. The precondition covers only the primary space."
	return SessionView{st.ID, st.Snapshots[st.Primary].Commit, st.SDKVersion, help}
}
func (s *Sessions) load(ctx context.Context, p Principal, id string) (SessionState, string, error) {
	if !safeID.MatchString(id) {
		return SessionState{}, "", ErrInvalid
	}
	if _, err := s.Broker.Auth.Current(ctx, p); err != nil {
		return SessionState{}, "", err
	}
	var facts SessionFacts = SessionFacts{Version: 1, HasPartialReads: true}
	var st SessionState
	var tag string
	var err error
	if src, ok := s.State.(SessionFactsSource); ok {
		st, tag, facts, err = src.SessionWithFacts(ctx, id)
	} else {
		st, tag, err = s.State.Session(ctx, id)
	}
	if err != nil {
		return SessionState{}, "", ErrDenied
	}
	if st.Principal != p.TokenHash {
		return SessionState{}, "", ErrDenied
	}
	now := s.Now()
	if now.Sub(st.Created) > 8*time.Hour || now.Sub(st.LastUsed) > 30*time.Minute {
		return SessionState{}, "", errors.New("session expired")
	}
	if st.SDKVersion != "v1" {
		return SessionState{}, "", errors.New("unsupported session SDK")
	}
	st.restoreReadGuards()
	// A session that already ran on a server which stored no page
	// boundaries keeps its reads untrusted until each record is read in
	// full here. The flag survives later saves by this server; a save by an
	// older server drops the key again and the classification repeats.
	if facts.Version > 1 && !facts.HasPartialReads {
		st.LegacyCoverage = true
	}
	return st, tag, nil
}

// SessionFacts describes the stored session row as the store sees it: the
// numeric row version and whether the raw state JSON carries the
// partial_reads key (null counts as present). Both come from the same row
// read as the state and its tag.
type SessionFacts struct {
	Version         int64
	HasPartialReads bool
}

// SessionFactsSource is implemented by stores that can report SessionFacts
// atomically with the state. Stores without it are treated as new format.
type SessionFactsSource interface {
	SessionWithFacts(ctx context.Context, id string) (SessionState, string, SessionFacts, error)
}

// Match by ID because a run may also create a replacement at the same path.
func (e *Execution) deletesLiveDependency() bool {
	for _, d := range e.Dependencies {
		if d.Space == e.Primary && !d.AllowDeleted {
			if change, ok := e.Staged[d.Record]; ok && change.Deleted && change.Parent != "" {
				return true
			}
		}
	}
	return false
}

func (s *Sessions) returnReceipt(ctx context.Context, p Principal, primary string, r Receipt) (Receipt, error) {
	if _, err := s.Broker.Auth.Current(ctx, p); err != nil {
		return Receipt{}, err
	}
	var deletion *receiptDeletion
	if r.Status == "completed" && r.ChangeID != "" && r.Result == nil && r.Stdout == "" && r.Error == "" {
		deletion = &receiptDeletion{space: primary, commit: r.ChangeID}
	}
	if err := s.Broker.checkDependencies(ctx, p, r.Dependencies, deletion); err != nil {
		return Receipt{}, err
	}
	r.Dependencies = nil
	r.Fingerprint = ""
	return r, nil
}
func (s *Sessions) Run(ctx context.Context, p Principal, r RunRequest) (Receipt, error) {
	local := *s
	local.Broker = s.Broker.withReadCache()
	s = &local
	if len(r.Code) > 65536 || r.Code == "" || !safeID.MatchString(r.OperationID) {
		return Receipt{}, ErrInvalid
	}
	st, stag, err := s.load(ctx, p, r.SessionID)
	if err != nil {
		return Receipt{}, err
	}
	fingerprint := digest(fmt.Sprintf("%s\x00%s\x00%s\x00%t", st.SDKVersion, p.TokenHash, r.Code, r.DryRun))
	op := digest(st.ID + "/" + r.OperationID)
	objectKey := "executions/" + st.ID + "/" + op
	current, err := s.Broker.Store.Load(ctx, st.Primary)
	if err != nil {
		return Receipt{}, err
	}
	if prior, e := s.Broker.Store.Operation(ctx, current, op); e == nil {
		if prior.Fingerprint != fingerprint {
			return Receipt{}, fmt.Errorf("%w: operation_id already used with different code; use a new operation_id", ErrConflict)
		}
		return s.returnReceipt(ctx, p, st.Primary, prior)
	} else if !errors.Is(e, ErrNotFound) {
		return Receipt{}, e
	}
	if previous, _, e := s.State.Execution(ctx, objectKey); e == nil {
		if previous.Receipt.Fingerprint != fingerprint {
			return Receipt{}, fmt.Errorf("%w: operation_id already used with different code; use a new operation_id", ErrConflict)
		}
		if previous.Receipt.Status == "pending" && s.Now().After(previous.Deadline) {
			previous.Receipt.Status = "failed"
			previous.Receipt.Error = "execution interrupted; use a new operation id after checking state"
		}
		return s.returnReceipt(ctx, p, st.Primary, previous.Receipt)
	} else if !errors.Is(e, ErrNotFound) {
		return Receipt{}, e
	}
	if st.Active != "" && s.Now().Before(st.Lease) {
		return Receipt{}, ErrConflict
	}
	st.Active = op
	st.Lease = s.Now().Add(s.Timeout + 5*time.Second)
	st.LastUsed = s.Now()
	if stag, err = s.State.SaveSession(ctx, &st, stag); err != nil {
		return Receipt{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		st.Active = ""
		st.LastUsed = s.Now()
		_, _ = s.State.SaveSession(cleanup, &st, stag)
	}()
	pending := ExecutionState{Receipt: Receipt{Status: "pending", Fingerprint: fingerprint}, Deadline: st.Lease}
	etag, err := s.State.CreateExecution(ctx, objectKey, pending)
	if err != nil {
		return Receipt{}, err
	}
	// MemState can share these maps with callers resuming the session.
	st.Snapshots = maps.Clone(st.Snapshots)
	e := &Execution{
		Principal: p, Primary: st.Primary, Snapshots: st.Snapshots,
		Staged: map[string]Revision{}, CursorKey: st.CursorKey, reads: st.Reads.clone(),
		partialReads: maps.Clone(st.PartialReads), fullReads: maps.Clone(st.FullReads), fullChain: maps.Clone(st.FullChain), legacy: st.LegacyCoverage,
	}
	if !r.DryRun {
		e.stagedReads = make(sessionReads)
	}
	runctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	output, runerr := s.Executor.Execute(runctx, r.Code, func(c context.Context, m string, a map[string]any) (any, error) { return s.Broker.Call(c, e, m, a) })
	if runerr == nil && e.invalidProbe() {
		runerr = ErrInvalid
	}
	result := Receipt{Status: "completed", Result: output.Value, Stdout: output.Stdout, Fingerprint: fingerprint, Dependencies: e.Dependencies}
	if runerr == nil {
		encoded, e := encode(output)
		if e != nil || len(encoded) > 16384 {
			runerr = errors.New("result must be JSON within 16 KiB")
		}
	}
	if runerr == nil {
		runerr = runctx.Err()
	}
	if runerr == nil {
		runerr = s.Broker.CheckDependencies(runctx, p, e.Dependencies)
	}
	if runerr != nil {
		result.Status = "failed"
		result.Result = nil
		result.Stdout = ""
		result.Error = "execution failed"
		var sdkErr *SDKError
		if errors.As(runerr, &sdkErr) {
			result.Error = sdkErr.Message
		}
		if errors.Is(runerr, context.DeadlineExceeded) || errors.Is(runctx.Err(), context.DeadlineExceeded) {
			result.Status = "timeout"
		}
	}
	// A successful receipt can become replayable before deferred lease
	// release. Persist new read guards first, retaining existing guards
	// until the rereading run succeeds.
	protected := st.Reads
	protectedPartial := st.PartialReads
	protectedFull := st.FullReads
	protectedChain := st.FullChain
	// Full-read confirmations are credited only with a delivered receipt:
	// the early checkpoint below never carries them.
	if runerr == nil && (len(e.reads) > len(st.Reads) || len(e.stagedReads) > 0 || e.hasNewPartialRead(st.PartialReads)) {
		checkpoint := st
		checkpoint.Reads = e.reads.clone()
		maps.Copy(checkpoint.Reads, e.stagedReads)
		maps.Copy(checkpoint.Reads, st.Reads)
		// A replayable partial read must block replacement even if lease
		// release fails. Do not credit unseen pages before delivery.
		checkpoint.PartialReads = make(map[string]readCursor, len(e.partialReads))
		for id := range e.partialReads {
			checkpoint.PartialReads[id] = readCursor{}
		}
		maps.Copy(checkpoint.PartialReads, st.PartialReads)
		checkpoint.Snapshots = maps.Clone(st.Snapshots)
		tag, saveErr := s.State.SaveSession(runctx, &checkpoint, stag)
		if saveErr != nil {
			return Receipt{}, saveErr
		}
		stag = tag
		protected = checkpoint.Reads
		protectedPartial = checkpoint.PartialReads
		protectedFull = checkpoint.FullReads
		protectedChain = checkpoint.FullChain
	}
	var deletionReceipt bool
	if runerr == nil && (r.DryRun || len(e.Staged) == 0) {
		result.Status = "no_changes"
		if e.probeAttempted {
			result.Result = nil
			result.Stdout = ""
		}
	} else if runerr == nil {
		// Either output channel can contain deleted text. Strip both before
		// storing either receipt so a later restore cannot change the reply.
		deletionReceipt = e.deletesLiveDependency()
		if deletionReceipt {
			result.Result = nil
			result.Stdout = ""
		}
		accepted, commitErr := s.Broker.Finish(runctx, e, op, result)
		if commitErr == nil {
			result.ChangeID = accepted.Commit
			st.Snapshots[st.Primary] = accepted
		} else {
			latest, le := s.Broker.Store.Load(ctx, st.Primary)
			if le == nil {
				saved, se := s.Broker.Store.Operation(ctx, latest, op)
				if se == nil {
					result = saved
					st.Snapshots[st.Primary] = latest
					commitErr = nil
				}
			}
			if commitErr != nil {
				result.Status = "failed"
				result.Result = nil
				result.Stdout = ""
				result.Error = "commit not accepted"
				if errors.Is(commitErr, ErrConflict) {
					result.Status = "conflict"
					result.Error = "conflict: another change was accepted first; call camp.refresh(), use camp.read() to review the current text, then re-apply with a new operation id"
				}
			}
		}
	}
	finalctx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	err = s.State.SaveExecution(finalctx, objectKey, ExecutionState{Receipt: result, Deadline: pending.Deadline}, etag)
	if err != nil && result.Status != "completed" {
		return Receipt{}, err
	}
	var receipt Receipt
	if err == nil {
		receipt, err = s.returnReceipt(finalctx, p, st.Primary, result)
	}
	if result.Status == "completed" || result.Status == "no_changes" {
		st.Reads = e.reads
		if err != nil || deletionReceipt {
			// A missing or output-free deletion receipt cannot show a
			// reread. Keep prior guards, but reflect our committed writes.
			st.Reads = protected.clone()
			st.PartialReads = protectedPartial
			st.FullReads = protectedFull
			st.FullChain = protectedChain
		} else {
			st.PartialReads = e.partialReads
			st.FullReads = e.fullReads
			st.FullChain = e.fullChain
		}
		if result.Status == "completed" {
			e.acceptReads(st.Reads)
		}
	}
	return receipt, err
}
