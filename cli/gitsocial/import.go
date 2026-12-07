// import.go - CLI commands for importing data from external platforms
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	importpkg "github.com/gitsocial-org/gitsocial/library/import"
	ghimport "github.com/gitsocial-org/gitsocial/library/import/github"
	glimport "github.com/gitsocial-org/gitsocial/library/import/gitlab"
)

type importFlags struct {
	limit       int
	since       string
	dryRun      bool
	update      bool
	yes         bool
	mapFile     string
	labels      string
	skipBots    bool
	host        string
	apiURL      string
	token       string
	verbose     bool
	state       string
	categories  string
	emailMap    string
	allBranches bool
}

// addImportFlags registers all import flags on a command.
func addImportFlags(cmd *cobra.Command, f *importFlags, hasSocial bool, defaultLimit int) {
	limitHelp := "Max items per type, 0 for all"
	cmd.Flags().IntVarP(&f.limit, "limit", "n", defaultLimit, limitHelp)
	cmd.Flags().StringVar(&f.since, "since", "", "Only import items created after this date")
	cmd.Flags().BoolVar(&f.dryRun, "dry-run", false, "Print what would be imported without creating commits")
	cmd.Flags().BoolVar(&f.update, "update", false, "Sync changes from platform for already-imported items")
	cmd.Flags().BoolVarP(&f.yes, "yes", "y", false, "Skip confirmation and first-run prompts")
	cmd.Flags().StringVar(&f.mapFile, "map-file", "", "Path to the id mapping file")
	cmd.Flags().StringVar(&f.labels, "labels", "auto", "Label mapping: auto, raw, skip")
	cmd.Flags().BoolVar(&f.skipBots, "skip-bots", true, "Skip items authored by bots")
	cmd.Flags().StringVar(&f.host, "host", "", "Force host type: github, gitlab, gitea, bitbucket")
	cmd.Flags().StringVar(&f.apiURL, "api-url", "", "API base URL, else the one the repository URL names")
	cmd.Flags().StringVar(&f.token, "token", "", "API token, else the platform CLI or the environment")
	cmd.Flags().BoolVarP(&f.verbose, "verbose", "v", false, "Print each item as it's imported")
	cmd.Flags().StringVar(&f.state, "state", "all", "Filter by state: open, closed, merged, all")
	cmd.Flags().StringVar(&f.emailMap, "email-map", "", "Path to a username=email mapping file")
	cmd.Flags().BoolVar(&f.allBranches, "all-branches", false, "Track all upstream branches on the first fetch")
	if hasSocial {
		cmd.Flags().StringVar(&f.categories, "categories", "", "Comma-separated discussion category slugs")
	}
}

// newImportCmd creates the top-level import command with subcommands.
func newImportCmd() *cobra.Command {
	var f importFlags
	allExtensions := []string{"pm", "release", "review", "social"}
	cmd := &cobra.Command{
		Use:         "import [url]",
		Annotations: needs(needsRepository),
		Short:       "Import data from external platforms",
		Long: `Import issues, releases, pull requests and discussions from a forge.
With no URL origin is used; with no subcommand every type is imported in
dependency order. Re-running skips what is already imported.

GitHub imports through the gh CLI, GitLab through its REST API. Comments
and discussions come from GitHub only.

Examples:
  gitsocial import                                 # origin, everything
  gitsocial import https://github.com/org/repo     # one URL, everything
  gitsocial import pm https://github.com/org/repo  # milestones, issues
  gitsocial import release https://gitlab.com/org/repo
  gitsocial import review https://codeberg.org/org/repo
  gitsocial import social --state open --limit 100 --dry-run`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runImport(cmd, args, "all", allExtensions, &f)
		},
	}
	addImportFlags(cmd, &f, true, 0)
	cmd.AddCommand(
		newImportSubCmd("all", "Import everything in dependency order", allExtensions, 0),
		newImportSubCmd("pm", "Import milestones and issues", []string{"pm"}, 50),
		newImportSubCmd("release", "Import releases", []string{"release"}, 50),
		newImportSubCmd("review", "Import forks and pull requests", []string{"review"}, 50),
		newImportSubCmd("social", "Import discussions as posts", []string{"social"}, 50),
		newImportAvatarsCmd(),
	)
	return cmd
}

