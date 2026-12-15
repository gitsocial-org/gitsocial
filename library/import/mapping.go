// mapping.go - ID mapping file for idempotent imports
package importpkg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// mappingSchemaVersion is written to every mapping file; readers reject files
// written by a newer schema instead of misparsing them.
const mappingSchemaVersion = 1

// MappingFile tracks external IDs to GitSocial commit hashes.
type MappingFile struct {
	Version    int                   `json:"version"`
	Source     string                `json:"source"`
	RepoURL    protocol.RepoID       `json:"repo_url"`
	ImportedAt time.Time             `json:"imported_at"`
	Items      map[string]MappedItem `json:"items"`
	Dropped    int                   `json:"-"` // the entries that ReadMapping dropped because their commit is not on their branch in the workspace
}

// MappedItem is a single imported item's mapping.
type MappedItem struct {
	Hash      string `json:"hash"`
	Branch    string `json:"branch"`
	Type      string `json:"type"`
	UpdatedAt string `json:"updated_at,omitempty"` // platform's updated_at (RFC3339)
}

// MappingKey builds the canonical key for a mapped item.
func MappingKey(platform, itemType, externalID string) string {
	return fmt.Sprintf("%s:%s:%s", platform, itemType, externalID)
}

// ReadMapping returns the mapping file of repoURL with each entry whose commit is not on its branch in the workspace dropped, so a mapping of another workspace of the same forge repository skips no item that this workspace does not have.
func ReadMapping(ws gitmsg.Workspace, cacheDir string, repoURL protocol.RepoID, mapFile string) (*MappingFile, error) {
	m, err := readMappingFile(cacheDir, repoURL, mapFile)
	if err != nil {
		return nil, err
	}
	m.Dropped = dropAbsentEntries(ws, m)
	return m, nil
}

// dropAbsentEntries removes each entry whose hash is not on its branch in the workspace, with one git process for each branch, and returns the count; an entry with no hash or no branch, or of a branch that git cannot read, stays.
func dropAbsentEntries(ws gitmsg.Workspace, m *MappingFile) int {
	onBranch := map[string]map[string]bool{}
	for _, item := range m.Items {
		if _, read := onBranch[item.Branch]; read || item.Branch == "" {
			continue
		}
		hashes, err := git.BranchCommitHashes(ws.Dir, item.Branch)
		if err != nil {
			log.Warn("read the commits of a branch of the import mapping", "branch", item.Branch, "error", err)
		}
		onBranch[item.Branch] = hashes
	}
	dropped := 0
	for key, item := range m.Items {
		hashes := onBranch[item.Branch]
		if item.Hash == "" || hashes == nil || hashes[shortSHA(item.Hash)] {
			continue
		}
		delete(m.Items, key)
		dropped++
	}
	return dropped
}

// readMappingFile returns the mapping file of repoURL as it is on disk, empty when there is none; a file that does not parse or has a newer schema is an error, because an empty mapping imports each item again.
func readMappingFile(cacheDir string, repoURL protocol.RepoID, mapFile string) (*MappingFile, error) {
	path := ResolveMappingPath(cacheDir, repoURL, mapFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &MappingFile{RepoURL: repoURL, Items: make(map[string]MappedItem)}, nil
		}
		return nil, fmt.Errorf("read mapping file %s: %w", path, err)
	}
	var m MappingFile
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("mapping file %s is corrupt, remove it to re-import: %w", path, err)
	}
	if m.Version > mappingSchemaVersion {
		return nil, fmt.Errorf("mapping file %s is schema v%d, newer than v%d: upgrade gitsocial", path, m.Version, mappingSchemaVersion)
	}
	if m.Items == nil {
		m.Items = make(map[string]MappedItem)
	}
	m.RepoURL = repoURL
	return &m, nil
}

// WriteMapping saves the mapping file to disk atomically (temp file + rename)
// so a crash or concurrent reader never sees a torn file.
func WriteMapping(ws gitmsg.Workspace, cacheDir string, repoURL protocol.RepoID, mapFile string, m *MappingFile) error {
	m.Version = mappingSchemaVersion
	m.ImportedAt = ws.Now
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal mapping: %w", err)
	}
	path := ResolveMappingPath(cacheDir, repoURL, mapFile)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create import dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*")
	if err != nil {
		return fmt.Errorf("create temp mapping: %w", err)
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return fmt.Errorf("write temp mapping: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("close temp mapping: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0600); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("chmod temp mapping: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("rename mapping: %w", err)
	}
	return nil
}

