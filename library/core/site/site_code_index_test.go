// site_code_index_test.go - the CODE items index (one merged corpus across every
// code branch) and its bodies corpus. Mirrors the ext site_items tests over
// an in-process memBucket seeding real loose commit objects: bootstrap across
// pushes with a small budget, incremental append, multi-branch dedup +
// attribution, and force-push repair (a rewrite dropping a commit from one branch
// while it survives on another rebuilds the affected shards).

package site

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// codeTipsOf builds the code-tip list from a refname→sha map with the given
// default branch (the same shape codeBranchTips takes).
func codeTipsOf(refs map[string]string, defaultBranch string) []codeTip {
	return codeBranchTips(refs, defaultBranch)
}

// mustUpdateCode runs updateSiteCodeIndex over the current code tips (default
// branch = "main") and fails on any error (the code corpus's repair contract:
// with a manifest present no state may error).
func mustUpdateCode(t *testing.T, client *objstore.Client, refs map[string]string, defaultBranch string) {
	t.Helper()
	// defaultBranch is threaded from the caller so the attribution tests can vary
	// it; it is validated against the refs so an absent default is a no-op (every
	// commit then attributes to the first branch that reached it).
	if _, ok := refs["refs/heads/"+defaultBranch]; !ok && defaultBranch != "" {
		defaultBranch = ""
	}
	if err := updateSiteCodeIndex(client, "", codeTipsOf(refs, defaultBranch), defaultBranch, nil); err != nil {
		t.Fatalf("updateSiteCodeIndex: %v", err)
	}
}

// codeCorpusShas reads the code corpus's full sha sequence oldest-first (every
// sealed shard then the head).
func codeCorpusShas(t *testing.T, client *objstore.Client) []string {
	t.Helper()
	m, err := readItemsManifest(client, "", siteCodeExt)
	if err != nil || m == nil {
		t.Fatalf("code manifest: %v (nil=%v)", err, m == nil)
	}
	return corpusShas(t, client, m, siteItemsDir, siteItemsHeadKey, siteCodeExt)
}

// codeCorpusEntries reads every code entry (sealed shards then head) as metadata
// entries, oldest-first, so a test can assert per-commit Branch attribution.
func codeCorpusEntries(t *testing.T, client *objstore.Client) []siteMetaEntry {
	t.Helper()
	m, err := readItemsManifest(client, "", siteCodeExt)
	if err != nil || m == nil {
		t.Fatalf("code manifest: %v (nil=%v)", err, m == nil)
	}
	out := make([]siteMetaEntry, 0, len(m.Shards))
	for _, s := range m.Shards {
		entries, err := readItemsHeadEntries(client, siteItemsDir(siteCodeExt)+s.Key)
		if err != nil {
			t.Fatalf("read shard %s: %v", s.Key, err)
		}
		out = append(out, entries...)
	}
	head, err := readItemsHeadEntries(client, siteItemsHeadKey(siteCodeExt))
	if err != nil {
		t.Fatalf("read head: %v", err)
	}
	return append(out, head...)
}

// assertCodeBodies asserts the code bodies corpus is at the items tip and holds the message of every indexed commit.
func assertCodeBodies(t *testing.T, client *objstore.Client) {
	t.Helper()
	items, err := readItemsManifest(client, "", siteCodeExt)
	if err != nil || items == nil {
		t.Fatalf("code manifest: %v (nil=%v)", err, items == nil)
	}
	bodies, err := readBodiesManifest(client, "", siteCodeExt)
	if err != nil || bodies == nil {
		t.Fatalf("code bodies manifest: %v (nil=%v)", err, bodies == nil)
	}
	if bodies.Tip != items.Tip {
		t.Fatalf("bodies tip %s, items tip %s", bodies.Tip[:8], items.Tip[:8])
	}
	messages := map[string]string{}
	keys := make([]string, 0, 1+len(bodies.Shards))
	keys = append(keys, bodiesHeadKey(siteCodeExt))
	for _, s := range bodies.Shards {
		keys = append(keys, siteBodiesDir(siteCodeExt)+s.Key)
	}
	for _, key := range keys {
		entries, err := readBodyDocItems(client, key)
		if err != nil {
			t.Fatalf("read %s: %v", key, err)
		}
		for _, e := range entries {
			messages[e.SHA] = e.Message
		}
	}
	for _, e := range codeCorpusEntries(t, client) {
		msg, ok := messages[e.SHA]
		if !ok || subjectOf(msg) != e.Subject {
			t.Fatalf("indexed commit %s has no body in bodies/code (found=%v)", e.SHA[:8], ok)
		}
	}
}

