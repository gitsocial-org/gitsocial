// memo.go - CLI commands for the memo extension
package main

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
)

const memoExt = "memo"

// init registers the memo command tree.
func init() {
	RegisterExtension(ExtensionRegistration{
		Use:   "memo",
		Short: "Memos stored as commits across tiers",
		Register: func(cmd *cobra.Command) {
			cmd.AddCommand(
				newMemoStatusCmd(),
				NewExtConfigCmd(memoExt),
				newMemoProjectCmd(),
				newMemoPersonalCmd(),
				newMemoSessionCmd(),
				newMemoInheritCmd(),
				newMemoCreateCmd(),
				newMemoEditCmd(),
				newMemoRetractCmd(),
				newMemoPromoteCmd(),
				newMemoListCmd(),
				newMemoShowCmd(),
			)
		},
	})
}

// newMemoStatusCmd creates the command to show memo extension status.
func newMemoStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "status",
		Annotations: needs(needsItems),
		Short:       "Show memo extension status",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			if err := memo.SyncAllTierReposToCache(ws); err != nil {
				slog.Debug("memo sync", "error", err)
			}
			projectInit := gitmsg.IsExtInitialized(cfg.WorkDir, memoExt)
			personalPath, _ := settings.PersonalRepoPath()
			sessionDir, _ := memo.SessionDir()
			sessions := memo.ListSessions(ws)
			inherits := memo.InheritsStatus(ws)

			counts := map[string]int{}
			tiers := []memo.Tier{memo.TierSession, memo.TierPersonal, memo.TierProject}
			for _, t := range tiers {
				res := memo.ListMemos(ws, memo.ListOptions{Tier: t})
				if res.Success {
					counts[string(t)] = len(res.Data)
				}
			}

			if cfg.JSONOutput {
				return PrintJSON(cmd, map[string]interface{}{
					"project_initialized": projectInit,
					"personal_repo":       personalPath,
					"session_dir":         sessionDir,
					"counts":              counts,
					"sessions":            sessions.Data,
					"inherits":            inherits,
				})
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Memo:")
			fmt.Fprintf(cmd.OutOrStdout(), "  Project initialized: %v\n", projectInit)
			fmt.Fprintf(cmd.OutOrStdout(), "  Personal repo: %s\n", personalPath)
			fmt.Fprintf(cmd.OutOrStdout(), "  Session dir: %s\n", sessionDir)
			fmt.Fprintf(cmd.OutOrStdout(), "  Counts: session=%d personal=%d project=%d\n",
				counts["session"], counts["personal"], counts["project"])
			if sessions.Success {
				fmt.Fprintf(cmd.OutOrStdout(), "  Active sessions: %d\n", len(sessions.Data))
			}
			if len(inherits) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "  Inherited: %s\n", formatInheritsLine(ws, inherits))
			}
			return nil
		},
	}
}

// formatInheritsLine summarizes inherited sources for memo status: the count, then the sources not yet fetched or the oldest fetch age.
func formatInheritsLine(ws gitmsg.Workspace, statuses []memo.InheritStatus) string {
	neverFetched := 0
	var oldest time.Time
	for _, s := range statuses {
		if s.LastFetch.IsZero() {
			neverFetched++
			continue
		}
		if oldest.IsZero() || s.LastFetch.Before(oldest) {
			oldest = s.LastFetch
		}
	}
	line := fmt.Sprintf("%d source(s)", len(statuses))
	switch {
	case neverFetched > 0:
		line += fmt.Sprintf(", %d not yet fetched — run `gitsocial fetch`", neverFetched)
	case !oldest.IsZero():
		line += fmt.Sprintf(", oldest fetch %s ago", memo.FormatAge(ws, oldest))
	}
	return line
}

// newMemoProjectCmd creates the parent command for project-tier subcommands.
func newMemoProjectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "Project-tier subcommands",
	}
	cmd.AddCommand(&cobra.Command{
		Use:         "init",
		Annotations: needs(needsRepository),
		Short:       "Initialize the project memo branch",
		Args:        cobra.NoArgs,
		Long:        `Initialize the project memo branch. Running it again changes nothing.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			res := memo.InitProject(cfg.Workspace)
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			PrintSuccess(cmd, "project tier initialized")
			return nil
		},
	})
	return cmd
}

// newMemoPersonalCmd creates the parent command for personal-tier subcommands.
func newMemoPersonalCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "personal",
		Short: "Personal-tier subcommands",
	}
	cmd.AddCommand(&cobra.Command{
		Use:         "init",
		Annotations: needs(needsNothing),
		Short:       "Initialize the personal bare repository",
		Args:        cobra.NoArgs,
		Long: `Initialize the personal bare repo for personal-tier memos. Running it
again changes nothing.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			res := memo.InitPersonal()
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			PrintSuccess(cmd, "personal tier initialized at "+res.Data)
			return nil
		},
	})
	return cmd
}

