// explore.go - CLI command for browsing and discovering repositories
package main

import (
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// newExploreCmd creates the command for browsing and discovering repositories.
func newExploreCmd() *cobra.Command {
	var listName string
	var limit int

	cmd := &cobra.Command{
		Use:   "explore",
		Short: "Browse and discover repositories",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			result := social.GetRepositories(cfg.Workspace, limit)
			if listName != "" {
				if _, err := client.SyncWorkspaceLocal(cfg.Workspace); err != nil {
					slog.Debug("sync workspace", "error", err)
				}
				listID, err := listOfText(cfg.Workspace, listName)
				if err != nil {
					PrintError(cmd, err.Error())
					return exit(ExitError)
				}
				result = social.GetListRepositories(cfg.Workspace, listID, limit)
			}
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitCode(result.Error.Code))
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				printWithPager(cmd, social.FormatRepositories(result.Data))
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&listName, "list", "l", "", "Filter by the name or the ID of a list")
	cmd.Flags().IntVar(&limit, "limit", 100, "Maximum repositories to show, 0 for all")

	return cmd
}
