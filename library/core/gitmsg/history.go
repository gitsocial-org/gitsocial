// history.go - Message edit history retrieval and formatting
package gitmsg

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

type MessageVersion struct {
	ID          string
	CommitHash  string
	Branch      string
	RepoURL     string
	AuthorName  string
	AuthorEmail string
	Timestamp   time.Time
	Extension   string
	Type        string
	Content     string
	EditOf      string
	IsRetracted bool
	Labels      []string          // parsed from the GitMsg `labels` header field
	Fields      map[string]string // all parsed GitMsg header fields (state, assignees, etc.)
}

// historyColumns are the columns of a core_commits row that a version of the history reads.
const historyColumns = `SELECT c.repo_url, c.hash, c.branch, c.author_name, c.author_email, c.message, c.timestamp, c.edits FROM core_commits c `

// GetHistory returns the versions of a message from the latest to the original, each with the fixed fields of the original.
func GetHistory(ref string, workspaceURL string) ([]MessageVersion, error) {
	parsed := protocol.ParseRef(ref)
	if parsed.Value == "" {
		return nil, nil
	}
	repoURL := parsed.Repository
	if repoURL == "" {
		repoURL = workspaceURL
	}
	branch := parsed.Branch
	canonicalRepoURL, canonicalHash, canonicalBranch, err := cache.ResolveToCanonical(repoURL, parsed.Value, branch)
	if err != nil {
		return nil, err
	}
	edits, err := cache.GetVersionHistory(canonicalRepoURL, canonicalHash, canonicalBranch)
	if err != nil {
		return nil, err
	}
	return cache.QueryLocked(func(db *sql.DB) ([]MessageVersion, error) {
		var versions []MessageVersion
		for _, e := range edits {
			v, err := readHistoryVersion(db, branch, historyColumns+`WHERE c.repo_url = ? AND c.hash = ? AND c.branch = ?`, e.EditRepoURL, e.EditHash, e.EditBranch)
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil {
				return nil, err
			}
			versions = append(versions, v)
		}
		original, err := readHistoryVersion(db, branch, historyColumns+`WHERE c.repo_url = ? AND c.hash = ?
			ORDER BY `+cache.LiveFirstOrder("c")+`, c.branch = ? DESC, c.branch LIMIT 1`, canonicalRepoURL, canonicalHash, canonicalBranch)
		if err == sql.ErrNoRows {
			return versions, nil
		}
		if err != nil {
			return nil, err
		}
		versions = append(versions, original)
		for i := range versions {
			applyFixedFields(&versions[i], original)
		}
		return versions, nil
	})
}

// applyFixedFields gives a version the fixed fields and the type of the original.
func applyFixedFields(v *MessageVersion, original MessageVersion) {
	if v.Fields == nil {
		v.Fields = map[string]string{}
	}
	for _, key := range protocol.FixedFields {
		if value, ok := original.Fields[key]; ok {
			v.Fields[key] = value
		} else {
			delete(v.Fields, key)
		}
	}
	v.Type = original.Type
}

// readHistoryVersion reads one row of historyColumns into a version; a row with no branch takes the branch of the reference.
func readHistoryVersion(db *sql.DB, branch, query string, args ...any) (MessageVersion, error) {
	var repoURL, hash, rowBranch, authorName, authorEmail, message, timestamp string
	var edits sql.NullString
	if err := db.QueryRow(query, args...).Scan(&repoURL, &hash, &rowBranch, &authorName, &authorEmail, &message, &timestamp, &edits); err != nil {
		return MessageVersion{}, err
	}
	if rowBranch == "" {
		rowBranch = branch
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
		for _, label := range strings.Split(msg.Header.Fields["labels"], ",") {
			if label = strings.TrimSpace(label); label != "" {
				v.Labels = append(v.Labels, label)
			}
		}
	}
	return v, nil
}

// FormatHistory formats version history for display.
func FormatHistory(versions []MessageVersion) string {
	if len(versions) == 0 {
		return "No versions found."
	}

	var parts []string
	for i, v := range versions {
		var label string
		if i == 0 {
			label = "latest"
		} else if i == len(versions)-1 && v.EditOf == "" {
			label = "original"
		} else {
			label = fmt.Sprintf("v%d", len(versions)-i-1)
		}

		commitID := v.CommitHash
		if len(commitID) > 12 {
			commitID = commitID[:12]
		}
		ref := fmt.Sprintf("#commit:%s@%s", commitID, v.Branch)
		header := fmt.Sprintf("Version %d (%s) - %s - %s", len(versions)-i-1, label, ref, v.Timestamp.Local().Format("Jan 2, 2006 15:04 MST"))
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
