package herdr

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

const bindingPrefix = "camp.agent-space."

var reference = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

type agentBinding struct {
	Profile string `json:"profile"`
	Server  string `json:"server"`
	Space   string `json:"space"`
}

// AgentSpace pins the first binding for this terminal and Camp connection.
// Herdr core owns the label for the life of the terminal, including bridge restarts.
func AgentSpace(ctx context.Context, profile, endpoint string) string {
	terminalID := os.Getenv("HC_TERMINAL_ID")
	if !reference.MatchString(terminalID) {
		return ""
	}
	home, err := Home()
	if err != nil {
		return ""
	}
	// Serialize the read and first label write across bridges on this client.
	unlock, err := lockMods(filepath.Join(home, "mods"))
	if err != nil {
		return ""
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "hc", "get", "--json", "--", terminalID).Output()
	if err != nil {
		return ""
	}
	var terminal struct {
		Labels map[string]string `json:"labels"`
	}
	if json.Unmarshal(raw, &terminal) != nil {
		return ""
	}
	contextID := terminal.Labels["herdr.space"]
	if !reference.MatchString(contextID) {
		return ""
	}
	connection := sha256.Sum256([]byte(profile + "\x00" + endpoint))
	key := fmt.Sprintf("camp.binding.%x", connection[:16])
	if pinned, ok := terminal.Labels[key]; ok {
		if reference.MatchString(pinned) {
			return pinned
		}
		return ""
	}

	state, err := os.Open(filepath.Join(home, "shared.json"))
	if err != nil {
		return ""
	}
	defer state.Close()
	var bindings map[string]json.RawMessage
	if json.NewDecoder(io.LimitReader(state, 1<<20)).Decode(&bindings) != nil {
		return ""
	}
	var binding agentBinding
	space := "." // A terminal that started without a binding stays unbound.
	if json.Unmarshal(bindings[bindingPrefix+contextID], &binding) == nil &&
		binding.Profile == profile && binding.Server == endpoint && reference.MatchString(binding.Space) {
		space = binding.Space
	}
	if err := exec.CommandContext(ctx, "hc", "label", "--", terminalID, key+"="+space).Run(); err != nil || space == "." {
		return ""
	}
	return space
}