// sessionWorkspace gives the value of a session command; a command with no config has the zero value.
func sessionWorkspace(cfg *Config) gitmsg.Workspace {
	var ws gitmsg.Workspace
	if cfg != nil {
		ws = cfg.Workspace
	}
	return ws
}

// newMemoSessionCmd creates the parent command for session-tier subcommands.
func newMemoSessionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "session",
		Short: "Session-tier subcommands",
	}
	cmd.AddCommand(&cobra.Command{
		Use:         "init [id]",
		Annotations: needs(needsNothing),
		Short:       "Create or resume a session",
		Long: `Create a session, or resume the one with this id. With no id, the
session is that of MEMO_SESSION_ID, else the session of the workspace and
the UTC day. The resolved id is printed.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			cfg := GetConfig(cmd)
			res := memo.InitSession(sessionWorkspace(cfg), id)
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			if cfg != nil && cfg.JSONOutput {
				return PrintJSON(cmd, map[string]string{"session_id": res.Data})
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), res.Data)
			}
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:         "list",
		Annotations: needs(needsNothing),
		Short:       "List active sessions with ages",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			ws := sessionWorkspace(cfg)
			res := memo.ListSessions(ws)
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			if cfg != nil && cfg.JSONOutput {
				return PrintJSON(cmd, res.Data)
			}
			if len(res.Data) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "(no sessions)")
				return nil
			}
			for _, s := range res.Data {
				remote := ""
				if s.HasRemote {
					remote = " (remote)"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s  %s%s\n", s.ID, memo.FormatAge(ws, s.LastUsed), remote)
			}
			return nil
		},
	})
	syncCmd := &cobra.Command{
		Use:         "sync <id>",
		Annotations: needs(needsNothing),
		Short:       "Sync a session's memos with its remote",
		Args:        cobra.ExactArgs(1),
	}
	var pushOnly, fetchOnly bool
	syncCmd.Flags().BoolVar(&pushOnly, "push-only", false, "push only, skip the fetch")
	syncCmd.Flags().BoolVar(&fetchOnly, "fetch-only", false, "fetch only, skip the push")
	syncCmd.RunE = func(cmd *cobra.Command, args []string) error {
		doFetch := !pushOnly
		doPush := !fetchOnly
		if doFetch {
			if res := memo.FetchSession(args[0]); !res.Success {
				return failResult(cmd, res.Error)
			}
		}
		if doPush {
			if res := memo.PushSession(args[0]); !res.Success {
				return failResult(cmd, res.Error)
			}
		}
		switch {
		case doFetch && doPush:
			PrintSuccess(cmd, "synced session "+args[0])
		case doFetch:
			PrintSuccess(cmd, "fetched session "+args[0])
		case doPush:
			PrintSuccess(cmd, "pushed session "+args[0])
		}
		return nil
	}
	cmd.AddCommand(syncCmd)
	gcCmd := &cobra.Command{
		Use:         "gc [id]",
		Annotations: needs(needsNothing),
		Short:       "Delete a session or idle sessions",
		Long: `Delete the session with this id, or every session idle past
--older-than.`,
		Args: cobra.MaximumNArgs(1),
	}
	var olderThan string
	gcCmd.Flags().StringVar(&olderThan, "older-than", "", "delete sessions idle past this duration, such as 30d")
	gcCmd.RunE = func(cmd *cobra.Command, args []string) error {
		if olderThan != "" {
			d, err := parseDurationFriendly(olderThan)
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(1)
			}
			res := memo.GCSessionsOlderThan(sessionWorkspace(GetConfig(cmd)), d)
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			cfg := GetConfig(cmd)
			if cfg != nil && cfg.JSONOutput {
				return PrintJSON(cmd, map[string]interface{}{"deleted": res.Data})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "deleted %d session(s)\n", len(res.Data))
			return nil
		}
		if len(args) != 1 {
			PrintError(cmd, "session id required: pass one or --older-than <duration>")
			return exit(1)
		}
		res := memo.GCSession(args[0])
		if !res.Success {
			return failResult(cmd, res.Error)
		}
		PrintSuccess(cmd, "deleted session "+args[0])
		return nil
	}
	cmd.AddCommand(gcCmd)
	return cmd
}

// newMemoInheritCmd creates the parent command for managing inherited memo source repos.
func newMemoInheritCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inherit",
		Short: "Manage inherited memo sources",
	}
	cmd.AddCommand(&cobra.Command{
		Use:         "add <url>",
		Annotations: needs(needsRepository),
		Short:       "Register a memo source repository",
		Long: `Register a repository this project inherits memos from. The repository
is followed on all branches through the memo-inherits list. Give the
address with no #: an address with a # is refused.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			res, removed := memo.AddInherit(cfg.Workspace, args[0])
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			PrintCredentialsNotStored(cmd, removed)
			if res.Data {
				PrintSuccess(cmd, "added inherit: "+protocol.WithoutUserInformation(args[0])+" (followed via '"+memo.InheritsListID+"' list — run `gitsocial fetch` to pull memos)")
			} else {
				PrintSuccess(cmd, "already inherited: "+protocol.WithoutUserInformation(args[0]))
			}
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:         "list",
		Annotations: needs(needsRepository),
		Short:       "List inherited memo source repos",
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			urls := memo.ListInherits(cfg.Workspace)
			if cfg.JSONOutput {
				return PrintJSON(cmd, urls)
			}
			if len(urls) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "(no inherited sources)")
				return nil
			}
			for _, u := range urls {
				fmt.Fprintln(cmd.OutOrStdout(), u)
			}
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:         "remove <url>",
		Annotations: needs(needsRepository),
		Short:       "Remove a memo source repository",
		Long: `Remove a memo source repository, and its entry in the memo-inherits
list.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd)
			res := memo.RemoveInherit(cfg.Workspace, args[0])
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			PrintSuccess(cmd, "removed inherit: "+protocol.WithoutUserInformation(args[0]))
			return nil
		},
	})
	return cmd
}

// newMemoCreateCmd creates the command to create a new memo (defaults to session tier).
func newMemoCreateCmd() *cobra.Command {
	var labels, scope, body string
	cmd := &cobra.Command{
		Use:         "create <subject>",
		Annotations: needs(needsNothing),
		Short:       "Create a memo",
		Long: `Create a memo on the session tier, or on the tier --scope names. The
