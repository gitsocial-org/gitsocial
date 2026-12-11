// list.go - List CRUD operations and repository management
package social

import (
	"regexp"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

var listIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

const socialExtension = "social"

// GetLists retrieves all social lists from the workspace.
func GetLists(ws gitmsg.Workspace) Result[[]List] {
	names, err := gitmsg.EnumerateLists(ws.Dir, socialExtension)
	if err != nil {
		return failureWithDetails[[]List]("GIT_ERROR", "enumerate lists", err)
	}

	lists := make([]List, 0, len(names))
	for _, name := range names {
		data, err := gitmsg.ReadList(ws.Dir, socialExtension, name)
		if err != nil || data == nil {
			continue
		}
		lists = append(lists, listDataToList(*data))
	}

	return success(lists)
}

// GetList retrieves a single list by its ID.
func GetList(ws gitmsg.Workspace, listID string) Result[*List] {
	data, err := gitmsg.ReadList(ws.Dir, socialExtension, listID)
	if err != nil {
		return failureWithDetails[*List]("GIT_ERROR", "read list", err)
	}

	if data == nil {
		return success[*List](nil)
	}

	list := listDataToList(*data)
	return success(&list)
}

// CreateList creates a new empty list with the given ID and name.
func CreateList(ws gitmsg.Workspace, listID, name string) Result[List] {
	if !listIDPattern.MatchString(listID) {
		return failure[List](result.InvalidArgument, "list ID must match [a-zA-Z0-9_-]{1,40}")
	}

	// The write path can reach a list whose ID differs only in case, on a file system that ignores case.
	existing, _ := gitmsg.ReadList(ws.Dir, socialExtension, listID)
	if existing != nil || gitmsg.ListMetaLive(ws.Dir, socialExtension, listID) {
		return failure[List]("LIST_EXISTS", "list '"+listID+"' already exists")
	}

	if name == "" {
		name = listID
	}

	data := gitmsg.ListData{
		Version:      "0.1.0",
		ID:           listID,
		Name:         name,
		Repositories: []string{},
	}

	if err := gitmsg.WriteList(ws.Dir, socialExtension, listID, data); err != nil {
		return failureWithDetails[List]("GIT_ERROR", "create list", err)
	}

	return success(listDataToList(data))
}

// DeleteList removes a list by its ID.
func DeleteList(ws gitmsg.Workspace, listID string) Result[struct{}] {
	existing, _ := gitmsg.ReadList(ws.Dir, socialExtension, listID)
	if existing == nil {
		return failure[struct{}]("LIST_NOT_FOUND", "list '"+listID+"' not found")
	}

	if err := gitmsg.DeleteList(ws.Dir, socialExtension, listID); err != nil {
		return failureWithDetails[struct{}]("GIT_ERROR", "delete list", err)
	}

	return success(struct{}{})
}

// AddRepositoryToList adds a repository to a list and returns the saved ref, and true when it removed user information; allBranches stores "*". A member of the identity that is stored with user information is written again without it, and an address with a # is refused.
func AddRepositoryToList(ws gitmsg.Workspace, listID, typed, branch string, allBranches bool) (Result[string], bool) {
	data, _ := gitmsg.ReadList(ws.Dir, socialExtension, listID)
	if data == nil {
		return failure[string]("LIST_NOT_FOUND", "list '"+listID+"' not found"), false
	}
	if strings.Contains(typed, "#") {
		return failure[string](result.InvalidArgument, "the address has a #: give the branch with --branch or --all-branches"), false
	}

	// The member ref keeps the address with no user information, the spelling git is handed; the cache keeps the identity.
	address, stripped := protocol.StripUserInformation(protocol.Address(strings.TrimSpace(typed)))
	identity := protocol.IdentityOf(address)
	if allBranches {
		branch = "*"
	} else if branch == "" {
		branch = git.GetRemoteDefaultBranch(ws.Dir, protocol.Address(strings.TrimSpace(typed)))
	}
	repoRef := string(address) + "#branch:" + branch

	// A clean member after an old one that the loop removed is the answer of a success.
	rewritten := false
	for _, repo := range data.Repositories {
		if protocol.ParseRepositoryID(repo).Repository != identity {
			continue
		}
		part, _, _ := strings.Cut(repo, "#branch:")
		clean, removed := protocol.StripUserInformation(protocol.Address(part))
		if !removed && rewritten {
			return success(repo), true
		}
		if !removed {
			return failure[string](CodeRepositoryExists, "repository already in the list: use --all-branches to follow every branch"), false
		}
		// A member stored with user information is written again without it, on its own branch.
		if err := gitmsg.RemoveListMember(ws.Dir, socialExtension, listID, repo); err != nil {
			return failureWithDetails[string]("GIT_ERROR", "update list", err), false
		}
		branch, stripped, rewritten = protocol.ParseRepositoryID(repo).Branch, true, true
		repoRef = string(clean) + "#branch:" + branch
	}

	if err := gitmsg.AddListMember(ws.Dir, socialExtension, listID, repoRef); err != nil {
		return failureWithDetails[string]("GIT_ERROR", "update list", err), false
	}

	// Sync to cache for immediate visibility
	if err := cache.AddRepositoryToList(ws.CommonDir, listID, identity, branch); err != nil {
		log.Warn("cache sync for list add failed", "list", listID, "repo", identity, "error", err)
	}

	return success(repoRef), stripped
}

// RemoveRepositoryFromList removes a repository from a list.
func RemoveRepositoryFromList(ws gitmsg.Workspace, listID, typed string) Result[struct{}] {
	data, _ := gitmsg.ReadList(ws.Dir, socialExtension, listID)
	if data == nil {
		return failure[struct{}]("LIST_NOT_FOUND", "list '"+listID+"' not found")
	}

	// Any spelling removes the member: both sides compare as identities, and a branch in the argument picks that member.
	target := protocol.ParseRepositoryID(typed)
	_, wantBranch, _ := strings.Cut(typed, "#branch:")
	var foundRef string
	for _, repo := range data.Repositories {
		member := protocol.ParseRepositoryID(repo)
		if member.Repository == target.Repository && (wantBranch == "" || member.Branch == wantBranch) {
			foundRef = repo
			break
		}
	}
	if foundRef == "" {
		return failure[struct{}](CodeRepositoryNotFound, "repository not in the list")
	}

	if err := gitmsg.RemoveListMember(ws.Dir, socialExtension, listID, foundRef); err != nil {
		return failureWithDetails[struct{}]("GIT_ERROR", "update list", err)
	}

	return success(struct{}{})
}

// listDataToList converts gitmsg.ListData to the social List type.
func listDataToList(data gitmsg.ListData) List {
	return List{
		ID:           data.ID,
		Name:         data.Name,
		Version:      data.Version,
		Repositories: data.Repositories,
	}
}
