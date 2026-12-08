// history.go - CLI command for viewing edit history of a message
package main

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// newHistoryCmd creates the command for viewing edit history of a message.
func newHistoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "history <ref>",
		Annotations: needs(needsItems),
		Short:       "View edit history of a message",
		Long: `Show the versions of a message from the latest to the original, with
the numbers and the labels of the TUI history: the first version is 1. An
edit of another repository is a proposal, with no number. For a pull
request, review pr diff --from and --to take the numbers of review pr show
--versions, and history prints that command on stderr.

<ref> is a hash, a prefix, #commit:<hash> or a reference with a
repository, read as show reads it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			ref := args[0]

			ws := cfg.Workspace
			key, others, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), ref, false, cache.AnyItemCandidates)
			if errors.Is(err, sql.ErrNoRows) {
				PrintError(cmd, "no edit history for "+ref)
				return exit(ExitError)
			}
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			printSharedRef(cmd, key, others)
			versions, err := gitmsg.GetHistory(protocol.CreateRef(protocol.RefTypeCommit, key.Hash, key.RepoURL, ""), ws.RepoURL)
			if err != nil {
				PrintError(cmd, "read history: "+err.Error())
				return exit(ExitError)
			}

			if len(versions) == 0 {
				PrintError(cmd, "no edit history for "+ref)
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, versions)
			} else {
				printWithPager(cmd, gitmsg.FormatHistory(versions))
				if original := versions[len(versions)-1]; original.Extension == "review" && original.Type == "pull-request" {
					fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: review pr diff --from and --to take the numbers of: gitsocial review pr show %s --versions\n", key.Hash)
				}
			}
			return nil
		},
	}

	return cmd
}