body comes from --body, from stdin with --body -, or from the editor
when --body is omitted and the command runs interactively. The editor is
$GITSOCIAL_EDITOR, then $EDITOR, $VISUAL, vi.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := enumFlag(cmd, "scope", strings.TrimSpace(scope), string(memo.TierSession), string(memo.TierPersonal), string(memo.TierProject)); err != nil {
				return err
			}
			cfg := GetConfig(cmd)
			tier := memo.Tier(strings.TrimSpace(scope))
			if tier == "" {
				tier = memo.TierSession
			}
			if tier == memo.TierProject && !EnsureGitRepo(cmd) {
				return exit(ExitNotRepo)
			}
			resolvedBody, err := resolveMemoBody(cmd, body, args[0], tier)
			if err != nil {
				PrintError(cmd, err.Error())
				return exit(1)
			}
			res := memo.CreateMemo(cfg.Workspace, args[0], resolvedBody, memo.CreateMemoOptions{
				Tier:   tier,
				Labels: text.SplitCSV(labels),
			})
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, res.Data)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "memo created: %s\n", res.Data.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&labels, "labels", "", "comma-separated labels, such as kind/policy")
	cmd.Flags().StringVar(&scope, "scope", "", "tier: session, personal or project")
	cmd.Flags().StringVar(&body, "body", "", "memo body text; `-` to read from stdin; omit to open editor")
	return cmd
}