// branchOf returns the attributed branch of a sha in a code entry list ("" when
// absent).
func branchOf(entries []siteMetaEntry, sha string) string {
	for _, e := range entries {
		if e.SHA == sha {
			return e.Branch
		}
	}
	return ""
}

// TestCode_BootstrapSingleBranch: a linear main branch indexes in one push, and
// every commit is attributed to the default branch.
func TestCode_BootstrapSingleBranch(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		shas := seedChain(t, client, "", "", 6)
		refs := map[string]string{"refs/heads/main": shas[5]}
		mustUpdateCode(t, client, refs, "main")
		m, err := readItemsManifest(client, "", siteCodeExt)
		if err != nil || m == nil {
			t.Fatalf("manifest: %v (nil=%v)", err, m == nil)
		}
		if !m.Complete {
			t.Fatalf("small branch should complete in one push")
		}
		assertCodeBodies(t, client)
		got := codeCorpusShas(t, client)
		if len(got) != 6 {
			t.Fatalf("covered %d commits, want 6", len(got))
		}
		entries := codeCorpusEntries(t, client)
		for _, sha := range shas {
			if b := branchOf(entries, sha); b != "main" {
				t.Fatalf("commit %s attributed %q, want main", sha[:8], b)
			}
		}
	})
}

// TestCode_MultiBranchDedupAndAttribution: a feature branch off main; the shared
// base is attributed to main (default wins), the feature-only commits to the
// feature branch, and every commit appears once.
func TestCode_MultiBranchDedupAndAttribution(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		base := seedChain(t, client, "", "", 3) // shared main history
		mainTip := base[2]
		mainExtra := seedChain(t, client, mainTip, "main-", 2) // main advances
		featTip := seedChain(t, client, mainTip, "feat-", 2)   // feature off the base
		refs := map[string]string{
			"refs/heads/main":      mainExtra[1],
			"refs/heads/feature/x": featTip[1],
		}
		mustUpdateCode(t, client, refs, "main")
		got := codeCorpusShas(t, client)
		// base(3) + mainExtra(2) + featTip(2) = 7 distinct commits, no dup.
		if len(got) != 7 {
			t.Fatalf("covered %d commits, want 7 (dedup failed?)", len(got))
		}
		entries := codeCorpusEntries(t, client)
		for _, sha := range append(append([]string{}, base...), mainExtra...) {
			if b := branchOf(entries, sha); b != "main" {
				t.Fatalf("main commit %s attributed %q, want main", sha[:8], b)
			}
		}
		for _, sha := range featTip {
			if b := branchOf(entries, sha); b != "feature/x" {
				t.Fatalf("feature commit %s attributed %q, want feature/x", sha[:8], b)
			}
		}
	})
}