// newImportSubCmd builds the import subcommand for one set of extensions.
func newImportSubCmd(name, short string, extensions []string, defaultLimit int) *cobra.Command {
	var f importFlags
	hasSocial := false
	for _, e := range extensions {
		if e == "social" {
			hasSocial = true
			break
		}
	}
	cmd := &cobra.Command{
		Use:         name + " [url]",
		Annotations: needs(needsRepository),
		Short:       short,
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runImport(cmd, args, name, extensions, &f)
		},
	}
	addImportFlags(cmd, &f, hasSocial, defaultLimit)
	return cmd
}

// validateImportFlags rejects invalid enum flag values up front, before any
// repo or network work: a typo must not fall back to a default.
func validateImportFlags(f *importFlags) error {
	oneOf := func(v string, allowed ...string) bool {
		for _, a := range allowed {
			if v == a {
				return true
			}
		}
		return false
	}
	if !oneOf(f.labels, "auto", "raw", "skip") {
		return fmt.Errorf("invalid --labels %q: use auto, raw or skip", f.labels)
	}
	if f.state != "" && !oneOf(f.state, "open", "closed", "merged", "all") {
		return fmt.Errorf("invalid --state %q: use open, closed, merged or all", f.state)
	}
	if f.host != "" && !oneOf(f.host, "github", "gitlab", "gitea", "bitbucket") {
		return fmt.Errorf("invalid --host %q: use github, gitlab, gitea or bitbucket", f.host)
	}
	return nil
}

// importSource gives the address that git fetches from and the URL of the source: the argument, else the origin of the workspace.
func importSource(ws gitmsg.Workspace, args []string) (protocol.Address, string, error) {
	if len(args) == 0 && ws.Address == "" {
		return "", "", fmt.Errorf("no URL given and no origin remote: pass the repository URL")
	}
	rawURL := string(ws.Address)
	if len(args) > 0 {
		rawURL = args[0]
	}
	if !strings.Contains(rawURL, "://") && !strings.HasPrefix(rawURL, "git@") {
		rawURL = "https://" + rawURL
	}
	if len(args) > 0 {
		return protocol.Address(rawURL), rawURL, nil
	}
	return ws.Address, rawURL, nil
}

