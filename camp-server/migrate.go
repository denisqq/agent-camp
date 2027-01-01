package campserver

import (
	"errors"
	"fmt"

	"github.com/denisqq/agent-camp/camp-server/control"
	"github.com/denisqq/agent-camp/internal/credstore"
	"github.com/spf13/cobra"
)

func migrateControlCmd() *cobra.Command {
	var source string
	var offline bool
	cmd := &cobra.Command{Use: "migrate-control", Short: "Import stopped SQLite control state into an empty PostgreSQL database", RunE: func(cmd *cobra.Command, args []string) error {
		if !offline || source == "" {
			return errors.New("stop Camp and settle outstanding runs, then use --offline --from-sqlite PATH")
		}
		cfg, err := loadCfg()
		if err != nil {
			return err
		}
		if cfg.Database.Driver != "postgres" {
			return errors.New("select the destination with CAMP_DATABASE_DRIVER=postgres and CAMP_DATABASE_URL")
		}
		// The destination override must not hide a SQLite ambiguity.
		// The import itself still reads only the explicit --from-sqlite file.
		if err := cfg.CheckSQLitePaths(true); err != nil {
			return err
		}
		dsn, err := credstore.DatabaseURL(cfg.Database)
		if err != nil {
			return err
		}
		dst, err := control.OpenPostgres(cmd.Context(), dsn)
		if err != nil {
			return err
		}
		defer dst.Close()
		if err = dst.ImportSQLite(cmd.Context(), source); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Control data imported. Source and configuration preserved. Select PostgreSQL, rebuild search with camp-server index, then start Camp.")
		return nil
	}}
	cmd.Flags().StringVar(&source, "from-sqlite", "", "source control.sqlite file")
	cmd.Flags().BoolVar(&offline, "offline", false, "confirm the source and destination Camp servers are stopped")
	return cmd
}