// TestCode_BootstrapResumesAcrossPushes: a branch larger than the walk budget
// bootstraps over several pushes, each prepending an older segment, until the
// root is reached and the manifest is complete with full coverage.
func TestCode_BootstrapResumesAcrossPushes(t *testing.T) {
	withTestShardCount(func() {
		withTestWalkBudget(5, func() {
			client, _ := testClient(t)
			shas := seedChain(t, client, "", "", 13)
			refs := map[string]string{"refs/heads/main": shas[12]}

			mustUpdateCode(t, client, refs, "main")
			c1, err := readItemsCursor(client, "", siteCodeExt)
			if err != nil || c1 == nil {
				t.Fatalf("push 1 left no cursor: %v (nil=%v)", err, c1 == nil)
			}
			m1, _ := readItemsManifest(client, "", siteCodeExt)
			if m1 == nil || m1.Complete {
				t.Fatalf("push 1 manifest must be incomplete")
			}

			// Backfill pushes until complete (bounded).
			for i := 0; i < 10; i++ {
				assertCodeBodies(t, client)
				m, _ := readItemsManifest(client, "", siteCodeExt)
				if m != nil && m.Complete {
					break
				}
				mustUpdateCode(t, client, refs, "main")
			}
			m, err := readItemsManifest(client, "", siteCodeExt)
			if err != nil || m == nil || !m.Complete {
				t.Fatalf("bootstrap never completed: %v (nil=%v)", err, m == nil)
			}
			if c, _ := readItemsCursor(client, "", siteCodeExt); c != nil {
				t.Fatalf("completed bootstrap left a cursor")
			}
			got := codeCorpusShas(t, client)
			if len(got) != 13 {
				t.Fatalf("covered %d commits, want 13", len(got))
			}
			for i, sha := range shas {
				if got[i] != sha {
					t.Fatalf("covered sha %d = %s, want %s", i, got[i][:8], sha[:8])
				}
			}
		})
	})
}

// TestCode_AppendNewCommits: a second push with the branch advanced appends only
// the new commits, keeping the sealed prefix.
func TestCode_AppendNewCommits(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		shas := seedChain(t, client, "", "", 6)
		refs := map[string]string{"refs/heads/main": shas[5]}
		mustUpdateCode(t, client, refs, "main")
		shas = append(shas, seedChain(t, client, shas[5], "", 3)...)
		refs["refs/heads/main"] = shas[8]
		mustUpdateCode(t, client, refs, "main")
		assertCodeBodies(t, client)
		got := codeCorpusShas(t, client)
		if len(got) != 9 {
			t.Fatalf("covered %d commits, want 9", len(got))
		}
		for i, sha := range shas {
			if got[i] != sha {
				t.Fatalf("covered sha %d = %s, want %s", i, got[i][:8], sha[:8])
			}
		}
	})
}

// TestCode_NoOpWhenUnchanged: a re-push with identical tips is a NO-OP (the code
// manifest is unchanged).
func TestCode_NoOpWhenUnchanged(t *testing.T) {
	withTestShardCount(func() {
		client, bucket := testClient(t)
		shas := seedChain(t, client, "", "", 6)
		refs := map[string]string{"refs/heads/main": shas[5]}
		mustUpdateCode(t, client, refs, "main")
		before := bucket.PutCount(siteItemsManifestKey(siteCodeExt))
		mustUpdateCode(t, client, refs, "main")
		after := bucket.PutCount(siteItemsManifestKey(siteCodeExt))
		if after != before {
			t.Fatalf("NO-OP re-wrote the manifest: %d -> %d PUTs", before, after)
		}
	})
}

