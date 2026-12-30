// items.go - Release item queries and cache operations
package release

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type ReleaseItem struct {
	RepoURL          protocol.RepoID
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

// GetReleaseItemByRef returns the release item that a reference from a user names, by gitmsg.UserRef in the standard groups of the workspace.
func GetReleaseItemByRef(ws gitmsg.Workspace, refStr string) (*ReleaseItem, error) {
	return releaseItemByRef(ws, refStr, false)
}

// releaseItemByRef returns the release item that a reference from a user names; a write stops when one hash is in two repositories of one group.
func releaseItemByRef(ws gitmsg.Workspace, refStr string, write bool) (*ReleaseItem, error) {
	candidates := func(repo protocol.RepoID, prefix string) ([]protocol.CommitKey, []protocol.CommitKey, error) {
		return cache.ItemCandidates("release_items_resolved", "", nil, repo, prefix)
	}
	key, _, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), refStr, write, candidates)
	if err != nil {
		return nil, err
	}
	return GetReleaseItem(key)
}

// notFoundMessage names an ambiguous hash prefix, and the ref itself otherwise.
func notFoundMessage(ref string, err error) string {
	if errors.Is(err, cache.ErrNotFound) {
		return "release not found: " + ref
	}
	return err.Error()
}

// GetReleaseItems queries release items with optional filtering.
func GetReleaseItems(repoURL protocol.RepoID, branch, cursor string, limit int) ([]ReleaseItem, error) {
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
			cond, cursorArgs := cache.AfterCursor(cursor)
			where = append(where, cond)
			args = append(args, cursorArgs...)
		}

		where = append(where, cache.LiveItemFilter)

		sqlQuery := baseSelectFromView
		if len(where) > 0 {
			sqlQuery += " WHERE " + strings.Join(where, " AND ")
		}
		sqlQuery += " ORDER BY v.timestamp DESC, v.hash DESC"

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
func CountReleases(repoURL protocol.RepoID, branch string) (int, error) {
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
func GetReleases(ws gitmsg.Workspace, repoURL protocol.RepoID, branch, cursor string, limit int) Result[[]Release] {
	items, err := GetReleaseItems(repoURL, branch, cursor, limit)
	if err != nil {
		return result.Err[[]Release]("QUERY_FAILED", err.Error())
	}
	releases := make([]Release, len(items))
	for i, item := range items {
		releases[i] = ReleaseItemToRelease(item)
	}
	return result.Ok(markReleases(ws, releases))
}

// MessageToReleaseItem builds the ReleaseItem of a row from its parsed release message; it reads the header fields only.
func MessageToReleaseItem(msg *protocol.Message, row cache.RowKey) ReleaseItem {
	return ReleaseItem{
		RepoURL:     row.RepoURL,
		Hash:        row.Hash,
		Branch:      row.Branch,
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

// markReleases sets the unpushed mark of each release: a release of the workspace whose commit no branch of the push remote has.
func markReleases(ws gitmsg.Workspace, releases []Release) []Release {
	unpushed := gitmsg.UnpushedItems(ws, ReleaseBranch)
	for i := range releases {
		releases[i].IsUnpushed = unpushed(protocol.CommitKey{RepoURL: releases[i].Repository, Hash: protocol.RefHash(releases[i].ID)})
	}
	return releases
}

// GetReleaseItemByTagOrVersion returns the live release of a repository that a text names: the release with the text as its tag, else the release whose version (resolve.VersionOf) is the text with its outer spaces and a leading v removed, the live row and then the newest first in each step; an empty repoURL reads each repository.
func GetReleaseItemByTagOrVersion(repoURL protocol.RepoID, value string) (*ReleaseItem, error) {
	items, err := cache.QueryLocked(func(db *sql.DB) ([]ReleaseItem, error) {
		query := baseSelectFromView + `
			WHERE (? = '' OR v.repo_url = ?) AND NOT v.is_edit_commit AND NOT v.is_retracted
			ORDER BY ` + cache.LiveFirstOrder("v") + `, v.timestamp DESC`
		rows, err := db.Query(query, repoURL, repoURL)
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
	if err != nil {
		return nil, err
	}
	if matches := textMatches(items, value); len(matches) > 0 {
		return &matches[0], nil
	}
	return nil, cache.ErrNotFound
}

// textMatches returns the releases that a text names, in the order of the items: each with the text as its tag, else each whose version (resolve.VersionOf) is the text by the same rule.
func textMatches(items []ReleaseItem, value string) []ReleaseItem {
	if value == "" {
		return nil
	}
	var matches []ReleaseItem
	for _, item := range items {
		if item.Tag == value {
			matches = append(matches, item)
		}
	}
	if len(matches) > 0 {
		return matches
	}
	version := resolve.VersionOf("", value)
	for _, item := range items {
		if version != "" && resolve.VersionOf(item.Tag, item.Version) == version {
			matches = append(matches, item)
		}
	}
	return matches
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
	item.IsEdited, item.HasProposedEdits = meta.IsEdited, meta.HasProposedEdits
	return &item, nil
}

// recordedVersions returns the versions under artifacts/ that each version of each release of a repository can name, live or retracted, its edits included.
func recordedVersions(repoURL protocol.RepoID) (map[string]bool, error) {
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
			for _, version := range bucketVersions(msg.Header.Fields["tag"], msg.Header.Fields["version"]) {
				if version != "" {
					recorded[version] = true
				}
			}
		}
		return recorded, rows.Err()
	})
}

// ReleaseTags returns the hash of the live release of a repository for each of its tags and each of its versions (resolve.VersionOf), keyed by that text; a tag wins over a version with the same text.
func ReleaseTags(repoURL protocol.RepoID) (map[string]string, error) {
	return cache.QueryLocked(func(db *sql.DB) (map[string]string, error) {
		rows, err := db.Query(`SELECT v.hash, v.tag, v.version FROM release_items_resolved v
			WHERE v.repo_url = ? AND `+cache.LiveItemFilter, repoURL)
		if err != nil {
			return nil, fmt.Errorf("release tags: %w", err)
		}
		defer rows.Close()
		tags, versions := map[string]string{}, map[string]string{}
		for rows.Next() {
			var hash string
			var tag, version sql.NullString
			if err := rows.Scan(&hash, &tag, &version); err != nil {
				return nil, fmt.Errorf("release tags: %w", err)
			}
			if tag.String != "" {
				tags[tag.String] = hash
			}
			if v := resolve.VersionOf(tag.String, version.String); v != "" {
				versions[v] = hash
			}
		}
		maps.Copy(versions, tags)
		return versions, rows.Err()
	})
}
