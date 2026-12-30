package campcli

import (
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"strings"
)

// Reject duplicate names (including escaped equivalents) and malformed
// Unicode before unmarshalling. Do not let a case alias shadow a known key.
func doctorObject(raw []byte, fields ...string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if !jsontext.Value(raw).IsValid() || json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, errors.New("invalid doctor object")
	}
	for name := range obj {
		for _, field := range fields {
			if name != field && strings.EqualFold(name, field) {
				return nil, errors.New("ambiguous doctor field")
			}
		}
	}
	return obj, nil
}

// Required string fields are compared with nonempty expected values.
func doctorString(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

// Omission and an explicit empty string are allowed. JSON null is neither.
func doctorEmpty(raw json.RawMessage) bool { return raw == nil || string(raw) == `""` }

func matchesDoctorIdentity(raw []byte, agentID, userID string) bool {
	obj, err := doctorObject(raw, "agent", "user_id", "error")
	if err != nil || !doctorEmpty(obj["error"]) || doctorString(obj["user_id"]) != userID {
		return false
	}
	agent, err := doctorObject(obj["agent"], "id", "owner_user_id")
	return err == nil && doctorString(agent["id"]) == agentID && doctorString(agent["owner_user_id"]) == userID
}

func doctorSessionID(raw []byte, space string) string {
	obj, err := doctorObject(raw, "session_id", "snapshot", "sdk_version", "help", "error")
	if err != nil || !doctorEmpty(obj["error"]) || doctorString(obj["sdk_version"]) != "v1" || strings.TrimSpace(doctorString(obj["snapshot"])) == "" {
		return ""
	}
	id := doctorString(obj["session_id"])
	help, err := doctorObject(obj["help"], "primary_space", "doctor_probe_v1")
	if err != nil || !doctorSafeID.MatchString(id) || doctorString(help["primary_space"]) != space || string(help["doctor_probe_v1"]) != "true" {
		return ""
	}
	return id
}

const doctorConflict = "conflict: another change was accepted first; call camp.refresh(), use camp.read() to review the current text, then re-apply with a new operation id"

// A failed response can follow a successful publication with a lost
// acknowledgement. Only recognized, unambiguous refusals prove failure.
func classifyProbe(raw []byte, id, space string) (string, string) {
	obj, err := doctorObject(raw, "status", "change_id", "result", "error", "stdout")
	if err != nil || !doctorEmpty(obj["stdout"]) {
		return "unconfirmed", ""
	}
	status := doctorString(obj["status"])
	message := obj["error"]
	if status == "completed" {
		change := doctorString(obj["change_id"])
		result, err := doctorObject(obj["result"], "probe_id", "space", "path", "checked")
		if err == nil && len(result) == 4 && doctorSafeID.MatchString(change) && doctorEmpty(message) &&
			doctorString(result["probe_id"]) == id && doctorString(result["space"]) == space &&
			doctorString(result["path"]) == doctorProbePath(id) && string(result["checked"]) == "true" {
			return "passed", change
		}
		return "unconfirmed", ""
	}
	if obj["change_id"] != nil || obj["result"] != nil {
		return "unconfirmed", ""
	}
	switch status {
	case "conflict":
		if doctorEmpty(message) || doctorString(message) == doctorConflict {
			return "failed", ""
		}
	case "no_changes":
		if doctorEmpty(message) {
			return "failed", ""
		}
	case "failed":
		switch doctorString(message) {
		case "access denied", "invalid request", "conflict", "not found":
			return "failed", ""
		}
	}
	return "unconfirmed", ""
}
