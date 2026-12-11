// releases.go - Fetch GitLab releases via REST API
package gitlab

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	importpkg "github.com/gitsocial-org/gitsocial/library/import"
)

type glRelease struct {
	TagName     string   `json:"tag_name"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	ReleasedAt  string   `json:"released_at"`
	UpdatedAt   string   `json:"updated_at"`
	Author      glUser   `json:"author"`
	Assets      glAssets `json:"assets"`
}

type glAssets struct {
	Links []glAssetLink `json:"links"`
}

type glAssetLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// FetchReleases fetches releases from GitLab.
func (a *Adapter) FetchReleases(opts importpkg.FetchOptions) (*importpkg.ReleasePlan, error) {
	unlimited := opts.Limit == 0
	limit := opts.Limit
	if limit <= 0 {
		limit = 999999
	}
	perPage := 100
	path := fmt.Sprintf("projects/%s/releases?per_page=%d&order_by=released_at&sort=desc",
		a.projectPath(), perPage)
	var raw []glRelease
	nextPath, err := a.apiGetPage(path, &raw)
	if err != nil {
		return nil, fmt.Errorf("fetch releases: %w", err)
	}
	for nextPath != "" && (unlimited || len(raw) < limit) {
		var page []glRelease
		nextPath, err = a.apiGetPage(nextPath, &page)
		if err != nil {
			return nil, fmt.Errorf("fetch releases: %w", err)
		}
		raw = append(raw, page...)
		if opts.OnFetchProgress != nil {
			opts.OnFetchProgress(len(raw))
		}
	}
	if !unlimited && len(raw) > limit {
		raw = raw[:limit]
	}
	releases := make([]importpkg.ImportRelease, 0, len(raw))
	var filtered int
	for _, r := range raw {
		if opts.SkipExternalIDs["release:"+r.TagName] {
			continue
		}
		releasedAt, _ := time.Parse(time.RFC3339, r.ReleasedAt)
		if opts.Since != nil && releasedAt.Before(*opts.Since) {
			filtered++
			continue
		}
		names := make([]string, 0, len(r.Assets.Links))
		for _, link := range r.Assets.Links {
			names = append(names, link.Name)
		}
		artifacts, checksums, sbom := importpkg.SplitAssets(names)
		name := r.Name
		if strings.TrimSpace(name) == "" {
			name = r.TagName
		}
		author := a.resolveUser(r.Author.Username)
		updatedAt, _ := time.Parse(time.RFC3339, r.UpdatedAt)
		releases = append(releases, importpkg.ImportRelease{
			ExternalID:  r.TagName,
			Name:        name,
			Body:        r.Description,
			Tag:         r.TagName,
			Version:     resolve.VersionOf(r.TagName, ""),
			Artifacts:   artifacts,
			ArtifactURL: linksDirectory(r.Assets.Links),
			Checksums:   checksums,
			SBOM:        sbom,
			AuthorName:  author.name,
			AuthorEmail: author.email,
			CreatedAt:   releasedAt,
			UpdatedAt:   updatedAt,
		})
	}
	return &importpkg.ReleasePlan{Releases: releases, Filtered: filtered}, nil
}

// linksDirectory returns the directory of the asset links of a release when each link URL is that directory, a slash and the name of the link, and resolve.AssetURL gives that URL back; "" in each other case.
func linksDirectory(links []glAssetLink) string {
	dir := ""
	for i, link := range links {
		d, ok := strings.CutSuffix(link.URL, "/"+link.Name)
		if !ok || link.Name == "" || (i > 0 && d != dir) || resolve.AssetURL(d, link.Name) != link.URL {
			return ""
		}
		dir = d
	}
	return dir
}
