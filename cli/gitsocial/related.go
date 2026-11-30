// related.go - CLI command for finding related repositories
package main

import (
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// newRelatedCmd creates the command for finding related repositories.
func newRelatedCmd() *cobra.Command {
	var limit int

	cmd := &cobra.Command{
		Use:   "related <repository>",
		Short: "Find repositories related to one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			repoURL := protocol.NormalizeURL(normalizeRepoURL(args[0]))
			result := social.GetRelatedRepositories(cfg.Workspace, repoURL)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitCode(result.Error.Code))
			}

			repos := result.Data
			if limit > 0 && len(repos) > limit {
				repos = repos[:limit]
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, repos)
			} else {
				printWithPager(cmd, social.FormatRelatedRepositories(repos))
			}
			return nil
		},
	}

	cmd.Flags().IntVarP(&limit, "limit", "l", 0, "Limit number of results")

	return cmd
}

// normalizeRepoURL converts shorthand repository references to full URLs.
func normalizeRepoURL(input string) string {
	if strings.HasPrefix(input, "https://") || strings.HasPrefix(input, "git@") {
		return input
	}
	if strings.Contains(input, "/") && !strings.Contains(input, "://") {
		return "https://github.com/" + input
	}
	return input
}
