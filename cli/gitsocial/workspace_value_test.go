// workspace_value_test.go - The fetch steps of the CLI store the value that they read after the state refs
package main

import (
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestFetchSteps_storeTheValueAfterTheFetch: the full fetch returns, and each mirror fetch stores, the value read after the state refs of the origin, not the value from before.
func TestFetchSteps_storeTheValueAfterTheFetch(t *testing.T) {
	origin, dir, cacheDir := t.TempDir(), t.TempDir(), t.TempDir()
	if _, err := git.ExecGit(origin, []string{"init", "--bare", "-q"}); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "value@example.com"},
		{"config", "user.name", "Value"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
		{"remote", "add", "origin", origin},
		{"push", "-q", "origin", "main"},
	} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	newConfig := func() *Config {
		ws := gitmsg.ReadWorkspace(dir)
		ws.Now = old
		return &Config{WorkDir: dir, CacheDir: cacheDir, JSONOutput: true, Workspace: ws}
	}
	steps := map[string]func(cfg *Config) gitmsg.Workspace{
		"full fetch": func(cfg *Config) gitmsg.Workspace {
			ws, _, _ := runFullFetch(&cobra.Command{}, cfg, client.FetchOptions{}, true, false)
			return ws
		},
		"mirror fetch": func(cfg *Config) gitmsg.Workspace {
			mirrorFetch(&cobra.Command{}, cfg, &mirrorFlags{}, true)
			return cfg.Workspace
		},
		"mirror full fetch": func(cfg *Config) gitmsg.Workspace {
			mirrorFetch(&cobra.Command{}, cfg, &mirrorFlags{fullFetch: true}, true)
			return cfg.Workspace
		},
	}
	for name, step := range steps {
		if got := step(newConfig()); !got.Now.After(old) {
			t.Errorf("%s: Now of the value = %v, want the time of the read after the fetch", name, got.Now)
		}
	}
}
