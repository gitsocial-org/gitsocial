// root.go - Root command setup, global flags, and initialization
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
)

// newRootCmd creates the root command with global flags and initialization.
func newRootCmd() *cobra.Command {
	// One config per command tree: the flags write here, GetConfig reads it.
	cfg := &Config{}
	cmd := &cobra.Command{
		Use:           "gitsocial",
		Short:         "GitSocial - Social networking over Git",
		Version:       version,
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// The config is in the context first, so an error of the hook has the JSON form with --json.
			cmd.SetContext(WithConfig(context.Background(), cfg))
			// -C names the repository of each git process; the helper keeps the GIT_DIR that git gives it, for its own git calls.
			if cmd.Name() != "__git-remote-s3" {
				git.UnsetRedirectEnv()
			}
			if cfg.WorkDir == "" {
				wd, err := os.Getwd()
				if err != nil {
					return failError(cmd, err)
				}
				cfg.WorkDir = wd
			}

			cacheDir, err := resolveCacheDir(cfg.CacheDir)
			if err != nil {
				return failError(cmd, err)
			}
			cfg.CacheDir = cacheDir
			// The git that a push runs execs the remote helper with this environment, so the hook reads the same cache.
			if err := os.Setenv(cacheDirEnv, cfg.CacheDir); err != nil {
				return failError(cmd, err)
			}

			initLogging(cmd.ErrOrStderr(), cfg.JSONOutput)
			applyGitTimeout()
			// The remote-helper command is itself spawned by git; skip the
			// workspace read and the alias check there to keep helper invocations lean.
			if cmd.Name() != "__git-remote-s3" {
				cfg.Workspace = gitmsg.ReadWorkspace(cfg.WorkDir)
				ensureWorkspaceS3Alias(cfg.Workspace)
			}

			// The remote helper opens the cache only in its site pass: for the fork pull request area, and for the records only at the present version.
			if cmd.Name() == "__git-remote-s3" {
				return nil
			}
			if err := cache.Open(cfg.CacheDir); err != nil {
				return failError(cmd, err)
			}
			moveOldWorkspaceIdentity(cmd, cfg)
			return requireNeed(cmd)
		},
	}

	cmd.PersistentFlags().BoolVar(&cfg.JSONOutput, "json", false, "Output in JSON format")
	cmd.PersistentFlags().StringVarP(&cfg.WorkDir, "workdir", "C", "", "Working directory, default the current directory")
	cmd.PersistentFlags().StringVar(&cfg.CacheDir, "cache-dir", "", "Cache directory, default ~/.cache/gitsocial")

	cmd.CompletionOptions.HiddenDefaultCmd = true

	return cmd
}

// settingsHistoryLine is the line to the user when the settings move removed a key with user information.
const settingsHistoryLine = "the old settings key held the credentials of a URL; they stay in the history of the personal repository: change the token"

// moveOldWorkspaceIdentity moves the settings keys and deletes the cache rows that older code keyed by an identity with the user information of the workspace address; a workspace with none does nothing.
func moveOldWorkspaceIdentity(cmd *cobra.Command, cfg *Config) {
	old, credentials, err := settings.MoveOldWorkspaceKeys(cfg.Workspace.Address)
	if err != nil {
		log.Warn("move the settings of the workspace", "error", err)
	}
	if credentials {
		fmt.Fprintln(cmd.ErrOrStderr(), settingsHistoryLine)
	}
	if old == "" {
		return
	}
	if err := cache.DeleteOldIdentity(old, cfg.Workspace.RepoURL); err != nil {
		log.Warn("delete the cache rows of the old identity of the workspace", "error", err)
	}
}

// cacheDirEnv carries --cache-dir to the remote helper that git execs; the flag has priority over it.
const cacheDirEnv = "GITSOCIAL_CACHE_DIR"

// resolveCacheDir returns the cache directory: the flag, then the environment, then the default under the home directory.
func resolveCacheDir(flag string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	if env := os.Getenv(cacheDirEnv); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "gitsocial"), nil
}

// initLogging initializes the logger based on settings and output format.
func initLogging(out io.Writer, jsonOutput bool) {
	settingsPath, err := settings.DefaultPath()
	if err != nil {
		slog.Debug("settings default path", "error", err)
	}
	s, err := settings.Load(settingsPath)
	if err != nil {
		slog.Debug("settings load", "error", err)
	}

	level := log.LevelInfo
	if s != nil {
		if lvl, ok := settings.Get(s, "log.level"); ok {
			level = log.ParseLevel(lvl)
		}
		identity.SetDNSVerificationEnabled(s.Identity.DNSVerification)
	}

	mode := log.ModeText
	if jsonOutput {
		mode = log.ModeJSON
	}

	log.Init(log.Config{
		Level:  level,
		Mode:   mode,
		Output: out,
	})
}

// applyGitTimeout loads fetch.timeout from settings and applies it to the git package.
func applyGitTimeout() {
	settingsPath, err := settings.DefaultPath()
	if err != nil {
		slog.Debug("settings default path", "error", err)
	}
	s, err := settings.Load(settingsPath)
	if err != nil {
		slog.Debug("settings load", "error", err)
	}
	if s == nil {
		return
	}
	if val, ok := settings.Get(s, "fetch.timeout"); ok {
		var seconds int
		for _, c := range val {
			if c >= '0' && c <= '9' {
				seconds = seconds*10 + int(c-'0')
			}
		}
		if seconds > 0 {
			git.SetTimeout(time.Duration(seconds) * time.Second)
		}
	}
}
