// fetch.go - CLI command for fetching updates from subscribed repositories
package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

// newFetchCmd creates the command for fetching updates from subscribed repositories.
func newFetchCmd() *cobra.Command {
	var listID string
	var parallel int
	var allBranches, noWait bool

	cmd := &cobra.Command{
		Use:         "fetch [url]",
		Annotations: needs(needsItems),
		Short:       "Fetch updates from all extensions",
		Long: `Fetch updates from all extensions.

This is a convenience wrapper that calls each extension's fetch command.
Currently fetches: social, pm

Examples:
  gitsocial fetch                     # Fetch all subscribed repos
  gitsocial fetch --list reading      # Fetch only repos in 'reading' list
  gitsocial fetch https://github.com/user/repo  # Fetch specific repo

For extension-specific options, use the extension's fetch command directly:
  gitsocial social fetch --list reading`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)

			if len(args) == 1 {
				repoURL := args[0]
				// A fetch of one repository changes no field of the value, so the delivery reads the same one.
				ws := cfg.Workspace
				address, err := repositoryArgument(cmd, repoURL)
				if err != nil {
					return err
				}
				result := client.FetchRepository(ws, cfg.CacheDir, address, "")
				if !result.Success {
					return failResult(cmd, result.Error)
				}
				if err := failedRepositoryFetch(cmd, result.Data); err != nil {
					return err
				}
				if cfg.JSONOutput {
					if err := PrintJSON(cmd, result.Data); err != nil {
						return err
					}
				} else {
					printOneRepository(cmd.OutOrStdout(), address, result.Data)
					printUnread(cmd.OutOrStdout(), client.Deliver(ws, cfg.CacheDir, "", true))
				}
				return nil
			}

			if listID != "" {
				id, err := listOfText(cfg.Workspace, listID)
				if err != nil {
					PrintError(cmd, err.Error())
					return exit(ExitError)
				}
				listID = id
			}
			if !cfg.JSONOutput {
				if listID != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "Fetching repositories from list '%s'...\n", listID)
				} else {
					fmt.Fprintln(cmd.OutOrStdout(), "Fetching all subscribed repositories...")
				}
			}

			ws, result, forkStats := runFullFetch(cmd, cfg, client.FetchOptions{
				ListID:   listID,
				Parallel: parallel,
				NoWait:   noWait,
			}, false, allBranches)
			if !cfg.JSONOutput && forkStats.Items > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Fetched %d items from %d forks\n", forkStats.Items, forkStats.Repositories)
			}
			if !cfg.JSONOutput {
				printForkErrors(cmd, forkStats)
			}
			if !result.Success {
				return failResult(cmd, result.Error)
			}
			stats := result.Data

			if cfg.JSONOutput {
				return printFetchJSON(cmd, stats, forkStats)
			} else {
				for _, e := range stats.Errors {
					fmt.Fprintf(cmd.OutOrStdout(), "  ✗ %s (%s)\n", e.Repository, e.Error)
				}
				printClones(cmd.OutOrStdout(), stats, forkStats)

				if stats.Repositories > 0 || len(stats.Errors) == 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "\nFetched %d items from %d repositories\n", stats.Items, stats.Repositories)
				}

				if len(stats.Errors) > 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "Failed: %d repositories\n", len(stats.Errors))
				}
				printWaiting(cmd.OutOrStdout(), stats, forkStats)
				printUnread(cmd.OutOrStdout(), client.Deliver(ws, cfg.CacheDir, "", true))
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&listID, "list", "l", "", "Fetch only the members of a list, by its name or its ID")
	cmd.Flags().IntVarP(&parallel, "parallel", "p", 4, "Number of concurrent fetches")
	cmd.Flags().BoolVar(&allBranches, "all-branches", false, "Track all upstream branches on the first fetch")
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "Ask each repository, also one that did not answer before")

	return cmd
}

// repositoryArgument gives the argument of a fetch of one repository as its address, and a usage error for an empty one.
func repositoryArgument(cmd *cobra.Command, arg string) (protocol.Address, error) {
	if strings.TrimSpace(arg) == "" {
		PrintError(cmd, "no repository URL: pass a URL, or no argument to fetch each followed repository")
		return "", exit(ExitInvalidArgs)
	}
	return protocol.Address(arg), nil
}

// resolveWorkspaceMode checks the saved workspace fetch mode and prompts on first use.
// A saved mode always wins. On first use, allBranches selects all-branch mode explicitly;
// assumeYes, JSON output, or a non-interactive stdin selects the default without prompting.
func resolveWorkspaceMode(cmd *cobra.Command, ws gitmsg.Workspace, jsonOutput, assumeYes, allBranches bool) bool {
	originURL := protocol.IdentityOf(ws.Address)
	if originURL == "" {
		return false
	}
	mode := settings.GetWorkspaceMode(originURL)
	if mode != "" {
		return mode == "*"
	}
	if allBranches {
		if err := settings.WriteWorkspaceMode(originURL, "*"); err != nil {
			slog.Warn("save workspace mode", "error", err)
		}
		return true
	}
	if jsonOutput || assumeYes || !isatty.IsTerminal(os.Stdin.Fd()) {
		if err := settings.WriteWorkspaceMode(originURL, "default"); err != nil {
			slog.Warn("save workspace mode", "error", err)
		}
		return false
	}
	branches, _ := git.ListRemoteBranches(ws.Dir, "origin")
	branchCount := len(branches)
	fmt.Fprintln(cmd.OutOrStdout(), "\nWorkspace fetch mode (first time setup):")
	fmt.Fprintln(cmd.OutOrStdout(), "  [1] Default branch + gitmsg refs only")
	if branchCount > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "  [2] All upstream branches (%d branches)\n", branchCount)
	} else {
		fmt.Fprintln(cmd.OutOrStdout(), "  [2] All upstream branches")
	}
	fmt.Fprint(cmd.OutOrStdout(), "\nChoice [1]: ")
	reader := bufio.NewReader(cmd.InOrStdin())
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)
	if input == "2" {
		mode = "*"
	} else {
		mode = "default"
	}
	if err := settings.WriteWorkspaceMode(originURL, mode); err != nil {
		slog.Warn("save workspace mode", "error", err)
	}
	fmt.Fprintln(cmd.OutOrStdout())
	return mode == "*"
}