// runImport is the shared import logic for both the parent command and subcommands.
func runImport(cmd *cobra.Command, args []string, label string, extensions []string, f *importFlags) error {
	if err := validateImportFlags(f); err != nil {
		return err
	}
	cfg := GetConfig(cmd)
	ws := cfg.Workspace
	address, rawURL, err := importSource(ws, args)
	if err != nil {
		return err
	}
	repoURL := protocol.NormalizeURL(rawURL)
	repoInfo := protocol.ParseRepo(string(repoURL))
	if repoInfo == nil {
		return fmt.Errorf("no owner/repo in %s", protocol.WithoutUserInformation(rawURL))
	}
	hostType, err := importpkg.ResolveHost(repoURL, f.host)
	if err != nil {
		return err
	}
	adapter, err := createAdapter(hostType, string(repoURL), repoInfo.Owner, repoInfo.Repo, f.apiURL, f.token)
	if err != nil {
		return err
	}
	if f.emailMap != "" {
		emails, err := importpkg.ParseEmailMap(f.emailMap)
		if err != nil {
			return err
		}
		if len(emails) > 0 {
			switch a := adapter.(type) {
			case *ghimport.Adapter:
				a.SetUserEmails(emails)
			case *glimport.Adapter:
				a.SetUserEmails(emails)
			}
		}
	}
	isTTY := isatty.IsTerminal(os.Stderr.Fd())
	if !cfg.JSONOutput {
		fmt.Fprintf(cmd.OutOrStdout(), "Importing %s from %s\n", label, repoURL)
		fmt.Fprintf(cmd.OutOrStdout(), "Host: %s\n\n", hostType)
	}
	fetchOpts := importpkg.FetchOptions{
		RepoURL:  repoURL,
		Owner:    repoInfo.Owner,
		Repo:     repoInfo.Repo,
		Limit:    f.limit,
		SkipBots: f.skipBots,
		Token:    f.token,
		State:    f.state,
	}
	if f.since != "" {
		t, err := parseDate(f.since)
		if err != nil {
			return fmt.Errorf("invalid --since date: %w", err)
		}
		fetchOpts.Since = &t
	}
	hasSocial := false
	for _, e := range extensions {
		if e == "social" {
			hasSocial = true
			break
		}
	}
	if hasSocial && f.categories != "" {
		fetchOpts.Categories = strings.Split(f.categories, ",")
	}
	// Pre-import: full fetch to sync gitmsg branches and populate cache
	if !cfg.JSONOutput {
		fmt.Fprintf(cmd.OutOrStdout(), "Fetching latest updates...\n")
	}
	_, _, forkStats := runFullFetch(cmd, cfg, client.FetchOptions{}, f.yes, f.allBranches)
	logForkErrors(forkStats)
	// Count items and show confirmation prompt
	if !cfg.JSONOutput {
		fmt.Fprintf(cmd.OutOrStdout(), "Counting items...\n")
	}
	counts, _ := adapter.CountItems(fetchOpts)
	mapping, err := importpkg.ReadMapping(cfg.CacheDir, repoURL, f.mapFile)
	if err != nil {
		return err
	}
	if len(mapping.Items) == 0 {
		importpkg.RebuildMapping(ws, mapping)
	}
	mapped := importpkg.CountMapped(mapping, counts)
	if !cfg.JSONOutput {
		summary := importpkg.FormatItemCounts(counts)
		if summary != "" {
			printStatusTable(cmd.OutOrStdout(), counts, mapped, importpkg.Stats{}, f.limit)
		}
	}
	if !f.yes && !f.dryRun && !cfg.JSONOutput && isTTY {
		fmt.Fprintf(cmd.OutOrStdout(), "\nProceed with import? [Y/n] ")
		reader := bufio.NewReader(cmd.InOrStdin())
		answer, _ := reader.ReadString('\n')
		answer = strings.TrimSpace(strings.ToLower(answer))
		if answer != "" && answer != "y" && answer != "yes" {
			fmt.Fprintln(cmd.OutOrStdout(), "Import canceled.")
			return nil
		}
		fmt.Fprintln(cmd.OutOrStdout())
	}
	var spinner *importSpinner
	if isTTY && !cfg.JSONOutput {
		spinner = newImportSpinner(cmd.OutOrStdout(), cmd.ErrOrStderr())
		spinner.Start()
	}
	// The import stamps its commits with the time after the prompt, so the workspace is read again here.
	cfg.Workspace = gitmsg.ReadWorkspace(cfg.WorkDir)
	opts := importpkg.Options{
		Workspace:      cfg.Workspace,
		RepoURL:        repoURL,
		Address:        address,
		CacheDir:       cfg.CacheDir,
		Extensions:     extensions,
		MapFile:        f.mapFile,
		LabelMode:      f.labels,
		DryRun:         f.dryRun,
		Update:         f.update,
		Verbose:        f.verbose,
		FetchOpts:      fetchOpts,
		Counts:         &counts,
		Mapping:        mapping,
		WorkspaceSyncs: client.WorkspaceSyncs(),
		OnProgress: func(ev importpkg.ProgressEvent) {
			if cfg.JSONOutput {
				return
			}
			if spinner != nil {
				spinner.Update(ev)
			} else {
				printProgressLine(cmd.OutOrStdout(), ev)
			}
		},
	}
	stats, ws, err := importpkg.Run(adapter, opts)
	cfg.Workspace = ws
	if spinner != nil {
		spinner.Stop()
	}
	if err != nil {
		return err
	}
	// Post-import: full fetch to pick up activity pushed during import
	if !f.dryRun {
		if !cfg.JSONOutput {
			fmt.Fprintf(cmd.OutOrStdout(), "\nFetching latest updates...\n")
		}
		_, _, forkStats := runFullFetch(cmd, cfg, client.FetchOptions{}, f.yes, f.allBranches)
		logForkErrors(forkStats)
	}
	mapPath := importpkg.ResolveMappingPath(cfg.CacheDir, repoURL, f.mapFile)
	if cfg.JSONOutput {
		if err := PrintJSON(cmd, stats); err != nil {
			return err
		}
	} else {
		for _, e := range stats.Errors {
			fmt.Fprintf(cmd.ErrOrStderr(), "  error  %s %s: %s\n", e.Type, e.ExternalID, e.Message)
		}
		imported := importpkg.ItemCounts{
			Issues:      addImported(mapped.Issues, stats.Issues),
			PRs:         addImported(mapped.PRs, stats.PRs),
			Releases:    addImported(mapped.Releases, stats.Releases),
			Discussions: addImported(mapped.Discussions, stats.Posts),
		}
		fmt.Fprintln(cmd.OutOrStdout())
		printStatusTable(cmd.OutOrStdout(), counts, imported, stats, 0)
		if !f.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "Map file: %s\n", mapPath)
		}
	}
	// Partial failure must not read as success: report it and exit non-zero.
	if len(stats.Errors) > 0 {
		if !cfg.JSONOutput {
			fmt.Fprintf(cmd.ErrOrStderr(), "\nImport completed with %d error(s) — the affected items were not imported; fix the cause and re-run (already-imported items are skipped).\n", len(stats.Errors))
		}
		return exit(ExitError)
	}
	return nil
}

