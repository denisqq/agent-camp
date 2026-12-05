package campcli

import (
	"context"
	"fmt"

	"github.com/denisqq/agent-camp/installer/herdr"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/spf13/cobra"
)

func herdrCmd() *cobra.Command {
	root := &cobra.Command{Use: "herdr", Short: "Manage the Camp mod for Herdr Desktop"}
	var profile string
	install := &cobra.Command{
		Use: "install", Short: "Install the Camp workspace browser", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return configureHerdr(cmd, profile)
		},
	}
	install.Flags().StringVar(&profile, "profile", "", "saved Camp profile")
	root.AddCommand(install, &cobra.Command{
		Use: "uninstall", Short: "Remove the managed Camp mod", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := herdr.Home()
			if err != nil {
				return err
			}
			return herdr.Uninstall(home)
		},
	})
	return root
}

func installHerdr(ctx context.Context, profile string) (string, error) {
	if !workspace.ValidProfile(profile) {
		return "", fmt.Errorf("choose a saved Camp profile with --profile")
	}
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(profile)
	if err != nil {
		return "", err
	}
	client, err := workspace.OpenForServer(ctx, profile, p.ServerURL)
	if err != nil {
		return "", err
	}
	defer client.Close()
	if _, err := client.Map(ctx, workspace.MapRequest{}); err != nil {
		return "", err
	}
	launcher, err := absoluteLauncher()
	if err != nil {
		return "", err
	}
	home, err := herdr.Home()
	if err != nil {
		return "", err
	}
	return herdr.Install(home, herdr.Connection{Launcher: launcher, Profile: profile, Server: p.ServerURL})
}

func configureHerdr(cmd *cobra.Command, profile string) error {
	path, err := installHerdr(cmd.Context(), profile)
	if err != nil {
		return fmt.Errorf("Camp connection is configured; Herdr installation is incomplete: %w", err)
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "Camp mod installed at %s. Choose Open Camp workspace in Herdr's command palette.\n", path)
	return nil
}