// runFullFetch fetches the subscribed repos, the registered forks and the workspace, and returns the workspace value after the state refs.
func runFullFetch(cmd *cobra.Command, cfg *Config, opts client.FetchOptions, assumeYes, allBranches bool) (gitmsg.Workspace, fetch.Result, fetch.Stats) {
	ws := cfg.Workspace
	opts.FetchAllBranches = resolveWorkspaceMode(cmd, ws, cfg.JSONOutput, assumeYes, allBranches)
	return client.Fetch(ws, cfg.CacheDir, opts)
}

// failedRepositoryFetch prints the error of a fetch of one repository whose remote did not answer and returns exit code 1, else nil.
func failedRepositoryFetch(cmd *cobra.Command, stats fetch.Stats) error {
	if len(stats.Errors) == 0 {
		return nil
	}
	PrintError(cmd, "fetch repository: "+stats.Errors[0].Error)
	return exit(ExitError)
}

// warnNoAnswer prints one stderr line for each repository whose remote did not answer, so a --repo list shows the last fetch.
func warnNoAnswer(cmd *cobra.Command, stats fetch.Stats) {
	for _, e := range stats.Errors {
		fmt.Fprintf(cmd.ErrOrStderr(), "gitsocial: %s did not answer: the list is from the last fetch\n", e.Repository)
	}
}

// printOneRepository prints the line of a fetch of one repository: the = line of a repository that a clone of the cache holds, else the count of its posts.
func printOneRepository(out io.Writer, address protocol.Address, stats fetch.Stats) {
	if cloneDir := stats.Clones[protocol.IdentityOf(address)]; cloneDir != "" {
		fmt.Fprintf(out, "= %s (read from the clone at %s as of its last sync)\n", protocol.WithoutUserInformation(string(address)), cloneDir)
		return
	}
	fmt.Fprintf(out, "✓ %s (%d posts)\n", protocol.WithoutUserInformation(string(address)), stats.Items)
}

// printClones prints the = line of each member and each fork that a clone of the cache holds, by identity.
func printClones(out io.Writer, members, forks fetch.Stats) {
	for _, stats := range []fetch.Stats{members, forks} {
		for _, id := range slices.Sorted(maps.Keys(stats.Clones)) {
			fmt.Fprintf(out, "  = %s (read from the clone at %s as of its last sync)\n", id, stats.Clones[id])
		}
	}
}

// printWaiting prints one line for the members and the forks that wait, each identity one time: their count and the UTC date of the oldest first failure.
func printWaiting(out io.Writer, members, forks fetch.Stats) {
	waiting := map[protocol.RepoID]cache.NoAnswer{}
	maps.Copy(waiting, members.Waiting)
	maps.Copy(waiting, forks.Waiting)
	if len(waiting) == 0 {
		return
	}
	oldest := slices.MinFunc(slices.Collect(maps.Values(waiting)), func(a, b cache.NoAnswer) int { return a.Since.Compare(b.Since) })
	since := oldest.Since.UTC().Format("2006-01-02")
	if len(waiting) == 1 {
		fmt.Fprintf(out, "1 repository does not answer since %s and was not asked: gitsocial fetch --no-wait asks it, gitsocial doctor names it\n", since)
		return
	}
	fmt.Fprintf(out, "%d repositories do not answer, the first since %s, and were not asked: gitsocial fetch --no-wait asks them, gitsocial doctor names them\n", len(waiting), since)
}

// printForkErrors prints one error line on stderr for the forks that the fetch could not read: the fork and its error for one, the count, the first by name and the repair for more.
func printForkErrors(cmd *cobra.Command, forks fetch.Stats) {
	switch {
	case len(forks.Errors) == 1:
		PrintError(cmd, fmt.Sprintf("fork %s: %s", forks.Errors[0].Repository, forks.Errors[0].Error))
	case len(forks.Errors) > 1:
		first := slices.MinFunc(forks.Errors, func(a, b fetch.Error) int { return cmp.Compare(a.Repository, b.Repository) })
		PrintError(cmd, fmt.Sprintf("cannot fetch %d forks, the first is %s: %s: remove a deleted fork with gitsocial fork remove <url>", len(forks.Errors), first.Repository, first.Error))
	}
}

// logForkErrors logs each fork that the fetch could not read at warn level, for a command that prints no fetch result.
func logForkErrors(forks fetch.Stats) {
	for _, e := range forks.Errors {
		slog.Warn("fork fetch", "fork", e.Repository, "error", e.Error)
	}
}

// printFetchJSON prints the stats of a full fetch with the stats of the fork fetch under the key Forks.
func printFetchJSON(cmd *cobra.Command, stats, forks fetch.Stats) error {
	return PrintJSON(cmd, struct {
		fetch.Stats
		Forks fetch.Stats
	}{stats, forks})
}

// printUnread writes the unread notification count to out when it is not zero.
func printUnread(out io.Writer, count int) {
	if count == 1 {
		fmt.Fprintln(out, "You have 1 unread notification")
	} else if count > 1 {
		fmt.Fprintf(out, "You have %d unread notifications\n", count)
	}
}