// resolveMemoBody decides how to source the memo body:
//   - `--body <text>` is taken verbatim
//   - `--body -` reads from stdin until EOF
//   - omitted: opens $EDITOR with a template (only when interactive)
//   - omitted + non-interactive: returns empty (script-friendly default)
func resolveMemoBody(cmd *cobra.Command, body, subject string, tier memo.Tier) (string, error) {
	if cmd.Flags().Changed("body") {
		if body == "-" {
			data, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return "", fmt.Errorf("read stdin: %w", err)
			}
			return strings.TrimRight(string(data), "\n"), nil
		}
		return body, nil
	}
	if !IsInteractive() {
		return "", nil
	}
	template := fmt.Sprintf(`
# Body for memo: %s
# Tier: %s
#
# Lines starting with `+"`#`"+` are stripped before saving.
# Save and quit to commit the memo; quit without saving to abort.
`, subject, tier)
	return OpenInEditor(template, ".md")
}

// newMemoEditCmd creates the command to edit a memo on its source tier (creates a new version).
func newMemoEditCmd() *cobra.Command {
	var subject, body, labels string
	var setSubject, setBody, setLabels bool
	cmd := &cobra.Command{
		Use:         "edit <ref>",
		Annotations: needs(needsNothing),
		Short:       "Edit a memo on its source tier",
		Long: `Edit a memo on the tier it was created on. The edit is a new version of
the memo, and the earlier versions stay in history.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("subject") && strings.TrimSpace(subject) == "" {
				PrintError(cmd, "memo subject cannot be empty")
				return exit(ExitInvalidArgs)
			}
			syncProjectTier(cmd)
			cfg := GetConfig(cmd)
			opts := memo.EditMemoOptions{}
			if setSubject {
				opts.Subject = &subject
			}
			if setBody {
				opts.Body = &body
			}
			if setLabels {
				ls := text.SplitCSV(labels)
				opts.Labels = &ls
			}
			res := memo.EditMemo(cfg.Workspace, args[0], opts)
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			PrintSuccess(cmd, "memo edited")
			return nil
		},
	}
	cmd.Flags().StringVar(&subject, "subject", "", "new subject")
	cmd.Flags().StringVar(&body, "body", "", "new body")
	cmd.Flags().StringVar(&labels, "labels", "", "new comma-separated labels")
	cmd.PreRun = func(cmd *cobra.Command, args []string) {
		setSubject = cmd.Flags().Changed("subject")
		setBody = cmd.Flags().Changed("body")
		setLabels = cmd.Flags().Changed("labels")
	}
	return cmd
}

// newMemoRetractCmd creates the command to retract a memo via the edit chain.
func newMemoRetractCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "retract <ref>",
		Annotations: needs(needsNothing),
		Short:       "Retract a memo",
		Long: `Retract a memo. The retraction is a marker on the edit chain, so the
memo stays in history, marked as removed.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			syncProjectTier(cmd)
			cfg := GetConfig(cmd)
			res := memo.RetractMemo(cfg.Workspace, args[0])
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			PrintSuccess(cmd, "memo retracted")
			return nil
		},
	}
}

// newMemoPromoteCmd creates the command to promote a memo to a higher tier as a fresh commit.
func newMemoPromoteCmd() *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:         "promote <ref> --to <tier>",
		Annotations: needs(needsNothing),
		Short:       "Promote a memo to a higher tier",
		Long: `Promote a memo to a higher tier. The memo is copied as a fresh commit on
the target tier and the source memo stays where it is.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := enumFlag(cmd, "to", strings.TrimSpace(to), string(memo.TierPersonal), string(memo.TierProject)); err != nil {
				return err
			}
			cfg := GetConfig(cmd)
			tier := memo.Tier(strings.TrimSpace(to))
			if tier == "" {
				PrintError(cmd, "--to <tier> is required")
				return exit(1)
			}
			syncProjectTier(cmd)
			res := memo.PromoteMemo(cfg.Workspace, args[0], tier)
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, res.Data)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "promoted to %s: %s\n", tier, res.Data.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "target tier: personal or project")
	return cmd
}

// newMemoListCmd creates the command to list memos across tiers (external hidden by default).
func newMemoListCmd() *cobra.Command {
	var tier, includeSessions, labels string
	var includeExpired, onlyExpired, includeExternal bool
	var limit int
	cmd := &cobra.Command{
		Use:         "list",
		Annotations: needs(needsNothing),
		Short:       "List memos across tiers",
		Args:        cobra.NoArgs,
		Long: `List memos across tiers. Session, personal, project and inherited memos
