// search.go - CLI command for searching with filters
package main

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// newSearchCmd creates the command for searching posts with filters.
func newSearchCmd() *cobra.Command {
	var limit int
	var author string
	var repo string
	var typeFilter string
	var hash string
	var after string
	var before string
	var scope string
	var sortBy string
	var state string
	var labels string
	var assignee string
	var reviewer string
	var milestone string
	var sprint string
	var draft bool
	var prerelease bool
	var tag string
	var base string
	var groupByField string
	var top int
	var countOnly bool
	var tier string

	cmd := &cobra.Command{
		Use:         "search [query]",
		Annotations: needs(needsItems),
		Short:       "Search across all extensions",
		Long: `Search posts, issues, pull requests, releases and memos.

A filter is a flag or an inline prefix, and the flag wins.

Inline filters:
  author:<email>      author name or email
  repo:<url>          repository URL
  repository:<url>    repository URL, the long form of repo:
  type:<type>         item type
  hash:<prefix>       commit hash prefix
  commit:<prefix>     commit hash prefix, the long form of hash:
  list:<name>         a list of the workspace, by name or ID
  after:YYYY-MM-DD    items after the date
  before:YYYY-MM-DD   items before the date
  assignee:<email>    assignee email or a part of it
  reviewer:<email>    reviewer email or a part of it
  label:<name>        a label, or a comma-separated list, any match

Any other prefix is text: state:open searches for state:open.

Types: post, comment, repost, quote, pr, issue, milestone, sprint,
release, feedback, memo; also pull-request, pullrequest and review.

Type filters:
  --state       open, closed, merged, canceled, planned, active,
                completed, all
  --labels      comma-separated, any match
  --assignee    implies --type issue
  --milestone   implies --type issue
  --sprint      implies --type issue
  --reviewer    implies --type pr
  --draft       implies --type pr
  --base        implies --type pr
  --prerelease  implies --type release
  --tag         implies --type release
  --tier        needs --type memo and no --repo: session, personal,
                project, inherited, external

Scopes: timeline, the default, list:<name or ID> and repository:<url>;
another scope is exit code 2. A repository and a list are an
intersection. Of two filters of one kind, the first of --tier, --repo,
--scope and the inline prefix wins. my and workspace name this
repository in --repo, repository: and repo:; a repo: that names no
repository gives no result.
Sort: score, the default, or date.
Group by: state, author, type, extension, repo, label, assignee,
reviewer, milestone, base. --top caps the items per group and
--count-only prints the counts alone.

Examples:
  gitsocial search "hello world"
  gitsocial search "feature" --author dev@example.com --type post
  gitsocial search --type pr --state open --json
  gitsocial search --type issue --labels bug --assignee dev@example.com
  gitsocial search --type pr --group-by author --top 5`,
		Args: cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			states := []string{string(pm.StateOpen), string(pm.StateClosed), string(review.PRStateMerged), string(pm.StateCancelled), string(pm.SprintStatePlanned), string(pm.SprintStateActive), string(pm.SprintStateCompleted), "all"}
			if _, err := enumFlag(cmd, "type", strings.ToLower(typeFilter), search.TypeNames()...); err != nil {
				return err
			}
			if _, err := enumFlag(cmd, "sort", sortBy, "score", "date"); err != nil {
				return err
			}
			if _, err := enumFlag(cmd, "group-by", groupByField, search.GroupByFields()...); err != nil {
				return err
			}
			var err error
			if state, err = enumFlag(cmd, "state", state, states...); err != nil {
				return err
			}
			_, err = enumFlag(cmd, "tier", tier, memoTiers()...)
			return err
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var afterTime, beforeTime *time.Time
			if after != "" {
				t, err := dateFlag(cmd, "after", after)
				if err != nil {
					return err
				}
				afterTime = &t
			}
			if before != "" {
				t, err := dateFlag(cmd, "before", before)
				if err != nil {
					return err
				}
				beforeTime = &t
			}
			if state == "all" {
				state = ""
			}

			cfg := GetConfig(cmd)
			query := ""
			if len(args) > 0 {
				query = args[0]
			}

			ws := cfg.Workspace
			repos, list, err := searchScope(ws, scope)
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitInvalidArgs)
			}
			if repo != "" {
				id := gitmsg.RepositoryOfText(ws, repo)
				if id == "" {
					PrintError(cmd, fmt.Sprintf("invalid --repo %q: use a repository URL, my or workspace", repo))
					return exit(ExitInvalidArgs)
				}
				repos = []protocol.RepoID{id}
			}
			// The repositories of a memo tier replace the scope; only meaningful for --type memo.
			if tier != "" {
				if !strings.EqualFold(typeFilter, "memo") {
					PrintError(cmd, "--tier is only valid with --type memo")
					return exit(ExitInvalidArgs)
				}
				if repo != "" {
					PrintError(cmd, "--tier is not valid with --repo")
					return exit(ExitInvalidArgs)
				}
				if err := memo.SyncAllTierReposToCache(ws); err != nil {
					slog.Debug("memo sync", "error", err)
				}
				repos = tierRepoURLs(memo.Tier(tier), ws)
				if len(repos) == 0 {
					PrintError(cmd, "no repos for tier "+tier)
					return exit(ExitError)
				}
				list = ""
			}
			if list != "" {
				if list, err = listOfText(ws, list); err != nil {
					PrintError(cmd, err.Error())
					return exit(ExitError)
				}
			}

			result, err := search.Search(ws, search.Params{
				Query:      query,
				Author:     author,
				Repos:      repos,
				List:       list,
				Type:       typeFilter,
				Hash:       hash,
				After:      afterTime,
				Before:     beforeTime,
				Limit:      limit,
				Sort:       sortBy,
				State:      state,
				Labels:     labels,
				Assignee:   assignee,
				Reviewer:   reviewer,
				Milestone:  milestone,
				Sprint:     sprint,
				Draft:      draft,
				Prerelease: prerelease,
				Tag:        tag,
				Base:       base,
				GroupBy:    groupByField,
				Top:        top,
				CountOnly:  countOnly,
			})
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(ExitError)
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, result)
			} else {
				printWithPager(cmd, search.FormatResult(ws, result))
			}
			return nil
		},
	}

	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "Maximum number of results")
	cmd.Flags().StringVarP(&author, "author", "a", "", "Author: each word starts a word of the name or email")
	cmd.Flags().StringVarP(&repo, "repo", "r", "", "Filter by repository URL, my or workspace")
	cmd.Flags().StringVarP(&typeFilter, "type", "t", "", "Filter by item type")
	cmd.Flags().StringVar(&hash, "hash", "", "Filter by commit hash prefix")
	cmd.Flags().StringVar(&after, "after", "", "Items after this date, YYYY-MM-DD")
	cmd.Flags().StringVar(&before, "before", "", "Items before this date, YYYY-MM-DD")
	cmd.Flags().StringVarP(&scope, "scope", "s", "", "Search scope: timeline, list:<name>, repository:<url>")
	cmd.Flags().StringVar(&sortBy, "sort", "", "Sort: score or date")
	cmd.Flags().StringVar(&state, "state", "", "Filter by state, see Type filters")
	cmd.Flags().StringVar(&labels, "labels", "", "Filter by comma-separated labels, any match")
	cmd.Flags().StringVar(&assignee, "assignee", "", "Filter by assignee email or a part of it")
	cmd.Flags().StringVar(&reviewer, "reviewer", "", "Filter by reviewer email or a part of it")
	cmd.Flags().StringVar(&milestone, "milestone", "", "Filter by milestone name")
	cmd.Flags().StringVar(&sprint, "sprint", "", "Filter by sprint name")
	cmd.Flags().BoolVar(&draft, "draft", false, "Filter draft PRs only")
	cmd.Flags().BoolVar(&prerelease, "prerelease", false, "Filter pre-releases only")
	cmd.Flags().StringVar(&tag, "tag", "", "Filter by release tag")
	cmd.Flags().StringVar(&base, "base", "", "Filter by PR base branch")
	cmd.Flags().StringVar(&groupByField, "group-by", "", "Group results by one field, see Group by")
	cmd.Flags().IntVar(&top, "top", 0, "Max items per group")
	cmd.Flags().BoolVar(&countOnly, "count-only", false, "Show only group counts, no items")
	cmd.Flags().StringVar(&tier, "tier", "", "Memo tier: session, personal, project, inherited, external")

	return cmd
}