// TestCode_ForcePushRebaseRepairsShards: a feature branch's commit is force-moved
// (rebased) so its old sha is dropped from that branch. The corpus is defined as
// "reachable from any current code tip", so if the commit is no longer reachable
// from ANY tip its shard membership changed and the repair path rebuilds the
// affected (head) shards. When it remains reachable from another branch it stays.
func TestCode_ForcePushRebaseRepairsShards(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		// main: linear base. feature: two commits off the base tip.
		base := seedChain(t, client, "", "", 3)
		mainTip := base[2]
		feat := seedChain(t, client, mainTip, "feat-", 2)
		refs := map[string]string{
			"refs/heads/main":      mainTip,
			"refs/heads/feature/x": feat[1],
		}
		mustUpdateCode(t, client, refs, "main")
		if got := len(codeCorpusShas(t, client)); got != 5 {
			t.Fatalf("initial coverage %d, want 5", got)
		}

		// Force-push: rebase the feature branch onto main with DIFFERENT shas
		// (rewrite), dropping the old feat commits from every tip.
		feat2 := seedChain(t, client, mainTip, "feat2-", 2)
		refs["refs/heads/feature/x"] = feat2[1]
		mustUpdateCode(t, client, refs, "main")

		got := codeCorpusShas(t, client)
		set := map[string]bool{}
		for _, s := range got {
			set[s] = true
		}
		// The rewritten feature shas must now be indexed; the old ones gone.
		for _, s := range feat2 {
			if !set[s] {
				t.Fatalf("rewritten feature commit %s missing after force-push", s[:8])
			}
		}
		for _, s := range feat {
			if set[s] {
				t.Fatalf("dropped feature commit %s still indexed after force-push", s[:8])
			}
		}
		// base + main tip already counted in base; total distinct = 3 + 2 = 5.
		if len(got) != 5 {
			t.Fatalf("post-force-push coverage %d, want 5", len(got))
		}
		m, _ := readItemsManifest(client, "", siteCodeExt)
		if m == nil || !m.Complete {
			t.Fatalf("post-force-push manifest not complete")
		}
		assertCodeBodies(t, client)
	})
}

// TestCode_ForcePushKeepsCommitReachableFromOtherBranch: a commit dropped from one
// branch but still reachable from another stays in the corpus (the multi-branch
// membership subtlety) — with default attribution winning once main reaches it.
func TestCode_ForcePushKeepsCommitReachableFromOtherBranch(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		base := seedChain(t, client, "", "", 2)
		shared := seedChain(t, client, base[1], "shared-", 2) // built on base
		// feature points at the shared tip; main points at base only, for now.
		refs := map[string]string{
			"refs/heads/main":      base[1],
			"refs/heads/feature/x": shared[1],
		}
		mustUpdateCode(t, client, refs, "main")
		entries := codeCorpusEntries(t, client)
		if branchOf(entries, shared[1]) != "feature/x" {
			t.Fatalf("shared commit should be feature-attributed initially, got %q", branchOf(entries, shared[1]))
		}

		// main advances to include the shared commits (merge-forward), then the
		// feature branch is deleted. The shared commits remain reachable from main
		// and must now be attributed to main (default wins).
		refs["refs/heads/main"] = shared[1]
		delete(refs, "refs/heads/feature/x")
		mustUpdateCode(t, client, refs, "main")

		got := codeCorpusShas(t, client)
		set := map[string]bool{}
		for _, s := range got {
			set[s] = true
		}
		for _, s := range shared {
			if !set[s] {
				t.Fatalf("shared commit %s dropped though reachable from main", s[:8])
			}
		}
		entries = codeCorpusEntries(t, client)
		for _, s := range shared {
			if b := branchOf(entries, s); b != "main" {
				t.Fatalf("shared commit %s attributed %q after main reached it, want main", s[:8], b)
			}
		}
		assertCodeBodies(t, client)
	})
}

// TestCode_DeleteWhenNoBranches: dropping every code branch deletes the corpus.
func TestCode_DeleteWhenNoBranches(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		shas := seedChain(t, client, "", "", 4)
		refs := map[string]string{"refs/heads/main": shas[3]}
		mustUpdateCode(t, client, refs, "main")
		if m, _ := readItemsManifest(client, "", siteCodeExt); m == nil {
			t.Fatalf("expected a code manifest after bootstrap")
		}
		mustUpdateCode(t, client, map[string]string{}, "main")
		if m, _ := readItemsManifest(client, "", siteCodeExt); m != nil {
			t.Fatalf("code manifest survived dropping every code branch")
		}
		if m, _ := readBodiesManifest(client, "", siteCodeExt); m != nil {
			t.Fatalf("code bodies manifest survived dropping every code branch")
		}
	})
}

