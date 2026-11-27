// versions.go - Message versioning, edit tracking, and canonical resolution
package cache

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// sqlExecutor is the subset of *sql.DB / *sql.Tx that applyEditToCanonical
// uses, so the same implementation can be invoked from inside an in-flight
// transaction (insertCommitsTxn) or a top-level ExecLocked call.
type sqlExecutor interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
	Query(query string, args ...interface{}) (*sql.Rows, error)
	QueryRow(query string, args ...interface{}) *sql.Row
}

// csvLinkSpec describes a CSV column on an extension table that has a
// normalized linking-table sibling (e.g., pm_items.assignees → pm_assignees).
// applyEditToCanonical rebuilds the linking-table rows for the canonical
// after propagating the column from the edit's row.
type csvLinkSpec struct {
	col       string // column on the extension table (e.g. "assignees")
	linkTable string // linking table name (e.g. "pm_assignees")
	valueCol  string // value column on the linking table (e.g. "email")
}

// editableExtensionTables enumerates the per-extension column lists that
// applyEditToCanonical propagates from an edit's row to the canonical's row.
// Listed once here so the column inventory has a single source of truth.
var editableExtensionTables = []struct {
	table, cols string
	csvLinks    []csvLinkSpec
}{
	{
		table: "review_items",
		cols:  "state, draft, base, base_tip, head, head_tip, depends_on, closes, reviewers, review_state, suggestion, commit_ref, file, old_line, new_line, old_line_end, new_line_end",
		csvLinks: []csvLinkSpec{
			{col: "reviewers", linkTable: "review_reviewers", valueCol: "email"},
		},
	},
	{
		table: "pm_items",
		cols:  "state, assignees, due, start_date, end_date, milestone_repo_url, milestone_hash, milestone_branch, sprint_repo_url, sprint_hash, sprint_branch, parent_repo_url, parent_hash, parent_branch, root_repo_url, root_hash, root_branch",
		csvLinks: []csvLinkSpec{
			{col: "assignees", linkTable: "pm_assignees", valueCol: "email"},
		},
	},
	{
		table: "release_items",
		cols:  "tag, version, prerelease, artifacts, artifact_url, checksums, signed_by, sbom",
	},
}

// sameRepoEdits joins each same-repo edit of a canonical to its rows, aliased c, and to an optional join; the query takes the canonical's repository and hash.
func sameRepoEdits(join string) string {
	return `FROM core_commits_version v
	JOIN core_commits c ON c.repo_url = v.edit_repo_url AND c.hash = v.edit_hash ` + join + `
	WHERE v.canonical_repo_url = ? AND v.canonical_hash = ? AND v.edit_repo_url = v.canonical_repo_url`
}

// editVersion is a same-repo edit of a canonical on the live row of its hash.
type editVersion struct {
	repoURL, hash, branch, message string
	retracted                      bool
	unix                           int64
}

