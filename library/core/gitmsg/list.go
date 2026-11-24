// list.go - Lists as state refs: metadata at <name>/_meta, one ref per member at <name>/items/<hash>
package gitmsg

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

type ListData struct {
	Version      string   `json:"version"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Repositories []string `json:"repositories,omitempty"`
}

const (
	itemsSubpath = "/items/"
	metaSubpath  = "/_meta"
)

// refPath returns the git ref path for a list's metadata. Stored under
// `<name>/_meta` so the parent `<name>/` namespace can host items.
func refPath(extension, name string) string {
	return fmt.Sprintf("refs/gitmsg/%s/lists/%s%s", extension, name, metaSubpath)
}

// itemRefPath returns the per-member ref name for a list.
func itemRefPath(extension, name, memberRef string) string {
	h := sha256.Sum256([]byte(memberRef))
	return fmt.Sprintf("refs/gitmsg/%s/lists/%s%s%s",
		extension, name, itemsSubpath, hex.EncodeToString(h[:6]))
}

// EnumerateLists returns the name of each list of an extension whose _meta ref is live.
func EnumerateLists(workdir, extension string) ([]string, error) {
	refs, err := git.ListRefs(workdir, fmt.Sprintf("%s/lists/", extension))
	if err != nil {
		return nil, err
	}
	prefix := fmt.Sprintf("%s/lists/", extension)
	seen := make(map[string]struct{})
	var names []string
	for _, ref := range refs {
		stripped := strings.TrimPrefix(ref, prefix)
		if stripped == "" {
			continue
		}
		// Every ref under lists/ is <name>/_meta or <name>/items/<h>, so the first segment is the name.
		if i := strings.Index(stripped, "/"); i >= 0 {
			stripped = stripped[:i]
		}
		if _, ok := seen[stripped]; ok {
			continue
		}
		seen[stripped] = struct{}{}
		if _, live := ReadStateRef(workdir, refPath(extension, stripped)); live {
			names = append(names, stripped)
		}
	}
	return names, nil
}

// ReadList reads a list's metadata and its member set from the per-element refs.
func ReadList(workdir, extension, name string) (*ListData, error) {
	data := readListMetadata(workdir, extension, name)
	if data == nil {
		return nil, nil
	}
	data.Repositories = readListMembers(workdir, extension, name)
	return data, nil
}

// WriteList writes the list's metadata; Repositories is stripped, since members live in per-element refs.
func WriteList(workdir, extension, name string, data ListData) error {
	data.Repositories = nil
	ref := refPath(extension, name)
	content, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal list metadata: %w", err)
	}
	var parent string
	if existingHash, err := git.ReadRef(workdir, ref); err == nil {
		parent = existingHash
	}
	commitHash, err := git.CreateCommitTree(workdir, string(content), parent)
	if err != nil {
		return fmt.Errorf("create list metadata commit: %w", err)
	}
	return git.WriteRef(workdir, ref, commitHash)
}

// AddListMember adds a member ref (`https://x/y#branch:main`) to the named list; a live member is left as it is.
func AddListMember(workdir, extension, name, memberRef string) error {
	if memberRef == "" {
		return fmt.Errorf("empty member ref")
	}
	if _, err := AddStateRef(workdir, itemRefPath(extension, name, memberRef), memberRef+"\n"); err != nil {
		return fmt.Errorf("add list member: %w", err)
	}
	return nil
}

// RemoveListMember tombstones a member ref of the list; a member that is not live is a no-op.
func RemoveListMember(workdir, extension, name, memberRef string) error {
	if memberRef == "" {
		return nil
	}
	if _, err := RemoveStateRef(workdir, itemRefPath(extension, name, memberRef)); err != nil {
		return fmt.Errorf("remove list member: %w", err)
	}
	return nil
}

// DeleteList tombstones each live member ref of a list and then its _meta ref.
func DeleteList(workdir, extension, name string) error {
	for _, member := range readListMembers(workdir, extension, name) {
		if err := RemoveListMember(workdir, extension, name, member); err != nil {
			return err
		}
	}
	if _, err := RemoveStateRef(workdir, refPath(extension, name)); err != nil {
		return fmt.Errorf("delete list: %w", err)
	}
	return nil
}

// FindListAdditionTime finds when a member was added by reading the item-ref's commit timestamp.
func FindListAdditionTime(workdir, extension, listName, targetURL string) (time.Time, string, bool) {
	normalizedTarget := protocol.NormalizeURL(targetURL)
	for _, memberRef := range readListMembers(workdir, extension, listName) {
		parts := strings.Split(memberRef, "#branch:")
		if protocol.NormalizeURL(parts[0]) != normalizedTarget {
			continue
		}
		itemRef := itemRefPath(extension, listName, memberRef)
		hash, err := git.ReadRef(workdir, itemRef)
		if err != nil {
			continue
		}
		commits, err := git.GetCommits(workdir, &git.GetCommitsOptions{
			Branch: hash,
			Limit:  1,
		})
		if err != nil || len(commits) == 0 {
			continue
		}
		return commits[0].Timestamp, commits[0].Hash, true
	}
	return time.Time{}, "", false
}

// readListMetadata reads the metadata commit at the list's _meta ref, or nil when it does not resolve or is a tombstone.
func readListMetadata(workdir, extension, name string) *ListData {
	hash, err := git.ReadRef(workdir, refPath(extension, name))
	if err != nil {
		return nil
	}
	msg, err := git.GetCommitMessage(workdir, hash)
	if err != nil {
		slog.Debug("read list commit message", "error", err, "extension", extension, "name", name)
		return nil
	}
	if strings.TrimSpace(msg) == "" {
		return nil
	}
	var data ListData
	if err := json.Unmarshal([]byte(strings.TrimSpace(msg)), &data); err != nil {
		slog.Warn("list data JSON parse", "error", err, "extension", extension, "name", name)
		return nil
	}
	return &data
}

// readListMembers returns the member refs for a list by reading every
// per-element ref under <list>/items/.
func readListMembers(workdir, extension, name string) []string {
	prefix := fmt.Sprintf("%s/lists/%s%s", extension, name, itemsSubpath)
	refs, err := git.ListRefs(workdir, prefix)
	if err != nil || len(refs) == 0 {
		return nil
	}
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		hash, err := git.ReadRef(workdir, "refs/gitmsg/"+ref)
		if err != nil {
			continue
		}
		msg, err := git.GetCommitMessage(workdir, hash)
		if err != nil {
			continue
		}
		member := strings.TrimSpace(msg)
		if member != "" {
			out = append(out, member)
		}
	}
	return out
}
