// marks.go - the facts of the signed commits that the site pass of a push records, from the cache of the pusher
package client

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// markSource returns the facts of the open cache of the command for the site pass of a push, nil without a cache directory.
func markSource(cacheDir string) site.MarkSource {
	if cacheDir == "" {
		return nil
	}
	return attestedMarks
}

// HelperMarkSource returns the facts for the site pass of the remote helper; it opens the cache only when its file exists at the present version, so a plain git push makes and reseeds no cache.
func HelperMarkSource(cacheDir string) site.MarkSource {
	if cacheDir == "" {
		return nil
	}
	return func(repo protocol.RepoID) (map[string]site.Mark, error) {
		opened, err := cache.OpenCurrent(cacheDir)
		if err != nil {
			return nil, fmt.Errorf("open the cache: %w", err)
		}
		if !opened {
			return nil, nil
		}
		return attestedMarks(repo)
	}
}

// attestedMarks converts the attestations of the commits of a repository into the facts of the site pass.
func attestedMarks(repo protocol.RepoID) (map[string]site.Mark, error) {
	attestations, err := identity.Attestations(repo)
	if err != nil {
		return nil, err
	}
	marks := make(map[string]site.Mark, len(attestations))
	for hash, a := range attestations {
		marks[hash] = site.Mark{Email: a.Email, Source: string(a.Source), Host: a.Host, Denied: a.Denied}
	}
	return marks, nil
}