// unixTime returns the Unix seconds of an RFC 3339 timestamp of the cache, 0 when it does not parse.
func unixTime(timestamp string) int64 {
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// compareVersions orders two versions from the earlier to the later with resolve.LaterVersion.
func compareVersions(aTime int64, aHash string, bTime int64, bHash string) int {
	switch {
	case resolve.LaterVersion(aTime, aHash, bTime, bHash):
		return 1
	case resolve.LaterVersion(bTime, bHash, aTime, aHash):
		return -1
	}
	return 0
}

// editVersions returns the same-repo edits of a canonical that have a row in join, one per hash, from the earliest to the latest version.
func editVersions(tx sqlExecutor, canonicalRepoURL, canonicalHash, join string) ([]editVersion, error) {
	rows, err := tx.Query(`SELECT v.edit_repo_url, v.edit_hash, c.branch, c.message, v.is_retracted, c.timestamp `+
		sameRepoEdits(join)+` ORDER BY v.edit_hash, `+LiveFirstOrder("c")+`, c.branch`, canonicalRepoURL, canonicalHash)
	if err != nil {
		return nil, fmt.Errorf("read edits of %s/%s: %w", canonicalRepoURL, canonicalHash, err)
	}
	defer rows.Close()
	var versions []editVersion
	for rows.Next() {
		var e editVersion
		var timestamp string
		if err := rows.Scan(&e.repoURL, &e.hash, &e.branch, &e.message, &e.retracted, &timestamp); err != nil {
			return nil, fmt.Errorf("scan edit: %w", err)
		}
		if len(versions) > 0 && versions[len(versions)-1].hash == e.hash {
			continue
		}
		e.unix = unixTime(timestamp)
		versions = append(versions, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read edits: %w", err)
	}
	slices.SortFunc(versions, func(a, b editVersion) int { return compareVersions(a.unix, a.hash, b.unix, b.hash) })
	return versions, nil
}

// latestEdit returns the latest same-repo edit of a canonical that has a row in join; ok is false when it has none.
func latestEdit(tx sqlExecutor, canonicalRepoURL, canonicalHash, join string) (editVersion, bool, error) {
	versions, err := editVersions(tx, canonicalRepoURL, canonicalHash, join)
	if err != nil || len(versions) == 0 {
		return editVersion{}, false, err
	}
	return versions[len(versions)-1], true, nil
}

// messageEntry returns the resolve entry of a cached commit from its git author and message, the adopted original through resolve.Adopted.
func messageEntry(authorName, authorEmail, message string) resolve.Entry {
	e := resolve.Entry{Author: authorName, Email: authorEmail}
	msg := protocol.ParseMessage(message)
	if msg == nil {
		return e
	}
	e.Fields = msg.Header.Fields
	if ref, ok := resolve.Adopted(msg.Header.Fields, msg.References); ok {
		e.AdoptedAuthor, e.AdoptedEmail, e.AdoptedTime = ref.Author, ref.Email, ref.Time
	}
	return e
}

// editCanonical returns the canonical that the edits reference of a commit of repoURL on branch names: the hash of resolve.EditTarget in repoURL, else the repository, hash and branch of a proposal to another repository; ok is false for a reference that names neither.
func editCanonical(ref, repoURL, branch string) (canonicalRepoURL, hash, canonicalBranch string, ok bool) {
	if hash := resolve.EditTarget(ref, repoURL); hash != "" {
		_, value, _ := strings.Cut(ref, "#commit:")
		_, address, _ := strings.Cut(value, "@")
		return repoURL, hash, cmp.Or(address, branch), true
	}
	parsed := protocol.ParseRef(ref)
	if parsed.Value == "" || parsed.Repository == "" || parsed.Repository == protocol.NormalizeURL(repoURL) {
		return "", "", "", false
	}
	return parsed.Repository, parsed.Value, cmp.Or(parsed.Branch, branch), true
}

// applyEditToCanonical writes the resolved state of a canonical to each row of its hash from the latest same-repo edit; a field that the edit does not carry has no value.
func applyEditToCanonical(tx sqlExecutor, canonicalRepoURL, canonicalHash string) error {
	edit, ok, err := latestEdit(tx, canonicalRepoURL, canonicalHash, "")
	if err != nil {
		return fmt.Errorf("apply edit: %w", err)
	}
	if !ok {
		return nil
	}
	editRepoURL, editHash, editBranch, editMessage := edit.repoURL, edit.hash, edit.branch, edit.message
	var editAuthorName, editAuthorEmail string
	var editLabels sql.NullString
	if err := tx.QueryRow(`
		SELECT author_name, author_email, labels
		FROM core_commits WHERE repo_url = ? AND hash = ? AND branch = ?`,
		editRepoURL, editHash, editBranch,
	).Scan(&editAuthorName, &editAuthorEmail, &editLabels); err != nil {
		return fmt.Errorf("apply edit: read latest edit: %w", err)
	}

	var resolvedAuthorName, resolvedAuthorEmail, canonicalAuthorName, canonicalAuthorEmail, canonicalMessage string
	if err := tx.QueryRow(`
		SELECT COALESCE(c.origin_author_name, c.author_name),
		       COALESCE(c.origin_author_email, c.author_email), c.author_name, c.author_email, c.message
		FROM core_commits c
		WHERE c.repo_url = ? AND c.hash = ?
		ORDER BY `+LiveFirstOrder("c")+`, c.branch LIMIT 1`,
		canonicalRepoURL, canonicalHash,
	).Scan(&resolvedAuthorName, &resolvedAuthorEmail, &canonicalAuthorName, &canonicalAuthorEmail, &canonicalMessage); err != nil {
		return fmt.Errorf("apply edit: read canonical author: %w", err)
	}
	var editorNameArg, editorEmailArg interface{}
	if editor, ok := resolve.Editor(messageEntry(canonicalAuthorName, canonicalAuthorEmail, canonicalMessage), messageEntry(editAuthorName, editAuthorEmail, editMessage)); ok {
		editorNameArg = editor.Name
		editorEmailArg = editor.Email
	}

	if _, err := tx.Exec(`
		UPDATE core_commits
		SET has_edits = 1,
		    resolved_message = ?,
		    resolved_editor_name = ?,
		    resolved_editor_email = ?,
		    resolved_edit_repo_url = ?,
		    resolved_edit_hash = ?,
		    resolved_edit_branch = ?,
		    is_retracted = ?,
		    labels = ?
		WHERE repo_url = ? AND hash = ?`,
		editMessage, editorNameArg, editorEmailArg,
		editRepoURL, editHash, editBranch,
		edit.retracted, editLabels,
		canonicalRepoURL, canonicalHash,
	); err != nil {
		return fmt.Errorf("apply edit: update canonical: %w", err)
	}

	var rowids []int64
	labelsByBranch := map[string]string{}
	res, err := tx.Query(`SELECT rowid, branch, COALESCE(labels, '') FROM core_commits WHERE repo_url = ? AND hash = ?`,
		canonicalRepoURL, canonicalHash)
	if err != nil {
		return fmt.Errorf("apply edit: read canonical rows: %w", err)
	}
	for res.Next() {
		var rowid int64
		var branch, labels string
		if err := res.Scan(&rowid, &branch, &labels); err != nil {
			res.Close()
			return fmt.Errorf("apply edit: scan canonical row: %w", err)
		}
		rowids = append(rowids, rowid)
		labelsByBranch[branch] = labels
	}
	res.Close()
	if err := res.Err(); err != nil {
		return fmt.Errorf("apply edit: read canonical rows: %w", err)
	}
	for branch, labels := range labelsByBranch {
		if err := RebuildCSVLinkingTable(tx, "core_labels", "label",
			canonicalRepoURL, canonicalHash, branch, labels); err != nil {
			return fmt.Errorf("apply edit: rebuild core_labels: %w", err)
		}
	}

	if _, err := tx.Exec(`UPDATE core_commits SET is_edit_commit = 1 WHERE repo_url = ? AND hash = ?`,
		editRepoURL, editHash,
	); err != nil {
		return fmt.Errorf("apply edit: mark edit row: %w", err)
	}

	for _, ext := range editableExtensionTables {
		if err := propagateExtensionColumns(tx, ext.table, ext.cols, ext.csvLinks, canonicalRepoURL, canonicalHash); err != nil {
			return err
		}
	}

	if err := writeEditActions(tx, canonicalRepoURL, canonicalHash, canonicalMessage); err != nil {
		return err
	}

	// core_fts is contentless, so each row of the canonical is refreshed by a delete and an insert.
	for _, rowid := range rowids {
		if _, err := tx.Exec(`DELETE FROM core_fts WHERE rowid = ?`, rowid); err != nil {
			return fmt.Errorf("apply edit: delete canonical fts: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO core_fts(rowid, content, author) VALUES (?, ?, ?)`,
			rowid, editMessage, resolvedAuthorName+" "+resolvedAuthorEmail,
		); err != nil {
			return fmt.Errorf("apply edit: insert canonical fts: %w", err)
		}
	}
	return nil
}

// propagateExtensionColumns copies an extension's mutable columns from the latest same-repo edit that has a row in its table to each row of the canonical, and rebuilds the linking tables of those rows.
func propagateExtensionColumns(tx sqlExecutor, table, cols string, links []csvLinkSpec, canonicalRepoURL, canonicalHash string) error {
	// Any error skips the table: no edit has a row, or the extension's schema is not registered.
	edit, ok, err := latestEdit(tx, canonicalRepoURL, canonicalHash,
		`JOIN `+table+` x ON x.repo_url = c.repo_url AND x.hash = c.hash AND x.branch = c.branch`)
	if err != nil || !ok {
		return nil
	}
	editRepoURL, editHash, sourceBranch := edit.repoURL, edit.hash, edit.branch
	// The source row exists, so the row-value SET cannot NULL the canonical's columns.
	if _, err := tx.Exec(`UPDATE `+table+` SET (`+cols+`) =
		(SELECT `+cols+` FROM `+table+`
		 WHERE repo_url = ? AND hash = ? AND branch = ?)
		WHERE repo_url = ? AND hash = ?`,
		editRepoURL, editHash, sourceBranch,
		canonicalRepoURL, canonicalHash,
	); err != nil {
		return fmt.Errorf("apply edit: propagate %s fields: %w", table, err)
	}
	for _, link := range links {
		if err := rebuildExtensionLinks(tx, table, link, canonicalRepoURL, canonicalHash); err != nil {
			return err
		}
	}
	return nil
}

// rebuildExtensionLinks rebuilds one linking table for each extension row of a hash from its CSV column.
func rebuildExtensionLinks(tx sqlExecutor, table string, link csvLinkSpec, repoURL, hash string) error {
	res, err := tx.Query(`SELECT branch, COALESCE(`+link.col+`, '') FROM `+table+` WHERE repo_url = ? AND hash = ?`, repoURL, hash)
	if err != nil {
		return fmt.Errorf("apply edit: read canonical %s.%s: %w", table, link.col, err)
	}
	values := map[string]string{}
	for res.Next() {
		var branch, csv string
		if err := res.Scan(&branch, &csv); err != nil {
			res.Close()
			return fmt.Errorf("apply edit: scan canonical %s.%s: %w", table, link.col, err)
		}
		values[branch] = csv
	}
	res.Close()
	if err := res.Err(); err != nil {
		return fmt.Errorf("apply edit: read canonical %s.%s: %w", table, link.col, err)
	}
	for branch, csv := range values {
		if err := RebuildCSVLinkingTable(tx, link.linkTable, link.valueCol, repoURL, hash, branch, csv); err != nil {
			return fmt.Errorf("apply edit: rebuild %s: %w", link.linkTable, err)
		}
	}
	return nil
}

type Version struct {
	EditRepoURL      string
	EditHash         string
	EditBranch       string
	CanonicalRepoURL string
	CanonicalHash    string
	CanonicalBranch  string
	IsRetracted      bool
	Timestamp        time.Time
}

type LatestVersionResult struct {
	RepoURL     string
	Hash        string
	Branch      string
	IsRetracted bool
	HasEdits    bool
}

type LatestContentResult struct {
	Message  string
	HasEdits bool
}

// ProcessVersionFromHeader extracts edits/retracted fields from a parsed message header,
// resolves the canonical coordinates, and inserts a version record.
// No-op if the message has no edits field.
func ProcessVersionFromHeader(msg *protocol.Message, commitHash, repoURL, branch string) {
	if msg == nil {
		return
	}
	editsRef := msg.Header.Fields["edits"]
	isRetracted := msg.Header.Fields["retracted"] == "true"
	if editsRef == "" {
		return
	}
	canonicalRepoURL, canonicalHash, canonicalBranch, ok := editCanonical(editsRef, repoURL, branch)
	if !ok {
		return
	}
	_ = InsertVersion(repoURL, commitHash, branch, canonicalRepoURL, canonicalHash, canonicalBranch, isRetracted)

	// A same-repo mirror edit that accepts a cross-repo proposal derives the
	// acceptance (proposal coords -> this mirror) into core_edit_acceptances on
	// every fetch path (GITMSG.md §1.5). This clears the proposer's pending marker
	// without a separate published marker and gives accept idempotency.
	if acceptsRef := msg.Header.Fields["accepts"]; acceptsRef != "" {
		if p := protocol.ParseRef(acceptsRef); p.Value != "" {
			_ = RecordAcceptance(protocol.NormalizeURL(p.Repository), p.Value, p.Branch)
		}
	}
}

// InsertVersion stores an edit relationship between commits and applies the
// edit's state to the canonical via the unified writer.
func InsertVersion(editRepoURL, editHash, editBranch, canonicalRepoURL, canonicalHash, canonicalBranch string, isRetracted bool) error {
	return ExecLocked(func(db *sql.DB) error {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE repo_url = ? AND hash = ?`,
			canonicalRepoURL, canonicalHash).Scan(&count); err != nil {
			return fmt.Errorf("version insert: check canonical: %w", err)
		}
		if count == 0 {
			return fmt.Errorf("version insert: canonical commit not found: %s#%s", canonicalRepoURL, canonicalHash)
		}
		retracted := 0
		if isRetracted {
			retracted = 1
		}
		if _, err := db.Exec(`
			INSERT OR REPLACE INTO core_commits_version
			(edit_repo_url, edit_hash, edit_branch, canonical_repo_url, canonical_hash, canonical_branch, is_retracted)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			editRepoURL, editHash, editBranch, canonicalRepoURL, canonicalHash, canonicalBranch, retracted); err != nil {
			return err
		}
		return applyEditToCanonical(db, canonicalRepoURL, canonicalHash)
	})
}

// EditKey identifies an edit commit for extension field syncing.
type EditKey struct {
	RepoURL, Hash, Branch string
}

// SyncEditExtensionFields re-applies each edit's content to its canonical via
// the unified writer. Callers (extension fetch hooks) invoke this after they
// insert the edit's extension row, since ProcessVersionFromHeader runs before
// extension rows exist and the canonical's extension columns therefore weren't
// propagated on the first pass.
//
// The function name is preserved for caller compatibility; the work it does
// now also includes resolved_message / is_retracted / FTS, all idempotent.
func SyncEditExtensionFields(edits []EditKey) {
	if len(edits) == 0 {
		return
	}
	_ = ExecLocked(func(db *sql.DB) error {
		seen := make(map[[2]string]bool, len(edits))
		for _, e := range edits {
			var canonical [2]string
			err := db.QueryRow(`SELECT canonical_repo_url, canonical_hash
				FROM core_commits_version
				WHERE edit_repo_url = ? AND edit_hash = ? LIMIT 1`,
				e.RepoURL, e.Hash).Scan(&canonical[0], &canonical[1])
			if err != nil || seen[canonical] {
				continue
			}
			seen[canonical] = true
			_ = applyEditToCanonical(db, canonical[0], canonical[1])
		}
		return nil
	})
}

// EditRowids is a subquery of the rowid of the live row of each edit of a canonical; it takes the canonical's repository and hash.
func EditRowids() string {
	return `SELECT e.rowid FROM core_commits_version v
		JOIN core_commits e ON e.repo_url = v.edit_repo_url AND e.hash = v.edit_hash
		 AND e.branch = ` + LiveBranch("v.edit_repo_url", "v.edit_hash") + `
		WHERE v.canonical_repo_url = ? AND v.canonical_hash = ?`
}

// GetLatestVersion returns the live row of the latest same-repo edit of a canonical, matched by repository and hash.
// If no edits exist, returns the canonical commit info with HasEdits=false.
func GetLatestVersion(canonicalRepoURL, canonicalHash, canonicalBranch string) (LatestVersionResult, error) {
	return QueryLocked(func(db *sql.DB) (LatestVersionResult, error) {
		edit, ok, err := latestEdit(db, canonicalRepoURL, canonicalHash, "")
		if err != nil {
			return LatestVersionResult{}, err
		}
		if !ok {
			return LatestVersionResult{RepoURL: canonicalRepoURL, Hash: canonicalHash, Branch: canonicalBranch, IsRetracted: false, HasEdits: false}, nil
		}
		return LatestVersionResult{RepoURL: edit.repoURL, Hash: edit.hash, Branch: edit.branch, IsRetracted: edit.retracted, HasEdits: true}, nil
	})
}

// GetVersionHistory returns the edits of a canonical, one per edit hash on its live row, from the latest to the earliest version.
func GetVersionHistory(canonicalRepoURL, canonicalHash, canonicalBranch string) ([]Version, error) {
	return QueryLocked(func(db *sql.DB) ([]Version, error) {
		rows, err := db.Query(`
			SELECT v.edit_repo_url, v.edit_hash, c.branch, v.canonical_repo_url, v.canonical_hash, `+CanonicalBranch("v")+`,
			       v.is_retracted, c.timestamp
			FROM core_commits_version v
			JOIN core_commits c ON v.edit_repo_url = c.repo_url AND v.edit_hash = c.hash
			 AND c.branch = `+LiveBranch("v.edit_repo_url", "v.edit_hash")+`
			WHERE v.canonical_repo_url = ? AND v.canonical_hash = ?
			GROUP BY v.edit_repo_url, v.edit_hash`,
			canonicalRepoURL, canonicalHash)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var versions []Version
		for rows.Next() {
			var v Version
			var isRetracted int
			var ts string
			if err := rows.Scan(&v.EditRepoURL, &v.EditHash, &v.EditBranch, &v.CanonicalRepoURL, &v.CanonicalHash, &v.CanonicalBranch, &isRetracted, &ts); err != nil {
				return nil, err
			}
			v.IsRetracted = isRetracted == 1
			if t, err := time.Parse(time.RFC3339, ts); err == nil {
				v.Timestamp = t
			}
			versions = append(versions, v)
		}
		slices.SortFunc(versions, func(a, b Version) int {
			return compareVersions(b.Timestamp.Unix(), b.EditHash, a.Timestamp.Unix(), a.EditHash)
		})
		return versions, rows.Err()
	})
}

// HasEdits returns true if the canonical commit, matched by repository and hash, has any edits.
func HasEdits(canonicalRepoURL, canonicalHash, canonicalBranch string) (bool, error) {
	return QueryLocked(func(db *sql.DB) (bool, error) {
		var count int
		err := db.QueryRow(`
			SELECT COUNT(*) FROM core_commits_version
			WHERE canonical_repo_url = ? AND canonical_hash = ?`,
			canonicalRepoURL, canonicalHash).Scan(&count)
		return count > 0, err
	})
}

// IsEdit returns true if this commit, matched by repository and hash, is an edit (not a canonical).
func IsEdit(repoURL, hash, branch string) (bool, error) {
	return QueryLocked(func(db *sql.DB) (bool, error) {
		var count int
		err := db.QueryRow(`
			SELECT COUNT(*) FROM core_commits_version
			WHERE edit_repo_url = ? AND edit_hash = ?`,
			repoURL, hash).Scan(&count)
		return count > 0, err
	})
}

// GetCanonical returns the canonical of an edit matched by repository and hash, the version row of the given branch first; the canonical branch is that of its live row.
// Returns nil if the commit is not an edit.
func GetCanonical(repoURL, hash, branch string) (*Version, error) {
	return QueryLocked(func(db *sql.DB) (*Version, error) {
		var v Version
		var isRetracted int
		err := db.QueryRow(`
			SELECT v.edit_repo_url, v.edit_hash, v.edit_branch, v.canonical_repo_url, v.canonical_hash, `+CanonicalBranch("v")+`, v.is_retracted
			FROM core_commits_version v
			WHERE v.edit_repo_url = ? AND v.edit_hash = ?
			ORDER BY v.edit_branch = ? DESC LIMIT 1`,
			repoURL, hash, branch).Scan(&v.EditRepoURL, &v.EditHash, &v.EditBranch, &v.CanonicalRepoURL, &v.CanonicalHash, &v.CanonicalBranch, &isRetracted)
		if err == sql.ErrNoRows {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		v.IsRetracted = isRetracted == 1
		return &v, nil
	})
}

// ResolveToCanonical follows an edit, matched by repository and hash, to its canonical and the branch of the canonical's live row.
// If the commit is already canonical, returns the same repo/hash/branch.
func ResolveToCanonical(repoURL, hash, branch string) (string, string, string, error) {
	v, err := GetCanonical(repoURL, hash, branch)
	if err != nil {
		return "", "", "", err
	}
	if v == nil {
		return repoURL, hash, branch, nil
	}
	return v.CanonicalRepoURL, v.CanonicalHash, v.CanonicalBranch, nil
}

// ResolveRefToCanonical resolves a ref string to its canonical version.
// If the ref points to an edit, returns the canonical ref.
// If resolution fails or ref is already canonical, returns the original ref.
func ResolveRefToCanonical(refString string) string {
	parsed := protocol.ParseRef(refString)
	if parsed.Value == "" {
		return refString
	}
	canonicalRepoURL, canonicalHash, canonicalBranch, err := ResolveToCanonical(parsed.Repository, parsed.Value, parsed.Branch)
	if err != nil || canonicalHash == "" {
		return refString
	}
	if canonicalRepoURL == "" {
		canonicalRepoURL = parsed.Repository
	}
	if canonicalBranch == "" {
		canonicalBranch = parsed.Branch
	}
	return protocol.CreateRef(protocol.RefTypeCommit, canonicalHash, canonicalRepoURL, canonicalBranch)
}

// GetLatestContent returns the message content of the latest version.
// Resolves to canonical first, then finds latest edit's content.
func GetLatestContent(repoURL, hash, branch string) (string, bool, error) {
	canonicalRepoURL, canonicalHash, canonicalBranch, err := ResolveToCanonical(repoURL, hash, branch)
	if err != nil {
		return "", false, err
	}
	result, err := QueryLocked(func(db *sql.DB) (LatestContentResult, error) {
		edit, ok, err := latestEdit(db, canonicalRepoURL, canonicalHash, "")
		if err != nil {
			return LatestContentResult{}, err
		}
		if ok {
			return LatestContentResult{Message: edit.message, HasEdits: true}, nil
		}
		var latestMessage string
		err = db.QueryRow(`
			SELECT c.message FROM core_commits c
			WHERE c.repo_url = ? AND c.hash = ?
			ORDER BY `+LiveFirstOrder("c")+`, c.branch = ? DESC, c.branch LIMIT 1`,
			canonicalRepoURL, canonicalHash, canonicalBranch).Scan(&latestMessage)
		return LatestContentResult{Message: latestMessage, HasEdits: false}, err
	})
	return result.Message, result.HasEdits, err
}

// ReconcileVersions populates missing version records for commits with edits field.
// This handles cases where edits were fetched before their canonicals.
// Returns the number of version records created.
func ReconcileVersions() (int, error) {
	type pendingVersion struct {
		editRepoURL      string
		editHash         string
		editBranch       string
		canonicalRepoURL string
		canonicalHash    string
		canonicalBranch  string
		isRetracted      bool
	}

	// Phase 1: Read pending edits under read lock
	pending, err := QueryLocked(func(db *sql.DB) ([]pendingVersion, error) {
		rows, err := db.Query(`
			SELECT c.repo_url, c.hash, c.branch, c.edits, c.message
			FROM core_commits c
			WHERE c.edits IS NOT NULL AND c.edits != ''
			  AND NOT EXISTS (
			      SELECT 1 FROM core_commits_version v
			      WHERE v.edit_repo_url = c.repo_url AND v.edit_hash = c.hash AND v.edit_branch = c.branch
			  )`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var result []pendingVersion
		for rows.Next() {
			var repoURL, hash, branch, edits, message string
			if err := rows.Scan(&repoURL, &hash, &branch, &edits, &message); err != nil {
				return nil, err
			}
			canonicalRepoURL, canonicalHash, canonicalBranch, ok := editCanonical(edits, repoURL, branch)
			if !ok {
				continue
			}
			isRetracted := false
			if msg := protocol.ParseMessage(message); msg != nil {
				isRetracted = msg.Header.Fields["retracted"] == "true"
			}
			result = append(result, pendingVersion{
				editRepoURL:      repoURL,
				editHash:         hash,
				editBranch:       branch,
				canonicalRepoURL: canonicalRepoURL,
				canonicalHash:    canonicalHash,
				canonicalBranch:  canonicalBranch,
				isRetracted:      isRetracted,
			})
		}
		return result, rows.Err()
	})
	if err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		return 0, nil
	}

	// Phase 2: Write version records and apply each affected canonical once.
	// Multiple edits targeting the same canonical fold into a single
	// applyEditToCanonical call (which already picks the latest by timestamp).
	created := 0
	err = ExecLocked(func(db *sql.DB) error {
		canonicals := make(map[[2]string]bool, len(pending))
		for _, p := range pending {
			var exists int
			if err := db.QueryRow(`SELECT 1 FROM core_commits WHERE repo_url = ? AND hash = ? LIMIT 1`,
				p.canonicalRepoURL, p.canonicalHash).Scan(&exists); err != nil {
				continue
			}
			retracted := 0
			if p.isRetracted {
				retracted = 1
			}
			if _, err := db.Exec(`
				INSERT OR IGNORE INTO core_commits_version
				(edit_repo_url, edit_hash, edit_branch, canonical_repo_url, canonical_hash, canonical_branch, is_retracted)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				p.editRepoURL, p.editHash, p.editBranch, p.canonicalRepoURL, p.canonicalHash, p.canonicalBranch, retracted); err == nil {
				created++
				canonicals[[2]string{p.canonicalRepoURL, p.canonicalHash}] = true
			}
		}
		for k := range canonicals {
			if err := applyEditToCanonical(db, k[0], k[1]); err != nil {
				return fmt.Errorf("reconcile: %w", err)
			}
		}
		return nil
	})
	return created, err
}
