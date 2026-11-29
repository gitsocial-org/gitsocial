// fetch.go - Social extension fetch wrappers over core/fetch
package social

import (
	"cmp"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// FetchOptions controls social fetch behavior.
type FetchOptions struct {
	ListID           string
	Parallel         int
	FetchAllBranches bool
	ExtraProcessors  []fetch.CommitProcessor
	ExtraHooks       []fetch.PostFetchHook
	WorkspaceSyncs   []fetch.WorkspaceSyncFunc
	OnProgress       func(repoURL string, processed, total int)
}

// Fetch retrieves updates from all subscribed repositories and syncs to cache.
func Fetch(ws gitmsg.Workspace, cacheDir string, opts *FetchOptions) fetch.Result {
	workdir := ws.Dir
	if opts == nil {
		opts = &FetchOptions{}
	}

	gitRoot, err := git.GetRootDir(workdir)
	if err != nil || gitRoot == "" {
		gitRoot = workdir
	}

	result := GetLists(ws)
	if !result.Success {
		return failureWithDetails[fetch.Stats](result.Error.Code, result.Error.Message, result.Error.Details)
	}

	var repos []fetch.RepoInfo
	for _, list := range result.Data {
		if opts.ListID != "" && list.ID != opts.ListID {
			continue
		}

		syncListToCache(gitmsg.Workspace{Dir: gitRoot}, list)

		for _, repoRef := range list.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			if id.Repository == "" {
				continue
			}
			// The member ref's URL part is the address; ParseRepositoryID canonicalized it.
			address, _, _ := strings.Cut(repoRef, "#branch:")
			repos = append(repos, fetch.RepoInfo{
				URL:     id.Repository,
				Address: strings.TrimSpace(address),
				Branch:  id.Branch,
				ListID:  list.ID,
			})
		}
	}

	coreOpts := &fetch.Options{
		Parallel:         opts.Parallel,
		FetchAllBranches: opts.FetchAllBranches,
		OnProgress:       opts.OnProgress,
		WorkspaceSyncs:   opts.WorkspaceSyncs,
	}

	processors := Processors()
	if len(opts.ExtraProcessors) > 0 {
		processors = append(processors, opts.ExtraProcessors...)
	}
	hooks := Hooks()
	if len(opts.ExtraHooks) > 0 {
		hooks = append(hooks, opts.ExtraHooks...)
	}
	return fetch.FetchAll(ws, cacheDir, coreOpts, repos, processors, hooks)
}

// CacheExternalRepoLists fetches and caches lists defined by an external repository.
func CacheExternalRepoLists(cacheDir, repoURL, branch string) {
	storageDir, err := storage.EnsureRepository(cacheDir, repoURL, "", branch, nil)
	if err != nil {
		return
	}
	cacheExternalRepoLists(gitmsg.Workspace{}, storageDir, repoURL, "")
}

// Processors returns the commit processors for the social extension.
func Processors() []fetch.CommitProcessor {
	return []fetch.CommitProcessor{processSocialCommit}
}

// BackfillSpec tells the post-fetch backfill which table holds social items.
func BackfillSpec() fetch.ExtBackfillSpec {
	return fetch.ExtBackfillSpec{Extension: "social", ItemsTable: "social_items"}
}

// Hooks returns the post-fetch hooks for the social extension.
func Hooks() []fetch.PostFetchHook {
	return []fetch.PostFetchHook{checkIfRepoFollowsWorkspace, cacheExternalRepoLists}
}

// processSocialCommit handles social-specific commit processing.
func processSocialCommit(gc git.Commit, msg *protocol.Message, repoURL, branch string) {
	if msg != nil && msg.Header.Ext == "social" {
		_ = InsertSocialItem(buildSocialItem(gc, msg, repoURL, branch))

		for _, ref := range msg.References {
			if vi := createVirtualSocialItem(ref, repoURL, branch); vi != nil {
				if err := InsertSocialItem(*vi); err != nil {
					log.Debug("insert virtual item failed", "ref", ref, "error", err)
				}
			}
		}
	} else {
		upgradeVirtualItem(gc, repoURL, branch)
	}
}