// TestCode_NoDefaultBranchAttributesToReacher: with no default branch present,
// every commit attributes to the (sole) branch that reached it — the code walk
// must not require a default to produce a valid index.
func TestCode_NoDefaultBranchAttributesToReacher(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		shas := seedChain(t, client, "", "topic-", 4)
		refs := map[string]string{"refs/heads/topic": shas[3]}
		// Default branch "master" is NOT among the refs, so mustUpdateCode clears it.
		mustUpdateCode(t, client, refs, "master")
		entries := codeCorpusEntries(t, client)
		if len(codeCorpusShas(t, client)) != 4 {
			t.Fatalf("coverage %d, want 4", len(codeCorpusShas(t, client)))
		}
		for _, s := range shas {
			if b := branchOf(entries, s); b != "topic" {
				t.Fatalf("commit %s attributed %q, want topic", s[:8], b)
			}
		}
	})
}

// TestCode_GitmsgBranchesExcluded: gitmsg/* data branches never enter the code
// corpus even when passed among the refs.
func TestCode_GitmsgBranchesExcluded(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		code := seedChain(t, client, "", "", 4)
		data := seedChain(t, client, "", "gitmsg-", 3)
		refs := map[string]string{
			"refs/heads/main":          code[3],
			"refs/heads/gitmsg/social": data[2],
		}
		mustUpdateCode(t, client, refs, "main")
		got := codeCorpusShas(t, client)
		set := map[string]bool{}
		for _, s := range got {
			set[s] = true
		}
		for _, s := range data {
			if set[s] {
				t.Fatalf("gitmsg data commit %s leaked into the code corpus", s[:8])
			}
		}
		if len(got) != 4 {
			t.Fatalf("code coverage %d, want 4 (data branch excluded)", len(got))
		}
	})
}

// TestSiteCodeBodies_everyIndexedCommit: a commit's whole message, body included, is in bodies/code, and the bodies manifest commits before the items manifest.
func TestSiteCodeBodies_everyIndexedCommit(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		parent := ""
		for i := 0; i < 6; i++ {
			sha, loose := makeLooseCommit(t, parent, fmt.Sprintf("Subject %d\n\nBody paragraph %d", i, i), int64(1000+i))
			if err := client.Put("objects/"+sha[:2]+"/"+sha[2:], loose); err != nil {
				t.Fatalf("seed commit %d: %v", i, err)
			}
			parent = sha
		}
		mustUpdateCode(t, client, map[string]string{"refs/heads/main": parent}, "main")
		assertCodeBodies(t, client)
		head, err := readBodyDocItems(client, bodiesHeadKey(siteCodeExt))
		if err != nil || len(head) == 0 {
			t.Fatalf("bodies head: %v (len=%d)", err, len(head))
		}
		if newest := head[len(head)-1]; !strings.Contains(newest.Message, "Body paragraph 5") {
			t.Fatalf("newest body %q lacks its second paragraph", newest.Message)
		}

		failed, bucket := testClient(t)
		shas := seedChain(t, failed, "", "", 3)
		bucket.FailPut(bodiesManifestKey(siteCodeExt))
		if err := updateSiteCodeIndex(failed, "", codeTipsOf(map[string]string{"refs/heads/main": shas[2]}, "main"), "main", nil); err == nil {
			t.Fatalf("a failed bodies manifest write did not fail the rebuild")
		}
		if m, _ := readItemsManifest(failed, "", siteCodeExt); m != nil {
			t.Fatalf("the items manifest committed before the bodies manifest")
		}
	})
}