// searchScope reads the --scope text into the repositories or the list of a search: timeline, the default, repository:<url> or list:<ID or name>; another text, or a scope with no value, is an error.
func searchScope(ws gitmsg.Workspace, scope string) ([]protocol.RepoID, string, error) {
	kind, value, _ := strings.Cut(scope, ":")
	switch {
	case scope == "" || scope == "timeline":
		return nil, "", nil
	case kind == "repository":
		if id := gitmsg.RepositoryOfText(ws, value); id != "" {
			return []protocol.RepoID{id}, "", nil
		}
	case kind == "list" && strings.TrimSpace(value) != "":
		return nil, value, nil
	}
	return nil, "", fmt.Errorf("invalid --scope %q: use timeline, list:<name> or repository:<url>", scope)
}

// tierRepoURLs resolves a memo tier to the repositories that hold the memos of that tier, the source of a search with --tier.
func tierRepoURLs(t memo.Tier, ws gitmsg.Workspace) []protocol.RepoID {
	var personalURL protocol.RepoID
	if path, err := settings.PersonalRepoPath(); err == nil {
		personalURL = memo.LocalRepoURL(path)
	}
	switch t {
	case memo.TierProject:
		if u := ws.RepoURL; u != "" {
			return []protocol.RepoID{u}
		}
	case memo.TierPersonal:
		if personalURL != "" {
			return []protocol.RepoID{personalURL}
		}
	case memo.TierSession:
		all := memo.AllTierRepoURLs(ws)
		inherited := memo.ListInherits(ws)
		var out []protocol.RepoID
		for _, u := range all {
			if memo.TierForRepoURL(ws, u, inherited) == memo.TierSession {
				out = append(out, u)
			}
		}
		return out
	case memo.TierInherited:
		return memo.ListInherits(ws)
	case memo.TierExternal:
		// External tier not enumerable from search; the caller should rely on
		// the default merged view minus the local tier URLs.
	}
	return nil
}
