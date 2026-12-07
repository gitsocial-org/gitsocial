// history.go - Message edit history retrieval and formatting
package gitmsg

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

type MessageVersion struct {
	ID          string
	CommitHash  string
	Branch      string
	RepoURL     protocol.RepoID
	AuthorName  string
	AuthorEmail string
	Timestamp   time.Time
	Extension   string
	Type        string
	Content     string
	EditOf      string
	IsRetracted bool
	IsProposal  bool              // an edit of another repository than that of the item
	Labels      []string          // parsed from the GitMsg `labels` header field
	Fields      map[string]string // all parsed GitMsg header fields (state, assignees, etc.)
}

// historyColumns are the columns of a core_commits row that a version of the history reads.
const historyColumns = `SELECT c.repo_url, c.hash, c.branch, c.author_name, c.author_email, c.message, c.timestamp, c.edits FROM core_commits c `

// GetHistory returns the versions of a message from the latest to the original, each with the fixed fields of the original.
func GetHistory(ref string, workspaceURL protocol.RepoID) ([]MessageVersion, error) {
	parsed := protocol.ParseRef(ref)
	if parsed.Value == "" {
		return nil, nil
	}
	repoURL := parsed.Repository
	if repoURL == "" {
		repoURL = workspaceURL
	}
	canonical, err := cache.ResolveToCanonical(protocol.CommitKey{RepoURL: repoURL, Hash: parsed.Value})
	if err != nil {
		return nil, err
	}
	edits, err := cache.GetVersionHistory(canonical)
	if err != nil {
		return nil, err
	}
	return cache.QueryLocked(func(db *sql.DB) ([]MessageVersion, error) {
		var versions []MessageVersion
		for _, e := range edits {
			v, err := readHistoryVersion(db, historyColumns+`WHERE c.repo_url = ? AND c.hash = ? AND c.branch = ?`, e.EditRepoURL, e.EditHash, e.EditBranch)
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil {
				return nil, err
			}
			v.IsProposal = v.RepoURL != canonical.RepoURL
			versions = append(versions, v)
		}
		original, err := readHistoryVersion(db, historyColumns+`WHERE c.repo_url = ? AND c.hash = ?
			ORDER BY `+cache.LiveFirstOrder("c")+`, c.branch LIMIT 1`, canonical.RepoURL, canonical.Hash)
		if err == sql.ErrNoRows {
			return versions, nil
		}
		if err != nil {
			return nil, err
		}
		versions = append(versions, original)
		for i := range versions {
			versions[i].Fields = resolve.Fields(original.Fields, versions[i].Fields)
			versions[i].Type = original.Type
		}
		return versions, nil
	})
}

// readHistoryVersion reads one row of historyColumns into a version, with the branch of the row.
func readHistoryVersion(db *sql.DB, query string, args ...any) (MessageVersion, error) {
	var repoURL protocol.RepoID
	var hash, rowBranch, authorName, authorEmail, message, timestamp string
	var edits sql.NullString
	if err := db.QueryRow(query, args...).Scan(&repoURL, &hash, &rowBranch, &authorName, &authorEmail, &message, &timestamp, &edits); err != nil {
		return MessageVersion{}, err
	}
	ts, _ := time.Parse(time.RFC3339, timestamp) // zero-time fallback acceptable for display
	v := MessageVersion{
		ID:          protocol.CreateRef(protocol.RefTypeCommit, hash, repoURL, rowBranch),
		CommitHash:  hash,
		Branch:      rowBranch,
		RepoURL:     repoURL,
		AuthorName:  authorName,
		AuthorEmail: authorEmail,
		Timestamp:   ts,
		Content:     protocol.ExtractCleanContent(message),
		EditOf:      edits.String,
	}
	if msg := protocol.ParseMessage(message); msg != nil {
		v.Extension = msg.Header.Ext
		v.Fields = msg.Header.Fields
		v.Type = msg.Header.Fields["type"]
		v.IsRetracted = msg.Header.Fields["retracted"] == "true"
		if labels := resolve.Labels(msg.Header.Fields["labels"]); len(labels) > 0 {
			v.Labels = labels
		}
	}
	return v, nil
}

// FormatHistory formats version history for display; a proposal has no number and its full reference.
func FormatHistory(versions []MessageVersion) string {
	if len(versions) == 0 {
		return "No versions found."
	}
	number := -1
	for _, v := range versions {
		if !v.IsProposal {
			number++
		}
	}
	latest := true
	var parts []string
	for i, v := range versions {
		commitID := v.CommitHash
		if len(commitID) > 12 {
			commitID = commitID[:12]
		}
		when := v.Timestamp.Local().Format("Jan 2, 2006 15:04 MST")
		var header string
		if v.IsProposal {
			header = fmt.Sprintf("Proposal - %s - %s", protocol.CreateRef(protocol.RefTypeCommit, commitID, v.RepoURL, v.Branch), when)
		} else {
			label := fmt.Sprintf("v%d", number)
			if latest {
				label = "latest"
			} else if i == len(versions)-1 && v.EditOf == "" {
				label = "original"
			}
			header = fmt.Sprintf("Version %d (%s) - #commit:%s@%s - %s", number, label, commitID, v.Branch, when)
			latest, number = false, number-1
		}
		if v.IsRetracted {
			parts = append(parts, header+"\n  [deleted]")
		} else {
			content := strings.TrimSpace(v.Content)
			indented := "  " + strings.ReplaceAll(content, "\n", "\n  ")
			parts = append(parts, header+"\n"+indented)
		}
	}
	return strings.Join(parts, "\n\n")
}
