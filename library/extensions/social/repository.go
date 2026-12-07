// repository.go - Repository discovery and related repository queries
package social

import (
	"sort"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// GetRepositories returns the repositories of the lists of the workspace and of the cache, at most limit of them for a limit above zero.
func GetRepositories(ws gitmsg.Workspace, limit int) Result[[]Repository] {
	return limitRepositories(getAllRepositories(ws), limit)
}

// GetListRepositories returns the repositories of a list of the workspace, at most limit of them for a limit above zero; an unknown list is LIST_NOT_FOUND.
func GetListRepositories(ws gitmsg.Workspace, listID string, limit int) Result[[]Repository] {
	return limitRepositories(getRepositoriesByList(ws, listID), limit)
}

// limitRepositories cuts a result to its first limit repositories for a limit above zero.
func limitRepositories(res Result[[]Repository], limit int) Result[[]Repository] {
	if res.Success && limit > 0 && len(res.Data) > limit {
		res.Data = res.Data[:limit]
	}
	return res
}

// getRepositoriesByList retrieves repositories belonging to a specific list.
func getRepositoriesByList(ws gitmsg.Workspace, listID string) Result[[]Repository] {
	data, err := gitmsg.ReadList(ws.Dir, socialExtension, listID)
	if err != nil {
		return failureWithDetails[[]Repository]("GIT_ERROR", "read list", err)
	}
	if data == nil {
		return failure[[]Repository]("LIST_NOT_FOUND", "list '"+listID+"' not found")
	}

	repos := make([]Repository, 0, len(data.Repositories))
	for _, repoRef := range data.Repositories {
		id := protocol.ParseRepositoryID(repoRef)
		url, branch := id.Repository, id.Branch
		repo := Repository{
			ID:     string(url),
			URL:    url,
			Name:   protocol.GetFullDisplayName(string(url)),
			Branch: branch,
			Type:   repoTypeOther,
			Lists:  []string{listID},
		}
		if ranges, err := cache.GetFetchRanges(url); err == nil && len(ranges) > 0 {
			repo.FetchedRanges = make([]FetchedRange, len(ranges))
			for i, r := range ranges {
				repo.FetchedRanges[i] = FetchedRange{Start: r.RangeStart, End: r.RangeEnd}
			}
		}
		repos = append(repos, repo)
	}

	return success(repos)
}

// getAllRepositories retrieves all repositories from lists and cache.
func getAllRepositories(ws gitmsg.Workspace) Result[[]Repository] {
	listsResult := GetLists(ws)
	if !listsResult.Success {
		return failureWithDetails[[]Repository](listsResult.Error.Code, listsResult.Error.Message, listsResult.Error.Details)
	}

	repoMap := make(map[string]*Repository)
	for _, list := range listsResult.Data {
		for _, repoRef := range list.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			url, branch := id.Repository, id.Branch
			if existing, ok := repoMap[string(url)]; ok {
				existing.Lists = append(existing.Lists, list.ID)
			} else {
				repoMap[string(url)] = &Repository{
					ID:     string(url),
					URL:    url,
					Name:   protocol.GetFullDisplayName(string(url)),
					Branch: branch,
					Type:   repoTypeOther,
					Lists:  []string{list.ID},
				}
			}
		}
	}

	cachedRepos, err := cache.GetRepositories()
	if err == nil {
		for _, cached := range cachedRepos {
			if _, ok := repoMap[string(cached.URL)]; !ok {
				repoMap[string(cached.URL)] = &Repository{
					ID:     string(cached.URL),
					URL:    cached.URL,
					Name:   protocol.GetFullDisplayName(string(cached.URL)),
					Branch: cached.Branch,
					Type:   repoTypeOther,
					Lists:  []string{},
				}
			}
		}
	}

	repos := make([]Repository, 0, len(repoMap))
	for _, repo := range repoMap {
		if ranges, err := cache.GetFetchRanges(repo.URL); err == nil && len(ranges) > 0 {
			repo.FetchedRanges = make([]FetchedRange, len(ranges))
			for i, r := range ranges {
				repo.FetchedRanges[i] = FetchedRange{Start: r.RangeStart, End: r.RangeEnd}
			}
		}
		repos = append(repos, *repo)
	}

	sort.Slice(repos, func(i, j int) bool {
		return repos[i].Name < repos[j].Name
	})

	return success(repos)
}

