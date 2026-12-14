package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/config"
)

func newCacheCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Manage local API response cache",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "clear",
		Short: "Clear all locally cached 42 API responses",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := config.DefaultCacheDir()
			if err != nil {
				return err
			}
			if err := cache.NewFileCache(dir).Clear(); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Cleared cache at %s\n", dir)
			return nil
		},
	})
	return cmd
}
