// show.go - Top-level show command that auto-detects extension
package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// newShowCmd creates the top-level show command that auto-detects the extension.
func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <ref>",
		Short: "Show item details (auto-detects extension)",
		Long: `Show full details for any GitSocial item by its ref.

Automatically detects whether the ref is an issue, pull request, release,
or social post and displays the appropriate detail view.

Examples:
  gitsocial show #commit:abc123
  gitsocial show https://github.com/user/repo#commit:abc123`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ref := args[0]
			ws := gitmsg.ReadWorkspace(cfg.WorkDir)

			key, others, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), ref, false, cache.AnyItemCandidates)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			if err == nil {
				printSharedRef(cmd, cfg, key, others)
				if hits, err := cache.DetectExtension(key); err == nil && len(hits) > 0 {
					if shown, err := showByExtension(cmd, cfg, ws, hits[0]); shown || err != nil {
						return err
					}
				}
			}

			// A tag or a version names a release.
			if shown, err := showRelease(cmd, cfg, strings.TrimPrefix(ref, "#tag:")); shown || err != nil {
				return err
			}
			// A feedback, a memo and a commit with no extension row show as a social item.
			if err == nil {
				if shown, err := showSocial(cmd, cfg, ws, key); shown || err != nil {
					return err
				}
			}

			slog.Debug("show: no extension matched", "ref", ref)
			PrintError(cmd, "item not found: "+ref)
			return exit(ExitError)
		},
	}
}

// showByExtension dispatches to the correct extension getter using the full PK from DetectExtension.
func showByExtension(cmd *cobra.Command, cfg *Config, ws gitmsg.Workspace, hit cache.ExtensionHit) (bool, error) {
	switch hit.Extension {
	case "review":
		res := review.GetPRDetail(gitmsg.ReadWorkspace(cfg.WorkDir), protocol.CreateRef(protocol.RefTypeCommit, hit.Hash, hit.RepoURL, hit.Branch))
		if !res.Success {
			return false, nil
		}
		pr := res.Data
		if cfg.JSONOutput {
			return true, PrintJSON(cmd, pr)
		}
		printPRDetails(cmd.OutOrStdout(), cfg.WorkDir, pr, false)
		return true, nil
	case "pm":
		item, err := pm.GetPMItem(protocol.CommitKey{RepoURL: hit.RepoURL, Hash: hit.Hash})
		if err != nil {
			return false, nil
		}
		issue := pm.PMItemToIssue(*item)
		if cfg.JSONOutput {
			return true, PrintJSON(cmd, issue)
		}
		printIssueDetails(cmd.OutOrStdout(), issue)
		return true, nil
	case "release":
		item, err := release.GetReleaseItem(protocol.CommitKey{RepoURL: hit.RepoURL, Hash: hit.Hash})
		if err != nil {
			return false, nil
		}
		rel := release.ReleaseItemToRelease(*item)
		if cfg.JSONOutput {
			return true, PrintJSON(cmd, rel)
		}
		printReleaseDetails(cmd.OutOrStdout(), cfg.WorkDir, rel)
		return true, nil
	case "social":
		return showSocial(cmd, cfg, ws, protocol.CommitKey{RepoURL: hit.RepoURL, Hash: hit.Hash})
	}
	return false, nil
}

// showSocial displays the item of a commit key by the social reader, which holds each commit of the cache.
func showSocial(cmd *cobra.Command, cfg *Config, ws gitmsg.Workspace, key protocol.CommitKey) (bool, error) {
	item, err := social.GetSocialItem(ws, key)
	if err != nil {
		return false, nil
	}
	post := social.SocialItemToPost(*item)
	if cfg.JSONOutput {
		return true, PrintJSON(cmd, post)
	}
	fmt.Fprintln(cmd.OutOrStdout(), social.FormatPost(post))
	return true, nil
}

// printSharedRef prints a hint on stderr, not with --json, when other repositories of the group of a reference hold its item.
func printSharedRef(cmd *cobra.Command, cfg *Config, key protocol.CommitKey, others []protocol.CommitKey) {
	if cfg.JSONOutput || len(others) == 0 {
		return
	}
	refs := make([]string, len(others))
	for i, other := range others {
		refs[i] = protocol.CreateRef(protocol.RefTypeCommit, other.Hash, other.RepoURL, "")
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: the hash is in more than one repository, the first is used: %s. To read another, give one of: %s\n",
		protocol.CreateRef(protocol.RefTypeCommit, key.Hash, key.RepoURL, ""), strings.Join(refs, ", "))
}

// hintSharedRef prints the hint of printSharedRef for a read command whose reader is in an extension, from a read of the reference over each extension.
func hintSharedRef(cmd *cobra.Command, cfg *Config, ws gitmsg.Workspace, ref string) {
	if cfg.JSONOutput {
		return
	}
	if key, others, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), ref, false, cache.AnyItemCandidates); err == nil {
		printSharedRef(cmd, cfg, key, others)
	}
}

// showRelease displays a release if the ref matches.
func showRelease(cmd *cobra.Command, cfg *Config, ref string) (bool, error) {
	relResult := release.GetSingleRelease(gitmsg.ReadWorkspace(cfg.WorkDir), ref)
	if !relResult.Success {
		return false, nil
	}
	if cfg.JSONOutput {
		return true, PrintJSON(cmd, relResult.Data)
	}
	printReleaseDetails(cmd.OutOrStdout(), cfg.WorkDir, relResult.Data)
	return true, nil
}
