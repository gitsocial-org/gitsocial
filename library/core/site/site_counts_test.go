// site_counts_test.go - counts.json: the same counts with and without pages, after a push, and none from a partial index

package site

import (
	"fmt"
	"maps"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// pmMessage builds a pm message of the given type and state.
func pmMessage(subject, typ, state string) string {
	return subject + "\n\nGitMsg: ext=\"pm\"; type=\"" + typ + "\"; state=\"" + state + "\"; v=\"0.1.0\""
}

// seedCountsBucket seeds three commits on main and an item of each counted list with the pages on or off, builds the site, and returns the pm and main shas.
func seedCountsBucket(t *testing.T, pages bool) (*objstore.Client, []string, []string) {
	t.Helper()
	client, _ := testClient(t)
	site := pagesTestSite()
	if !pages {
		delete(site, "pages")
	}
	seedPagesConfig(t, client, site)
	main := seedCodeBranch(t, client, "", "counts ", 3)
	pm := seedExtMessages(t, client, "pm", "", []pageMsgSpec{
		{msg: pmMessage("Open issue", "issue", "open")},
		{msg: pmMessage("Closed issue", "issue", "closed")},
		{msg: pmMessage("First milestone", "milestone", "open")},
		{msg: pmMessage("First sprint", "sprint", "active")},
	})
	seedExtMessages(t, client, "review", "", []pageMsgSpec{
		{msg: "Open change\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:open\"; v=\"0.1.0\""},
		{msg: "Merged change\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"merged\"; base=\"#branch:main\"; head=\"#branch:done\"; v=\"0.1.0\""},
	})
	seedExtMessages(t, client, "release", "", []pageMsgSpec{{msg: "Ship it\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v1.0.0\"; v=\"0.1.0\""}})
	seedExtMessages(t, client, "memo", "", []pageMsgSpec{{msg: "A memo\n\nGitMsg: ext=\"memo\"; type=\"memo\"; v=\"0.1.0\""}})
	if pending, _ := buildCodePages(t, client); pending {
		t.Fatal("the first pass has work left")
	}
	return client, pm, main
}

// readSiteCounts reads counts.json; found is false when it is absent.
func readSiteCounts(t *testing.T, client *objstore.Client) (siteCountsDoc, bool) {
	t.Helper()
	var doc siteCountsDoc
	found, err := objstore.ReadCompressedJSON(client, siteCountsKey, &doc)
	if err != nil {
		t.Fatalf("read counts: %v", err)
	}
	return doc, found
}

// TestSiteCounts_equalWithAndWithoutPages: a site with pages off has the same counts as the same bucket with pages on.
func TestSiteCounts_equalWithAndWithoutPages(t *testing.T) {
	want := map[string]int{"issues": 1, "milestones": 1, "sprints": 1, "prs": 1, "releases": 1, "memos": 1}
	docs := make([]siteCountsDoc, 0, 2)
	for _, pages := range []bool{true, false} {
		client, _, _ := seedCountsBucket(t, pages)
		doc, found := readSiteCounts(t, client)
		if !found {
			t.Fatalf("pages %v: no counts.json", pages)
		}
		if doc.V != 1 || !maps.Equal(doc.Items, want) || doc.Commits == nil || *doc.Commits != 3 {
			t.Errorf("pages %v: counts = %+v (commits %v), want v 1, %v and 3 commits", pages, doc, doc.Commits, want)
		}
		docs = append(docs, doc)
	}
	if !maps.Equal(docs[0].Items, docs[1].Items) || docs[0].Commits == nil || docs[1].Commits == nil || *docs[0].Commits != *docs[1].Commits {
		t.Errorf("counts with pages %+v differ from counts without pages %+v", docs[0], docs[1])
	}
}

// TestSiteCounts_followAPush: with pages off, a push that closes an issue and adds a commit changes the counts.
func TestSiteCounts_followAPush(t *testing.T) {
	client, pm, main := seedCountsBucket(t, false)
	seedExtMessages(t, client, "pm", pm[len(pm)-1], []pageMsgSpec{{msg: "Open issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; edits=\"#commit:" + pm[0][:12] + "@gitmsg/pm\"; state=\"closed\"; v=\"0.1.0\""}})
	seedCodeBranch(t, client, main[len(main)-1], "more ", 1)
	buildCodePages(t, client)
	doc, found := readSiteCounts(t, client)
	if !found || doc.Items["issues"] != 0 || doc.Commits == nil || *doc.Commits != 4 {
		t.Errorf("counts after the push = %+v (found %v, commits %v), want 0 issues and 4 commits", doc, found, doc.Commits)
	}
}

// TestSiteCounts_notFromAPartialIndex: an item index that is not complete writes no counts, and a code index that is not complete writes no commit count.
func TestSiteCounts_notFromAPartialIndex(t *testing.T) {
	for _, pages := range []bool{true, false} {
		t.Run(fmt.Sprintf("pages %v", pages), func(t *testing.T) {
			withTestShardCount(func() {
				client, pm, _ := seedCountsBucket(t, pages)
				if err := client.Delete(siteCountsKey); err != nil {
					t.Fatalf("delete counts: %v", err)
				}
				// An older-version manifest that is not complete takes the bootstrap, which the walk budget cuts short.
				stale, _ := readItemsManifest(client, "", "pm")
				stale.Version, stale.Complete = shardUnsaltedVersion, false
				if err := putShardManifest(client, itemsCorpus, "", "pm", stale); err != nil {
					t.Fatalf("plant the stale manifest: %v", err)
				}
				seedExtMessages(t, client, "pm", pm[len(pm)-1], []pageMsgSpec{{msg: pmMessage("New issue", "issue", "open")}})
				withTestWalkBudget(2, func() { buildCodePages(t, client) })
				if m, _ := readItemsManifest(client, "", "pm"); m == nil || m.Complete {
					t.Fatal("the pm index is complete after the cut pass")
				}
				if _, found := readSiteCounts(t, client); found {
					t.Error("a partial item index wrote counts.json")
				}
				buildCodePages(t, client)
				if doc, found := readSiteCounts(t, client); !found || doc.Items["issues"] != 2 {
					t.Errorf("counts after the backfill = %+v (found %v), want 2 issues", doc, found)
				}
			})
		})
	}
	// A code index that is not complete leaves the commit count out.
	client, _, _ := seedCountsBucket(t, false)
	code, _ := readItemsManifest(client, "", siteCodeExt)
	code.Complete = false
	if err := putShardManifest(client, itemsCorpus, "", siteCodeExt, code); err != nil {
		t.Fatalf("plant the code manifest: %v", err)
	}
	if _, _, err := rebuildSitePages(client, "", pagesRefs(client, t), "main", nil, nil, objstore.SiteOverride{}); err != nil {
		t.Fatalf("rebuildSitePages: %v", err)
	}
	if doc, found := readSiteCounts(t, client); !found || doc.Commits != nil || doc.Items["issues"] != 1 {
		t.Errorf("counts from a partial code index = %+v (found %v, commits %v), want the items and no commits", doc, found, doc.Commits)
	}
}