// LockMapping takes an exclusive lock on the mapping file via an O_EXCL sidecar
// lock file, serializing concurrent imports of the same repo. Returns an unlock
// function. Fails immediately (no waiting) when another import holds the lock.
func LockMapping(cacheDir string, repoURL protocol.RepoID, mapFile string) (func(), error) {
	path := ResolveMappingPath(cacheDir, repoURL, mapFile) + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create import dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("another import is running for this repo: remove the lock file %s if it crashed", path)
		}
		return nil, fmt.Errorf("create mapping lock: %w", err)
	}
	fmt.Fprintf(f, "%d\n", os.Getpid())
	f.Close()
	return func() { os.Remove(path) }, nil
}

// IsMapped checks if an external ID has already been imported.
func (m *MappingFile) IsMapped(key string) bool {
	_, ok := m.Items[key]
	return ok
}

// Record adds a mapping entry.
func (m *MappingFile) Record(key string, item MappedItem) {
	m.Items[key] = item
}

// GetHash returns the GitSocial commit hash for a mapped item.
func (m *MappingFile) GetHash(key string) string {
	if item, ok := m.Items[key]; ok {
		return item.Hash
	}
	return ""
}

// SetUpdatedAt records the platform's updated_at timestamp for a mapped item; a zero time is not stored.
func (m *MappingFile) SetUpdatedAt(key string, t time.Time) {
	if item, ok := m.Items[key]; ok && !t.IsZero() {
		item.UpdatedAt = t.Format(time.RFC3339)
		m.Items[key] = item
	}
}

// GetUpdatedAt returns the stored updated_at timestamp for a mapped item.
func (m *MappingFile) GetUpdatedAt(key string) string {
	if item, ok := m.Items[key]; ok {
		return item.UpdatedAt
	}
	return ""
}

// RebuildMapping scans extension branches for commits with origin metadata in the repository of the mapping
// and rebuilds the mapping file from git history. Returns the count of recovered entries.
func RebuildMapping(ws gitmsg.Workspace, mapping *MappingFile) int {
	exts := []string{"social", "pm", "release", "review"}
	branches := make([]string, len(exts))
	for i, ext := range exts {
		branches[i] = gitmsg.GetExtBranch(ws.Dir, ext)
	}
	recovered := 0
	for _, branch := range branches {
		commits, err := git.GetCommits(ws.Dir, &git.GetCommitsOptions{Branch: branch})
		if err != nil {
			continue
		}
		for _, c := range commits {
			msg := protocol.ParseMessage(c.Message)
			if msg == nil {
				continue
			}
			if _, hasEdits := msg.Header.Fields["edits"]; hasEdits {
				continue
			}
			origin := protocol.ExtractOrigin(&msg.Header)
			if origin == nil || origin.URL == "" {
				continue
			}
			itemType, externalID := reverseMapOriginURL(origin.URL, mapping.RepoURL)
			if itemType == "" {
				continue
			}
			// Milestones are keyed by title (their ExternalID), but the origin URL
			// only carries the platform number. Recover the title from the commit
			// subject so the rebuilt key matches the create-time key. Otherwise a
			// cache/mapping wipe re-imports every milestone as a duplicate.
			if itemType == "milestone" {
				if subject, _ := protocol.SplitSubjectBody(msg.Content); subject != "" {
					externalID = subject
				}
			}
			if mapping.Source == "" && origin.Platform != "" {
				mapping.Source = origin.Platform
			}
			platform := origin.Platform
			if platform == "" {
				platform = mapping.Source
			}
			key := MappingKey(platform, itemType, externalID)
			if mapping.IsMapped(key) {
				continue
			}
			mapping.Record(key, MappedItem{Hash: c.Hash, Branch: branch, Type: itemType})
			recovered++
		}
	}
	return recovered
}

