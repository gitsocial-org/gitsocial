// review.go - CLI commands for the review extension
package main

import (
	"cmp"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

const reviewExt = "review"

// init registers the review command tree.
func init() {
	RegisterExtension(ExtensionRegistration{
		Use:   "review",
		Short: "Code review (pull requests, feedback)",
		Register: func(cmd *cobra.Command) {
			cmd.AddCommand(
				newReviewStatusCmd(),
				newReviewInitCmd(),
				NewExtConfigCmd(reviewExt),
				newReviewPRCmd(),
				newReviewFeedbackCmd(),
				newReviewSuggestionCmd(),
				newReviewForkCmd(),
			)
		},
	})
}

// --- status ---

func newReviewStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show review extension status",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			branch := review.ReviewBranch
			repoURL := ws.RepoURL
			count, _ := review.CountPullRequests(repoURL, nil)
			openCount, _ := review.CountPullRequests(repoURL, []string{"open"})

			forks := ws.Forks
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]interface{}{
					"branch":        branch,
					"pull_requests": count,
					"open":          openCount,
					"forks":         len(forks),
				})
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Review:")
				fmt.Fprintf(cmd.OutOrStdout(), "  Branch: %s\n", branch)
				fmt.Fprintf(cmd.OutOrStdout(), "  Pull Requests: %d (%d open)\n", count, openCount)
				if len(forks) > 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "  Forks: %d\n", len(forks))
				}
			}
			return nil
		},
	}
}

// --- init ---

func newReviewInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize GitReview in this repository",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)

			branch := review.ReviewBranch
			if !configReadable(cmd, cfg.WorkDir, "review") {
				return exit(ExitError)
			}
			// An init of an initialized extension keeps its config.
			if !gitmsg.IsExtInitialized(cfg.WorkDir, "review") {
				if err := review.SaveReviewConfig(cfg.Workspace, review.ReviewConfig{Version: "0.1.0"}); err != nil {
					PrintError(cmd, "save review config: "+err.Error())
					return exit(ExitError)
				}
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{
					"status": "initialized",
					"branch": branch,
				})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("GitReview initialized (branch: %s)", branch))
			}
			return nil
		},
	}

	return cmd
}

// --- pr ---

func newReviewPRCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "Pull request management",
	}
	cmd.AddCommand(
		newReviewPRCreateCmd(),
		newReviewPRListCmd(),
		newReviewPRShowCmd(),
		newReviewPREditCmd(),
		newReviewPRUpdateCmd(),
		newReviewPRMergeCmd(),
		newReviewPRCloseCmd(),
		newReviewPRAdoptCmd(),
		newReviewPRRetractCmd(),
		newReviewPRDiffCmd(),
		newReviewPRSyncCmd(),
		newReviewPRReadyCmd(),
		newReviewPRDraftCmd(),
		newReviewPRStackCmd(),
		newReviewPRRebaseStackCmd(),
		newReviewPRSyncStackCmd(),
	)
	return cmd
}

// newReviewPRCreateCmd builds the command that creates a pull request.
func newReviewPRCreateCmd() *cobra.Command {
	var base, head, dependsOnStr, closesStr, reviewersStr, labelsStr string
	var draft, stack, allowUnpublished bool

	cmd := &cobra.Command{
		Use:   "create <subject>",
		Short: "Create a new pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			subject := args[0]
			body := ""

			if subject == "-" {
				var err error
				if subject, body, err = readStdinSubjectBody(cmd.InOrStdin()); err != nil {
					PrintError(cmd, "read stdin: "+err.Error())
					return exit(ExitError)
				}
			}
			if strings.TrimSpace(subject) == "" {
				PrintError(cmd, "pull request subject cannot be empty")
				return exit(ExitInvalidArgs)
			}
			if !expandRemoteBranches(cmd, cfg.Workspace, &base, &head) {
				return exit(ExitInvalidArgs)
			}

			// Auto-detect stack relationship from base branch matching
			ws := cfg.Workspace
			if stack && dependsOnStr == "" && base != "" {
				if _, err := client.SyncWorkspaceLocal(ws); err != nil {
					slog.Debug("sync workspace", "error", err)
				}
				workspaceURL := ws.RepoURL
				normalizedBase := protocol.LocalizeRef(protocol.EnsureBranchRef(base), workspaceURL)
				matches := review.FindPRByHead(workspaceURL, normalizedBase)
				switch len(matches) {
				case 1:
					dependsOnStr = matches[0].ID
				case 0:
					// No match — not an error, base may target trunk
				default:
					PrintError(cmd, fmt.Sprintf("%d open PRs have head %s: pass --depends-on <pr-ref>", len(matches), base))
					return exit(ExitInvalidArgs)
				}
			}

			// Warn when local head has unpushed commits — those won't be in the PR.
			if head != "" && !cfg.JSONOutput {
				headParsed := protocol.ParseRef(protocol.LocalizeRef(protocol.EnsureBranchRef(head), ws.RepoURL))
				if headParsed.Repository == "" && headParsed.Value != "" {
					if unpushed, err := git.GetUnpushedCommits(cfg.WorkDir, headParsed.Value); err == nil && len(unpushed) > 0 {
						fmt.Fprintf(cmd.OutOrStdout(), "warning: local %s is %d commit(s) ahead of origin — those commits won't be in the PR until you push.\n",
							headParsed.Value, len(unpushed))
					}
				}
			}

			opts := review.CreatePROptions{
				Base:                 base,
				Head:                 head,
				Draft:                draft,
				AllowUnpublishedHead: allowUnpublished,
			}
			if dependsOnStr != "" {
				opts.DependsOn = text.SplitCSV(dependsOnStr)
			}
			if closesStr != "" {
				opts.Closes = text.SplitCSV(closesStr)
			}
			if reviewersStr != "" {
				opts.Reviewers = text.SplitCSV(reviewersStr)
			}
			if labelsStr != "" {
				opts.Labels = text.SplitCSV(labelsStr)
			}

			result := review.CreatePR(ws, subject, body, opts)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request created")
				fmt.Fprintln(cmd.OutOrStdout())
				printPRDetails(cmd.OutOrStdout(), ws, result.Data, true)
				printUpstreamHint(cmd, cfg.WorkDir, result.Data)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&base, "base", "", "Target branch, such as main or upstream:main, required")
	cmd.Flags().StringVar(&head, "head", "", "Source branch, such as feature or origin:feature, required")
	cmd.Flags().StringVar(&dependsOnStr, "depends-on", "", "Comma-separated PR refs this depends on")
	cmd.Flags().BoolVar(&stack, "stack", false, "Auto-detect depends-on from base branch matching")
	cmd.Flags().StringVar(&closesStr, "closes", "", "Comma-separated PM issue refs to close on merge")
	cmd.Flags().StringVar(&reviewersStr, "reviewers", "", "Comma-separated reviewer email addresses")
	cmd.Flags().StringVarP(&labelsStr, "labels", "l", "", "Comma-separated labels, such as area/tui")
	cmd.Flags().BoolVar(&draft, "draft", false, "Create as a draft pull request")
	cmd.Flags().BoolVar(&allowUnpublished, "allow-unpublished-head", false, "Allow creation when head branch is not resolvable on origin")

	return cmd
}

