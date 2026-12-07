package campserver

import (
	"fmt"

	server "github.com/denisqq/agent-camp/camp-server/runtime"
	"github.com/spf13/cobra"
)

func migrationsCmd() *cobra.Command {
	var offline bool
	cmd := &cobra.Command{
		Use: "migrate", Short: "Apply pending workspace migrations", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !offline {
				return fmt.Errorf("stop all Camp servers using this storage, then rerun with --offline")
			}
			cfg, err := loadCfg()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			engine, err := server.Open(ctx, cfg)
			if err != nil {
				return err
			}
			defer engine.Close()
			spaces, err := engine.Store.Spaces(ctx)
			if err != nil {
				return err
			}
			// Run steps in dependency order. Each step owns its completion
			// marker and may safely be rerun after an interrupted update.
			for _, step := range []struct {
				name string
				run  func(string) error
			}{
				{"review-index-v1", func(space string) error { return engine.Store.MigrateReviewIndex(ctx, space) }},
			} {
				for _, space := range spaces {
					if err := step.run(space.ID); err != nil {
						return fmt.Errorf("%s in workspace %s: %w", step.name, space.ID, err)
					}
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Camp workspace migrations complete.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&offline, "offline", false, "confirm all Camp servers using this storage are stopped")
	return cmd
}
