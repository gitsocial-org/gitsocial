// log.go - CLI command for showing activity log with filters
package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// newLogCmd creates the command for showing activity log with filters.
func newLogCmd() *cobra.Command {
	var limit int
	var scope string
	var typeFilter string
	var after string
	var before string
	var author string

	cmd := &cobra.Command{
		Use:   "log",
		Short: "Show activity log",
		Long: `Show the activity log of this repository, or of the timeline with
--scope timeline.

Scopes:
  repository:my  this repository, the default; also repository:workspace
                 or repository:<url> with the URL of this repository
  timeline       all activity in the timeline

A list or another repository is refused: use gitsocial search.
Another scope is exit code 2.

Types: post, comment, repost, quote, list-create, list-delete,
repository-follow, repository-unfollow, config, metadata.

Examples:
  gitsocial log --scope timeline
  gitsocial log --type post,comment
  gitsocial log --after 2024-01-01 --before 2024-06-01
  gitsocial log --author dev@example.com`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			var types []social.LogEntryType
			if typeFilter != "" {
				for _, t := range strings.Split(typeFilter, ",") {
					types = append(types, social.LogEntryType(strings.TrimSpace(t)))
				}
			}

			var afterTime, beforeTime *time.Time
			if after != "" {
				t, err := time.Parse("2006-01-02", after)
				if err != nil {
					PrintError(cmd, "invalid --after date: use YYYY-MM-DD")
					return exit(ExitInvalidArgs)
				}
				afterTime = &t
			}
			if before != "" {
				t, err := time.Parse("2006-01-02", before)
				if err != nil {
					PrintError(cmd, "invalid --before date: use YYYY-MM-DD")
					return exit(ExitInvalidArgs)
				}
				beforeTime = &t
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			timeline, code, err := logScope(ws, scope)
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(code)
			}
			result := social.GetLogs(ws, &social.GetLogsOptions{
				Limit:    limit,
				Timeline: timeline,
				Types:    types,
				After:    afterTime,
				Before:   beforeTime,
				Author:   author,
			})
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitCode(result.Error.Code))
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				printWithPager(cmd, social.FormatLogs(ws, result.Data))
			}
			return nil
		},
	}

	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "Maximum number of entries")
	cmd.Flags().StringVarP(&scope, "scope", "s", "", "Scope: timeline or repository:my")
	cmd.Flags().StringVarP(&typeFilter, "type", "t", "", "Filter by comma-separated types")
	cmd.Flags().StringVar(&after, "after", "", "Show entries after this date, YYYY-MM-DD")
	cmd.Flags().StringVar(&before, "before", "", "Show entries before this date, YYYY-MM-DD")
	cmd.Flags().StringVarP(&author, "author", "a", "", "Filter by author email")

	return cmd
}

// logScope reads the --scope text of log: true for timeline, false for this repository; a list or another repository is refused with the general exit code, and another text with the code of an invalid argument.
func logScope(ws gitmsg.Workspace, scope string) (bool, int, error) {
	kind, value, _ := strings.Cut(scope, ":")
	switch {
	case scope == "":
		return false, ExitSuccess, nil
	case scope == "timeline":
		return true, ExitSuccess, nil
	case kind == "list" && value != "":
		return false, ExitError, errors.New("list scope is not supported for logs: use gitsocial search")
	case kind == "repository":
		switch gitmsg.RepositoryOfText(ws, value) {
		case "":
		case ws.RepoURL:
			return false, ExitSuccess, nil
		default:
			return false, ExitError, errors.New("external repository scope is not supported for logs: use gitsocial search")
		}
	}
	return false, ExitInvalidArgs, fmt.Errorf("invalid --scope %q: use timeline or repository:my", scope)
}