// newReviewPRListCmd builds the command that lists pull requests.
func newReviewPRListCmd() *cobra.Command {
	var state string
	var limit int
	var repoURL, branch string

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List pull requests",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if repoURL != "" {
				fetchResult := client.FetchRepository(ws, cfg.CacheDir, protocol.Address(repoURL), cmp.Or(branch, review.ReviewBranch))
				if !fetchResult.Success {
					PrintError(cmd, fetchResult.Error.Text())
					return exit(ExitError)
				}
			} else {
				if !EnsureGitRepo(cmd) {
					return exit(ExitNotRepo)
				}
				if _, err := client.SyncWorkspaceLocal(ws); err != nil {
					slog.Debug("sync workspace", "error", err)
				}
			}

			var states []string
			if state != "" {
				states = text.SplitCSV(state)
			}
			var result review.Result[[]review.PullRequest]
			if repoURL == "" {
				workspaceBranch := review.ReviewBranch
				result = review.GetPullRequestsWithForks(ws, workspaceBranch, states, "", limit)
			} else {
				result = review.GetPullRequests(protocol.NormalizeURL(repoURL), branch, states, "", limit)
			}
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			}
			if len(result.Data) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No pull requests found")
			}
			for _, pr := range result.Data {
				printPRLine(cmd.OutOrStdout(), pr)
			}
			if repoURL == "" {
				printElsewhereLine(cmd, review.CountForkPRsForOtherRepositories(ws).Data)
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&state, "state", "s", "open", "Filter by state: open, merged, closed")
	cmd.Flags().IntVarP(&limit, "limit", "n", 50, "Maximum number of results")
	cmd.Flags().StringVarP(&repoURL, "repo", "r", "", "Repository URL")
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "Branch name")

	return cmd
}