show by default; external memos, from repositories followed for other
reasons, need --include-external.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := enumFlag(cmd, "tier", tier, memoTiers()...); err != nil {
				return err
			}
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			syncProjectTier(cmd)
			if err := memo.SyncAllTierReposToCache(ws); err != nil {
				slog.Debug("memo sync", "error", err)
			}
			res := memo.ListMemos(ws, memo.ListOptions{
				Tier:            memo.Tier(tier),
				IncludeSessions: includeSessions,
				IncludeExpired:  includeExpired,
				OnlyExpired:     onlyExpired,
				IncludeExternal: includeExternal,
				Labels:          text.SplitCSV(labels),
				Limit:           limit,
			})
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, res.Data)
			}
			if len(res.Data) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "(no memos)")
				return nil
			}
			for _, m := range res.Data {
				labelStr := ""
				if len(m.Labels) > 0 {
					labelStr = " [" + strings.Join(m.Labels, ",") + "]"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%-9s %s  %s%s\n", m.Tier, shortHash(m.ID), m.Subject, labelStr)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&tier, "tier", "", "tier: session, personal, project, inherited or external")
	cmd.Flags().StringVar(&includeSessions, "include-sessions", "", "widen session visibility to all or one session id")
	cmd.Flags().BoolVar(&includeExpired, "include-expired", false, "include expired memos")
	cmd.Flags().BoolVar(&onlyExpired, "expired", false, "show only expired memos")
	cmd.Flags().BoolVar(&includeExternal, "include-external", false, "also include memos from followed repositories")
	cmd.Flags().StringVar(&labels, "labels", "", "filter by labels, all must match")
	cmd.Flags().IntVar(&limit, "limit", 0, "max number of memos to return")
	return cmd
}

// newMemoShowCmd creates the command to show a single memo.
func newMemoShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "show <ref>",
		Annotations: needs(needsNothing),
		Short:       "Show a single memo",
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			syncProjectTier(cmd)
			cfg := GetConfig(cmd)
			ws := cfg.Workspace
			res := memo.GetSingleMemo(ws, args[0], memo.ListInherits(ws))
			if !res.Success {
				return failResult(cmd, res.Error)
			}
			if cfg.JSONOutput {
				return PrintJSON(cmd, res.Data)
			}
			m := res.Data
			fmt.Fprintf(cmd.OutOrStdout(), "ID:     %s\n", m.ID)
			fmt.Fprintf(cmd.OutOrStdout(), "Tier:   %s\n", m.Tier)
			fmt.Fprintf(cmd.OutOrStdout(), "Author: %s <%s>\n", text.WithoutBadge(m.Author.Name), m.Author.Email)
			fmt.Fprintf(cmd.OutOrStdout(), "Time:   %s\n", m.Timestamp.Format(time.RFC3339))
			if len(m.Labels) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Labels: %s\n", strings.Join(m.Labels, ","))
			}
			fmt.Fprintln(cmd.OutOrStdout())
			fmt.Fprintln(cmd.OutOrStdout(), m.Subject)
			if m.Body != "" {
				fmt.Fprintln(cmd.OutOrStdout())
				fmt.Fprintln(cmd.OutOrStdout(), m.Body)
			}
			return nil
		},
	}
}

// syncProjectTier syncs the workspace in a repository, where a memo can be of the project tier; outside a repository it does nothing.
func syncProjectTier(cmd *cobra.Command) {
	if GetConfig(cmd).Workspace.Repository {
		_ = requireItems(cmd) // a repository passes the check of requireItems
	}
}

// memoTiers gives the tiers of a memo.
func memoTiers() []string {
	return []string{string(memo.TierSession), string(memo.TierPersonal), string(memo.TierProject), string(memo.TierInherited), string(memo.TierExternal)}
}

// shortHash returns the first 12 hex chars of the commit hash in a protocol ref.
func shortHash(id string) string {
	// id is `[repo_url]#commit:<hash>` per protocol.CreateRef
	if i := strings.LastIndex(id, ":"); i >= 0 && i+1 < len(id) {
		h := id[i+1:]
		if len(h) > 12 {
			return h[:12]
		}
		return h
	}
	return id
}

// parseDurationFriendly accepts go's time.Duration syntax plus the suffix `d`
// (days), so users can pass `30d` directly.
func parseDurationFriendly(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		days := strings.TrimSuffix(s, "d")
		var n int
		if _, err := fmt.Sscanf(days, "%d", &n); err != nil || n < 0 {
			return 0, fmt.Errorf("invalid duration: %s", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration: %s", s)
	}
	return d, nil
}
