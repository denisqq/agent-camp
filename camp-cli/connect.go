package campcli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/clients"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/spf13/cobra"
)

// connectCmd establishes a profile and installs user-wide integration by default.
func connectCmd() *cobra.Command {
	var options connectOptions
	var legacyURL string
	cmd := &cobra.Command{
		Use:       "connect <" + strings.Join(clients.ClientKeys(), "|") + "|generic> [client...]",
		ValidArgs: append(clients.ClientKeys(), "generic"), Short: "Connect this device and its agent clients to Camp", Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("url") {
				if cmd.Flags().Changed("server") && options.Server != legacyURL {
					return fmt.Errorf("--server and --url disagree")
				}
				options.Server = legacyURL
			}
			return inviteRetryError(connectConfigured(cmd, args, options), false)
		},
	}
	cmd.Flags().StringVar(&options.Server, "server", env("CAMP_MCP_URL", ""), "existing Camp server URL")
	cmd.Flags().StringVar(&legacyURL, "url", "", "deprecated alias for --server")
	_ = cmd.Flags().MarkDeprecated("url", "use --server")
	cmd.Flags().StringVar(&options.Profile, "profile", "", "saved profile (default: local, or derived from server)")
	cmd.Flags().StringVar(&options.Name, "name", "agent-camp", "server name in client configs")
	cmd.Flags().StringVar(&options.AgentName, "agent-name", "", "device agent display name (default: hostname)")
	cmd.Flags().BoolVar(&options.JSON, "json", false, "emit a structured connection result")
	cmd.Flags().BoolVar(&options.PrintOnly, "print", false, "preview without network, credentials, or writes")
	cmd.Flags().BoolVar(&options.Project, "project", false, "limit harness integration to the current directory")
	cmd.Flags().BoolVar(&options.InviteStdin, "invite-stdin", false, "read a private invitation code from stdin")
	cmd.Flags().BoolVar(&options.ResetPending, "reset-pending", false, "discard a previous incomplete connection attempt before retrying")
	return cmd
}

// connectMultiple is the shared install-only adapter used by legacy callers.
func connectMultiple(out io.Writer, args []string, url, profileName, name string, printOnly, project bool) error {
	keys, err := parseConnectClients(args)
	if err != nil {
		return err
	}
	launcher, err := absoluteLauncher()
	if err != nil {
		return err
	}
	p := profiles.Profile{Name: profileName, ServerURL: url, Launcher: launcher, CredentialRef: "profile-" + profileName}
	scope := clients.Scope{Project: project}
	if project {
		scope.Root, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	_, err = installConnections(out, keys, p, scope, name, printOnly)
	return err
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
func connectWithScope(out io.Writer, key, url, profile, name string, printOnly, project bool) error {
	return connectMultiple(out, []string{key}, url, profile, name, printOnly, project)
}