// newReviewPRShowCmd builds the command that shows one pull request.
func newReviewPRShowCmd() *cobra.Command {
	var showVersions bool

	cmd := &cobra.Command{
		Use:   "show <pr-ref>",
		Short: "Show pull request details",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.GetPRDetail(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			hintSharedRef(cmd, cfg, ws, args[0])

			pr := result.Data

			if cfg.JSONOutput {
				data := map[string]interface{}{"pull_request": pr}
				if showVersions {
					vRes := review.GetPRVersions(ws, pr.ID)
					if vRes.Success {
						data["versions"] = vRes.Data
					}
				}
				vaRes := review.GetVersionAwareReviews(ws, args[0])
				if vaRes.Success && len(vaRes.Data) > 0 {
					data["version_aware_reviews"] = vaRes.Data
				}
				return PrintJSON(cmd, data)
			} else {
				printPRDetails(cmd.OutOrStdout(), ws, pr, false)

				// Version-aware reviews
				vaRes := review.GetVersionAwareReviews(ws, args[0])
				if vaRes.Success && len(vaRes.Data) > 0 {
					fmt.Fprintln(cmd.OutOrStdout())
					fmt.Fprintln(cmd.OutOrStdout(), "Reviews:")
					for _, r := range vaRes.Data {
						printVersionAwareReview(cmd.OutOrStdout(), r)
					}
				}

				// Show feedback
				feedbackResult := review.GetFeedbackForPR(ws, protocol.CommitKey{RepoURL: pr.Repository, Hash: protocol.RefHash(pr.ID)})
				if feedbackResult.Success && len(feedbackResult.Data) > 0 {
					fmt.Fprintln(cmd.OutOrStdout())
					fmt.Fprintln(cmd.OutOrStdout(), "Feedback:")
					for _, r := range feedbackResult.Data {
						printFeedbackLine(cmd.OutOrStdout(), r)
					}
				}

				// Show versions
				if showVersions {
					vRes := review.GetPRVersions(ws, pr.ID)
					if vRes.Success && len(vRes.Data) > 0 {
						fmt.Fprintln(cmd.OutOrStdout())
						fmt.Fprintln(cmd.OutOrStdout(), "Versions:")
						fmt.Fprintf(cmd.OutOrStdout(), "  %-4s %-10s %-14s %-14s %-12s %s\n", "#", "Label", "Base-Tip", "Head-Tip", "Author", "Date")
						for _, v := range vRes.Data {
							baseTip := v.BaseTip
							if baseTip == "" {
								baseTip = "-"
							}
							headTip := v.HeadTip
							if headTip == "" {
								headTip = "-"
							}
							fmt.Fprintf(cmd.OutOrStdout(), "  %-4d %-10s %-14s %-14s %-12s %s\n",
								v.Number, v.Label, baseTip, headTip, v.AuthorName, v.Timestamp.Format("2006-01-02"))
						}
					}
				}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&showVersions, "versions", false, "Show version history")
	return cmd
}

// newReviewPREditCmd creates the command to edit a PR's metadata. Unset flags
// preserve existing values via changed-flag detection. Draft state is toggled
// via the separate `pr ready` / `pr draft` commands.
func newReviewPREditCmd() *cobra.Command {
	var title, body, base, head, reviewersStr, closesStr, dependsOnStr, labelsStr string

	cmd := &cobra.Command{
		Use:   "edit <pr-ref>",
		Short: "Edit a pull request's metadata",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			if !expandRemoteBranches(cmd, cfg.Workspace, &base, &head) {
				return exit(ExitInvalidArgs)
			}
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			opts := review.UpdatePROptions{}
			if cmd.Flags().Changed("title") {
				opts.Subject = &title
			}
			if cmd.Flags().Changed("body") {
				opts.Body = &body
			}
			if cmd.Flags().Changed("base") {
				opts.Base = &base
			}
			if cmd.Flags().Changed("head") {
				opts.Head = &head
			}
			if cmd.Flags().Changed("reviewers") {
				r := text.SplitCSV(reviewersStr)
				opts.Reviewers = &r
			}
			if cmd.Flags().Changed("closes") {
				c := text.SplitCSV(closesStr)
				opts.Closes = &c
			}
			if cmd.Flags().Changed("depends-on") {
				d := text.SplitCSV(dependsOnStr)
				opts.DependsOn = &d
			}
			if cmd.Flags().Changed("labels") {
				l := text.SplitCSV(labelsStr)
				opts.Labels = &l
			}

			result := review.UpdatePR(ws, args[0], opts)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			// Only the detail reader fills the summary and the merge or close author.
			if detail := review.GetPRDetail(ws, result.Data.ID); detail.Success {
				result = detail
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request updated")
				fmt.Fprintln(cmd.OutOrStdout())
				printPRDetails(cmd.OutOrStdout(), ws, result.Data, false)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&title, "title", "", "Updated title/subject")
	cmd.Flags().StringVar(&body, "body", "", "Updated body/description")
	cmd.Flags().StringVar(&base, "base", "", "Target branch, such as main or upstream:main")
	cmd.Flags().StringVar(&head, "head", "", "Source branch, such as feature or origin:feature")
	cmd.Flags().StringVar(&reviewersStr, "reviewers", "", "Comma-separated reviewer emails, replacing any set")
	cmd.Flags().StringVar(&closesStr, "closes", "", "PM issue refs to close on merge, replacing any set")
	cmd.Flags().StringVar(&dependsOnStr, "depends-on", "", "PR refs this depends on, replacing any set")
	cmd.Flags().StringVarP(&labelsStr, "labels", "l", "", "Comma-separated labels, replacing any set")

	return cmd
}

// newReviewPRUpdateCmd builds the command that updates a PR with current branch tips.
func newReviewPRUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update <pr-ref>",
		Short: "Update a PR with current branch tips",
		Long: `Update a pull request with the current tips of its head and base
branches, which signals that new code is ready for review.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			before := review.GetPR(ws, args[0])
			result := review.UpdatePRTips(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request updated with current branch tips")
			}
			// A read of an adopted copy through its original has the head-tip of the original, so only the same item is compared.
			if before.Success && before.Data.ID == result.Data.ID && review.HeadTipBehind(ws, result.Data.HeadTip, before.Data.HeadTip) {
				fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: head-tip moved back from %s to %s\n", before.Data.HeadTip, result.Data.HeadTip)
			}
			return nil
		},
	}
}

// newReviewPRMergeCmd builds the command that merges a pull request.
func newReviewPRMergeCmd() *cobra.Command {
	var strategy string

	cmd := &cobra.Command{
		Use:   "merge <pr-ref>",
		Short: "Merge a pull request",
		Long: `Merge the commit of the recorded head-tip of a pull request into its base.
When the head branch moved after the last pr update, the merge fails with
HEAD_MOVED: run gitsocial review pr update <pr-ref>, then merge again.
When the head branch on the remote is behind the recorded head-tip, push
or fetch the branch, then merge again: pr update records the older tip.
With require-review on, an approval of an older version of the code fails
with REVIEW_STALE: each reviewer that the error names approves again.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.MergePR(ws, args[0], review.MergeStrategy(strategy))
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			// Publish the merged base so origin's code agrees with the merged
			// state on gitmsg/review. Failure is a warning: the merge succeeded.
			pushErr := review.PushMergedBase(ws, result.Data)

			if cfg.JSONOutput {
				if err := PrintJSON(cmd, result.Data); err != nil {
					return err
				}
			} else {
				PrintSuccess(cmd, "Pull request merged")
			}
			if pushErr != nil {
				PrintError(cmd, fmt.Sprintf("push the merged base branch: %s", pushErr))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&strategy, "strategy", "ff", "Merge strategy: ff, squash, rebase, merge")
	return cmd
}

// newReviewPRCloseCmd builds the command that closes a pull request.
func newReviewPRCloseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "close <pr-ref>",
		Short: "Close a pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.ClosePR(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request closed")
			}
			return nil
		},
	}
}

