// gitremote.go - Hidden git remote-helper entry point for s3:// remotes
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/site"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// newGitRemoteS3Cmd creates the hidden command git execs as `git-remote-s3`
// (via a shim). Args per gitremote-helpers(7): <remote-name> [<url>].
func newGitRemoteS3Cmd() *cobra.Command {
	return &cobra.Command{
		Use:         "__git-remote-s3 <remote> [<url>]",
		Annotations: needs(needsNothing),
		Short:       "git remote helper for s3:// remotes",
		Long: `The remote helper git execs for an s3:// remote, per
gitremote-helpers(7). git invokes it through the helper alias; it is not
a command to run by hand.`,
		Hidden: true,
		Args:   cobra.RangeArgs(1, 2),
		// PersistentPreRunE gives the helper its log config and opens no cache.
		RunE: func(cmd *cobra.Command, args []string) error {
			// Two args: <remote-name> <url> (a configured remote, whose per-remote
			// site overrides the helper reads). One arg: an anonymous URL, no name
			// and so no overrides.
			name, url := "", args[0]
			if len(args) == 2 {
				name, url = args[0], args[1]
			}
			// The hook is the only path from a plain git push to the site.
			cfg := GetConfig(cmd)
			hook := func(out objstore.PushOutcome) {
				workdir := hookDir(out.GitDir, cfg.WorkDir)
				// gitsocial.pushSite=false, from the config or from push --no-site as git -c, stops only the site hook.
				if !git.PushSiteEnabled(workdir) {
					return
				}
				ws := hookWorkspace(workdir)
				site.PostPushMaintenance(ws, out, cfg.CacheDir, func() ([]site.ForkPull, error) { return openForkPulls(ws, cfg.CacheDir) })
			}
			return failError(cmd, objstore.RunHelper(name, url, objstore.HelperEnvFromOS(), cmd.InOrStdin(), cmd.OutOrStdout(), hook))
		},
	}
}

// hookDir returns the directory of the pushed repository from the git directory that git gives the helper: the work tree of a .git directory or of a linked worktree, else the git directory.
func hookDir(gitDir, workDir string) string {
	if gitDir == "" {
		return workDir
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(workDir, gitDir)
	}
	if filepath.Base(gitDir) == ".git" {
		return filepath.Dir(gitDir)
	}
	// The git directory of a linked worktree has a gitdir file that names the .git file of the worktree.
	if data, err := os.ReadFile(filepath.Join(gitDir, "gitdir")); err == nil {
		dotGit := strings.TrimSpace(string(data))
		if !filepath.IsAbs(dotGit) {
			dotGit = filepath.Join(gitDir, dotGit)
		}
		if filepath.Base(dotGit) == ".git" {
			return filepath.Dir(dotGit)
		}
	}
	return gitDir
}

// hookWorkspace reads the workspace of the pushed repository without the GIT_DIR that git exports to the helper, which would point each git command of the read at the pushed repository from another directory.
func hookWorkspace(workdir string) gitmsg.Workspace {
	if gitDir, ok := os.LookupEnv("GIT_DIR"); ok {
		os.Unsetenv("GIT_DIR")
		defer os.Setenv("GIT_DIR", gitDir)
	}
	return gitmsg.ReadWorkspace(workdir)
}

// openForkPulls opens the cache and reads the fork pull requests without the GIT_DIR git exports to the helper, which would point every git command of the review extension at the pushed repository.
func openForkPulls(ws gitmsg.Workspace, cacheDir string) ([]site.ForkPull, error) {
	if err := cache.Open(cacheDir); err != nil {
		return nil, fmt.Errorf("open cache: %w", err)
	}
	if gitDir, ok := os.LookupEnv("GIT_DIR"); ok {
		os.Unsetenv("GIT_DIR")
		defer os.Setenv("GIT_DIR", gitDir)
	}
	return review.OpenForkPulls(ws, cacheDir)
}
