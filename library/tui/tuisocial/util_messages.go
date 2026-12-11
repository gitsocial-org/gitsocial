// util_messages.go - Social extension message types for async operations
package tuisocial

import (
	"time"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// threadLoadedMsg is sent when thread data is loaded
type threadLoadedMsg struct {
	Workspace gitmsg.Workspace // the value of the load
	Posts     []social.Post
	Err       error
	Refresh   bool // a reload of the shown thread, which keeps the selected post
}

// repositoryLoadedMsg is sent when repository posts are loaded
type repositoryLoadedMsg struct {
	Workspace gitmsg.Workspace // the value of the load, for the nested items of its cards
	Posts     []social.Post
	HasMore   bool
	Append    bool
	Total     int
	Err       error
	// the state of a repository that is not the workspace, which each first page reads again
	LastFetch time.Time
	Months    []string
	Lists     []social.List
	Followers map[protocol.RepoID]bool
	InList    bool
}

// repositoryCountLoadedMsg is sent when the repository total count finishes
// loading. Sent independently of repositoryLoadedMsg because COUNT(*) over
// huge repos (e.g. linux kernel) can take many seconds.
type repositoryCountLoadedMsg struct {
	Total int
}

// ListsLoadedMsg is sent when lists are loaded
type ListsLoadedMsg struct {
	Lists []social.List
	Err   error
}

// listPostsLoadedMsg is sent when posts from a list are loaded
type listPostsLoadedMsg struct {
	Workspace gitmsg.Workspace // the value of the load, for the nested items of its cards
	ListID    string
	List      *social.List
	Posts     []social.Post
	HasMore   bool
	Append    bool
	Total     int
	Err       error
}

// listCreatedMsg is sent when a list is created
type listCreatedMsg struct {
	List social.List
	Err  error
}

// listDeletedMsg is sent when a list is deleted
type listDeletedMsg struct {
	ListID string
	Err    error
}

// repoAddedMsg is sent when a repo is added to a list
type repoAddedMsg struct {
	ListID             string
	ListName           string
	RepoURL            string
	Err                error
	Exists             bool // the list has the repository already
	CredentialsRemoved bool
}

// repoRemovedMsg is sent when a repo is removed from a list
type repoRemovedMsg struct {
	ListID  string
	RepoURL string
	Err     error
}

// commentCreatedMsg is sent when a comment is created
type commentCreatedMsg struct {
	Workspace gitmsg.Workspace // the value of the write
	Post      social.Post
}

// retractStartedMsg is sent when retraction begins
type retractStartedMsg struct{}

// postRetractedMsg is sent when a post has been retracted
type postRetractedMsg struct {
	PostID string
	Err    error
}

// TimelineLoadedMsg is sent when timeline posts are loaded (initial or paginated)
type TimelineLoadedMsg struct {
	Workspace gitmsg.Workspace // the value of the load, for the nested items of its cards
	Posts     []social.Post
	HasMore   bool
	Append    bool
	Total     int // total timeline items (only set on initial load)
	Err       error
}

// TimelineCountLoadedMsg is sent when the timeline total count finishes
// loading. Sent independently of TimelineLoadedMsg to keep the page render
// off the COUNT path.
type TimelineCountLoadedMsg struct {
	Total int
}

// listPostsCountLoadedMsg is sent when a list's total count finishes loading.
// ListID lets the receiving view ignore counts for stale list selections.
type listPostsCountLoadedMsg struct {
	ListID string
	Total  int
}

// FetchCompletedMsg is sent when fetch completes
type FetchCompletedMsg struct {
	Stats fetch.Stats
	Err   error
	// Breakdown is the per-extension count of newly cached items this fetch
	// (keys: social, pm, review, release, memo, code), used for the summary toast.
	Breakdown map[string]int
	// Auto is true when the periodic auto-fetch timer started this fetch.
	Auto bool
	// Unread is the unread count after the delivery of this fetch.
	Unread int
}

// PushCompletedMsg carries one result per remote in push order, and Err names the failures.
type PushCompletedMsg struct {
	Results []client.Result
	Err     error
}

// repositoryFetchedMsg is sent when unfollowed repo posts are fetched
type repositoryFetchedMsg struct {
	Posts  int
	Months []string // Fetched months (e.g., ["2026-01", "2025-12"])
	Err    error
}

// RepoFetchedAfterAddMsg is sent when a newly added repo has been fetched
type RepoFetchedAfterAddMsg struct {
	RepoURL string
	Posts   int
	Err     error
}

// repoListsLoadedMsg is sent when lists are loaded from cache
type repoListsLoadedMsg struct {
	Lists []cache.ExternalRepoList
	Err   error
}

// branchesLoadedMsg is sent when the branches of a repository are read from the cache
type branchesLoadedMsg struct {
	URL         protocol.RepoID // the repository of the location, empty for the workspace
	IsWorkspace bool
	Branches    []cache.BranchSummary
	Default     string // the default branch of the workspace, empty for a remote
	Err         error
}

// codeLoadedMsg is sent when the code view has read a tree or a file of a branch
type codeLoadedMsg struct {
	Type    string // tree or blob
	Branch  string // the branch that was read, resolved when the location named none
	Entries []git.TreeEntry
	Content string
	Err     error
}

// tagsLoadedMsg is sent when the tags of a repository are read from its local clone
type tagsLoadedMsg struct {
	URL      protocol.RepoID // the repository of the location, empty for the workspace
	Name     string
	RepoDir  string
	Tags     []tagRow
	Releases map[string]string // the release hash by tag or version name
	Err      error
}

// changesLoadedMsg is sent when the status of the working tree of the workspace has been read
type changesLoadedMsg struct {
	Entries []git.StatusEntry
	Err     error
}

// fileDiffLoadedMsg is sent when the diff of the selected file has been read; the staged diff comes first when both exist
type fileDiffLoadedMsg struct {
	Path  string
	Diffs []git.FileDiff
	Err   error
}

// indexChangedMsg is sent when a stage or an unstage has run
type indexChangedMsg struct {
	Err error
}

// commitCreatedMsg is sent when the commit form has run git commit
type commitCreatedMsg struct {
	Hash string
	Err  error
}