// newReviewPRAdoptCmd builds the command that adopts a registered fork's pull request into this repository.
func newReviewPRAdoptCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "adopt <pr-ref>",
		Short: "Adopt a registered fork's pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := review.AdoptPR(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			}
			PrintSuccess(cmd, "Pull request adopted: "+result.Data.ID)
			return nil
		},
	}
}

// newReviewPRRetractCmd builds the command that retracts a pull request.
func newReviewPRRetractCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "retract <pr-ref>",
		Short: "Retract a pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.RetractPR(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]bool{"retracted": true})
			} else {
				PrintSuccess(cmd, "Pull request retracted")
			}
			return nil
		},
	}
}

// newReviewPRDiffCmd builds the command that range-diffs two PR versions.
func newReviewPRDiffCmd() *cobra.Command {
	var from, to int

	cmd := &cobra.Command{
		Use:   "diff <pr-ref>",
		Short: "Show range-diff between PR versions",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			// Resolve default from/to if not set
			if !cmd.Flags().Changed("from") || !cmd.Flags().Changed("to") {
				vRes := review.GetPRVersions(ws, args[0])
				if !vRes.Success {
					PrintError(cmd, vRes.Error.Text())
					return exit(ExitError)
				}
				n := len(vRes.Data)
				if n < 2 {
					PrintError(cmd, "need at least 2 versions for range-diff")
					return exit(ExitError)
				}
				if !cmd.Flags().Changed("from") {
					from = n - 2
				}
				if !cmd.Flags().Changed("to") {
					to = n - 1
				}
			}

			result := review.ComparePRVersions(ws, cfg.CacheDir, args[0], from, to)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]interface{}{
					"from":       from,
					"to":         to,
					"range_diff": result.Data,
				})
			} else {
				fmt.Fprint(cmd.OutOrStdout(), result.Data)
			}
			return nil
		},
	}

	cmd.Flags().IntVar(&from, "from", 0, "Source version number")
	cmd.Flags().IntVar(&to, "to", 0, "Target version number")
	return cmd
}

// newReviewPRSyncCmd builds the command that syncs a PR head with its base.
func newReviewPRSyncCmd() *cobra.Command {
	var strategy string

	cmd := &cobra.Command{
		Use:   "sync <pr-ref>",
		Short: "Sync a PR head with its base branch",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.SyncPRBranch(ws, args[0], strategy)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "PR branch synced with base")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&strategy, "strategy", "rebase", "Sync strategy: rebase, merge")
	return cmd
}

// newReviewPRReadyCmd builds the command that marks a draft PR ready.
func newReviewPRReadyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ready <pr-ref>",
		Short: "Mark a draft pull request ready",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := review.MarkReady(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request marked as ready for review")
			}
			return nil
		},
	}
}

// newReviewPRDraftCmd builds the command that converts an open PR to draft.
func newReviewPRDraftCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "draft <pr-ref>",
		Short: "Convert an open pull request to draft",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := review.ConvertToDraft(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request converted to draft")
			}
			return nil
		},
	}
}

