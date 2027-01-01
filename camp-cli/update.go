package campcli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/denisqq/agent-camp/installer/localservice"
	"github.com/denisqq/agent-camp/installer/setup"
	"github.com/denisqq/agent-camp/internal/buildinfo"
	"github.com/denisqq/agent-camp/internal/config"
	"github.com/spf13/cobra"
)

func updateCmd() *cobra.Command {
	var channel string
	cmd := &cobra.Command{
		Use: "update", Short: "Install a Camp release and migrate local data", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if channel != "latest" && channel != "next" {
				return fmt.Errorf("choose --channel latest or next")
			}
			npx, err := exec.LookPath("npx")
			if err != nil {
				return fmt.Errorf("camp update requires npm's npx: %w", err)
			}
			child := exec.CommandContext(cmd.Context(), npx, "--yes", "--prefer-online", "--package", "agent-camp@"+channel, "camp", "apply-update")
			child.Env = append(os.Environ(), "CAMP_UPDATE_FROM_VERSION="+buildinfo.Version)
			child.Stdin, child.Stdout, child.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
			return child.Run()
		},
	}
	cmd.Flags().StringVar(&channel, "channel", "latest", "npm release channel: latest or next")
	return cmd
}

// applyUpdateCmd runs in the downloaded release, with its matching server.
func applyUpdateCmd() *cobra.Command {
	var installDir string
	cmd := &cobra.Command{
		Use: "apply-update", Hidden: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if installDir == "" {
				return fmt.Errorf("apply-update requires --install-dir")
			}
			err := activateRelease(installDir, buildinfo.Version, os.Getenv("CAMP_UPDATE_FROM_VERSION"), func() error {
				return updateLocalServer(cmd)
			})
			if err == nil {
				fmt.Fprintf(cmd.OutOrStdout(), "Camp %s is active.\n", buildinfo.Version)
			}
			return err
		},
	}
	cmd.Flags().StringVar(&installDir, "install-dir", "", "npm installation directory")
	return cmd
}

func updateLocalServer(cmd *cobra.Command) error {
	path := config.DiscoverPath()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil // Client-only installation.
	} else if err != nil {
		return err
	}
	cfg, err := config.Load(path, config.Overrides{})
	if err != nil {
		return err
	}
	if err := cfg.CheckSQLitePaths(false); err != nil {
		return err
	}
	binary, err := serverBinary()
	if err != nil {
		return err
	}
	svc := localservice.Service{Dir: cfg.DataRoot, Command: binary, ConfigPath: cfg.Path}
	lock, err := os.OpenFile(cfg.Path+".update.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("another Camp update is already running: %w", err)
	}
	pid, err := svc.Running()
	if err != nil {
		return err
	}
	restartPath := filepath.Join(cfg.DataRoot, "update-restart")
	_, restartErr := os.Stat(restartPath)
	if restartErr != nil && !errors.Is(restartErr, os.ErrNotExist) {
		return restartErr
	}
	if err := setup.PrepareLocalRuntime(cmd.Context(), cfg.Path); err != nil {
		return err
	}
	if pid != 0 {
		if err := os.WriteFile(restartPath, nil, 0600); err != nil {
			return err
		}
		if err := svc.Stop(); err != nil {
			return fmt.Errorf("stop managed Camp server: %w", err)
		}
	}
	if probe, err := localservice.AcquirePort(cfg.Listen); err == nil {
		probe.Close()
	} else {
		return fmt.Errorf("stop the Camp server listening at %s before updating: %w", cfg.Listen, err)
	}
	migration := exec.CommandContext(cmd.Context(), binary, "migrate", "--offline")
	migration.Stdout, migration.Stderr = cmd.OutOrStdout(), cmd.ErrOrStderr()
	if err := migration.Run(); err != nil {
		return fmt.Errorf("workspace migration failed. Rerun camp update before restarting the server: %w", err)
	}
	if pid != 0 || restartErr == nil {
		if _, err := svc.Start(cfg.Listen); err != nil {
			return fmt.Errorf("migration completed but startup failed. Rerun camp update to restart the updated server: %w", err)
		}
		if err := os.Remove(restartPath); err != nil {
			return err
		}
	}
	return nil
}
