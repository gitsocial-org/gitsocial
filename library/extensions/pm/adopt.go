// adopt.go - Adopting a registered fork's issue as a workspace copy (GITMSG.md 1.5)
package pm

import (
	"database/sql"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// AdoptIssue adopts a registered fork's issue as a workspace copy without changing it; an issue adopted before returns its copy.
func AdoptIssue(ws gitmsg.Workspace, issueRef string) Result[Issue] {
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, issueRef, string(ItemTypeIssue), true)
	if err != nil {
		return result.Err[Issue]("NOT_FOUND", notFoundMessage("issue", issueRef, err))
	}
	if existing.RepoURL == repoURL {
		return result.Err[Issue]("NOT_FOREIGN", "the issue is already in this repository")
	}
	if copied := findAdoptedCopy(ws, rowKeyOf(*existing).CommitKey); copied != nil {
		return result.Ok(PMItemToIssue(*copied))
	}
	if !gitmsg.IsWorkspaceOrFork(ws, existing.RepoURL) {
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

// shortKey is a commit key with its hash cut to 12 characters, the form in which a reference and a cache row compare.
func shortKey(key protocol.CommitKey) protocol.CommitKey {
	return protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash[:min(len(key.Hash), 12)]}
}

// adoptedOriginals returns the key of every original the workspace has adopted.
func adoptedOriginals(ws gitmsg.Workspace) map[protocol.CommitKey]bool {
	copies, err := adoptedCopies(ws)
	if err != nil {
		return nil
	}
	out := make(map[protocol.CommitKey]bool, len(copies))
	for _, c := range copies {
		if key, ok := resolve.RefKey(c.Adopts, c.RepoURL); ok {
			out[protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash}] = true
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
	want := shortKey(original)
	for i := range copies {
		if key, ok := resolve.RefKey(copies[i].Adopts, copies[i].RepoURL); ok && (protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash}) == want {
			return &copies[i]
		}
	}
	return nil
}

// adoptedRefSection snapshots the adopted original's author and content for the copy's GitMsg-Ref trailer.
func adoptedRefSection(existing *PMItem, subject, body, adopts string) protocol.Ref {
	content := subject
	if body != "" {
		content += "\n\n" + body
	}
	return protocol.Ref{
		Ext:      "pm",
		Author:   existing.AuthorName,
		Email:    existing.AuthorEmail,
		Time:     protocol.RefTime(existing.Timestamp),
		Ref:      adopts,
		V:        "0.1.0",
		Fields:   map[string]string{"type": string(ItemTypeIssue)},
		Metadata: protocol.QuoteContent(content),
	}
}

// adoptedAuthor reads the adopted original's author and time from the section that resolve.Adopted finds.
func adoptedAuthor(adopts string, refs []protocol.Ref) (*resolve.Author, time.Time) {
	ref, ok := resolve.Adopted(map[string]string{"adopts": adopts}, refs)
	if !ok {
		return nil, time.Time{}
	}
	var t time.Time
	if unix, ok := resolve.ParseTime(ref.Time); ok {
		t = time.Unix(unix, 0).UTC()
	}
	return &resolve.Author{Name: ref.Author, Email: ref.Email}, t
}
