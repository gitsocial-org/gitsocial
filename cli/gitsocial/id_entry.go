// id_entry.go - The id entry command: the domain file of the user from a test signature of the git config
package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/identity"
)

// newIDEntryCmd builds the command that prints the domain file of the user with the key of the git config.
func newIDEntryCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "entry",
		Annotations: needs(needsRepository),
		Short:       "Print the domain file entry of the user",
		Long: `Print a domain file with one entry: the local part of the author email
and the SSH key that the git config of the repository gives a commit. Both
come from one test signature, an object that no ref names. The command
sends no request and does not upload the file. Publish the file at the
address that the command prints on stderr. The steps are in
documentation/IDENTITY.md.

Examples:
  gitsocial id entry > <file>
  gitsocial id entry --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := GetConfig(cmd)
			address, entries, err := identity.DomainEntry(cfg.Workspace.Dir, cfg.Workspace.Email)
			if err != nil {
				return failError(cmd, err)
			}
			if err := PrintJSON(cmd, map[string]any{"identities": entries}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: publish this at %s\n", address)
			if !cfg.Workspace.Sign {
				fmt.Fprintln(cmd.ErrOrStderr(), "gitsocial: commit.gpgsign is off: GitSocial signs no item")
			}
			return nil
		},
	}
}
