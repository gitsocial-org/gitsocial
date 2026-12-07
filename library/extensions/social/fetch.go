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
	OnProgress       func(repoURL protocol.RepoID, processed, total int)
}

// Fetch retrieves updates from all subscribed repositories and syncs to cache, and returns the workspace value after the state refs of the origin.
func Fetch(ws gitmsg.Workspace, cacheDir string, opts *FetchOptions) (gitmsg.Workspace, fetch.Result) {
	if opts == nil {
		opts = &FetchOptions{}
	}

	result := GetLists(ws)
	if !result.Success {
		return ws, failureWithDetails[fetch.Stats](result.Error.Code, result.Error.Message, result.Error.Details)
	}

	syncListsToCache(ws, result.Data)
	var repos []fetch.RepoInfo
	for _, list := range result.Data {
		if opts.ListID != "" && list.ID != opts.ListID {
			continue
		}
		for _, repoRef := range list.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			if id.Repository == "" {
				continue
			}
			repos = append(repos, fetch.RepoInfo{
				URL:     id.Repository,
				Address: MemberAddress(repoRef),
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

// MemberAddress returns the address of a list member ref: its URL part as the member stores it.
func MemberAddress(member string) protocol.Address {
	address, _, _ := strings.Cut(member, "#branch:")
	return protocol.Address(strings.TrimSpace(address))
}

// RepositoryAddress returns the stored address of an identity: the origin of the workspace, a registered fork, a git remote, a list member, else the fallback of a repository with no stored address.
func RepositoryAddress(ws gitmsg.Workspace, identity protocol.RepoID) protocol.Address {
	if identity == ws.RepoURL && ws.Address != "" {
		return ws.Address
	}
	if address, ok := fetch.ForkAddress(ws.ForkAddresses, identity); ok {
		return address
	}
	if remotes, err := git.ListRemotes(ws.Dir); err == nil {
		for _, remote := range remotes {
			if protocol.NormalizeURL(remote.URL) == identity {
				return protocol.Address(remote.URL)
			}
		}
	}
	if lists := GetLists(ws); lists.Success {
		for _, list := range lists.Data {
			for _, repoRef := range list.Repositories {
				if protocol.ParseRepositoryID(repoRef).Repository == identity {
					return MemberAddress(repoRef)
				}
			}
		}
	}
	return protocol.AddressOfIdentity(identity)
}

// CacheExternalRepoLists fetches and caches lists defined by an external repository, from its address and keyed by the identity of the address; a repository that is a workspace of the cache is read from its clone.
func CacheExternalRepoLists(ws gitmsg.Workspace, cacheDir string, address protocol.Address, branch string) {
	repoURL := protocol.IdentityOf(address)
	if cloneDir := fetch.WorkspaceClone(ws, repoURL); cloneDir != "" {
		storeExternalRepoLists(cloneDir, repoURL, ws.Now)
		return
	}
	storageDir, err := storage.EnsureRepository(cacheDir, repoURL, address, branch, nil)
	if err != nil {
		return
	}
	storeExternalRepoLists(storageDir, repoURL, ws.Now)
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
func processSocialCommit(gc git.Commit, msg *protocol.Message, repoURL protocol.RepoID, branch string) {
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

// parseSocialRefField parses an original or reply-to field of a message of repoURL on branch: the key of resolve.RefKey with branch as the hint of a reference that has none, else none.
func parseSocialRefField(fieldValue string, repoURL protocol.RepoID, branch string) protocol.ResolvedRef {
	key, ok := resolve.RefKey(fieldValue, repoURL)
	if !ok {
		return protocol.ResolvedRef{}
	}
	key.Branch = cmp.Or(key.Branch, branch)
	return key
}

// SyncWorkspaceLists stores the lists of the workspace in the cache when a list ref moved since the last store of its common git directory; with no move it runs one git process.
func SyncWorkspaceLists(ws gitmsg.Workspace) {
	out, err := git.ExecGit(ws.Dir, []string{"for-each-ref", "--format=%(refname) %(objectname)", "refs/gitmsg/" + socialExtension + "/lists/"})
	if err != nil {
		log.Debug("list the list refs", "error", err)
		return
	}
	key := "lists:" + ws.CommonDir
	if stored, err := cache.GetSyncTip(key); err == nil && stored == out.Stdout {
		return
	}
	result := GetLists(ws)
	if !result.Success || !syncListsToCache(ws, result.Data) {
		return
	}
	if err := cache.SetSyncTip(key, out.Stdout); err != nil {
		log.Debug("store the tip of the list refs", "error", err)
	}
}

// syncListsToCache stores the lists of the refs as all the lists of the workspace in the cache, keyed by the common git directory, so a deleted list leaves the cache; it reports whether the store worked.
func syncListsToCache(ws gitmsg.Workspace, lists []List) bool {
	cached := make([]cache.CachedList, 0, len(lists))
	for _, list := range lists {
		repos := make([]cache.ListRepository, 0, len(list.Repositories))
		for _, repoRef := range list.Repositories {
			id := protocol.ParseRepositoryID(repoRef)
			repos = append(repos, cache.ListRepository{ListID: list.ID, RepoURL: id.Repository, Branch: id.Branch, AddedAt: ws.Now})
		}
		cached = append(cached, cache.CachedList{ID: list.ID, Name: list.Name, Version: list.Version, CreatedAt: ws.Now, UpdatedAt: ws.Now, Repositories: repos})
	}
	if err := cache.ReplaceLists(ws.CommonDir, cached); err != nil {
		log.Warn("store the lists in the cache", "error", err)
		return false
	}
	return true
}

// checkIfRepoFollowsWorkspace detects if a remote repo has the workspace in its lists.
func checkIfRepoFollowsWorkspace(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, _ string) {
	if ws.RepoURL == "" {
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
			if id.Repository == ws.RepoURL {
				followedAt, commitHash, found := gitmsg.FindListAdditionTime(storageDir, socialExtension, listName, ws.RepoURL)
				if !found {
					followedAt = ws.Now
				}
				if err := insertFollower(ws, protocol.CommitKey{RepoURL: repoURL, Hash: commitHash}, listName, followedAt); err != nil {
					log.Debug("insert follower failed", "repo", repoURL, "workspace", ws.RepoURL, "error", err)
				}
				return
			}
		}
	}
}

// cacheExternalRepoLists stores lists defined by an external repository in the cache, at the time of the fetch.
func cacheExternalRepoLists(ws gitmsg.Workspace, storageDir string, repoURL protocol.RepoID, _ string) {
	storeExternalRepoLists(storageDir, repoURL, ws.Now)
}

// storeExternalRepoLists stores lists defined by the repository in storageDir in the cache, with cachedAt as their time.
func storeExternalRepoLists(storageDir string, repoURL protocol.RepoID, cachedAt time.Time) {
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
			CachedAt:     cachedAt,
			Repositories: repos,
		}); err != nil {
			log.Debug("cache external repo list failed", "repo", repoURL, "list", data.ID, "error", err)
		}
	}
}