// GetRelatedRepositories finds repositories related by shared lists or authors.
func GetRelatedRepositories(ws gitmsg.Workspace, targetURL protocol.RepoID) Result[[]RelatedRepository] {
	listsResult := GetLists(ws)
	if !listsResult.Success {
		return failureWithDetails[[]RelatedRepository](listsResult.Error.Code, listsResult.Error.Message, listsResult.Error.Details)
	}

	targetLists := make(map[string]bool)
	repoToLists := make(map[protocol.RepoID][]string)
	repoBranch := make(map[protocol.RepoID]string)
	for _, list := range listsResult.Data {
		for _, repoRef := range list.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			if id.Repository == "" {
				continue
			}
			if parsed := protocol.ParseRef(repoRef); parsed.Type == protocol.RefTypeBranch && repoBranch[id.Repository] == "" {
				repoBranch[id.Repository] = parsed.Value
			}
			repoToLists[id.Repository] = append(repoToLists[id.Repository], list.ID)
			if id.Repository == targetURL {
				targetLists[list.ID] = true
			}
		}
	}

	if cachedRepos, err := cache.GetRepositories(); err == nil {
		for _, cached := range cachedRepos {
			if repoBranch[cached.URL] == "" {
				repoBranch[cached.URL] = cached.Branch
			}
		}
	}

	items, err := getSocialItems(socialQuery{Limit: 1000})
	if err != nil {
		items = []SocialItem{}
	}

	// The authors of a repository are one for each key of a person, with the first email as it is written.
	targetAuthors := make(map[string]bool)
	repoToAuthors := make(map[protocol.RepoID][]string)
	for _, item := range items {
		key := resolve.PersonKey(item.AuthorEmail)
		if key == "" {
			continue
		}
		if !resolve.HasPerson(repoToAuthors[item.RepoURL], key) {
			repoToAuthors[item.RepoURL] = append(repoToAuthors[item.RepoURL], item.AuthorEmail)
		}
		if item.RepoURL == targetURL {
			targetAuthors[key] = true
		}
	}

	relatedMap := make(map[protocol.RepoID]*RelatedRepository)
	for url, lists := range repoToLists {
		if url == targetURL {
			continue
		}
		var sharedLists []string
		for _, listID := range lists {
			if targetLists[listID] {
				sharedLists = append(sharedLists, listID)
			}
		}
		if len(sharedLists) > 0 {
			relatedMap[url] = &RelatedRepository{
				Repository: Repository{
					ID:     string(url),
					URL:    url,
					Name:   protocol.GetFullDisplayName(string(url)),
					Branch: repoBranch[url],
					Type:   repoTypeOther,
				},
				Relationships: RelationshipInfo{
					SharedLists: sharedLists,
				},
			}
		}
	}

	for url, authors := range repoToAuthors {
		if url == targetURL {
			continue
		}
		var sharedAuthors []string
		for _, email := range authors {
			if targetAuthors[resolve.PersonKey(email)] {
				sharedAuthors = append(sharedAuthors, email)
			}
		}
		if len(sharedAuthors) > 0 {
			if existing, ok := relatedMap[url]; ok {
				existing.Relationships.SharedAuthors = sharedAuthors
			} else {
				relatedMap[url] = &RelatedRepository{
					Repository: Repository{
						ID:     string(url),
						URL:    url,
						Name:   protocol.GetFullDisplayName(string(url)),
						Branch: repoBranch[url],
						Type:   repoTypeOther,
					},
					Relationships: RelationshipInfo{
						SharedAuthors: sharedAuthors,
					},
				}
			}
		}
	}

	related := make([]RelatedRepository, 0, len(relatedMap))
	for _, r := range relatedMap {
		related = append(related, *r)
	}

	sort.SliceStable(related, func(i, j int) bool {
		scoreI := len(related[i].Relationships.SharedLists)*2 + len(related[i].Relationships.SharedAuthors)
		scoreJ := len(related[j].Relationships.SharedLists)*2 + len(related[j].Relationships.SharedAuthors)
		if scoreI != scoreJ {
			return scoreI > scoreJ
		}
		return related[i].Name < related[j].Name
	})

	return success(related)
}