// TestSiteCodeBodies_olderBucketRepairs: a bucket with items/code/ and no bodies/code/ classifies as a repair, and the next push writes the corpus.
func TestSiteCodeBodies_olderBucketRepairs(t *testing.T) {
	withTestShardCount(func() {
		client, _ := testClient(t)
		shas := seedChain(t, client, "", "", 6)
		refs := map[string]string{"refs/heads/main": shas[5]}
		mustUpdateCode(t, client, refs, "main")
		if err := deleteBodiesSharded(client, "", siteCodeExt); err != nil {
			t.Fatalf("drop bodies: %v", err)
		}
		items, _ := readItemsManifest(client, "", siteCodeExt)
		head, _ := readItemsHeadEntries(client, siteItemsHeadKey(siteCodeExt))
		tip := codeCorpusTip(codeTipsOf(refs, "main"), "main")
		if got := classifyCodeState(items, nil, nil, len(head), 0, tip); got != actionRepair {
			t.Fatalf("a bucket with no code bodies classified %d, want repair", got)
		}
		mustUpdateCode(t, client, refs, "main")
		assertCodeBodies(t, client)
		if got := len(codeCorpusShas(t, client)); got != 6 {
			t.Fatalf("coverage %d after repair, want 6", got)
		}
	})
}

// TestSiteCodeBodies_tailRepairMidBootstrap: a tip that moves while a bootstrap is in flight repairs the tail of both corpora, and the backfill completes them together.
func TestSiteCodeBodies_tailRepairMidBootstrap(t *testing.T) {
	withTestShardCount(func() {
		withTestWalkBudget(5, func() {
			client, _ := testClient(t)
			shas := seedChain(t, client, "", "", 13)
			refs := map[string]string{"refs/heads/main": shas[12]}
			mustUpdateCode(t, client, refs, "main")
			if c, _ := readItemsCursor(client, "", siteCodeExt); c == nil {
				t.Fatalf("push 1 left no cursor")
			}
			shas = append(shas, seedChain(t, client, shas[12], "more-", 2)...)
			refs["refs/heads/main"] = shas[14]
			mustUpdateCode(t, client, refs, "main")
			assertCodeBodies(t, client)
			for i := 0; i < 10; i++ {
				if m, _ := readItemsManifest(client, "", siteCodeExt); m != nil && m.Complete {
					break
				}
				mustUpdateCode(t, client, refs, "main")
				assertCodeBodies(t, client)
			}
			if got := len(codeCorpusShas(t, client)); got != 15 {
				t.Fatalf("coverage %d, want 15", got)
			}
			if m, _ := readBodiesManifest(client, "", siteCodeExt); m == nil || !m.Complete {
				t.Fatalf("bodies manifest not complete after the backfill")
			}
		})
	})
}

// codeBranchCounts returns the count of code index entries for each attributed branch.
func codeBranchCounts(t *testing.T, client *objstore.Client) map[string]int {
	t.Helper()
	m, err := readItemsManifest(client, "", siteCodeExt)
	if err != nil {
		t.Fatal(err)
	}
	all, err := readAllShardEntries(client, "", siteCodeExt, itemsCorpus, m)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]int{}
	for _, e := range all {
		by[e.Branch]++
	}
	return by
}

// seedFeatureBucket writes a chain of five commits, main at the third and feature at the fifth, and a bucket HEAD of main.
func seedFeatureBucket(t *testing.T) (*objstore.Client, map[string]string) {
	t.Helper()
	client, _ := testClient(t)
	shas := seedChain(t, client, "", "code", 5)
	refs := map[string]string{"refs/heads/main": shas[2], "refs/heads/feature": shas[4]}
	for ref, sha := range refs {
		if err := client.Put(ref, []byte(sha+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}
	return client, refs
}

// TestSiteCodeIndex_defaultBranchOfTheBucket: the hook of a push from a checkout of feature attributes the commits that main reaches to main, the HEAD of the bucket.
func TestSiteCodeIndex_defaultBranchOfTheBucket(t *testing.T) {
	withTestShardCount(func() {
		client, refs := seedFeatureBucket(t)
		updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs, DefaultBranch: "feature"}, nil)
		if got := codeBranchCounts(t, client); got["main"] != 3 || got["feature"] != 2 {
			t.Errorf("code index by branch after a push from feature = %v, want main 3 and feature 2", got)
		}
		if entries, _, err := readSiteCommitEntries(client, "", "main"); err != nil || len(entries) != 3 {
			t.Errorf("commits page of main lists %d, %v, want 3", len(entries), err)
		}
	})
}

