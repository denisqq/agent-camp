package herdr

import (
	"context"
	"encoding/json"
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

// AgentSpace reads an opt-in binding for the terminal's own Herdr space.
// Herdr core maintains terminal labels while the Desktop window is closed.
func AgentSpace(ctx context.Context, profile, endpoint string) string {
	terminalID := os.Getenv("HC_TERMINAL_ID")
	if !reference.MatchString(terminalID) {
		return ""
	}
	home, err := Home()
	if err != nil {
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
	var binding agentBinding
	if json.Unmarshal(bindings[bindingPrefix+contextID], &binding) != nil ||
		binding.Profile != profile || binding.Server != endpoint || !reference.MatchString(binding.Space) {
		return ""
	}
	return binding.Space
}
