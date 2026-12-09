// repo.go - Bare repository storage management for cached remote data
package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// GetStorageDir returns the storage directory path for a repository.
func GetStorageDir(baseDir string, repoURL protocol.RepoID) string {
	return filepath.Join(baseDir, "repositories", directoryName(repoURL))
}

// directoryName returns the directory name of an identity under the cache: its slug and a hash, so two identities with one slug get two names.
func directoryName(repoURL protocol.RepoID) string {
	h := sha256.Sum256([]byte(repoURL))
	return urlToDirectoryName(repoURL) + "-" + hex.EncodeToString(h[:8])
}

// urlToDirectoryName converts a URL to a safe directory name.
func urlToDirectoryName(url protocol.RepoID) string {
	slug := strings.TrimPrefix(string(url), "https://")
	slug = strings.TrimPrefix(slug, "http://")
	slug = strings.TrimSuffix(slug, ".git")
	slug = strings.ReplaceAll(slug, "/", "-")
	slug = strings.ReplaceAll(slug, ":", "-")
	if len(slug) > 50 {
		slug = slug[:50]
	}
	return slug
}

type EnsureOptions struct {
	IsPersistent bool
	Force        bool
	SetRemote    bool // the owner of the address calls, so it replaces the remote of an existing clone
}

// EnsureRepository creates the bare clone of the identity repoURL with its upstream at address, and sets that remote of an existing clone only with SetRemote.
func EnsureRepository(baseDir string, repoURL protocol.RepoID, address protocol.Address, branch string, opts *EnsureOptions) (string, error) {
	if opts == nil {
		opts = &EnsureOptions{}
	}

	storageDir := GetStorageDir(baseDir, repoURL)
	if _, err := os.Stat(storageDir); err == nil && !opts.Force {
		if opts.SetRemote && address != "" {
			if err := git.EnsureRemote(storageDir, "upstream", address); err != nil {
				slog.Debug("set upstream url", "dir", storageDir, "address", protocol.WithoutUserInformation(string(address)), "error", err)
			}
		}
		return storageDir, nil
	}
	if address == "" {
		return "", fmt.Errorf("no address for %s", repoURL)
	}

	if err := os.MkdirAll(storageDir, 0755); err != nil {
		return "", fmt.Errorf("create storage dir: %w", err)
	}

	_, err := git.ExecGit(storageDir, []string{"init", "--bare"})
	if err != nil {
		os.RemoveAll(storageDir)
		return "", fmt.Errorf("init bare repo: %w", err)
	}

	_, err = git.ExecGit(storageDir, []string{"remote", "add", "upstream", string(address)})
	if err != nil {
		os.RemoveAll(storageDir)
		return "", fmt.Errorf("add remote: %w", err)
	}

	_, err = git.ExecGit(storageDir, []string{
		"config", "remote.upstream.partialclonefilter", "blob:none",
	})
	if err != nil {
		os.RemoveAll(storageDir)
		return "", fmt.Errorf("set partial clone filter: %w", err)
	}

	_, err = git.ExecGit(storageDir, []string{
		"config", "remote.upstream.pushurl", "",
	})
	if err != nil {
		os.RemoveAll(storageDir)
		return "", fmt.Errorf("disable push: %w", err)
	}

	_, err = git.ExecGit(storageDir, []string{
		"config", "gitmsg.branch", branch,
	})
	if err != nil {
		os.RemoveAll(storageDir)
		return "", fmt.Errorf("set branch config: %w", err)
	}

	persistent := "0"
	if opts.IsPersistent {
		persistent = "1"
	}
	_, err = git.ExecGit(storageDir, []string{
		"config", "gitmsg.persistent", persistent,
	})
	if err != nil {
		os.RemoveAll(storageDir)
		return "", fmt.Errorf("set persistent config: %w", err)
	}

	return storageDir, nil
}

// smartByScheme reports whether an address speaks the smart protocol by its form: a local path, file, ssh or git.
func smartByScheme(address string) bool {
	scheme, _, ok := strings.Cut(address, "://")
	if !ok {
		return true
	}
	switch strings.ToLower(scheme) {
	case "file", "ssh", "git", "git+ssh", "ssh+git":
		return true
	}
	return false
}