// TestSiteCodeIndex_rebuildsAfterADefaultBranchChange: an index built with main as the default branch is built again one time when the bucket HEAD names feature.
func TestSiteCodeIndex_rebuildsAfterADefaultBranchChange(t *testing.T) {
	withTestShardCount(func() {
		client, refs := seedFeatureBucket(t)
		mustUpdateCode(t, client, refs, "main")
		if err := client.Put("HEAD", []byte("ref: refs/heads/feature\n")); err != nil {
			t.Fatal(err)
		}
		updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs, DefaultBranch: "main"}, nil)
		if got := codeBranchCounts(t, client); got["feature"] != 5 {
			t.Errorf("code index by branch after the default branch moved = %v, want feature 5", got)
		}
		before, err := client.Get(siteItemsManifestKey(siteCodeExt))
		if err != nil {
			t.Fatal(err)
		}
		updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs, DefaultBranch: "main"}, nil)
		if after, err := client.Get(siteItemsManifestKey(siteCodeExt)); err != nil || string(after) != string(before) {
			t.Errorf("a second pass with the same default branch wrote the code index again: %v", err)
		}
	})
}

// seedCodeBucket writes a chain of n commits, main at the commit mainAt and feature at featureAt (from 1), and a bucket HEAD that names head.
func seedCodeBucket(t *testing.T, n, mainAt, featureAt int, head string) (*objstore.Client, map[string]string) {
	t.Helper()
	client, _ := testClient(t)
	shas := seedChain(t, client, "", "code", n)
	refs := map[string]string{"refs/heads/main": shas[mainAt-1], "refs/heads/feature": shas[featureAt-1]}
	for ref, sha := range refs {
		if err := client.Put(ref, []byte(sha+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.Put("HEAD", []byte("ref: refs/heads/"+head+"\n")); err != nil {
		t.Fatal(err)
	}
	return client, refs
}

// passesUntilComplete runs the hook of a push from a checkout of feature until the code index is complete, at most ten passes.
func passesUntilComplete(t *testing.T, client *objstore.Client, refs map[string]string) {
	t.Helper()
	for pass := 0; pass < 10; pass++ {
		updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs, DefaultBranch: "feature"}, nil)
		if m, err := readItemsManifest(client, "", siteCodeExt); err == nil && m != nil && m.Complete {
			return
		}
	}
	t.Fatal("the code index is not complete after ten passes")
}

// codeIndexByCommit returns the attributed branch of each commit of the code index.
func codeIndexByCommit(t *testing.T, client *objstore.Client) map[string]string {
	t.Helper()
	m, err := readItemsManifest(client, "", siteCodeExt)
	if err != nil {
		t.Fatal(err)
	}
	all, err := readAllShardEntries(client, "", siteCodeExt, itemsCorpus, m)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]string{}
	for _, e := range all {
		by[e.SHA] = e.Branch
	}
	return by
}

// assertCodeIndexFromEmpty compares the code index of a bucket with the index that the passes build on an empty bucket with the same commits and HEAD.
func assertCodeIndexFromEmpty(t *testing.T, client *objstore.Client, n, mainAt, featureAt int, head string) {
	t.Helper()
	fresh, refs := seedCodeBucket(t, n, mainAt, featureAt, head)
	passesUntilComplete(t, fresh, refs)
	got, want := codeIndexByCommit(t, client), codeIndexByCommit(t, fresh)
	if len(got) != len(want) {
		t.Fatalf("code index has %d commits, a build from empty %d", len(got), len(want))
	}
	for sha, branch := range want {
		if got[sha] != branch {
			t.Errorf("commit %s has the branch %q, a build from empty gives %q (by branch %v, want %v)", sha[:8], got[sha], branch, codeBranchCounts(t, client), codeBranchCounts(t, fresh))
			return
		}
	}
}

