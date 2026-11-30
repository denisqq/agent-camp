package campcli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/spf13/cobra"
)

// connectCmd installs client-wide integration by default; --project limits its scope.
func connectCmd() *cobra.Command {
	var url, profileName, name string
	var printOnly, project bool
	cmd := &cobra.Command{
		Use:       "connect <" + strings.Join(clients.ClientKeys(), "|") + "|generic> [client...]",
		ValidArgs: append(clients.ClientKeys(), "generic"),
		Short:     "Connect one or more agent clients to Camp",
		Args:      cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return connectMultiple(cmd.OutOrStdout(), args, url, profileName, name, printOnly, project)
		},
	}
	cmd.Flags().StringVar(&url, "url", env("CAMP_MCP_URL", "http://127.0.0.1:8090"), "camp server URL")
	cmd.Flags().StringVar(&profileName, "profile", "local", "private profile name")
	cmd.Flags().StringVar(&name, "name", "agent-camp", "server name in client configs")
	cmd.Flags().BoolVar(&printOnly, "print", false, "preview Camp-owned changes without writing or exposing existing settings")
	cmd.Flags().BoolVar(&project, "project", false, "limit integration and startup instructions to the current directory")
	return cmd
}

// Preflight every requested harness before applying any edits. Installations
// revalidate their files immediately before writing; filesystem failures may
// still leave completed harnesses installed and are reported with that context.
func connectMultiple(out io.Writer, args []string, url, profileName, name string, printOnly, project bool) error {
	keys, err := parseConnectClients(args)
	if err != nil {
		return err
	}
	if len(keys) == 1 {
		return connectWithScope(out, keys[0], url, profileName, name, printOnly, project)
	}
	type clientPreview struct {
		Client  string          `json:"client"`
		Preview json.RawMessage `json:"preview"`
	}
	previews := make([]clientPreview, 0, len(keys))
	for _, key := range keys {
		var preview bytes.Buffer
		if err := connectWithScope(&preview, key, url, profileName, name, true, project); err != nil {
			return fmt.Errorf("%s preflight: %w", key, err)
		}
		previews = append(previews, clientPreview{key, json.RawMessage(preview.Bytes())})
	}
	if printOnly {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			Clients []clientPreview `json:"clients"`
		}{previews})
	}
	completed := []string{}
	for _, key := range keys {
		fmt.Fprintf(out, "Connecting %s\n", key)
		if err := connectWithScope(out, key, url, profileName, name, false, project); err != nil {
			return fmt.Errorf("%s installation failed (completed clients: %v): %w", key, completed, err)
		}
		completed = append(completed, key)
	}
	return nil
}

// parseConnectClients validates and deduplicates names while preserving order.
func parseConnectClients(args []string) ([]string, error) {
	keys := []string{}
	seen := map[string]bool{}
	for _, arg := range args {
		for _, key := range strings.Split(arg, ",") {
			key = strings.TrimSpace(key)
			if key == "" {
				return nil, fmt.Errorf("empty client name")
			}
			if key != "generic" && !clients.KnownClient(key) {
				return nil, fmt.Errorf("unknown client %q (supported: %s,generic)", key, supportedClientNames())
			}
			if !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
	}
	if seen["opencode"] && seen["opencode-v2"] {
		return nil, fmt.Errorf("choose opencode or opencode-v2 for the installed OpenCode version, not both")
	}
	return keys, nil
}

func connectRun(clientKey, url, profileName, name string, printOnly bool) error {
	return connectWithScope(os.Stdout, clientKey, url, profileName, name, printOnly, false)
}
func connectWithScope(out io.Writer, clientKey, url, profileName, name string, printOnly, project bool) error {
	launcher, err := absoluteLauncher()
	if err != nil {
		return err
	}
	if name == "" {
		name = "agent-camp"
	}
	profile := profiles.Profile{Name: profileName, ServerURL: url, CredentialRef: "profile-" + profileName, Launcher: launcher}
	if clientKey == "generic" {
		if err := profile.Validate(); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"mcpServers": map[string]any{name: map[string]any{"type": "stdio", "command": launcher, "args": []string{"bridge", "--profile", profile.Name}}}, "bootstrap_mode": "manual", "instructions": guide.Bootstrap})
	}
	scope := clients.Scope{Project: project}
	if project {
		scope.Root, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	client := clients.Client{Key: clientKey}
	if printOnly {
		files, result, err := clients.Preview(client, scope, profile, name)
		if err != nil {
			return err
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(struct {
			Files  []clients.FileEdit    `json:"files"`
			Result clients.InstallResult `json:"result"`
		}{files, result})
	}
	result, err := clients.Install(client, scope, profile, name)
	if err != nil {
		return err
	}
	for _, file := range result.Files {
		fmt.Fprintf(out, "updated %s\n", file)
	}
	fmt.Fprintln(out, result.Detail)
	fmt.Fprintf(out, "Bootstrap: %s. State: %s — verify tools after the client reloads and connects.\n", result.BootstrapMode, result.State)
	fmt.Fprintf(out, "Credentials remain in private profile storage (%s).\n", profile.CredentialRef)
	return nil
}
