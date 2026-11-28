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
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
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

// EnumerateLists returns the ID of each live list of an extension by resolve.Lists, in the order of the IDs.
func EnumerateLists(workdir, extension string) ([]string, error) {
	tips, err := ReadStateTips(workdir, fmt.Sprintf("refs/gitmsg/%s/lists/", extension))
	if err != nil {
		return nil, fmt.Errorf("enumerate lists: %w", err)
	}
	lists := resolve.Lists(tips)
	names := make([]string, 0, len(lists))
	for _, l := range lists {
		names = append(names, l.ID)
	}
	return names, nil
}

// ReadList reads a live list by resolve.Lists, its metadata and its members, from the per-element refs; nil when the list is not live.
func ReadList(workdir, extension, name string) (*ListData, error) {
	tips, err := ReadStateTips(workdir, fmt.Sprintf("refs/gitmsg/%s/lists/%s/", extension, name))
	if err != nil {
		return nil, fmt.Errorf("read list: %w", err)
	}
	// The prefix of the list admits one list.
	lists := resolve.Lists(tips)
	if len(lists) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(lists[0].Meta)
	if err != nil {
		return nil, fmt.Errorf("read list metadata: %w", err)
	}
	var data ListData
	if err := json.Unmarshal(raw, &data); err != nil {
		slog.Warn("list data JSON parse", "error", err, "extension", extension, "name", name)
		return nil, nil
	}
	data.Repositories = lists[0].Members
	return &data, nil
}

// ListMetaLive reports whether the _meta ref path of a list is live; on a file system that ignores case it also finds a list whose ID differs only in case.
func ListMetaLive(workdir, extension, name string) bool {
	_, live := ReadStateRef(workdir, refPath(extension, name))
	return live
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
	data, err := ReadList(workdir, extension, name)
	if err != nil {
		return err
	}
	var members []string
	if data != nil {
		members = data.Repositories
	}
	for _, member := range members {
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
	data, err := ReadList(workdir, extension, listName)
	if err != nil || data == nil {
		return time.Time{}, "", false
	}
	for _, memberRef := range data.Repositories {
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
