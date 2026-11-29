// items.go - Release item queries and cache operations
package release

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type ReleaseItem struct {
	RepoURL          string
	Hash             string
	Branch           string
	Tag              string
	Version          string
	Prerelease       bool
	Artifacts        string
	ArtifactURL      string
	Checksums        string
	SignedBy         string
	SBOM             string
	Labels           string
	Origin           *protocol.Origin
	Content          string
	AuthorName       string
	AuthorEmail      string
	Timestamp        time.Time
	EditOf           string
	IsRetracted      bool
	IsEdited         bool
	HasProposedEdits bool
	IsVirtual        bool
	// Derived from social_interactions
	Comments int
}

// rowKeyOf returns the key of the cache row that a release item was read from or is written to.
func rowKeyOf(item ReleaseItem) cache.RowKey {
	return cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}, Branch: item.Branch}
}

var baseSelectFromView = cache.ResolvedSelect("release_items_resolved", `v.tag, v.version, v.prerelease, v.artifacts, v.artifact_url,
       v.checksums, v.signed_by, v.sbom, v.labels`)

// InsertReleaseItem inserts or updates a release item in the cache database.
func InsertReleaseItem(item ReleaseItem) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`
			INSERT INTO release_items
			(repo_url, hash, branch, tag, version, prerelease, artifacts, artifact_url, checksums, signed_by, sbom)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(repo_url, hash, branch) DO UPDATE SET
				tag = excluded.tag,
				version = excluded.version,
				prerelease = excluded.prerelease,
				artifacts = excluded.artifacts,
				artifact_url = excluded.artifact_url,
				checksums = excluded.checksums,
				signed_by = excluded.signed_by,
				sbom = excluded.sbom`,
			item.RepoURL,
			item.Hash,
			item.Branch,
			cache.ToNullString(item.Tag),
			cache.ToNullString(item.Version),
			item.Prerelease,
			cache.ToNullString(item.Artifacts),
			cache.ToNullString(item.ArtifactURL),
			cache.ToNullString(item.Checksums),
			cache.ToNullString(item.SignedBy),
			cache.ToNullString(item.SBOM),
		)
		return err
	})
}

// GetReleaseItem returns an item by its repository and hash, the live row first, then a virtual row, then a stale row.
func GetReleaseItem(key protocol.CommitKey) (*ReleaseItem, error) {
	return cache.QueryLocked(func(db *sql.DB) (*ReleaseItem, error) {
		query := baseSelectFromView + `
			WHERE v.repo_url = ? AND v.hash = ?
			  AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.branch LIMIT 1`
		row := db.QueryRow(query, key.RepoURL, key.Hash)
		return scanResolvedRow(row)
	})
}

// GetReleaseItemByRef looks up a release item by a full or workspace-relative ref, or by a bare hash prefix.
func GetReleaseItemByRef(refStr string, defaultRepoURL string) (*ReleaseItem, error) {
	if refStr == "" {
		return nil, sql.ErrNoRows
	}
	if !strings.Contains(refStr, "#") && !strings.Contains(refStr, "://") {
		if item, err := GetReleaseItem(protocol.CommitKey{RepoURL: defaultRepoURL, Hash: refStr}); err == nil {
			return item, nil
		}
		return GetReleaseItemByHashPrefix(refStr)
	}
	ref := protocol.ResolveRefWithDefaults(refStr, defaultRepoURL, ReleaseBranch)
	if ref.Hash == "" {
		return nil, sql.ErrNoRows
	}
	return GetReleaseItem(protocol.CommitKey{RepoURL: ref.RepoURL, Hash: ref.Hash})
}

// notFoundMessage names an ambiguous hash prefix, and the ref itself otherwise.
func notFoundMessage(ref string, err error) string {
	if errors.Is(err, sql.ErrNoRows) {
		return "release not found: " + ref
	}
	return err.Error()
}

