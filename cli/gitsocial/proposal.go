// proposal.go - CLI commands that accept or decline a proposal of another repository
package main

import (
	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/proposals"
)

// proposalRefHelp is the paragraph of the help of accept and decline that names the reference.
const proposalRefHelp = `<ref> is the reference of the proposal with its repository, as the
Proposal line of gitsocial history <item> shows it.`

// newProposalCmd creates the command group for the proposals of other repositories.
func newProposalCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proposal",
		Short: "Accept or decline a proposal",
	}
	cmd.AddCommand(
		newProposalActionCmd("accept", "Accept a proposal of another repository", `Accept an edit of another repository to an item of this repository. The
accept writes an edit of this repository with the changes of the proposal.

`+proposalRefHelp, "Proposal accepted: ", proposals.Accept),
		newProposalActionCmd("decline", "Decline a proposal of another repository", `Decline an edit of another repository to an item of this repository. The
decline writes a decline ref and changes no item. A declined proposal
can still be accepted.

`+proposalRefHelp, "Proposal declined: ", proposals.Decline),
	)
	return cmd
}

// newProposalActionCmd builds the command that runs one proposal action of the library on the reference of a proposal.
func newProposalActionCmd(verb, short, long, done string, action func(gitmsg.Workspace, string) proposals.Result[proposals.Outcome]) *cobra.Command {
	return &cobra.Command{
		Use:         verb + " <ref>",
		Annotations: needs(needsItems),
		Short:       short,
		Long:        long,
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			out := action(cfg.Workspace, args[0])
			if !out.Success {
				return failResult(cmd, out.Error)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, out.Data)
			}
			PrintSuccess(cmd, done+out.Data.CanonicalRef)
			return nil
		},
	}
}
