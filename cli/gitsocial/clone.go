// clone.go - gitsocial clone: git clone with zero-setup s3:// remote support
package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// s3AliasKey/s3AliasValue is the per-repo git alias that lets the user's own
// git commands resolve s3:// remotes after gitsocial has touched the repo
// once (git spawns remote helpers as `git remote-s3`, which resolves aliases).
const (
	s3AliasKey   = "alias.remote-s3"
	s3AliasValue = "!gitsocial __git-remote-s3"
)

// newCloneCmd creates the clone command: git clone through gitsocial's git
// runner (which injects the s3 helper alias), so s3:// URLs need no setup.
func newCloneCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "clone <url> [directory]",
		Annotations: needs(needsNothing),
		Short:       "Clone a repository, s3:// included",
		Long: `Clone a repository. An s3:// URL needs no extra setup: it is normalized,
and the clone's local config records the s3 helper alias, so plain git
works in the clone too.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return failError(cmd, runClone(cmd, args))
		},
	}
}

// runClone clones the repository of the first argument into the second, or into the directory that its URL names.
func runClone(cmd *cobra.Command, args []string) error {
	cfg := GetConfig(cmd)
	remoteURL := args[0]
	if identity, isS3, err := protocol.ResolveS3URL(remoteURL); err != nil {
		return err
	} else if isS3 {
		remoteURL = identity
	}
	dir := ""
	if len(args) == 2 {
		dir = args[1]
	} else {
		derived, err := cloneDir(remoteURL)
		if err != nil {
			return err
		}
		dir = derived
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Minute)
	defer cancel()
	repoDir, err := cloneRepo(ctx, cfg.WorkDir, remoteURL, dir)
	if err != nil {
		return err
	}
	if strings.HasPrefix(remoteURL, "s3://") {
		ensureUpstreamRemote(repoDir, remoteURL)
	}
	if cfg.JSONOutput {
		return PrintJSON(cmd, map[string]string{"directory": dir})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Cloned into '%s'\n", dir)
	return nil
}

// cloneRepo clones remoteURL into dir (resolved against workdir) with any
// extra clone arguments, records the s3 helper alias for an s3 remote, and
// returns the absolute path of the new repository.
func cloneRepo(ctx context.Context, workdir, remoteURL, dir string, extraArgs ...string) (string, error) {
	args := append([]string{"clone"}, extraArgs...)
	args = append(args, remoteURL, dir)
	if _, err := git.ExecGitContext(ctx, workdir, args); err != nil {
		return "", err
	}
	repoDir := dir
	if !filepath.IsAbs(repoDir) {
		repoDir = filepath.Join(workdir, repoDir)
	}
	if strings.HasPrefix(remoteURL, "s3://") {
		if err := ensureLocalS3Alias(repoDir); err != nil {
			return "", err
		}
	}
	return repoDir, nil
}

// cloneDir derives the target directory from the remote URL. For s3 URLs the
// name comes from the prefix, falling back to the bucket name when the prefix
// is empty; otherwise it mirrors git's humanish rule (last segment, .git off).
func cloneDir(remoteURL string) (string, error) {
	if strings.HasPrefix(remoteURL, "s3://") {
		_, bucket, prefix, err := objstore.ParseS3URL(remoteURL)
		if err != nil {
			return "", err
		}
		if prefix == "" {
			return bucket, nil
		}
		return path.Base(strings.TrimSuffix(prefix, "/")), nil
	}
	trimmed := strings.TrimSuffix(strings.TrimSuffix(remoteURL, "/"), ".git")
	if u, err := url.Parse(trimmed); err == nil && u.Path != "" {
		trimmed = u.Path
	}
	name := path.Base(strings.ReplaceAll(trimmed, ":", "/"))
	if name == "" || name == "." || name == "/" {
		return "", fmt.Errorf("no directory name in %q: pass one explicitly", protocol.WithoutUserInformation(remoteURL))
	}
	return name, nil
}

// ensureLocalS3Alias writes the s3 helper alias into the repo's local git
// config (unless one is already set), so plain git commands in that repo can
// resolve its s3:// remote without gitsocial in the loop.
func ensureLocalS3Alias(repoDir string) error {
	// --local scope only: the injected environment config must not mask an
	// unset local value, and a user's custom alias must never be overwritten.
	if _, err := git.ExecGit(repoDir, []string{"config", "--local", "--get", s3AliasKey}); err == nil {
		return nil
	}
	if _, err := git.ExecGit(repoDir, []string{"config", "--local", s3AliasKey, s3AliasValue}); err != nil {
		return fmt.Errorf("set %s in %s: %w", s3AliasKey, repoDir, err)
	}
	return nil
}

// ensureUpstreamRemote registers the upstream a thin fork bucket names as a real
// git remote in the fresh clone. Reading that clone REQUIRES upstream, so the
// dependency belongs in the config where git (and the user) can see it, and the
// refs it fetches stay reachable for gc. The helper writes this mid-clone too;
// re-asserting here covers the case where that write does not stick. Best-effort:
// a bucket that is not a thin fork has no upstream, and a failure only leaves the
// remote unregistered (the overlay re-reads the bucket key on every fetch).
func ensureUpstreamRemote(repoDir, remoteURL string) {
	url, _, _, err := objstore.ThinUpstream(remoteURL, objstore.HelperEnvFromOS())
	if err != nil || url == "" {
		return
	}
	if _, err := git.ExecGit(repoDir, []string{"config", "--local", "--get", "remote.upstream.url"}); err == nil {
		return
	}
	_, _ = git.ExecGit(repoDir, []string{"config", "--local", "remote.upstream.url", url})
}

// ensureWorkspaceS3Alias best-effort applies the local alias when the current
// workspace's origin is an s3:// remote (covers repos pointed at a bucket by
// hand). Never fails a command.
func ensureWorkspaceS3Alias(ws gitmsg.Workspace) {
	if _, err := os.Stat(filepath.Join(ws.Dir, ".git")); err != nil {
		return
	}
	// The address of the value is the first check, so a workspace with no s3:// remote starts no git process here.
	if !strings.HasPrefix(string(ws.Address), "s3://") || !strings.HasPrefix(git.GetGitConfig(ws.Dir, "remote.origin.url"), "s3://") {
		return
	}
	_ = ensureLocalS3Alias(ws.Dir)
}