// GetReleaseItems queries release items with optional filtering.
func GetReleaseItems(repoURL, branch, cursor string, limit int) ([]ReleaseItem, error) {
	return cache.QueryLocked(func(db *sql.DB) ([]ReleaseItem, error) {
		var args []interface{}
		var where []string

		if repoURL != "" {
			where = append(where, "v.repo_url = ?")
			args = append(args, repoURL)
		}
		if branch != "" {
			where = append(where, "v.branch = ?")
			args = append(args, branch)
		}
		if cursor != "" {
			where = append(where, "v.timestamp < ?")
			args = append(args, cursor)
		}

		where = append(where, cache.LiveItemFilter)

		sqlQuery := baseSelectFromView
		if len(where) > 0 {
			sqlQuery += " WHERE " + strings.Join(where, " AND ")
		}
		sqlQuery += " ORDER BY v.timestamp DESC"

		if limit > 0 {
			sqlQuery += " LIMIT ?"
			args = append(args, limit)
		}

		rows, err := db.Query(sqlQuery, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var items []ReleaseItem
		for rows.Next() {
			item, err := scanResolvedRow(rows)
			if err != nil {
				return nil, err
			}
			items = append(items, *item)
		}
		return items, rows.Err()
	})
}

// CountReleases returns the total number of releases for the given repo/branch.
func CountReleases(repoURL, branch string) (int, error) {
	return cache.QueryLocked(func(db *sql.DB) (int, error) {
		var args []interface{}
		var where []string
		if repoURL != "" {
			where = append(where, "v.repo_url = ?")
			args = append(args, repoURL)
		}
		if branch != "" {
			where = append(where, "v.branch = ?")
			args = append(args, branch)
		}
		where = append(where, cache.LiveItemFilter)
		query := "SELECT COUNT(*) FROM release_items_resolved v"
		if len(where) > 0 {
			query += " WHERE " + strings.Join(where, " AND ")
		}
		var count int
		err := db.QueryRow(query, args...).Scan(&count)
		return count, err
	})
}

// GetReleases retrieves releases with optional filtering.
func GetReleases(repoURL, branch, cursor string, limit int) Result[[]Release] {
	items, err := GetReleaseItems(repoURL, branch, cursor, limit)
	if err != nil {
		return result.Err[[]Release]("QUERY_FAILED", err.Error())
	}
	releases := make([]Release, len(items))
	for i, item := range items {
		releases[i] = ReleaseItemToRelease(item)
	}
	return result.Ok(releases)
}

// MessageToReleaseItem builds a ReleaseItem from a parsed release message and its
// coordinates (pure: reads header fields only, no cache access).
func MessageToReleaseItem(msg *protocol.Message, repoURL, hash, branch string) ReleaseItem {
	return ReleaseItem{
		RepoURL:     repoURL,
		Hash:        hash,
		Branch:      branch,
		Tag:         msg.Header.Fields["tag"],
		Version:     msg.Header.Fields["version"],
		Prerelease:  msg.Header.Fields["prerelease"] == "true",
		Artifacts:   msg.Header.Fields["artifacts"],
		ArtifactURL: msg.Header.Fields["artifact-url"],
		Checksums:   msg.Header.Fields["checksums"],
		SignedBy:    msg.Header.Fields["signed-by"],
		SBOM:        msg.Header.Fields["sbom"],
	}
}

// ReleaseItemToRelease converts a ReleaseItem to a Release.
func ReleaseItemToRelease(item ReleaseItem) Release {
	subject, body := protocol.SplitSubjectBody(item.Content)
	id := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)

	artifacts := text.SplitCSV(item.Artifacts)
	labels := text.SplitCSV(item.Labels)

	return Release{
		ID:               id,
		Repository:       item.RepoURL,
		Branch:           item.Branch,
		Author:           resolve.Author{Name: item.AuthorName, Email: item.AuthorEmail},
		Timestamp:        item.Timestamp,
		Subject:          subject,
		Body:             body,
		Version:          item.Version,
		Tag:              item.Tag,
		Prerelease:       item.Prerelease,
		Artifacts:        artifacts,
		ArtifactURL:      item.ArtifactURL,
		Checksums:        item.Checksums,
		SignedBy:         item.SignedBy,
		SBOM:             item.SBOM,
		Labels:           labels,
		IsEdited:         item.IsEdited,
		HasProposedEdits: item.HasProposedEdits,
		IsRetracted:      item.IsRetracted,
		Comments:         item.Comments,
		Origin:           item.Origin,
	}
}

// GetArtifactURL returns the download link of an artifact of a release through resolve.AssetURL, "" when the release gives none.
func GetArtifactURL(rel Release, filename string) string {
	return resolve.AssetURL(rel.ArtifactURL, filename)
}

// GetReleaseItemByHashPrefix retrieves a release item by hash prefix, its live row first, refusing a prefix that several items share.
func GetReleaseItemByHashPrefix(hashPrefix string) (*ReleaseItem, error) {
	hashes, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		cond, args := cache.HashPrefixMatch("hash", hashPrefix)
		rows, err := db.Query(`SELECT DISTINCT hash FROM release_items_resolved
			WHERE `+cond+` AND NOT is_edit_commit AND NOT is_retracted
			LIMIT 2`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var hash string
			if err := rows.Scan(&hash); err != nil {
				return nil, err
			}
			out = append(out, hash)
		}
		return out, rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("get release item by hash prefix: %w", err)
	}
	if len(hashes) == 0 {
		return nil, sql.ErrNoRows
	}
	if len(hashes) > 1 {
		return nil, fmt.Errorf("hash %q is ambiguous between %s and %s: use a longer prefix", hashPrefix, hashes[0], hashes[1])
	}
	return cache.QueryLocked(func(db *sql.DB) (*ReleaseItem, error) {
		query := baseSelectFromView + `
			WHERE v.hash = ? AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.timestamp DESC LIMIT 1`
		return scanResolvedRow(db.QueryRow(query, hashes[0]))
	})
}