var extensionLabels = map[string]string{
	"pm":      "milestones & issues",
	"release": "releases",
	"review":  "pull requests",
	"social":  "posts & comments",
}

var phaseVerbs = map[importpkg.ProgressPhase]string{
	importpkg.PhaseCount:  "Counting",
	importpkg.PhaseFetch:  "Fetching",
	importpkg.PhaseCommit: "Importing",
}

// printProgressLine prints a simple non-TTY progress line.
func printProgressLine(out io.Writer, ev importpkg.ProgressEvent) {
	if ev.Phase == importpkg.PhaseCount {
		if ev.Detail != "" {
			fmt.Fprintf(out, "  %s\n", ev.Detail)
		}
		return
	}
	if ev.Phase != importpkg.PhaseDone {
		return
	}
	desc := extensionLabels[ev.Extension]
	line := formatExtStats(ev.Extension, ev.Stats)
	if line != "" {
		fmt.Fprintf(out, "  %s %s\n", desc, line)
	}
}

// importSpinner shows animated progress for TTY output.
type importSpinner struct {
	mu      sync.Mutex
	stop    chan struct{}
	done    chan struct{}
	message string
	out     io.Writer
	err     io.Writer
	frames  []string
	frame   int
}

// newImportSpinner builds a spinner writing its lines to out and err.
func newImportSpinner(out, err io.Writer) *importSpinner {
	return &importSpinner{
		out:    out,
		err:    err,
		frames: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
}

// Update takes a progress event and updates the spinner line.
func (s *importSpinner) Update(ev importpkg.ProgressEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.Phase == importpkg.PhaseCount {
		if ev.Detail != "" {
			s.clearLine()
			fmt.Fprintf(s.out, "  %s\n", ev.Detail)
		}
		return
	}
	if ev.Phase == importpkg.PhaseDone {
		s.clearLine()
		desc := extensionLabels[ev.Extension]
		line := formatExtStats(ev.Extension, ev.Stats)
		if line != "" {
			fmt.Fprintf(s.out, "  ✓ %s %s\n", desc, line)
		} else {
			fmt.Fprintf(s.out, "  ✓ %s (nothing to import)\n", desc)
		}
		return
	}
	verb := phaseVerbs[ev.Phase]
	desc := extensionLabels[ev.Extension]
	suffix := ""
	if ev.ItemCount > 0 {
		if ev.ItemTotal > 0 {
			suffix = fmt.Sprintf(" (%s/%s)", formatCount(ev.ItemCount), formatCount(ev.ItemTotal))
		} else {
			suffix = fmt.Sprintf(" (%s so far)", formatCount(ev.ItemCount))
		}
	}
	s.message = fmt.Sprintf("%s %s...%s", verb, desc, suffix)
}

// Start animates the spinner line until Stop.
func (s *importSpinner) Start() {
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-s.stop:
				s.mu.Lock()
				s.clearLine()
				s.mu.Unlock()
				return
			case <-ticker.C:
				s.mu.Lock()
				if s.message != "" {
					s.clearLine()
					fmt.Fprintf(s.err, "  %s %s", s.frames[s.frame], s.message)
					s.frame = (s.frame + 1) % len(s.frames)
				}
				s.mu.Unlock()
			}
		}
	}()
}

