package campcli

import (
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/spf13/cobra"
)

func clientCmd() *cobra.Command {
	client := &cobra.Command{Use: "client", Short: "Connect this device, configure agents and work with documents"}
	setup := connectCmd()
	setup.Use = "setup [client...]"
	setup.Short = "Connect this device to an existing server and optionally configure agent clients"
	setup.Args = cobra.ArbitraryArgs
	var nonInteractive, interactive bool
	var integrations string
	setup.Flags().BoolVar(&nonInteractive, "non-interactive", false, "skip the setup wizard and never prompt for an invitation")
	setup.Flags().BoolVar(&interactive, "interactive", false, "open the client setup wizard")
	setup.Flags().StringVar(&integrations, "integrations", "", "integration to install (herdr)")
	connect := setup.RunE
	setup.RunE = func(cmd *cobra.Command, args []string) error {
		if interactive {
			for _, name := range []string{"print", "project", "url", "agent-name", "reset-pending", "name"} {
				if cmd.Flags().Changed(name) {
					return fmt.Errorf("--interactive cannot be combined with --%s", name)
				}
			}
		}
		tty := setupTerminal(cmd.InOrStdin(), cmd.OutOrStdout())
		if len(args) == 0 && (interactive || cmd.Flags().NFlag() == 0) && setupWantsWizard(cmd, tty) {
			return interactiveSetup(cmd, true)
		}
		if interactive {
			return fmt.Errorf("--interactive requires a terminal and a wizard-compatible invocation")
		}
		if len(args) == 0 {
			args = []string{"generic"}
		}
		if integrations != "" && integrations != "herdr" {
			return fmt.Errorf("unknown client setup integration %q", integrations)
		}
		preview, _ := cmd.Flags().GetBool("print")
		if preview && integrations != "" {
			return fmt.Errorf("--print cannot install Herdr")
		}
		if err := connect(cmd, args); err != nil || integrations == "" {
			return err
		}
		server, _ := cmd.Flags().GetString("server")
		if cmd.Flags().Changed("url") {
			server, _ = cmd.Flags().GetString("url")
		}
		name, _ := cmd.Flags().GetString("profile")
		profile, err := connection.Resolve(server, name, "", false)
		if err != nil {
			return err
		}
		return configureHerdr(cmd, profile.Name)
	}
	client.AddCommand(setup, connectCmd(), doctorCmd(), bridgeCmd(), bootstrapCmd(), registerCmd(), workspaceCmd(), inviteCmd(), herdrCmd())
	return client
}

func serverCmd() *cobra.Command {
	server := &cobra.Command{Use: "server", Short: "Set up, run and maintain the server on this machine"}
	server.AddCommand(statusCmd(), upCmd(), downCmd())
	for _, entry := range []string{
		"setup Prepare a server instance", "serve Serve HTTP and MCP", "mcp Serve MCP over stdio",
		"init Initialize the instance", "init-and-serve Initialize and serve",
		"backup Export a workspace backup", "restore Restore a workspace backup",
		"token Issue an agent token", "index Rebuild the search projection",
		"migrate-control Migrate the control database",
		"migrate Apply pending workspace migrations",
	} {
		name, description, _ := strings.Cut(entry, " ")
		server.AddCommand(&cobra.Command{
			Use: name, Short: description, DisableFlagParsing: true,
			RunE: func(cmd *cobra.Command, args []string) error {
				binary, err := serverBinary()
				if err != nil {
					return err
				}
				// Replace this process so signals, binary streams and the exit status
				// belong to the runtime, including when PID 1 runs "camp server serve".
				err = syscall.Exec(binary, append([]string{"camp server", cmd.Name()}, args...), os.Environ())
				return fmt.Errorf("start server runtime %s: %w", binary, err)
			},
		})
	}
	return server
}
