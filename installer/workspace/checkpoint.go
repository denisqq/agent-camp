package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"time"
)

func (cp Checkpoint) Validate() error {
	e := cp.Event
	if e.SchemaVersion != 1 || !validSegment(e.EventID) || !validSegment(e.TaskRef.TaskKey) || e.TaskRef.Integration != "superpowers" || !validSegment(e.TaskRef.ExecutionID) || e.Actor == "" || e.Payload == nil {
		return ErrInvalid
	}
	if _, err := time.Parse(time.RFC3339, e.At); err != nil {
		return ErrInvalid
	}
	switch e.Type {
	case "execution.started", "design.recorded", "design.approved", "plan.recorded", "plan.approved", "task.started", "task.verified", "review.recorded", "handoff.recorded":
	default:
		return ErrInvalid
	}
	if e.Type == "task.verified" {
		v, ok := e.Payload["verification"].(map[string]any)
		if !ok {
			return ErrInvalid
		}
		command, ok := v["command"].(string)
		if !ok || command == "" {
			return ErrInvalid
		}
		digest, ok := v["output_sha256"].(string)
		if !ok || len(digest) != 64 {
			return ErrInvalid
		}
		code, ok := v["tested_code"].(map[string]any)
		if !ok {
			return ErrInvalid
		}
		head, ok := code["head"].(string)
		if !ok || head == "" {
			return ErrInvalid
		}
		if _, ok := code["dirty"].(bool); !ok {
			return ErrInvalid
		}
		if exit, ok := e.Payload["test_exit"]; !ok || exit != 0 && exit != float64(0) {
			return ErrInvalid
		}
	}
	if e.Type == "design.approved" || e.Type == "plan.approved" {
		for _, key := range []string{"content_hash", "approved_by", "approved_at", "scope"} {
			if s, ok := e.Payload[key].(string); !ok || s == "" {
				return ErrInvalid
			}
		}
	}
	if b := cp.Brief; b != nil {
		if e.Actor != "coordinator" {
			return ErrInvalid
		}
		if b.Create {
			if b.DocumentID != "" || b.ExpectedRevision != "" {
				return ErrInvalid
			}
		} else if b.DocumentID == "" || b.ExpectedRevision == "" {
			return ErrInvalid
		}
	}
	data, err := json.Marshal(cp)
	if err != nil || len(data) > MaxCheckpointBytes {
		return ErrInvalid
	}
	return nil
}
func (cp Checkpoint) Hash() (string, error) {
	// The brief participates in the immutable checkpoint identity, including its
	// revision fence. Retrying an accepted event must never apply a different brief.
	b, err := json.Marshal(cp)
	if err != nil {
		return "", ErrInvalid
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// readExact stays within the bounded read contract while checking full content.
const readExactCode = `def read_exact(p):
    page = camp.read(p, limit=100)
    record = page["record"]
    content = page["content"]
    for i in range(64):
        if not page.get("truncated"):
            return {"record": record, "content": content}
        separator = page.get("next_separator", "")
        page = camp.read(p, start_line=page["next_line"], line_offset=page["next_offset"], limit=100, revision=record["revision"])
        content += separator + page["content"]
    return {"record": record, "content": "", "incomplete": True}
`

func checkpointCode(b Binding, cp Checkpoint) (string, error) {
	if cp.Validate() != nil {
		return "", ErrInvalid
	}
	hash, err := cp.Hash()
	if err != nil {
		return "", err
	}
	base := path.Join(b.RootPath, "integrations", "tasks", cp.Event.TaskRef.TaskKey, "superpowers")
	content, _ := json.Marshal(cp.Event)
	code := dataCode(map[string]any{"checkpoint": cp, "hash": hash, "content": string(content), "root_id": b.RootDocumentID, "root_path": b.RootPath, "event_path": path.Join(base, "events", cp.Event.EventID), "brief_path": path.Join(base, "brief")}) + readExactCode + `root_valid = True
if d["root_id"]:
    root_valid = camp.stat(d["root_path"])["id"] == d["root_id"]
if not root_valid:
    result = {"error": "root_mismatch"}
else:
    page = camp.find(d["event_path"], limit=2)
    if page.get("cursor") or page.get("truncated"):
        result = {"error": "incomplete"}
    elif page["items"]:
        existing = read_exact(d["event_path"])
        rec = existing["record"]
        if not existing.get("incomplete") and rec.get("metadata", {}).get("checkpoint_hash") == d["hash"] and existing["content"] == d["content"]:
            result = {"id": rec["id"], "revision": rec["revision"]}
        else:
            result = {"error": "hash_mismatch"}
    else:
        brief = d["checkpoint"].get("brief")
        valid = True
        if brief:
            found = camp.find(d["brief_path"], limit=2)
            if found.get("cursor") or found.get("truncated"):
                valid = False
            elif brief.get("create"):
                valid = not found["items"]
            elif not found["items"]:
                valid = False
            else:
                current = camp.stat(d["brief_path"])
                valid = current["id"] == brief["document_id"] and current["revision"] == brief["expected_revision"]
        if not valid:
            result = {"error": "stale_brief"}
        else:
            if brief:
                camp.write(d["brief_path"], brief["text"], metadata=brief.get("metadata", {}))
            camp.write(d["event_path"], d["content"], metadata={"checkpoint_hash": d["hash"], "event_id": d["checkpoint"]["event"]["event_id"]})
            rec = camp.stat(d["event_path"])
            result = {"id": rec["id"], "revision": rec["revision"]}
result`
	if len(code) > 65536 {
		return "", ErrInvalid
	}
	return code, nil
}
func (c *Client) SaveCheckpoint(ctx context.Context, b Binding, cp Checkpoint) (Result, error) {
	fail := func(err error) (Result, error) { r := resultError(err); r.EventID = cp.Event.EventID; return r, err }
	if b.Validate() != nil {
		return fail(ErrInvalid)
	}
	if !b.Enabled {
		return Result{SchemaVersion: 1, Status: "disabled"}, nil
	}
	code, err := checkpointCode(b, cp)
	if err != nil {
		return fail(err)
	}
	session, err := c.start(ctx, b.SpaceID)
	if err != nil {
		return fail(err)
	}
	hash, _ := cp.Hash()
	out, err := c.run(ctx, session, "checkpoint-"+hash, code)
	if err != nil {
		return fail(err)
	}
	if out["error"] != nil {
		return fail(ErrConflict)
	}
	id, _ := out["id"].(string)
	revision, _ := out["revision"].(string)
	if id == "" || revision == "" {
		return fail(ErrInvalid)
	}
	// A separate fresh session reads the committed record; a staged revision alone
	// is not proof that this save became visible.
	verifySession, err := c.start(ctx, b.SpaceID)
	if err != nil {
		return fail(ErrUnavailable)
	}
	content, _ := json.Marshal(cp.Event)
	verifyCode := dataCode(map[string]any{"path": path.Join(b.RootPath, "integrations", "tasks", cp.Event.TaskRef.TaskKey, "superpowers", "events", cp.Event.EventID), "hash": hash, "content": string(content), "id": id, "revision": revision}) + readExactCode + `p = read_exact(d["path"])
rec = p["record"]
{"valid": not p.get("incomplete") and rec["id"] == d["id"] and rec["revision"] == d["revision"] and rec.get("metadata", {}).get("checkpoint_hash") == d["hash"] and p["content"] == d["content"]}`
	verified, err := c.run(ctx, verifySession, "verify-"+hash, verifyCode)
	if err != nil {
		return fail(ErrUnavailable)
	}
	if verified["valid"] != true {
		return fail(ErrConflict)
	}
	return Result{SchemaVersion: 1, Status: "accepted", EventID: cp.Event.EventID, DocumentID: id, Revision: revision}, nil
}