// Stop ends the animation and waits for it to finish.
func (s *importSpinner) Stop() {
	close(s.stop)
	<-s.done
}

// clearLine erases the spinner line.
func (s *importSpinner) clearLine() {
	fmt.Fprintf(s.err, "\r\033[K")
}

// printStatusTable displays the import status table with columns: Found, Imported, [Updated], Remaining, Skipped.
func printStatusTable(out io.Writer, found, imported importpkg.ItemCounts, stats importpkg.Stats, limit int) {
	totalUpdated := stats.UpdatedIssues + stats.UpdatedPRs + stats.UpdatedMilestones + stats.UpdatedReleases + stats.UpdatedPosts
	showUpdated := totalUpdated > 0
	type entry struct {
		label    string
		found    int
		imported int
		updated  int
		skipped  int
	}
	var entries []entry
	add := func(label string, f, imp, upd, skip int) {
		if f < 0 {
			return
		}
		if imp < 0 {
			imp = 0
		}
		entries = append(entries, entry{label, f, imp, upd, skip})
	}
	add("Issues", found.Issues, imported.Issues, stats.UpdatedIssues+stats.UpdatedMilestones, stats.FilteredIssues)
	add("PRs", found.PRs, imported.PRs, stats.UpdatedPRs, stats.FilteredPRs)
	add("Releases", found.Releases, imported.Releases, stats.UpdatedReleases, stats.FilteredReleases)
	add("Discussions", found.Discussions, imported.Discussions, stats.UpdatedPosts, stats.FilteredDiscussions)
	if len(entries) == 0 {
		return
	}
	var totalFound, totalImported, totalSkipped int
	for _, e := range entries {
		totalFound += e.found
		totalImported += e.imported
		totalSkipped += e.skipped
	}
	type frow struct{ cols []string }
	buildRow := func(label string, f, imp, upd, skip int) frow {
		rem := f - imp - skip
		if rem < 0 {
			rem = 0
		}
		if showUpdated {
			return frow{cols: []string{label, formatCount(f), formatCount(imp), formatCount(upd), formatCount(rem), formatCount(skip)}}
		}
		return frow{cols: []string{label, formatCount(f), formatCount(imp), formatCount(rem), formatCount(skip)}}
	}
	var header frow
	if showUpdated {
		header = frow{cols: []string{"", "Found", "Imported", "Updated", "Remaining", "Skipped"}}
	} else {
		header = frow{cols: []string{"", "Found", "Imported", "Remaining", "Skipped"}}
	}
	var rows []frow
	rows = append(rows, header)
	for _, e := range entries {
		rows = append(rows, buildRow(e.label, e.found, e.imported, e.updated, e.skipped))
	}
	totalRow := buildRow("Total", totalFound, totalImported, totalUpdated, totalSkipped)
	ncols := len(header.cols)
	widths := make([]int, ncols)
	for _, r := range append(append([]frow{}, rows...), totalRow) {
		for i, c := range r.cols {
			if len(c) > widths[i] {
				widths[i] = len(c)
			}
		}
	}
	printRow := func(r frow) {
		fmt.Fprintf(out, "  %-*s", widths[0], r.cols[0])
		for i := 1; i < len(r.cols); i++ {
			fmt.Fprintf(out, "  %*s", widths[i], r.cols[i])
		}
		fmt.Fprintln(out)
	}
	for _, r := range rows {
		printRow(r)
	}
	fmt.Fprintf(out, "  %s", strings.Repeat("─", widths[0]))
	for i := 1; i < ncols; i++ {
		fmt.Fprintf(out, "  %s", strings.Repeat("─", widths[i]))
	}
	fmt.Fprintln(out)
	printRow(totalRow)
	if limit > 0 {
		fmt.Fprintf(out, "  (limited to %d per type)\n", limit)
	}
}