// newReviewPRStackCmd builds the command that shows a PR's stack.
func newReviewPRStackCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stack <pr-ref>",
		Short: "Show the full stack for a pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := review.GetStack(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Stack (%d PRs):\n", len(result.Data))
				for _, entry := range result.Data {
					pr := entry.PullRequest
					icon := "  "
					switch pr.State {
					case review.PRStateMerged:
						icon = "✓ "
					case review.PRStateClosed:
						icon = "✗ "
					case review.PRStateOpen:
						if pr.IsDraft {
							icon = "◌ "
						} else {
							icon = "● "
						}
					}
					baseShort := review.BranchLabel(pr.Base, pr.Repository)
					headShort := review.BranchLabel(pr.Head, pr.Repository)
					fmt.Fprintf(cmd.OutOrStdout(), "  %s#%-2d %s  %s ← %s  [%s]\n",
						icon, entry.Position+1, pr.Subject, baseShort, headShort, pr.State)
				}
			}
			return nil
		},
	}
}

// newReviewPRRebaseStackCmd builds the command that rebases the PRs above one.
func newReviewPRRebaseStackCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rebase-stack <pr-ref>",
		Short: "Rebase the PRs above this one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := review.RebaseStack(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				for _, pr := range result.Data {
					fmt.Fprintf(cmd.OutOrStdout(), "  Rebased: %s (%s ← %s)\n", pr.Subject, review.BranchLabel(pr.Base, pr.Repository), review.BranchLabel(pr.Head, pr.Repository))
				}
				PrintSuccess(cmd, fmt.Sprintf("Rebased %d PR(s) in the stack", len(result.Data)))
			}
			return nil
		},
	}
}

// newReviewPRSyncStackCmd builds the command that updates branch tips across a stack.
func newReviewPRSyncStackCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sync-stack <pr-ref>",
		Short: "Update branch tips across the stack",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			result := review.SyncStackTips(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, fmt.Sprintf("Updated tips for %d PR(s)", len(result.Data)))
			}
			return nil
		},
	}
}

// --- feedback ---

func newReviewFeedbackCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "feedback",
		Short: "Review feedback on pull requests",
	}
	cmd.AddCommand(
		newFeedbackApproveCmd(),
		newFeedbackRequestChangesCmd(),
		newFeedbackCommentCmd(),
		newFeedbackEditCmd(),
		newFeedbackRetractCmd(),
	)
	return cmd
}

// newFeedbackApproveCmd builds the command that approves a pull request.
func newFeedbackApproveCmd() *cobra.Command {
	var message string

	cmd := &cobra.Command{
		Use:   "approve <pr-ref>",
		Short: "Approve a pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			if message == "" {
				message = "LGTM!"
			}
			opts := review.CreateFeedbackOptions{
				PullRequest: args[0],
				ReviewState: review.ReviewStateApproved,
			}
			result := review.CreateFeedback(ws, message, opts)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Pull request approved")
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&message, "message", "m", "", "Feedback message, default LGTM!")
	return cmd
}

// newFeedbackRequestChangesCmd builds the command that requests changes on a PR.
func newFeedbackRequestChangesCmd() *cobra.Command {
	var message string

	cmd := &cobra.Command{
		Use:   "request-changes <pr-ref>",
		Short: "Request changes on a pull request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			if message == "" {
				PrintError(cmd, "request-changes needs a message: pass -m <message>")
				return exit(ExitInvalidArgs)
			}
			opts := review.CreateFeedbackOptions{
				PullRequest: args[0],
				ReviewState: review.ReviewStateChangesRequested,
			}
			result := review.CreateFeedback(ws, message, opts)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Changes requested")
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&message, "message", "m", "", "Feedback message, required")
	return cmd
}

// newFeedbackCommentCmd builds the command that creates an inline feedback comment.
func newFeedbackCommentCmd() *cobra.Command {
	var prRef, file, commitHash string
	var oldLine, newLine, oldLineEnd, newLineEnd int
	var suggest bool

	cmd := &cobra.Command{
		Use:   "comment <message>",
		Short: "Create an inline feedback comment",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			content := args[0]
			if content == "-" {
				var err error
				if content, err = readStdin(cmd.InOrStdin()); err != nil {
					PrintError(cmd, "read stdin: "+err.Error())
					return exit(ExitError)
				}
			}
			if strings.TrimSpace(content) == "" {
				PrintError(cmd, "feedback comment cannot be empty")
				return exit(ExitInvalidArgs)
			}

			opts := review.CreateFeedbackOptions{
				PullRequest: prRef,
				Commit:      commitHash,
				File:        file,
				OldLine:     oldLine,
				NewLine:     newLine,
				OldLineEnd:  oldLineEnd,
				NewLineEnd:  newLineEnd,
				Suggestion:  suggest,
			}

			result := review.CreateFeedback(ws, content, opts)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			} else {
				PrintSuccess(cmd, "Feedback comment created")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&prRef, "pr", "", "Pull request ref, required")
	cmd.Flags().StringVar(&file, "file", "", "File path, required for inline feedback")
	cmd.Flags().StringVar(&commitHash, "commit", "", "Commit hash of 12 chars, required for inline")
	cmd.Flags().IntVar(&oldLine, "old-line", 0, "Line in old file version, 1-indexed")
	cmd.Flags().IntVar(&newLine, "new-line", 0, "Line in new file version, 1-indexed")
	cmd.Flags().IntVar(&oldLineEnd, "old-line-end", 0, "End line in old file version")
	cmd.Flags().IntVar(&newLineEnd, "new-line-end", 0, "End line in new file version")
	cmd.Flags().BoolVar(&suggest, "suggest", false, "Mark as code suggestion")

	_ = cmd.MarkFlagRequired("pr")

	return cmd
}

