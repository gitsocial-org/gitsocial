// workspace_test.go - Tests for the read of the workspace value
package gitmsg

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

func TestReadWorkspace_identityOfEachOriginForm(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		remote string
		url    string
		want   string
	}{
		{"https", "origin", "https://Example.com/Owner/Repo.git", "https://example.com/Owner/Repo"},
		{"scp ssh", "origin", "git@example.com:owner/repo.git", "https://example.com/owner/repo"},
		{"ssh scheme", "origin", "ssh://git@Example.com/owner/repo.git/", "ssh://git@example.com/owner/repo"},
		{"s3", "origin", "s3://S3.Example.com/bucket/repo/", "s3://s3.example.com/bucket/repo"},
		{"first remote with no origin", "upstream", "https://example.com/owner/repo", "https://example.com/owner/repo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t)
			mustGit(t, dir, "remote", "add", tt.remote, tt.url)
			ws := ReadWorkspace(dir)
			if ws.RepoURL != tt.want {
				t.Errorf("RepoURL = %q, want %q", ws.RepoURL, tt.want)
			}
			if ws.Dir != dir {
				t.Errorf("Dir = %q, want %q", ws.Dir, dir)
			}
		})
	}
}

func TestReadWorkspace_noOriginIsLocal(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if got := ReadWorkspace(dir).RepoURL; got != "local:"+dir {
		t.Errorf("RepoURL = %q, want %q", got, "local:"+dir)
	}
}

func TestReadWorkspace_noRemoteNamesTheRoot(t *testing.T) {
	t.Parallel()
	root := initTestRepo(t)
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ReadWorkspace(sub).RepoURL; got != "local:"+root {
		t.Errorf("RepoURL of a subdirectory = %q, want %q", got, "local:"+root)
	}
	if got := ReadWorkspace(root).RepoURL; got != "local:"+root {
		t.Errorf("RepoURL of the root = %q, want %q", got, "local:"+root)
	}
	if got := ResolveRepoURL(sub); got != "local:"+root {
		t.Errorf("ResolveRepoURL of a subdirectory = %q, want %q", got, "local:"+root)
	}
}

func TestReadWorkspace_bareRepositoryKeepsItsDir(t *testing.T) {
	t.Parallel()
	bare := t.TempDir()
	mustGit(t, bare, "init", "--bare", "-q")
	if got := ReadWorkspace(bare).RepoURL; got != "local:"+bare {
		t.Errorf("RepoURL = %q, want %q", got, "local:"+bare)
	}
	outside := t.TempDir()
	if got := ReadWorkspace(outside).RepoURL; got != "local:"+outside {
		t.Errorf("RepoURL of a directory that is no repository = %q, want %q", got, "local:"+outside)
	}
}

func TestReadWorkspace_liveForksOnly(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	const live, removed = "https://example.com/alice/Fork.git", "https://example.com/bob/fork"
	for _, u := range []string{live, removed} {
		if err := AddFork(dir, u); err != nil {
			t.Fatalf("AddFork(%q) error = %v", u, err)
		}
	}
	if err := RemoveFork(dir, removed); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	ws := ReadWorkspace(dir)
	if want := []string{"https://example.com/alice/Fork"}; !slices.Equal(ws.Forks, want) {
		t.Errorf("Forks = %v, want %v", ws.Forks, want)
	}
	if len(ws.ForkAddresses) != 1 || ws.ForkAddresses["https://example.com/alice/Fork"] != live {
		t.Errorf("ForkAddresses = %v, want the address %q of the live fork only", ws.ForkAddresses, live)
	}
}

func TestReadWorkspace_userEmail(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	mustGit(t, dir, "config", "user.email", "alice@example.com")
	if got := ReadWorkspace(dir).Email; got != "alice@example.com" {
		t.Errorf("Email = %q, want alice@example.com", got)
	}
}

func TestReadWorkspace_nowIsTheTimeOfTheCall(t *testing.T) {
	t.Parallel()
	before := time.Now()
	ws := ReadWorkspace(initTestRepo(t))
	if ws.Now.Before(before) || ws.Now.After(time.Now()) {
		t.Errorf("Now = %v, want the time of the call", ws.Now)
	}
	if ws.Today != utcDate(ws.Now) {
		t.Errorf("Today = %q, want utcDate(Now) = %q", ws.Today, utcDate(ws.Now))
	}
}

func TestUTCDate_differsFromTheLocalDate(t *testing.T) {
	t.Parallel()
	late := time.Date(2026, 11, 28, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	if got := utcDate(late); got != "2026-11-29" {
		t.Errorf("utcDate(%v) = %q, want 2026-11-29", late, got)
	}
}

func TestReadWorkspace_readsTheOriginEachTime(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	mustGit(t, dir, "remote", "add", "origin", "https://example.com/owner/old.git")
	if ws := ReadWorkspace(dir); ws.RepoURL != "https://example.com/owner/old" || ws.Address != "https://example.com/owner/old.git" {
		t.Fatalf("first read = %q, %q, want the old origin", ws.RepoURL, ws.Address)
	}
	mustGit(t, dir, "remote", "set-url", "origin", "https://example.com/owner/new.git")
	if ws := ReadWorkspace(dir); ws.RepoURL != "https://example.com/owner/new" || ws.Address != "https://example.com/owner/new.git" {
		t.Errorf("read after set-url = %q, %q, want the new origin", ws.RepoURL, ws.Address)
	}
}

func TestReadWorkspace_noRemoteHasNoAddress(t *testing.T) {
	t.Parallel()
	if got := ReadWorkspace(initTestRepo(t)).Address; got != "" {
		t.Errorf("Address = %q, want empty", got)
	}
}

func TestReadWorkspace_gitProcesses(t *testing.T) {
	dir := initTestRepo(t)
	mustGit(t, dir, "remote", "add", "origin", "https://example.com/owner/repo")
	if err := AddFork(dir, testFork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	var calls [][]string
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if workdir == dir {
			calls = append(calls, args)
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	for _, read := range []string{"first", "second"} {
		calls = nil
		ReadWorkspace(dir)
		if len(calls) != 3 {
			t.Errorf("git processes of the %s read = %d, want 3: %v", read, len(calls), calls)
		}
	}
}

func TestReadWorkspace_noRepositoryLogsNothing(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(previous)
	dir := t.TempDir()
	ws := ReadWorkspace(dir)
	if ws.Dir != dir || ws.RepoURL != "local:"+dir || ws.Address != "" || len(ws.Forks) != 0 || len(ws.ForkAddresses) != 0 {
		t.Errorf("ReadWorkspace(no repository) = %+v, want the directory, a local identity, no address and no fork", ws)
	}
	if logged.Len() != 0 {
		t.Errorf("log of ReadWorkspace(no repository) = %q, want none", logged.String())
	}
}