// TestSiteCodeIndex_defaultBranchChangeEqualsEmptyBuild: after a change of the default branch, the code index by branch is the index that a build from empty gives, with sealed shards, during a bootstrap and when the walk order changes.
func TestSiteCodeIndex_defaultBranchChangeEqualsEmptyBuild(t *testing.T) {
	t.Run("sealed shards with one walk order", func(t *testing.T) {
		withTestShardCount(func() {
			client, refs := seedCodeBucket(t, 14, 14, 14, "main")
			mustUpdateCode(t, client, refs, "feature")
			passesUntilComplete(t, client, refs)
			assertCodeIndexFromEmpty(t, client, 14, 14, 14, "main")
		})
	})
	t.Run("during a bootstrap", func(t *testing.T) {
		withTestShardCount(func() {
			withTestWalkBudget(6, func() {
				client, refs := seedCodeBucket(t, 14, 14, 14, "main")
				updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs}, nil)
				if c, _ := readItemsCursor(client, "", siteCodeExt); c == nil {
					t.Fatal("the first pass left no cursor")
				}
				if err := client.Put("HEAD", []byte("ref: refs/heads/feature\n")); err != nil {
					t.Fatal(err)
				}
				passesUntilComplete(t, client, refs)
				assertCodeIndexFromEmpty(t, client, 14, 14, 14, "feature")
			})
		})
	})
	t.Run("a new walk order", func(t *testing.T) {
		withTestShardCount(func() {
			client, refs := seedCodeBucket(t, 14, 12, 14, "feature")
			mustUpdateCode(t, client, refs, "main")
			passesUntilComplete(t, client, refs)
			assertCodeIndexFromEmpty(t, client, 14, 12, 14, "feature")
		})
	})
}

// TestSiteCodeIndex_unreadableHeadSkipsThePass: a hook pass that cannot read the bucket HEAD leaves the code index as it is and says why, and the next pass builds it with the default branch of the bucket.
func TestSiteCodeIndex_unreadableHeadSkipsThePass(t *testing.T) {
	withTestShardCount(func() {
		client, bucket := testClient(t)
		shas := seedChain(t, client, "", "code", 5)
		refs := map[string]string{"refs/heads/main": shas[2], "refs/heads/feature": shas[4]}
		if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
			t.Fatal(err)
		}
		bucket.FlakyGetStatus("HEAD", 1, 403)
		stderr := os.Stderr
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stderr = w
		codeRead := updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs, DefaultBranch: "feature"}, nil)
		os.Stderr = stderr
		w.Close()
		out, _ := io.ReadAll(r)
		if m, err := readItemsManifest(client, "", siteCodeExt); err != nil || m != nil {
			t.Errorf("a pass with no readable HEAD wrote the code index (manifest %v, %v)", m != nil, err)
		}
		if codeRead {
			t.Error("a pass with no readable HEAD reports the code index as read, so the hook would stamp the skip marker")
		}
		if !strings.Contains(string(out), "code index: read the bucket HEAD") {
			t.Errorf("stderr = %q, want the reason of the skipped code index", out)
		}
		if !updatePushedSiteItems(objstore.PushOutcome{Client: client, Refs: refs, DefaultBranch: "feature"}, nil) {
			t.Error("the next pass reports the code index as not read")
		}
		if got := codeBranchCounts(t, client); got["main"] != 3 || got["feature"] != 2 {
			t.Errorf("code index by branch after the next pass = %v, want main 3 and feature 2", got)
		}
	})
}