// newFeedbackEditCmd builds the command that edits the text or the verdict of a feedback.
func newFeedbackEditCmd() *cobra.Command {
	var message, state string

	cmd := &cobra.Command{
		Use:   "edit <feedback-ref>",
		Short: "Edit a feedback",
		Long: `Edit the text or the verdict of a feedback. Give the new text with
--message, or read it from stdin with --message -. Give the verdict with
--state approved or --state changes-requested. A flag that you do not give
keeps its value, and the pull request and the code location stay.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			opts := review.UpdateFeedbackOptions{}
			if cmd.Flags().Changed("message") {
				if message == "-" {
					var err error
					if message, err = readStdin(cmd.InOrStdin()); err != nil {
						PrintError(cmd, "read stdin: "+err.Error())
						return exit(ExitError)
					}
				}
				if strings.TrimSpace(message) == "" {
					PrintError(cmd, "feedback text cannot be empty")
					return exit(ExitInvalidArgs)
				}
				opts.Content = &message
			}
			if cmd.Flags().Changed("state") {
				verdict := review.ReviewState(state)
				if verdict != review.ReviewStateApproved && verdict != review.ReviewStateChangesRequested {
					PrintError(cmd, "invalid --state "+state+": use approved or changes-requested")
					return exit(ExitInvalidArgs)
				}
				opts.ReviewState = &verdict
			}
			if opts.Content == nil && opts.ReviewState == nil {
				PrintError(cmd, "nothing to edit: give --message or --state")
				return exit(ExitInvalidArgs)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.UpdateFeedback(ws, args[0], opts)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result.Data)
			}
			PrintSuccess(cmd, "Feedback edited")
			printFeedbackLine(cmd.OutOrStdout(), result.Data)
			return nil
		},
	}

	cmd.Flags().StringVarP(&message, "message", "m", "", "New feedback text, - reads stdin")
	cmd.Flags().StringVar(&state, "state", "", "New verdict: approved or changes-requested")
	return cmd
}

// newFeedbackRetractCmd builds the command that retracts a feedback.
func newFeedbackRetractCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "retract <feedback-ref>",
		Short: "Retract a feedback",
		Long: `Retract a feedback. The feedback and its verdict are then in no list
and in no review summary. You can retract only a feedback of this repository.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}

			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}

			result := review.RetractFeedback(ws, args[0])
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]bool{"retracted": true})
			}
			PrintSuccess(cmd, "Feedback retracted")
			return nil
		},
	}
}

// --- suggestion ---

// newReviewSuggestionCmd builds the group of commands for code suggestions.
func newReviewSuggestionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "suggestion",
		Short: "Code suggestions in review feedback",
	}
	cmd.AddCommand(newSuggestionApplyCmd())
	return cmd
}

// newSuggestionApplyCmd builds the command that applies a suggestion to the working tree.
func newSuggestionApplyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "apply <feedback-ref>",
		Short: "Apply a suggestion to the working tree",
		Long: `Apply the suggestion of a feedback comment to the working tree. The
suggested lines replace the lines that the comment covers. Nothing is staged
or committed.

Examples:
  gitsocial review suggestion apply '#commit:abc123456789@gitmsg/review'
  gitsocial review suggestion apply abc123`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if _, err := client.SyncWorkspaceLocal(ws); err != nil {
				slog.Debug("sync workspace", "error", err)
			}
			feedback := review.GetFeedback(ws, args[0])
			if !feedback.Success {
				PrintError(cmd, feedback.Error.Text())
				return exit(ExitError)
			}
			result := review.ApplySuggestion(ws, feedback.Data)
			if !result.Success {
				PrintError(cmd, result.Error.Text())
				return exit(ExitError)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"applied": result.Data})
			}
			PrintSuccess(cmd, "Suggestion applied to "+result.Data)
			return nil
		},
	}
}

// --- fork ---

func newReviewForkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fork",
		Short: "Manage registered forks for PR discovery",
	}
	cmd.AddCommand(
		newReviewForkAddCmd(),
		newReviewForkRemoveCmd(),
		newReviewForkListCmd(),
	)
	return cmd
}

// newReviewForkAddCmd builds the command that registers a fork.
func newReviewForkAddCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <url>",
		Short: "Register a fork for PR discovery",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			removed, err := gitmsg.RegisterFork(cfg.WorkDir, args[0])
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}
			PrintCredentialsNotStored(cmd, removed)
			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"added": protocol.WithoutUserInformation(args[0])})
			} else {
				PrintSuccess(cmd, fmt.Sprintf("Fork added: %s", protocol.WithoutUserInformation(args[0])))
			}
			return nil
		},
	}
}

// newReviewForkRemoveCmd builds the command that removes a registered fork.
func newReviewForkRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <url>",
		Short: "Remove a registered fork",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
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