// parseSocialRefField parses an original or reply-to field with its repo and branch context.
func parseSocialRefField(fieldValue, repoURL, branch string) (refRepoURL, refHash, refBranch string) {
	if fieldValue == "" {
		return "", "", ""
	}
	// A reference to this repository names its commit by hash, whatever text follows the @ (resolve.RefTarget).
	if hash := resolve.RefTarget(fieldValue, repoURL); hash != "" {
		_, value, _ := strings.Cut(fieldValue, "#commit:")
		_, address, _ := strings.Cut(value, "@")
		return protocol.NormalizeURL(repoURL), hash, cmp.Or(address, branch)
	}
	parsed := protocol.ParseRef(protocol.NormalizeRefWithContext(fieldValue, repoURL, branch))
	if parsed.Value == "" {
		return "", "", ""
	}
	refBranch = parsed.Branch
	if refBranch == "" {
		refBranch = branch
	}
	return parsed.Repository, parsed.Value, refBranch
}

// syncListToCache persists a list and its repositories to the cache database.
func syncListToCache(ws gitmsg.Workspace, list List) {
	workdir := ws.Dir
	repos := make([]cache.ListRepository, 0, len(list.Repositories))
	for _, repoRef := range list.Repositories {
		id := protocol.ParseRepositoryID(repoRef)
		repos = append(repos, cache.ListRepository{
			ListID:  list.ID,
			RepoURL: id.Repository,
			Branch:  id.Branch,
			AddedAt: time.Now(),
		})
	}

	if err := cache.InsertList(cache.CachedList{
		ID:           list.ID,
		Name:         list.Name,
		Version:      list.Version,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
		Workdir:      workdir,
		Repositories: repos,
	}); err != nil {
		log.Warn("insert list to cache failed", "list", list.ID, "error", err)
	}
}

// checkIfRepoFollowsWorkspace detects if a remote repo has the workspace in its lists.
func checkIfRepoFollowsWorkspace(ws gitmsg.Workspace, storageDir, repoURL, _ string) {
	workspaceURL := ws.RepoURL
	if workspaceURL == "" {
		return
	}

	lists, err := gitmsg.EnumerateLists(storageDir, socialExtension)
	if err != nil || len(lists) == 0 {
		return
	}

	for _, listName := range lists {
		data, err := gitmsg.ReadList(storageDir, socialExtension, listName)
		if err != nil || data == nil {
			continue
		}

		for _, repoRef := range data.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			if id.Repository == workspaceURL {
				followedAt, commitHash, found := gitmsg.FindListAdditionTime(storageDir, socialExtension, listName, workspaceURL)
				if !found {
					followedAt = time.Now()
				}
				if err := insertFollower(ws, repoURL, listName, commitHash, followedAt); err != nil {
					log.Debug("insert follower failed", "repo", repoURL, "workspace", workspaceURL, "error", err)
				}
				return
			}
		}
	}
}

// cacheExternalRepoLists stores lists defined by an external repository in the cache.
func cacheExternalRepoLists(_ gitmsg.Workspace, storageDir, repoURL, _ string) {
	lists, err := gitmsg.EnumerateLists(storageDir, socialExtension)
	if err != nil || len(lists) == 0 {
		return
	}

	for _, listName := range lists {
		data, err := gitmsg.ReadList(storageDir, socialExtension, listName)
		if err != nil || data == nil {
			continue
		}

		ref := "refs/gitmsg/" + socialExtension + "/lists/" + listName
		commitHash, _ := git.ReadRef(storageDir, ref)

		repos := make([]cache.ListRepository, 0, len(data.Repositories))
		for _, repoRef := range data.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			repos = append(repos, cache.ListRepository{
				ListID:  data.ID,
				RepoURL: id.Repository,
				Branch:  id.Branch,
			})
		}

		if err := cache.InsertExternalRepoList(cache.ExternalRepoList{
			RepoURL:      repoURL,
			ListID:       data.ID,
			Name:         data.Name,
			Version:      data.Version,
			CommitHash:   commitHash,
			CachedAt:     time.Now(),
			Repositories: repos,
		}); err != nil {
			log.Debug("cache external repo list failed", "repo", repoURL, "list", data.ID, "error", err)
		}
	}
}
