// history.go - Message edit history retrieval and formatting
package gitmsg

import (
	"database/sql"
	"fmt"
	"slices"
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
	Number      int               `json:",omitempty"` // the number of a version from 1 for the first version; none for a proposal
	Label       string            // current, original, v<n> or proposal
	Labels      []string          // parsed from the GitMsg `labels` header field
	Fields      map[string]string // all parsed GitMsg header fields (state, assignees, etc.)
}

// historyColumns are the columns of a core_commits row that a version of the history reads.
const historyColumns = `SELECT c.repo_url, c.hash, c.branch, c.author_name, c.author_email, c.message, c.timestamp, c.edits FROM core_commits c `

// GetHistory returns the versions of a message from the latest to the original, each with the fixed fields of the original and its number and label.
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
			return numbered(versions), nil
		}
		if err != nil {
			return nil, err
		}
		versions = append(versions, original)
		for i := range versions {
			versions[i].Fields = resolve.Fields(original.Fields, versions[i].Fields)
			versions[i].Type = original.Type
		}
		return numbered(versions), nil
	})
}

// numbered returns a copy of a history from the latest row with the number and the label of VersionLabel on each row.
func numbered(versions []MessageVersion) []MessageVersion {
	proposal := make([]bool, len(versions))
	for i, v := range versions {
		proposal[i] = v.IsProposal
	}
	out := slices.Clone(versions)
	for i := range out {
		out[i].Number, out[i].Label = VersionLabel(i, proposal, out[i].EditOf != "")
	}
	return out
}

// VersionLabel returns the number and the label of row index of a history from the latest row to the first version: a proposal has no number and the label proposal, and only the versions take a number, from 1.
func VersionLabel(index int, proposal []bool, hasEditOf bool) (int, string) {
	if proposal[index] {
		return 0, "proposal"
	}
	number := 0
	for _, other := range proposal[index:] {
		if !other {
			number++
		}
	}
	switch {
	case !slices.Contains(proposal[:index], false):
		return number, "current"
	case index == len(proposal)-1 && !hasEditOf:
		return number, "original"
	}
	return number, fmt.Sprintf("v%d", number)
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

// FormatHistory formats version history for display with the numbers of VersionLabel; a proposal has no number and its full reference.
func FormatHistory(versions []MessageVersion) string {
	if len(versions) == 0 {
		return "No versions found."
	}
	var parts []string
	for _, v := range numbered(versions) {
		commitID := v.CommitHash
		if len(commitID) > 12 {
			commitID = commitID[:12]
		}
		when := v.Timestamp.Local().Format("Jan 2, 2006 15:04 MST")
		header := fmt.Sprintf("Version %d (%s) - #commit:%s@%s - %s", v.Number, v.Label, commitID, v.Branch, when)
		if v.IsProposal {
			header = fmt.Sprintf("Proposal - %s - %s", protocol.CreateRef(protocol.RefTypeCommit, commitID, v.RepoURL, v.Branch), when)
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