// GetReleaseItemByTagOrVersion retrieves the live release of a repository by its tag or version, the newest first; an empty repoURL reads each repository.
func GetReleaseItemByTagOrVersion(repoURL, value string) (*ReleaseItem, error) {
	return cache.QueryLocked(func(db *sql.DB) (*ReleaseItem, error) {
		query := baseSelectFromView + `
			WHERE (v.tag = ? OR v.version = ?) AND (? = '' OR v.repo_url = ?) AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.timestamp DESC LIMIT 1`
		row := db.QueryRow(query, value, value, repoURL, repoURL)
		return scanResolvedRow(row)
	})
}

// GetReleaseItemByFullRef retrieves the release item of a repo#commit:hash[@branch] ref, its live and newest row first.
func GetReleaseItemByFullRef(fullRef string) (*ReleaseItem, error) {
	parsed := protocol.ParseRef(fullRef)
	if parsed.Type != protocol.RefTypeCommit || parsed.Repository == "" || parsed.Value == "" {
		return nil, sql.ErrNoRows
	}
	cond, args := cache.HashPrefixMatch("v.hash", parsed.Value)
	where := "v.repo_url = ? AND " + cond
	args = append([]interface{}{parsed.Repository}, args...)
	if parsed.Branch != "" {
		where += " AND v.branch = ?"
		args = append(args, parsed.Branch)
	}
	return cache.QueryLocked(func(db *sql.DB) (*ReleaseItem, error) {
		query := baseSelectFromView + `
			WHERE ` + where + ` AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.timestamp DESC LIMIT 1`
		return scanResolvedRow(db.QueryRow(query, args...))
	})
}

// scanResolvedRow scans a baseSelectFromView row (single- or multi-row query).
func scanResolvedRow(s cache.RowScanner) (*ReleaseItem, error) {
	var item ReleaseItem
	var prerelease int
	var tag, version, artifacts, artifactURL, checksums, signedBy, sbom, labels sql.NullString
	meta, err := cache.ScanResolved(s,
		&tag, &version, &prerelease, &artifacts, &artifactURL,
		&checksums, &signedBy, &sbom, &labels,
	)
	if err != nil {
		return nil, err
	}
	item.Tag, item.Version, item.Artifacts, item.ArtifactURL = tag.String, version.String, artifacts.String, artifactURL.String
	item.Checksums, item.SignedBy, item.SBOM, item.Labels = checksums.String, signedBy.String, sbom.String, labels.String
	item.RepoURL, item.Hash, item.Branch = meta.RepoURL, meta.Hash, meta.Branch
	item.AuthorName, item.AuthorEmail = meta.AuthorName, meta.AuthorEmail
	item.Content, item.Origin, item.Timestamp = meta.Content, meta.Origin, meta.Timestamp
	item.EditOf, item.Comments = meta.EditOf.String, meta.Comments
	item.Prerelease = prerelease == 1
	item.IsVirtual, item.IsRetracted = meta.IsVirtual, meta.IsRetracted
	item.IsEdited, item.HasProposedEdits = meta.IsEdited, meta.HasProposed
	return &item, nil
}

// recordedVersions returns the versions under artifacts/ that each version of each release of a repository can name, live or retracted, its edits included.
func recordedVersions(repoURL string) (map[string]bool, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]bool, error) {
		rows, err := db.Query(`SELECT v.raw_message FROM release_items_resolved v
			WHERE v.repo_url = ? AND (v.stale_since IS NULL OR v.is_virtual = 1)`, repoURL)
		if err != nil {
			return nil, fmt.Errorf("recorded versions: %w", err)
		}
		defer rows.Close()
		recorded := map[string]bool{}
		for rows.Next() {
			var raw sql.NullString
			if err := rows.Scan(&raw); err != nil {
				return nil, fmt.Errorf("recorded versions: %w", err)
			}
			msg := protocol.ParseMessage(raw.String)
			if msg == nil {
				continue
			}
			for _, version := range versionCandidates(msg.Header.Fields["version"], msg.Header.Fields["tag"]) {
				if version != "" {
					recorded[version] = true
				}
			}
		}
		return recorded, rows.Err()
	})
}

// ReleaseTags returns the hash of the live release that names each tag or version of a repository, keyed by that name.
func ReleaseTags(repoURL string) (map[string]string, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
		rows, err := db.Query(`SELECT v.hash, v.tag, v.version FROM release_items_resolved v
			WHERE v.repo_url = ? AND `+cache.LiveItemFilter, repoURL)
		if err != nil {
			return nil, fmt.Errorf("release tags: %w", err)
		}
		defer rows.Close()
		tags := map[string]string{}
		for rows.Next() {
			var hash string
			var tag, version sql.NullString
			if err := rows.Scan(&hash, &tag, &version); err != nil {
				return nil, fmt.Errorf("release tags: %w", err)
			}
			for _, name := range []string{tag.String, version.String} {
				if name != "" {
					tags[name] = hash
				}
			}
		}
		return tags, rows.Err()
	})
}
