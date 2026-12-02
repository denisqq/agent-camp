package workspace

import (
	"encoding/json"
	"strings"
	"testing"
)

func sampleCheckpoint() Checkpoint {
	return Checkpoint{Event: Event{SchemaVersion: 1, EventID: "event-1", TaskRef: TaskRef{TaskKey: "task-1", Integration: "superpowers", ExecutionID: "exec-1"}, Type: "task.verified", At: "2026-12-02T00:00:00Z", Actor: "coordinator", Payload: map[string]any{"test_exit": 0}}}
}
func TestCheckpointInvalidRevision(t *testing.T) {
	cp := sampleCheckpoint()
	cp.Brief = &BriefUpdate{DocumentID: "id", Text: "overwrite"}
	if cp.Validate() == nil {
		t.Fatal("unfenced brief accepted")
	}
}
func TestSameIDDifferentHashRejected(t *testing.T) {
	cp := sampleCheckpoint()
	a, _ := cp.Hash()
	cp.Event.Payload["test_exit"] = 1
	b, _ := cp.Hash()
	if a == b {
		t.Fatal("payload change not fingerprinted")
	}
}
func TestOversizedPayloadRejected(t *testing.T) {
	cp := sampleCheckpoint()
	cp.Event.Payload["text"] = strings.Repeat("x", MaxCheckpointBytes)
	if cp.Validate() == nil {
		t.Fatal("oversized accepted")
	}
}
func TestCheckpointRoundTripStrict(t *testing.T) {
	cp := sampleCheckpoint()
	b, _ := json.Marshal(cp)
	var out Checkpoint
	if Decode(b, &out) != nil {
		t.Fatal("roundtrip")
	}
	if Decode(append(b, []byte(" {}")...), &out) == nil {
		t.Fatal("trailing json accepted")
	}
}