// reverseMapOriginURL extracts item type and external ID from the path of an origin URL after the repository of the import, as the writer joins them, by host and path; a URL of another repository gives none.
func reverseMapOriginURL(originURL string, repoURL protocol.RepoID) (itemType, externalID string) {
	prefix, origin := hostAndPath(string(repoURL))+"/", hostAndPath(originURL)
	if repoURL == "" || len(origin) <= len(prefix) || !strings.EqualFold(origin[:len(prefix)], prefix) {
		return "", ""
	}
	path := origin[len(prefix):]
	switch {
	// GitHub paths
	case strings.HasPrefix(path, "milestone/"):
		return "milestone", strings.TrimPrefix(path, "milestone/")
	case strings.HasPrefix(path, "issues/"):
		return splitCommentFragment("issue", strings.TrimPrefix(path, "issues/"), "#issuecomment-")
	case strings.HasPrefix(path, "releases/tag/"):
		return "release", strings.TrimPrefix(path, "releases/tag/")
	case strings.HasPrefix(path, "pull/"):
		return splitCommentFragment("pr", strings.TrimPrefix(path, "pull/"), "#issuecomment-")
	case strings.HasPrefix(path, "discussions/"):
		suffix := strings.TrimPrefix(path, "discussions/")
		if fragIdx := strings.Index(suffix, "#discussioncomment-"); fragIdx != -1 {
			return "comment", suffix[fragIdx+len("#discussioncomment-"):]
		}
		return "post", suffix
	// GitLab paths (/-/ prefix)
	case strings.HasPrefix(path, "-/milestones/"):
		return "milestone", strings.TrimPrefix(path, "-/milestones/")
	case strings.HasPrefix(path, "-/issues/"):
		return splitCommentFragment("issue", strings.TrimPrefix(path, "-/issues/"), "#note_")
	case strings.HasPrefix(path, "-/releases/"):
		return "release", strings.TrimPrefix(path, "-/releases/")
	case strings.HasPrefix(path, "-/merge_requests/"):
		return splitCommentFragment("pr", strings.TrimPrefix(path, "-/merge_requests/"), "#note_")
	}
	return "", ""
}

// hostAndPath returns the text of a URL with no scheme and no user information, so one repository under two schemes gives one text.
func hostAndPath(text string) string {
	_, rest, found := strings.Cut(text, "://")
	if !found {
		rest = text
	}
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	return rest[strings.LastIndex(authority, "@")+1:]
}

// splitCommentFragment maps an item path suffix to either the item itself or,
// when the given comment fragment is present, its conversation comment.
func splitCommentFragment(itemType, suffix, fragment string) (string, string) {
	if fragIdx := strings.Index(suffix, fragment); fragIdx != -1 {
		return itemType + "-comment", suffix[fragIdx+len(fragment):]
	}
	return itemType, suffix
}

// MappedExternalIDs extracts external IDs by type from the mapping for a given platform.
// Returns a map with "type:externalID" keys suitable for FetchOptions.SkipExternalIDs.
func MappedExternalIDs(mapping *MappingFile, platform string) map[string]bool {
	ids := make(map[string]bool, len(mapping.Items))
	for key := range mapping.Items {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) < 3 || parts[0] != platform {
			continue
		}
		ids[parts[1]+":"+parts[2]] = true
	}
	return ids
}

// CountMapped returns counts of previously imported items by type from the mapping file.
// Only types present in found (>= 0) are included; others are set to -1 (hidden by FormatItemCounts).
func CountMapped(mapping *MappingFile, found ItemCounts) ItemCounts {
	counts := ItemCounts{Issues: -1, PRs: -1, Releases: -1, Discussions: -1}
	var issues, prs, releases, posts int
	for key := range mapping.Items {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) < 3 {
			continue
		}
		switch parts[1] {
		case "issue":
			issues++
		case "pr":
			prs++
		case "release":
			releases++
		case "post":
			posts++
		}
	}
	if found.Issues >= 0 {
		counts.Issues = issues
	}
	if found.PRs >= 0 {
		counts.PRs = prs
	}
	if found.Releases >= 0 {
		counts.Releases = releases
	}
	if found.Discussions >= 0 {
		counts.Discussions = posts
	}
	return counts
}

// ResolveMappingPath returns the mapping file path for a repository (also shown to the user).
func ResolveMappingPath(cacheDir string, repoURL protocol.RepoID, mapFile string) string {
	if mapFile != "" {
		clean := filepath.Clean(mapFile)
		if filepath.IsAbs(clean) {
			return clean
		}
		wd, _ := os.Getwd()
		return filepath.Join(wd, clean)
	}
	return filepath.Join(cacheDir, "imports", site.RepoSlug(repoURL)+".json")
}