// addImported adds newly imported count to mapped count, preserving -1 (unknown).
func addImported(mapped, newCount int) int {
	if mapped < 0 {
		return -1
	}
	return mapped + newCount
}

// formatExtStats returns a short summary for a completed extension.
func formatExtStats(ext string, stats importpkg.Stats) string {
	var parts []string
	switch ext {
	case "pm":
		if stats.Milestones > 0 {
			parts = append(parts, fmt.Sprintf("%d milestones", stats.Milestones))
		}
		if stats.Issues > 0 {
			parts = append(parts, fmt.Sprintf("%d issues", stats.Issues))
		}
		if stats.Comments > 0 {
			parts = append(parts, fmt.Sprintf("%d comments", stats.Comments))
		}
		updated := stats.UpdatedIssues + stats.UpdatedMilestones
		if updated > 0 {
			parts = append(parts, fmt.Sprintf("%d updated", updated))
		}
	case "release":
		if stats.Releases > 0 {
			parts = append(parts, fmt.Sprintf("%d releases", stats.Releases))
		}
		if stats.UpdatedReleases > 0 {
			parts = append(parts, fmt.Sprintf("%d updated", stats.UpdatedReleases))
		}
	case "review":
		if stats.Forks > 0 {
			parts = append(parts, fmt.Sprintf("%d forks", stats.Forks))
		}
		if stats.PRs > 0 {
			parts = append(parts, fmt.Sprintf("%d pull requests", stats.PRs))
		}
		if stats.Comments > 0 {
			parts = append(parts, fmt.Sprintf("%d comments", stats.Comments))
		}
		if stats.UpdatedPRs > 0 {
			parts = append(parts, fmt.Sprintf("%d updated", stats.UpdatedPRs))
		}
	case "social":
		if stats.Posts > 0 {
			parts = append(parts, fmt.Sprintf("%d posts", stats.Posts))
		}
		if stats.Comments > 0 {
			parts = append(parts, fmt.Sprintf("%d comments", stats.Comments))
		}
		if stats.UpdatedPosts > 0 {
			parts = append(parts, fmt.Sprintf("%d updated", stats.UpdatedPosts))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "— " + strings.Join(parts, ", ")
}

// formatCount formats an integer with comma separators for display.
func formatCount(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var result []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			result = append(result, ',')
		}
		result = append(result, byte(c))
	}
	return string(result)
}

// createAdapter returns the import adapter for a hosting service.
func createAdapter(host protocol.HostingService, repoURL, owner, repo, apiURL, token string) (importpkg.SourceAdapter, error) {
	switch host {
	case protocol.HostGitHub:
		if err := ghimport.CheckGH(); err != nil {
			return nil, err
		}
		return ghimport.New(owner, repo), nil
	case protocol.HostGitLab:
		return glimport.New(owner, repo, glimport.OptionsForRepo(repoURL, apiURL, token)), nil
	case protocol.HostGitea:
		return nil, fmt.Errorf("gitea import is not implemented")
	case protocol.HostBitbucket:
		return nil, fmt.Errorf("bitbucket import is not supported")
	default:
		return nil, fmt.Errorf("unsupported platform: pass --host")
	}
}

// parseDate parses a date in YYYY-MM-DD form.
func parseDate(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}
