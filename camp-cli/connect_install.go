package campcli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
)

func previewConnection(out io.Writer, key string, profile profiles.Profile, scope clients.Scope, name string) error {
	if key == "generic" {
		return json.NewEncoder(out).Encode(map[string]any{"mcpServers": map[string]any{name: map[string]any{"type": "stdio", "command": profile.Launcher, "args": []string{"bridge", "--profile", profile.Name}}}, "bootstrap_mode": "manual", "instructions": guide.Bootstrap, "access": "unverified"})
	}
	files, result, err := clients.Preview(clients.Client{Key: key}, scope, profile, name)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(struct {
		Files  []clients.FileEdit    `json:"files"`
		Result clients.InstallResult `json:"result"`
		Access string                `json:"access"`
	}{files, result, "unverified"})
}
func preflightConnections(keys []string, p profiles.Profile, scope clients.Scope, name string) error {
	for _, key := range keys {
		if err := previewConnection(io.Discard, key, p, scope, name); err != nil {
			return fmt.Errorf("%s preflight: %w", key, err)
		}
	}
	return clients.CheckClineBatch(keys, scope)
}

// Both setup and connect reconcile the selected clients through this batch.
func installConnections(out io.Writer, keys []string, p profiles.Profile, scope clients.Scope, name string, printOnly bool) ([]string, error) {
	if name == "" {
		name = "agent-camp"
	}
	type clientPreview struct {
		Client  string          `json:"client"`
		Preview json.RawMessage `json:"preview"`
	}
	previews := make([]clientPreview, 0, len(keys))
	for _, key := range keys {
		var buf bytes.Buffer
		if err := previewConnection(&buf, key, p, scope, name); err != nil {
			return nil, fmt.Errorf("%s preflight: %w", key, err)
		}
		previews = append(previews, clientPreview{key, json.RawMessage(buf.Bytes())})
	}
	if err := clients.CheckClineBatch(keys, scope); err != nil {
		return nil, err
	}
	if printOnly {
		if len(previews) == 1 {
			_, err := out.Write(previews[0].Preview)
			return nil, err
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return nil, encoder.Encode(struct {
			Clients []clientPreview `json:"clients"`
		}{previews})
	}
	var completed []string
	for _, key := range keys {
		if len(keys) > 1 {
			fmt.Fprintf(out, "Connecting %s\n", key)
		}
		if key == "generic" {
			if err := previewConnection(out, key, p, scope, name); err != nil {
				return completed, err
			}
		} else {
			result, err := clients.Install(clients.Client{Key: key}, scope, p, name)
			if err != nil {
				return completed, fmt.Errorf("%s installation failed (completed clients: %v): %w", key, completed, err)
			}
			for _, file := range result.Files {
				fmt.Fprintf(out, "updated %s\n", file)
			}
			fmt.Fprintln(out, result.Detail)
			if result.Hint != "" {
				fmt.Fprintln(out, result.Hint)
			}
			fmt.Fprintf(out, "Bootstrap: %s. State: %s — verify tools after the client reloads and connects.\n", result.BootstrapMode, result.State)
			fmt.Fprintf(out, "Credentials remain in private profile storage (%s).\n", p.CredentialRef)
		}
		completed = append(completed, key)
	}
	return completed, nil
}
