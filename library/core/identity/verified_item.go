// verified_item.go - The marks of an item for the version that shows, from the bindings of the keys of its versions
package identity

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// ItemMarks holds the email that each mark of an item covers: the author, the editor of the latest edit and the adopter of a copy; "" is no mark.
type ItemMarks struct {
	Author  string
	Editor  string
	Adopter string
}

// VerifiedItem returns the marks of one item by resolve.Marks.
func VerifiedItem(item protocol.CommitKey) ItemMarks {
	return VerifiedItemBatch([]protocol.CommitKey{item})[item]
}

// AuthorMarkWithNoEditor returns the author mark for a view that does not show the editor: none when another person with a mark edited the item.
func AuthorMarkWithNoEditor(m ItemMarks) string {
	if m.Editor != "" {
		return ""
	}
	return m.Author
}

// VerifiedItemBatch returns the marks of each item by resolve.Marks, from its first version, its latest same-repository edit and the bound emails of their keys, with one statement for each repository; an item with no row, or whose latest edit has no row, has no marks.
func VerifiedItemBatch(items []protocol.CommitKey) map[protocol.CommitKey]ItemMarks {
	out := make(map[protocol.CommitKey]ItemMarks, len(items))
	byRepo := make(map[protocol.RepoID][]string)
	for _, item := range items {
		if item.RepoURL != "" && item.Hash != "" {
			byRepo[item.RepoURL] = append(byRepo[item.RepoURL], item.Hash)
		}
	}
	for repoURL, hashes := range byRepo {
		marks, err := repoMarks(repoURL, hashes)
		if err != nil {
			log.Warn("read the marks of items", "repo", repoURL, "error", err)
			continue
		}
		for hash, m := range marks {
			out[protocol.CommitKey{RepoURL: repoURL, Hash: hash}] = m
		}
	}
	return out
}

// boundEmails returns the SQL expression of the emails, one on each line, of the positive bindings of the signer key column, none for a forge key, and its arguments.
func boundEmails(column string) (string, []any) {
	dnsFilter, dnsArgs := dnsSourceFilter()
	dnsFilter = strings.Replace(dnsFilter, " AND source", " AND b.source", 1)
	return `COALESCE((SELECT group_concat(b.email, char(10)) FROM core_verified_bindings b
		WHERE b.verified = 1 AND ` + column + ` != '' AND NOT ` + forgeKeyMatch(column) + `
		  AND (` + column + ` = b.key_fingerprint
		       OR (length(b.key_fingerprint) >= 16 AND ` + column + ` LIKE '%' || b.key_fingerprint)
		       OR (length(` + column + `) >= 16 AND b.key_fingerprint LIKE '%' || ` + column + `))` + dnsFilter + `), '')`, dnsArgs
}

// repoMarks reads the first version and the latest edit of the items of one repository in one statement and gives each its marks.
func repoMarks(repoURL protocol.RepoID, hashes []string) (map[string]ItemMarks, error) {
	firstBound, firstArgs := boundEmails("c.signer_key")
	editBound, editArgs := boundEmails("e.signer_key")
	args := append(append(append([]any{}, firstArgs...), editArgs...), repoURL)
	for _, h := range hashes {
		args = append(args, h)
	}
	query := `SELECT c.hash, c.author_name, c.author_email, c.message, ` + firstBound + `, COALESCE(c.resolved_edit_hash, ''),
		       COALESCE(e.hash, ''), COALESCE(e.author_name, ''), COALESCE(e.author_email, ''), COALESCE(e.message, ''), ` + editBound + `
		FROM core_commits c
		LEFT JOIN core_commits e ON e.repo_url = c.resolved_edit_repo_url AND e.hash = c.resolved_edit_hash AND e.branch = c.resolved_edit_branch
		WHERE c.repo_url = ? AND c.hash IN (?` + strings.Repeat(",?", len(hashes)-1) + `)
		  AND c.rowid = (SELECT c2.rowid FROM core_commits c2 WHERE c2.repo_url = c.repo_url AND c2.hash = c.hash ORDER BY ` + cache.LiveFirstOrder("c2") + `, c2.branch LIMIT 1)`
	return cache.QueryLocked(func(db *sql.DB) (map[string]ItemMarks, error) {
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("query the versions of items: %w", err)
		}
		defer rows.Close()
		out := make(map[string]ItemMarks)
		for rows.Next() {
			var first, edit cache.Commit
			var resolvedEdit, firstEmails, editEmails string
			if err := rows.Scan(&first.Hash, &first.AuthorName, &first.AuthorEmail, &first.Message, &firstEmails, &resolvedEdit,
				&edit.Hash, &edit.AuthorName, &edit.AuthorEmail, &edit.Message, &editEmails); err != nil {
				return nil, fmt.Errorf("scan the versions of an item: %w", err)
			}
			// An edit with no row can show a text that no mark covers.
			if resolvedEdit != "" && edit.Hash == "" {
				out[first.Hash] = ItemMarks{}
				continue
			}
			out[first.Hash] = itemMarks(first, edit, map[string]string{
				first.Hash: attestedEmail(firstEmails, first.AuthorEmail),
				edit.Hash:  attestedEmail(editEmails, edit.AuthorEmail),
			})
		}
		return out, rows.Err()
	})
}

// attestedEmail returns the bound email, of the emails on each line, that is the git author email of the commit, else "".
func attestedEmail(bound, gitEmail string) string {
	for _, email := range strings.Split(bound, "\n") {
		if email != "" && resolve.SamePerson(email, gitEmail) {
			return email
		}
	}
	return ""
}

// itemMarks returns the marks of an item by resolve.Marks from its first version, its latest edit (no hash for none) and the attested email of each.
func itemMarks(first, edit cache.Commit, attested map[string]string) ItemMarks {
	firstEntry := cache.CommitEntry(first)
	shown := firstEntry
	if edit.Hash != "" {
		shown = cache.CommitEntry(edit)
	}
	author, editor, adopter := resolve.Marks(firstEntry, shown, func(hash string) string { return attested[hash] })
	var m ItemMarks
	if author {
		m.Author = resolve.DisplayAuthor(firstEntry).Email
	}
	if editor {
		m.Editor = shown.Email
	}
	if adopter {
		m.Adopter = firstEntry.Email
	}
	return m
}