// FitFilter keeps the partial clone filter of a store only when its remote can apply it; on a dumb http server or a remote helper git fetches each missing object in its own process.
func FitFilter(storageDir string, address protocol.Address) error {
	if smartByScheme(string(address)) {
		return nil
	}
	result, err := git.ExecGit(storageDir, []string{"config", "--get-regexp", `^remote\.upstream\.(url|partialclonefilter|promisor)$`})
	if err != nil {
		return fmt.Errorf("read remote config: %w", err)
	}
	config := map[string]string{}
	for _, line := range strings.Split(result.Stdout, "\n") {
		key, value, _ := strings.Cut(line, " ")
		config[key] = value
	}
	url := config["remote.upstream.url"]
	// The promisor key marks a remote that the probe found able to filter.
	if config["remote.upstream.partialclonefilter"] == "" || config["remote.upstream.promisor"] == "true" || smartByScheme(url) {
		return nil
	}
	canFilter := false
	if scheme, _, _ := strings.Cut(strings.ToLower(url), "://"); scheme == "http" || scheme == "https" {
		if canFilter, err = git.RemoteCanFilter(storageDir, "upstream", url); err != nil {
			return fmt.Errorf("probe the remote: %w", err)
		}
	}
	if canFilter {
		_, err = git.ExecGit(storageDir, []string{"config", "remote.upstream.promisor", "true"})
	} else {
		_, err = git.ExecGit(storageDir, []string{"config", "--unset", "remote.upstream.partialclonefilter"})
	}
	return err
}

type FetchOptions struct {
	Since     string
	Depth     int
	Unshallow bool // fetch the full history of a shallow store
}

// IsShallow reports whether the store has only part of its history.
func IsShallow(storageDir string) (bool, error) {
	result, err := git.ExecGit(storageDir, []string{"rev-parse", "--is-shallow-repository"})
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(result.Stdout) == "true", nil
}

// historyArgs returns the flags that set the history of one fetch; git refuses --unshallow on a complete store.
func historyArgs(storageDir string, opts *FetchOptions) []string {
	if opts == nil {
		return nil
	}
	if opts.Since != "" {
		// Git reads a bare date at the clock time of the local zone, so a date goes as its UTC midnight.
		if day, err := time.Parse(time.DateOnly, opts.Since); err == nil {
			return []string{"--shallow-since=" + day.Format(time.RFC3339)}
		}
		return []string{"--shallow-since=" + opts.Since}
	}
	if !opts.Unshallow {
		return nil
	}
	if shallow, err := IsShallow(storageDir); err != nil || !shallow {
		return nil
	}
	return []string{"--unshallow"}
}

// FetchRepository fetches the gitmsg/* branches and refs, plus the named branch, or every branch when branch is "*"; it gives the error of the branches, else that of the refs under refs/gitmsg/.
func FetchRepository(storageDir string, branch string, opts *FetchOptions) error {
	branchRefspec := "+refs/heads/gitmsg/*:refs/heads/gitmsg/*"
	history := historyArgs(storageDir, opts)
	if len(history) == 0 && opts != nil && opts.Depth > 0 {
		history = []string{fmt.Sprintf("--depth=%d", opts.Depth)}
	}
	args := append(append([]string{"fetch", "upstream", branchRefspec}, history...), "--no-tags")

	_, err := git.ExecGit(storageDir, args)
	if err != nil {
		if opts != nil && opts.Since != "" {
			args = []string{"fetch", "upstream", branchRefspec, "--depth=100", "--no-tags"}
			_, err = git.ExecGit(storageDir, args)
		}
	}

	// A store whose state refs did not arrive is no complete copy of the lists and configs, so their error is the error of the fetch.
	if _, fetchErr := git.ExecGit(storageDir, []string{
		"fetch", "upstream",
		"+refs/gitmsg/*:refs/gitmsg/*",
		"--no-tags",
	}); fetchErr != nil && err == nil {
		err = fmt.Errorf("fetch state refs: %w", fetchErr)
	}

	if branch == "*" {
		// Follow all branches: fetch all refs/heads/*
		allArgs := append([]string{"fetch", "upstream", "+refs/heads/*:refs/heads/*", "--no-tags"}, historyArgs(storageDir, opts)...)
		if _, fetchErr := git.ExecGit(storageDir, allArgs); fetchErr != nil {
			slog.Debug("fetch all branches", "error", fetchErr, "dir", storageDir)
		}
	} else {
		// GITSOCIAL.md 2: the entry names the branch, and no reader opens a remote's config to find one.
		if branch != "" && !strings.HasPrefix(branch, "gitmsg/") {
			defaultRefspec := fmt.Sprintf("+refs/heads/%s:refs/heads/%s", branch, branch)
			defaultArgs := append([]string{"fetch", "upstream", defaultRefspec, "--no-tags"}, historyArgs(storageDir, opts)...)
			if _, fetchErr := git.ExecGit(storageDir, defaultArgs); fetchErr != nil {
				slog.Debug("fetch default branch", "error", fetchErr, "branch", branch)
			}
		}
	}

	return err
}