// newReviewForkListCmd builds the command that lists registered forks.
func newReviewForkListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List registered forks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			cfg := GetConfig(cmd)
			forks := cfg.Workspace.Forks
			if cfg.JSONOutput {
				return PrintJSON(cmd, forks)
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

// --- helpers ---

func printPRLine(out io.Writer, pr review.PullRequest) {
	icon := "⑂"
	stateStr := string(pr.State)
	if pr.IsDraft {
		stateStr = "draft"
	}
	dateStr := pr.Timestamp.Format("2006-01-02")
	baseShort := review.BranchLabel(pr.Base, pr.Repository)
	headShort := review.BranchLabel(pr.Head, pr.Repository)
	fmt.Fprintf(out, "%s %s  %s ← %s  [%s]  %s\n", icon, pr.Subject, baseShort, headShort, stateStr, dateStr)
}

// expandRemoteBranches rewrites each <remote>:<branch> value to its branch reference, and prints the error of the first that names no git remote.
func expandRemoteBranches(cmd *cobra.Command, ws gitmsg.Workspace, values ...*string) bool {
	for _, value := range values {
		res := review.RemoteBranchRef(ws, *value)
		if !res.Success {
			PrintError(cmd, res.Error.Text())
			return false
		}
		*value = res.Data
	}
	return true
}

// printUpstreamHint prints one line on stderr when a new pull request is for this repository and the clone has a git remote named upstream.
func printUpstreamHint(cmd *cobra.Command, workdir string, pr review.PullRequest) {
	baseRepo, baseName := resolve.BranchTarget(pr.Base, pr.Repository)
	if baseName == "" || baseRepo != pr.Repository || git.RemoteURL(workdir, "upstream") == "" {
		return
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: the pull request is for this repository. To make it for upstream, run: gitsocial review pr edit %s --base upstream:%s\n", protocol.RefHash(pr.ID), baseName)
}

// printElsewhereLine prints one line on stderr when registered forks other than the upstream have open pull requests for a different repository.
func printElsewhereLine(cmd *cobra.Command, count int) {
	if count == 0 {
		return
	}
	noun, verb := "requests", "are"
	if count == 1 {
		noun, verb = "request", "is"
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: %d open pull %s of registered forks %s not for this repository. List them with: gitsocial review pr list --repo <fork-url>\n", count, noun, verb)
}

// printPRDetails prints the fields, the review summary, the state change and the body of a pull request from review.GetPRDetail; the For line names the repository of its base when that is a different repository, or always with forAlways.
func printPRDetails(out io.Writer, ws gitmsg.Workspace, pr review.PullRequest, forAlways bool) {
	fmt.Fprintf(out, "Pull Request: %s\n", pr.ID)
	if pr.IsDraft {
		fmt.Fprintf(out, "State: %s (draft)\n", pr.State)
	} else {
		fmt.Fprintf(out, "State: %s\n", pr.State)
	}
	// An adopted copy names its original author, verified against the original's own commit.
	author, when, verifyRepo, verifyHash := pr.Author, pr.Timestamp, pr.Repository, protocol.ParseRef(pr.ID).Value
	if pr.OriginalAuthor != nil {
		adopted := protocol.ParseRef(pr.Adopts)
		author, verifyRepo, verifyHash = *pr.OriginalAuthor, adopted.Repository, adopted.Value
		if !pr.OriginalTime.IsZero() {
			when = pr.OriginalTime
		}
	}
	authorName, authorEmail, created := ResolveDisplayIdentity(author.Name, author.Email, when, pr.Origin)
	fmt.Fprintf(out, "Author: %s\n", FormatAuthorWithVerification(authorName, authorEmail, protocol.CommitKey{RepoURL: verifyRepo, Hash: verifyHash}))
	fmt.Fprintf(out, "Created: %s\n", created.Format(time.RFC3339))
	if pr.Adopts != "" {
		fmt.Fprintf(out, "Adopted from: %s\n", pr.Adopts)
	}
	var observation *review.PRObservation
	if pr.State == review.PRStateOpen {
		observation = review.ObserveLivePR(ws, pr)
	}
	if pr.Base != "" {
		fmt.Fprintf(out, "Base: %s%s\n", pr.Base, formatTipStaleMarker("base", pr.BaseTip, observation))
	}
	if pr.Head != "" {
		fmt.Fprintf(out, "Head: %s%s\n", pr.Head, formatTipStaleMarker("head", pr.HeadTip, observation))
	}
	headRepo, headName := resolve.BranchTarget(pr.Head, pr.Repository)
	baseRepo, baseName := resolve.BranchTarget(pr.Base, pr.Repository)
	wsURL := ws.RepoURL
	if baseRepo != "" && (forAlways || baseRepo != pr.Repository) {
		fmt.Fprintf(out, "For: %s\n", baseRepo)
	}
	if headRepo != "" && headRepo != wsURL {
		fmt.Fprintf(out, "Fork: %s\n", headRepo)
	}
	// The behind count reads two branches of this clone.
	if pr.State == review.PRStateOpen {
		if baseName != "" && headName != "" && headRepo == wsURL && baseRepo == wsURL {
			if behind, err := git.GetBehindCount(ws.Dir, baseName, headName); err == nil && behind > 0 {
				fmt.Fprintf(out, "Behind: %d commits behind %s\n", behind, baseName)
			}
		}
	}
	if len(pr.Labels) > 0 {
		fmt.Fprintf(out, "Labels: %s\n", strings.Join(pr.Labels, ", "))
	}
	if len(pr.Reviewers) > 0 {
		fmt.Fprintf(out, "Reviewers: %s\n", strings.Join(pr.Reviewers, ", "))
	}
	if len(pr.DependsOn) > 0 {
		fmt.Fprintf(out, "Depends on: %s\n", strings.Join(pr.DependsOn, ", "))
	}
	if len(pr.Closes) > 0 {
		fmt.Fprintf(out, "Closes: %s\n", strings.Join(pr.Closes, ", "))
	}
	if pr.IsEdited {
		fmt.Fprintln(out, "(edited)")
	}

	if pr.MergedBy != nil {
		fmt.Fprintf(out, "Merged by: %s <%s> on %s\n", pr.MergedBy.Name, pr.MergedBy.Email, pr.MergedAt.Format(time.RFC3339))
	}
	if pr.ClosedBy != nil {
		fmt.Fprintf(out, "Closed by: %s <%s> on %s\n", pr.ClosedBy.Name, pr.ClosedBy.Email, pr.ClosedAt.Format(time.RFC3339))
	}

	summary := pr.ReviewSummary
	if summary.Approved > 0 || summary.ChangesRequested > 0 || summary.Pending > 0 {
		fmt.Fprintf(out, "Review: %d approved, %d changes requested, %d pending\n",
			summary.Approved, summary.ChangesRequested, summary.Pending)
	}

	ref := protocol.ParseRef(pr.ID)
	if refs, err := cache.GetTrailerRefsTo(protocol.CommitKey{RepoURL: ref.Repository, Hash: ref.Value}); err == nil && len(refs) > 0 {
		fmt.Fprintf(out, "\nReferenced by:\n")
		for _, r := range refs {
			subject, _ := protocol.SplitSubjectBody(r.Message)
			fmt.Fprintf(out, "  %s %s (%s)  %s\n", r.Hash[:12], subject, r.AuthorName, r.TrailerKey)
		}
	}

	if pr.Body != "" {
		fmt.Fprintln(out)
		fmt.Fprintln(out, pr.Body)
	}
}

// formatTipStaleMarker returns " ⚠ ..." text when origin's observed tip on
// the given side ("head"/"base") differs from the PR's stored tip, or when
// the branch is missing on origin. Returns empty when in sync or no
// observation has been recorded.
func formatTipStaleMarker(side, storedTip string, obs *review.PRObservation) string {
	if obs == nil {
		return ""
	}
	var exists bool
	var observedTip string
	switch side {
	case "head":
		exists, observedTip = obs.HeadExists, obs.HeadTip
	case "base":
		exists, observedTip = obs.BaseExists, obs.BaseTip
	default:
		return ""
	}
	if !exists {
		return "  ⚠ deleted on origin"
	}
	if observedTip == "" || observedTip == storedTip {
		return ""
	}
	return "  ⚠ updated to #" + observedTip + " (run `pr update`)"
}

// printVersionAwareReview prints one review with the version it covers.
func printVersionAwareReview(out io.Writer, r review.VersionAwareReview) {
	icon := "  "
	switch r.State {
	case review.ReviewStateApproved:
		icon = "✓ "
	case review.ReviewStateChangesRequested:
		icon = "✗ "
	}
	reviewedLabel := r.ReviewedLabel
	if reviewedLabel == "" {
		reviewedLabel = fmt.Sprintf("v%d", r.ReviewedVersion)
	}
	currentLabel := r.CurrentLabel
	if currentLabel == "" {
		currentLabel = fmt.Sprintf("v%d", r.CurrentVersion)
	}
	status := fmt.Sprintf("%s (reviewed %s, current is %s", r.State, reviewedLabel, currentLabel)
	if r.CodeChanged {
		status += ", code changed"
	} else {
		status += ", no code changes"
	}
	status += ")"
	stale := ""
	if r.Stale {
		stale = " [stale]"
	}
	fmt.Fprintf(out, "  %s%-25s %s%s\n", icon, r.ReviewerEmail, status, stale)
}

// printFeedbackLine prints one feedback item as a list row.
func printFeedbackLine(out io.Writer, r review.Feedback) {
	icon := "  "
	switch r.ReviewState {
	case review.ReviewStateApproved:
		icon = "✓ "
	case review.ReviewStateChangesRequested:
		icon = "✗ "
	}

	location := ""
	if r.File != "" {
		location = fmt.Sprintf(" on %s", r.File)
		if r.NewLine > 0 {
			location += fmt.Sprintf(":%d", r.NewLine)
		} else if r.OldLine > 0 {
			location += fmt.Sprintf(":%d", r.OldLine)
		}
	}

	dateStr := r.Timestamp.Format("2006-01-02 15:04")
	fmt.Fprintf(out, "%s%s%s  %s  %s\n", icon, r.Author.Name, location, dateStr, text.Fit(strings.ReplaceAll(r.Content, "\n", " "), 60))
}
