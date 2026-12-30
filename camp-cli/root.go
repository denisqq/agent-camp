// Package cli implements the camp client command line: agent onboarding
// (setup, register, bridge, doctor, connect) and local-service
// management (status, up, down). The server runtime ships separately in
// the camp-server binary; this one finds it next to its own executable.
package campcli

import (
	"errors"
	"fmt"
	"os"

	"github.com/denisqq/agent-camp/internal/buildinfo"
	"github.com/spf13/cobra"
)

// NewRoot builds the camp command tree.
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "camp",
		Short: "Manage Camp servers, client connections and workspaces",
		Long: "Use camp server to operate the instance on this machine, camp client to connect " +
			"agents and work with documents, or camp setup for guided onboarding.",
		Version:       buildinfo.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(
		serverCmd(), clientCmd(), setupCmd(), registerCmd(), bridgeCmd(), doctorCmd(), connectCmd(), inviteCmd(), bootstrapCmd(),
		statusCmd(), upCmd(), downCmd(), configCmd(), workspaceCmd(), updateCmd(), applyUpdateCmd(),
	)
	root.AddCommand(readycheckCmd())
	return root
}

// Execute runs the camp command line and exits nonzero on error.
func Execute() {
	if err := NewRoot().Execute(); err != nil {
		if errors.Is(err, errDoctorReported) {
			os.Exit(1)
		}
		var we workspaceExit
		if errors.As(err, &we) {
			os.Exit(we.code)
		}
		fmt.Fprintln(os.Stderr, "camp:", err)
		os.Exit(1)
	}
}
