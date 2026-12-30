package clients

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/tailscale/hujson"
)

// A tool list is a user restriction, independent of the launcher proof.
// A negative count distinguishes a missing list from an explicit empty one.
func windsurfOwnership(name string, existing any, profile profiles.Profile, launchers []string) (ownership, int, error) {
	obj, ok := existing.(map[string]any)
	if !ok {
		return ownership{}, -1, foreignServerError(name)
	}
	// A registered literal path does not prove which program Windsurf
	// will launch after expanding a dollar expression.
	command, _ := obj["command"].(string)
	if strings.Contains(command, "$") {
		return ownership{}, -1, foreignServerError(name)
	}
	count := -1
	if raw, present := obj["disabledTools"]; present {
		tools, ok := raw.([]any)
		if !ok {
			return ownership{}, -1, foreignServerError(name)
		}
		for _, item := range tools {
			if _, ok := item.(string); !ok {
				return ownership{}, -1, foreignServerError(name)
			}
		}
		count = len(tools)
		obj = maps.Clone(obj)
		delete(obj, "disabledTools")
	}
	// The common check rejects every remaining key outside command and args.
	info, err := campOwnedEntry(name, obj, nativeEntryShape(Windsurf), profile, launchers)
	if err == nil && strings.Contains(info.Profile, "$") {
		return ownership{}, -1, foreignServerError(name)
	}
	return info, count, err
}

func reconnectWindsurf(value hujson.Value, old []byte, name string, existing any, profile profiles.Profile, launchers []string, note *string) ([]byte, error) {
	info, count, err := windsurfOwnership(name, existing, profile, launchers)
	if err != nil {
		return nil, err
	}
	if note != nil {
		*note = ownershipNote(info, nativeEntryShape(Windsurf), profile)
		if count >= 0 {
			*note = strings.TrimSpace(*note + fmt.Sprintf(" Kept disabledTools on %q (%d).", name, count))
		}
	}

	// Replace only changed fields. Rebuilding the entry would rewrite the
	// user's disabledTools list and comments even on a profile-only change.
	var edits []map[string]any
	replace := func(key, replacement string) {
		edits = append(edits, map[string]any{"op": "replace", "path": "/mcpServers/" + name + "/" + key, "value": replacement})
	}
	if existing.(map[string]any)["command"] != profile.Launcher {
		replace("command", profile.Launcher)
	}
	if info.Profile != profile.Name {
		replace("args/2", profile.Name)
	}
	if len(edits) == 0 {
		return old, nil
	}
	patch, err := json.Marshal(edits)
	if err != nil {
		return nil, err
	}
	if err = value.Patch(patch); err != nil {
		return nil, err
	}
	return value.Pack(), nil
}
