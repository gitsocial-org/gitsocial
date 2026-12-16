// site_counts.go - the sidebar counts of the app: the open items of each list and the commits of the default branch

package site

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// siteCountsKey is the counts document that the sidebar of the app reads.
const siteCountsKey = ".gitsocial/site/counts.json"

// siteCountsDoc is the counts.json document; Commits is absent when the code index is not complete.
type siteCountsDoc struct {
	V       int            `json:"v"`
	Items   map[string]int `json:"items"`
	Commits *int           `json:"commits,omitempty"`
}

// putSiteCounts writes counts.json from the roots of the item indexes, only when each is complete, and the commit count only from a complete code index.
func putSiteCounts(client *objstore.Client, prefix string, manifests map[string]*siteShardManifest, roots map[string][]*sitePageItem, commits int, defaultBranch string) error {
	if !siteCorporaComplete(manifests) {
		return nil
	}
	codeComplete, err := siteCodeIndexComplete(client, prefix, defaultBranch)
	if err != nil {
		return err
	}
	doc := siteCountsDoc{V: 1, Items: siteItemCounts(roots)}
	if codeComplete {
		doc.Commits = &commits
	}
	comp, err := objstore.CompressJSON(doc, objstore.BrotliQualityFull)
	if err != nil {
		return fmt.Errorf("compress site counts: %w", err)
	}
	return objstore.PutCompressed(client, prefix+siteCountsKey, comp, "")
}

// writeSiteIndexCounts writes counts.json of a site with no pages from the metadata index and the code index, with no bodies.
func writeSiteIndexCounts(client *objstore.Client, prefix string, refs map[string]string, defaultBranch string) error {
	manifests, _, err := readSitePagesManifests(client, prefix, refs)
	if err != nil {
		return err
	}
	metas := map[string][]sitePageMsg{}
	for ext, m := range manifests {
		if metas[ext], err = readSitePagesMeta(client, prefix, ext, m); err != nil {
			return fmt.Errorf("read pages index %s: %w", ext, err)
		}
	}
	commits, _, err := readSiteCommitEntries(client, prefix, defaultBranch)
	if err != nil {
		return err
	}
	return putSiteCounts(client, prefix, manifests, buildSitePageThreads(metas), len(commits), defaultBranch)
}

// siteCodeIndexComplete reports whether the code index holds each commit of the default branch, as readSiteCommitEntries reports it.
func siteCodeIndexComplete(client *objstore.Client, prefix, defaultBranch string) (bool, error) {
	if defaultBranch == "" {
		return false, nil
	}
	m, err := readItemsManifest(client, prefix, siteCodeExt)
	if err != nil || m == nil {
		return false, err
	}
	return m.Complete, nil
}
