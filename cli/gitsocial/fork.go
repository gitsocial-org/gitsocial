// fork.go - Top-level fork management commands
package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// newForkCmd creates the top-level fork command for managing registered forks.
func newForkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fork",
		Short: "Manage registered forks",
	}
	cmd.AddCommand(
		newForkCreateCmd(),
		newForkAddCmd(),
		newForkRemoveCmd(),
		newForkListCmd(),
	)
	return cmd
}

// newForkAddCmd builds the command that registers a fork.
func newForkAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "add <url>",
		Annotations: needs(needsRepository),
		Short:       "Register a fork for PR and issue discovery",
		Long: `Register a fork so its PRs, issues, and comments surface alongside yours.

Use a fork when another repo is a true fork of yours (or yours of theirs) and
you want to collaborate on shared items: PRs against your code, comments on
your issues, and cross-repo edits. A fork's edits to your items are proposals
you accept or decline with gitsocial proposal, or from the item's history
view in the TUI.

Forks vs. lists: for a soft fork or packaging fork (you keep your own issues
and just follow an upstream for awareness), use a list instead:
  gitsocial social list add <list> <upstream-url>
A list follows a repo without entangling its items with your own.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			removed, err := gitmsg.RegisterFork(cfg.WorkDir, args[0])
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			PrintCredentialsNotStored(cmd, removed)
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]interface{}{"added": protocol.WithoutUserInformation(args[0])})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("Fork added: %s", protocol.WithoutUserInformation(args[0])))
			}
			return nil
		},
	}
}

// newForkRemoveCmd builds the command that removes a registered fork.
func newForkRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "remove <url>",
		Annotations: needs(needsRepository),
		Short:       "Remove a registered fork",
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			if err := gitmsg.RemoveFork(cfg.WorkDir, args[0]); err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"removed": protocol.WithoutUserInformation(args[0])})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("Fork removed: %s", protocol.WithoutUserInformation(args[0])))
			}
			return nil
		},
	}
}

// newForkListCmd builds the command that lists registered forks.
func newForkListCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "list",
		Annotations: needs(needsRepository),
		Short:       "List registered forks",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			forks := cfg.Workspace.Forks
			if cfg.JSONOutput {
				out := make([]map[string]interface{}, 0, len(forks))
				for _, f := range forks {
					out = append(out, map[string]interface{}{"url": f})
				}
				return PrintJSON(cmd, out)
			} else {
				if len(forks) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "No forks registered")
					return nil
				}
				for _, f := range forks {
					fmt.Fprintln(cmd.OutOrStdout(), f)
				}
			}
			return nil
		},
	}
}
