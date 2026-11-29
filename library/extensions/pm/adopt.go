// adopt.go - Adopting a registered fork's issue as a workspace copy (GITMSG.md 1.5)
package pm

import (
	"database/sql"
	"slices"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// AdoptIssue adopts a registered fork's issue as a workspace copy without changing it; an issue adopted before returns its copy.
func AdoptIssue(ws gitmsg.Workspace, issueRef string) Result[Issue] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := pmItemByRef(ws, issueRef, "", true)
	if err != nil {
		return result.Err[Issue]("NOT_FOUND", notFoundMessage("issue", issueRef, err))
	}
	if existing.RepoURL == repoURL {
		return result.Err[Issue]("NOT_FOREIGN", "the issue is already in this repository")
	}
	if copied := findAdoptedCopy(gitmsg.ReadWorkspace(workdir), rowKeyOf(*existing).CommitKey); copied != nil {
		return result.Ok(PMItemToIssue(*copied))
	}
	if !IsRegisteredFork(ws, existing.RepoURL) {
		return result.Err[Issue]("NOT_A_FORK", "only a registered fork's issue can be adopted: add the fork with gitsocial fork add")
	}
	return UpdateIssue(ws, issueRef, UpdateIssueOptions{})
}

// adoptedCopies returns the workspace's issues that adopt another repository's issue.
func adoptedCopies(ws gitmsg.Workspace) ([]PMItem, error) {
	workspaceURL := ws.RepoURL
	return cache.QueryLocked(func(db *sql.DB) ([]PMItem, error) {
		rows, err := db.Query(baseSelectFromView+`
			WHERE v.repo_url = ? AND v.type = ? AND v.raw_message LIKE ? ESCAPE '\'
			  AND NOT v.is_edit_commit AND NOT v.is_retracted`,
			workspaceURL, string(ItemTypeIssue), "%"+cache.EscapeLike(`adopts="`)+"%")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []PMItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			if item.Adopts != "" {
				out = append(out, *item)
			}
		}
		return out, rows.Err()
	})
}

// adoptedKey names an adopted original by repository identity and short hash, the form a copy's adopts ref and a cache row compare in.
func adoptedKey(original protocol.CommitKey) protocol.CommitKey {
	return protocol.CommitKey{RepoURL: protocol.NormalizeURL(original.RepoURL), Hash: original.Hash[:min(len(original.Hash), 12)]}
}

// adoptedOriginals returns the key of every original the workspace has adopted.
func adoptedOriginals(ws gitmsg.Workspace) map[protocol.CommitKey]bool {
	copies, err := adoptedCopies(ws)
	if err != nil {
		return nil
	}
	out := make(map[protocol.CommitKey]bool, len(copies))
	for _, c := range copies {
		if ref := protocol.ParseRef(c.Adopts); ref.Type == protocol.RefTypeCommit && ref.Value != "" {
			out[adoptedKey(protocol.CommitKey{RepoURL: ref.Repository, Hash: ref.Value})] = true
		}
	}
	return out
}

// findAdoptedCopy returns the workspace copy adopting the given original, or nil.
func findAdoptedCopy(ws gitmsg.Workspace, original protocol.CommitKey) *PMItem {
	copies, err := adoptedCopies(ws)
	if err != nil {
		return nil
	}
	want := adoptedKey(original)
	for i := range copies {
		ref := protocol.ParseRef(copies[i].Adopts)
		if ref.Type == protocol.RefTypeCommit && adoptedKey(protocol.CommitKey{RepoURL: ref.Repository, Hash: ref.Value}) == want {
			return &copies[i]
		}
	}
	return nil
}

// IsRegisteredFork reports whether the workspace registers the repository as a fork, whose issues a change adopts.
func IsRegisteredFork(ws gitmsg.Workspace, repoURL string) bool {
	workdir := ws.Dir
	return slices.Contains(gitmsg.GetForks(workdir), protocol.NormalizeURL(repoURL))
}

// adoptedRefSection snapshots the adopted original's author and content for the copy's GitMsg-Ref trailer.
func adoptedRefSection(existing *PMItem, subject, body, forkRef string) protocol.Ref {
	content := subject
	if body != "" {
		content += "\n\n" + body
	}
	return protocol.Ref{
		Ext:      "pm",
		Author:   existing.AuthorName,
		Email:    existing.AuthorEmail,
		Time:     existing.Timestamp.Format(time.RFC3339),
		Ref:      forkRef,
		V:        "0.1.0",
		Fields:   map[string]string{"type": string(ItemTypeIssue)},
		Metadata: protocol.QuoteContent(content),
	}
}

// adoptedAuthor reads the adopted original's author and time from the copy's GitMsg-Ref trailer.
func adoptedAuthor(adopts string, refs []protocol.Ref) (*resolve.Author, time.Time) {
	for _, ref := range refs {
		if ref.Ref != adopts {
			continue
		}
		t, _ := time.Parse(time.RFC3339, ref.Time)
		return &resolve.Author{Name: ref.Author, Email: ref.Email}, t
	}
	return nil, time.Time{}
}
