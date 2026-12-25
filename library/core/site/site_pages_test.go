// site_pages_test.go - the static HTML page layer against the in-process S3
// stub (memBucket): guards + disable-path deletion, sealed-list-page overflow
// on both the bootstrap and incremental paths, hostile-string escaping,
// thread/edit/retract resolution (incl. the ts+hash tiebreak), thread cap
// truncation, manifest diff/partition (new root vs reply→root regeneration),
// bootstrap cursor resume under a small budget, sitemap/robots coverage and
// index mode, crawl hygiene (noindex tombstones, sitemap filtering, unique
// titles), the front-page README, and the pages-aware push-state marker.

package site

import (
	"crypto/sha1"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// makePageCommit builds a loose commit with a controllable author identity (the
// pages render author names, so escaping tests need hostile ones).
func makePageCommit(t *testing.T, parent, author, email, message string, ts int64) (string, []byte) {
	t.Helper()
	body := "tree " + emptyTree + "\n"
	if parent != "" {
		body += "parent " + parent + "\n"
	}
	body += fmt.Sprintf("author %s <%s> %d +0000\n", author, email, ts)
	body += fmt.Sprintf("committer %s <%s> %d +0000\n\n", author, email, ts)
	body += message
	sha := fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("commit %d\x00%s", len(body), body))))
	loose, err := objstore.EncodeLooseObject("commit", []byte(body))
	if err != nil {
		t.Fatalf("encodeLooseObject: %v", err)
	}
	return sha, loose
}

// pageMsgSpec is one seeded social commit: its message and author identity.
type pageMsgSpec struct {
	msg    string
	author string
	email  string
	ts     int64
}

// seedExtMessages appends the given messages as a linear chain on top of
// parent, uploads the objects, points refs/heads/gitmsg/<ext> at the new tip,
// and returns the shas oldest-first.
func seedExtMessages(t *testing.T, client *objstore.Client, ext, parent string, specs []pageMsgSpec) []string {
	t.Helper()
	shas := make([]string, 0, len(specs))
	for i, s := range specs {
		author, email, ts := s.author, s.email, s.ts
		if author == "" {
			author, email = "Ada", "ada@example.com"
		}
		if ts == 0 {
			ts = int64(1000 + len(shas) + i)
		}
		sha, loose := makePageCommit(t, parent, author, email, s.msg, ts)
		if err := client.Put("objects/"+sha[:2]+"/"+sha[2:], loose); err != nil {
			t.Fatalf("seed commit: %v", err)
		}
		shas = append(shas, sha)
		parent = sha
	}
	if err := client.Put("refs/heads/gitmsg/"+ext, []byte(parent+"\n")); err != nil {
		t.Fatalf("seed %s ref: %v", ext, err)
	}
	return shas
}

// seedSocialMessages is seedExtMessages on the social data branch.
func seedSocialMessages(t *testing.T, client *objstore.Client, parent string, specs []pageMsgSpec) []string {
	t.Helper()
	return seedExtMessages(t, client, "social", parent, specs)
}

// seedPagesConfig writes a core config commit carrying the given site
// sub-object and points refs/gitmsg/core/config at it, returning the sha.
func seedPagesConfig(t *testing.T, client *objstore.Client, site map[string]any) string {
	t.Helper()
	cfg, err := json.Marshal(map[string]any{"site": site})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	sha, loose := makePageCommit(t, "", "Ada", "ada@example.com", string(cfg), 900)
	if err := client.Put("objects/"+sha[:2]+"/"+sha[2:], loose); err != nil {
		t.Fatalf("seed config object: %v", err)
	}
	if err := client.Put("refs/gitmsg/core/config", []byte(sha+"\n")); err != nil {
		t.Fatalf("seed config ref: %v", err)
	}
	return sha
}

// pagesTestSite is the standard guard-enabled site config for these tests.
func pagesTestSite() map[string]any {
	return map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/", "title": "Pages Test"}
}

// pagesRefs assembles the refs map rebuildSitePages consumes.
func pagesRefs(client *objstore.Client, t *testing.T) map[string]string {
	t.Helper()
	refs, err := objstore.ReadRemoteRefs(client, "")
	if err != nil {
		t.Fatalf("read refs: %v", err)
	}
	return refs
}

// buildPages runs the items index for every present gitmsg data branch and the
// page layer (the direct, shell-free equivalent of a site rebuild's tail).
func buildPages(t *testing.T, client *objstore.Client) (pending bool, state string) {
	t.Helper()
	refs := pagesRefs(client, t)
	for _, ext := range siteItemsExts {
		if tip, ok := refs["refs/heads/gitmsg/"+ext]; ok {
			if err := updateSiteItemsIndex(client, "", ext, tip, nil); err != nil {
				t.Fatalf("items index %s: %v", ext, err)
			}
		}
	}
	pending, state, err := rebuildSitePages(client, "", pagesRefs(client, t), "", nil, nil, objstore.SiteOverride{})
	if err != nil {
		t.Fatalf("rebuildSitePages: %v", err)
	}
	return pending, state
}

// getKey fetches a bucket key as a string, decoding a stored brotli encoding
// (Go's transport auto-decodes gzip only, so a br object arrives compressed) so
// assertions read what a browser renders. Fails the test when absent.
func getKey(t *testing.T, client *objstore.Client, key string) string {
	t.Helper()
	data, err := client.Get(key)
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}
	if raw, decErr := objstore.BrotliDecompress(data); decErr == nil && len(raw) > 0 {
		return string(raw)
	}
	return string(data)
}

// keyExists reports whether a bucket key is present.
func keyExists(client *objstore.Client, key string) bool {
	_, err := client.Get(key)
	return err == nil
}

// socialComment builds a comment message on the given root/parent refs.
func socialComment(text, original string) string {
	return text + "\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"#commit:" + original[:12] + "@gitmsg/social\"; v=\"0.1.0\""
}

func TestSitePages_GuardsAndDisable(t *testing.T) {
	client, bucket := testClient(t)
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "first post\n\nhello"}, {msg: "second post"}})
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}

	// generatedFront reports whether index.html currently holds the GENERATED
	// front page (plain HTML carrying the PE mount) rather than the embedded shell
	// (brotli-compressed on upload, so the literal mount bytes are absent).
	generatedFront := func() bool {
		body, err := client.Get("index.html")
		return err == nil && strings.Contains(string(body), `id="gs-page"`)
	}

	// No config at all: publish is off — a full rebuildSite must move repo-data
	// artifacts only and stamp the marker with pages "off". index.html is the
	// embedded shell (uploadSiteFiles always ships it), never the generated front
	// page.
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite: %v", err)
	}
	if !keyExists(client, "index.html") || generatedFront() {
		t.Error("guards off: index.html must be the embedded shell, not the generated front page")
	}
	for _, key := range []string{sitePagesManifestKey, sitePagesSitemapKey, sitePagesRobotsKey, "posts/index.html"} {
		if keyExists(client, key) {
			t.Errorf("guards off: %s must not exist", key)
		}
	}
	if state, ok := readSitePushState(client, ""); !ok || state.Pages != sitePagesStateOff {
		t.Errorf("marker pages state = %q ok=%v, want %q", state.Pages, ok, sitePagesStateOff)
	}

	// publish on, pages off: site artifacts yes, page layer no. index.html stays
	// the shell.
	seedPagesConfig(t, client, map[string]any{"publish": "true", "title": "Pages Test"})
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite publish-only: %v", err)
	}
	if !keyExists(client, siteCustomizationKey) {
		t.Error("publish on: site-config.json must exist")
	}
	if generatedFront() || keyExists(client, sitePagesManifestKey) {
		t.Error("pages off: no page keys expected (index.html stays the shell)")
	}

	// Both guards + url: the page layer appears and index.html BECOMES the
	// generated front page (the entry flip), overwriting the embedded shell.
	seedPagesConfig(t, client, pagesTestSite())
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite pages-on: %v", err)
	}
	if !generatedFront() {
		t.Error("pages on: index.html must be the generated front page")
	}
	front := getKey(t, client, "index.html")
	if !strings.Contains(front, `src="./`+sitePagesShellDir+`gs-upgrade.js"`) {
		t.Error("pages on: front page must reference gs-upgrade.js")
	}
	if strings.Contains(front, "open in app") {
		t.Error("pages on: front page must not carry an 'open in app' link")
	}
	for _, key := range []string{sitePagesManifestKey, sitePagesShellDir + "pages-core.css", sitePagesShellDir + "pages-full.css", sitePagesSitemapKey, sitePagesRobotsKey, sitePagesFeedKey, sitePagesShellDir + sitePagesUpgradeKey, "posts/index.html", "issues/index.html", "posts/feed.xml", "issues/feed.xml"} {
		if !keyExists(client, key) {
			t.Errorf("pages on: %s must exist", key)
		}
	}
	if state, ok := readSitePushState(client, ""); !ok || state.Pages != sitePagesStateOn {
		t.Errorf("marker pages state = %q ok=%v, want %q", state.Pages, ok, sitePagesStateOn)
	}
	robots := getKey(t, client, sitePagesRobotsKey)
	if !strings.Contains(robots, "User-agent: *") || !strings.Contains(robots, "Sitemap: https://example.com/sitemap.xml") {
		t.Errorf("robots.txt content wrong:\n%s", robots)
	}

	// Count the item pages so the disable sweep can be checked exhaustively.
	itemKeys, err := client.List("i/")
	if err != nil || len(itemKeys) != 2 {
		t.Fatalf("item pages = %v (err %v), want 2", itemKeys, err)
	}

	// pages=false on a bucket that has pages: the disable path deletes every page
	// key (manifest last) and RESTORES the embedded shell at index.html (the flip
	// back — index.html is never deleted, it is dual-owned), and the marker
	// returns to "off".
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "false", "url": "https://example.com/", "title": "Pages Test"})
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite disable: %v", err)
	}
	gone := append([]string{sitePagesSitemapKey, sitePagesRobotsKey, sitePagesFeedKey, "posts/index.html", "issues/index.html", "posts/feed.xml", "issues/feed.xml", sitePagesManifestKey}, itemKeys...)
	for _, key := range gone {
		if keyExists(client, key) {
			t.Errorf("disable: %s must be deleted", key)
		}
	}
	if !keyExists(client, "index.html") || generatedFront() {
		t.Error("disable: index.html must be restored to the embedded shell")
	}
	if state, ok := readSitePushState(client, ""); !ok || state.Pages != sitePagesStateOff {
		t.Errorf("marker after disable = %q ok=%v, want %q", state.Pages, ok, sitePagesStateOff)
	}
	_ = bucket
}

// TestSitePages_IndexHTMLReclaim pins the dual-mode index.html ownership: while
// the page layer is effective, a shell (re)upload over index.html must be
// reclaimed by the pages pass so index.html serves the generated front page, not
// the embedded shell — the deterministic path that keeps a shell-version bump
// from stranding index.html as the shell after a no-op-tips push.
func TestSitePages_IndexHTMLReclaim(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "first post\n\nhello"}})
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}
	// A full rebuildSite: uploadSiteFiles ships the shell at index.html, then
	// rebuildSitePages overwrites it with the generated front page (the flip).
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite: %v", err)
	}
	isFront := func() bool {
		body, err := client.Get("index.html")
		return err == nil && strings.Contains(string(body), `id="gs-page"`)
	}
	if !isFront() {
		t.Fatal("after pages-on push, index.html must be the generated front page")
	}
	// Simulate a shell (re)upload clobbering index.html with the embedded shell
	// (brotli-compressed, so the plain mount bytes vanish). Move a non-pages ref
	// (a fork ref) so the push-state digest changes and the pass is NOT skipped,
	// while the pages tips stay put — so rebuildSitePages takes its no-op-tips
	// branch, which must RECLAIM index.html (reclaimSiteFrontPage) rather than
	// leave the shell the upload just wrote.
	if err := uploadShellIndexHTML(client, ""); err != nil {
		t.Fatalf("clobber index.html: %v", err)
	}
	if isFront() {
		t.Fatal("test setup: the shell upload should have clobbered the front page")
	}
	socialTip := strings.TrimSpace(getKey(t, client, "refs/heads/gitmsg/social"))
	if err := client.Put("refs/tags/v0.1", []byte(socialTip+"\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite reclaim: %v", err)
	}
	if !isFront() {
		t.Error("a no-op-tips push must reclaim index.html to the generated front page")
	}
}

func TestSitePages_SealedListOverflow(t *testing.T) {
	client, bucket := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	specs := make([]pageMsgSpec, 0, 230)
	for i := 0; i < 230; i++ {
		specs = append(specs, pageMsgSpec{msg: fmt.Sprintf("post number %03d", i), ts: int64(1000 + i)})
	}
	shas := seedSocialMessages(t, client, "", specs)
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("bootstrap of 230 posts must complete in one pass")
	}

	// 230 visible → two sealed pages (1 = oldest) + a 30-entry head.
	head := getKey(t, client, "posts/index.html")
	if !strings.Contains(head, `href="2.html">older →`) {
		t.Error("head must link older → 2.html")
	}
	page2 := getKey(t, client, "posts/2.html")
	if !strings.Contains(page2, `href="index.html">← newer`) || !strings.Contains(page2, `href="1.html">older →`) {
		t.Error("page 2 must chain newer→index and older→1")
	}
	page1 := getKey(t, client, "posts/1.html")
	if strings.Contains(page1, "older →") {
		t.Error("page 1 (oldest) must have no older link")
	}
	// Sealed AND head list pages carry both autodiscovery links: the global feed
	// and their own type feed.
	globalLink := `<link rel="alternate" type="application/atom+xml" title="Pages Test" href="https://example.com/feed.xml">`
	typeLink := `<link rel="alternate" type="application/atom+xml" title="Timeline · Pages Test" href="https://example.com/posts/feed.xml">`
	for name, page := range map[string]string{"posts/index.html": head, "posts/1.html": page1} {
		if !strings.Contains(page, globalLink) || !strings.Contains(page, typeLink) {
			t.Errorf("%s must carry both the global and type feed autodiscovery links", name)
		}
		if !strings.Contains(page, "<h1>Timeline</h1>") {
			t.Errorf("%s must head with the nav label", name)
		}
	}
	if !strings.Contains(page1, "post number 000") || !strings.Contains(page1, "post number 099") {
		t.Error("page 1 must hold the oldest hundred")
	}
	if keyExists(client, "posts/3.html") {
		t.Error("no page 3 yet")
	}
	manifest, err := readSitePagesManifest(client, "")
	if err != nil || manifest == nil {
		t.Fatalf("pages manifest: %v", err)
	}
	if manifest.Counts["posts"] != 2 || manifest.Frontier["posts"] == "" {
		t.Errorf("manifest counts/frontier = %d/%q, want 2/non-empty", manifest.Counts["posts"], manifest.Frontier["posts"])
	}

	// +80 posts: the incremental pass must seal page 3 and never rewrite 1/2.
	puts1, puts2 := bucket.PutCount("posts/1.html"), bucket.PutCount("posts/2.html")
	more := make([]pageMsgSpec, 0, 80)
	for i := 230; i < 310; i++ {
		more = append(more, pageMsgSpec{msg: fmt.Sprintf("post number %03d", i), ts: int64(1000 + i)})
	}
	seedSocialMessages(t, client, shas[len(shas)-1], more)
	if pending, state := buildPages(t, client); pending || state != sitePagesStateOn {
		t.Fatalf("incremental pass pending=%v state=%q", pending, state)
	}
	if bucket.PutCount("posts/1.html") != puts1 || bucket.PutCount("posts/2.html") != puts2 {
		t.Error("sealed pages 1/2 must not be rewritten by the incremental pass")
	}
	page3 := getKey(t, client, "posts/3.html")
	if !strings.Contains(page3, "post number 200") || !strings.Contains(page3, "post number 299") {
		t.Error("page 3 must hold entries 200..299 (sealed off the old head)")
	}
	head = getKey(t, client, "posts/index.html")
	if !strings.Contains(head, `href="3.html">older →`) || !strings.Contains(head, "310 posts") {
		t.Error("head must link older → 3.html and count 310")
	}
	if !strings.Contains(head, "post number 309") || strings.Contains(head, "post number 299") {
		t.Error("head must hold only the unsealed newest entries (300..309)")
	}
	manifest, _ = readSitePagesManifest(client, "")
	if manifest.Counts["posts"] != 3 {
		t.Errorf("manifest counts = %d, want 3", manifest.Counts["posts"])
	}
}

func TestSitePages_HostileEscaping(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	hostile := "</title><script>alert(1)</script>\n\n\"><script>body()</script> with `backticks` and 'quotes'"
	shas := seedSocialMessages(t, client, "", []pageMsgSpec{{
		msg: hostile, author: "\"> evil() & 'x'", email: "eve@example.com\"><script>",
	}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	for _, key := range []string{"i/" + shas[0][:12] + ".html", "posts/index.html"} {
		// Drop the layer's own boot script first: it is a constant of this file,
		// never content, and it is the only bare "<script>" a page carries (the
		// upgrade tag has attributes). What this check is for is a script tag
		// CONSTRUCTED from hostile input.
		page := strings.Replace(getKey(t, client, key), sitePagesBootScript, "", 1)
		// The shell announce tag is the same kind of constant: strip it before the hostile scan.
		page = strings.Replace(page, string(sitePagesShellScript), "", 1)
		if strings.Contains(page, "<script>") || strings.Contains(page, "</title><") {
			t.Errorf("%s carries unescaped hostile input", key)
		}
		if !strings.Contains(page, "&lt;script&gt;") {
			t.Errorf("%s must carry the escaped form", key)
		}
	}
	item := getKey(t, client, "i/"+shas[0][:12]+".html")
	if !strings.Contains(item, "&#34;&gt; evil() &amp; &#39;x&#39;") && !strings.Contains(item, "&quot;&gt; evil() &amp; &#39;x&#39;") {
		t.Error("author name must render escaped")
	}
}

func TestSitePages_ThreadEditRetractResolution(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	post := "Original subject\n\noriginal body"
	shas := seedSocialMessages(t, client, "", []pageMsgSpec{{msg: post, ts: 1000}})
	root := shas[0]
	c1 := socialComment("First reply text", root)
	shas = seedSocialMessages(t, client, root, []pageMsgSpec{
		{msg: c1, author: "Bob", email: "bob@example.com", ts: 1010},
	})
	c1sha := shas[0]
	// A nested reply under the comment that is retracted below: it stays in the thread of its original.
	nested := "Nested reply text\n\nGitMsg: ext=\"social\"; type=\"comment\"; reply-to=\"#commit:" + c1sha[:12] + "@gitmsg/social\"; original=\"#commit:" + root[:12] + "@gitmsg/social\"; v=\"0.1.0\""
	// Two same-second edits of the root: the higher hash wins (GITMSG.md 1.5).
	editA := "Edited subject A\n\nedited body A\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:" + root[:12] + "@gitmsg/social\"; v=\"0.1.0\""
	editB := "Edited subject B\n\nedited body B\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:" + root[:12] + "@gitmsg/social\"; v=\"0.1.0\""
	retract := "GitMsg: ext=\"social\"; edits=\"#commit:" + c1sha[:12] + "@gitmsg/social\"; retracted=\"true\"; v=\"0.1.0\""
	edited := seedSocialMessages(t, client, c1sha, []pageMsgSpec{
		{msg: nested, author: "Cee", email: "cee@example.com", ts: 1020},
		{msg: editA, ts: 1500},
		{msg: editB, ts: 1500},
		{msg: retract, author: "Bob", email: "bob@example.com", ts: 1600},
	})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}

	winner, loser := "Edited subject B", "Edited subject A"
	if edited[1] > edited[2] {
		winner, loser = loser, winner
	}
	page := getKey(t, client, "i/"+root[:12]+".html")
	if !strings.Contains(page, winner) || strings.Contains(page, loser) {
		t.Errorf("same-second edits: the higher hash must win, want %q", winner)
	}
	if !strings.Contains(page, "edited") {
		t.Error("edited marker missing")
	}
	if !strings.Contains(page, "was retracted by its author") || strings.Contains(page, "First reply text") {
		t.Error("retracted reply must render as a tombstone line")
	}
	if !strings.Contains(page, "Nested reply text") {
		t.Error("nested reply must resolve to the root's thread")
	}
	// Replies get no pages of their own.
	if keyExists(client, "i/"+c1sha[:12]+".html") {
		t.Error("a reply must not get its own page")
	}
	// The lists show the resolved subject.
	if head := getKey(t, client, "posts/index.html"); !strings.Contains(head, winner) {
		t.Error("list must show the resolved subject")
	}
}

// TestSitePages_editAbsentFieldHasNoValue asserts a field an edit omits has no value on the pages (GITMSG.md 1.5): a ready pull request, a stable release, a cleared assignee.
func TestSitePages_editAbsentFieldHasNoValue(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	pr := seedExtMessages(t, client, "review", "", []pageMsgSpec{{msg: "Rework the walk\n\nbody\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; draft=\"true\"; base=\"#branch:main\"; head=\"#branch:walk\"; v=\"0.1.0\"", ts: 1000}})
	seedExtMessages(t, client, "review", pr[0], []pageMsgSpec{{msg: "Rework the walk\n\nbody\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; edits=\"#commit:" + pr[0][:12] + "@gitmsg/review\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:walk\"; v=\"0.1.0\"", ts: 1100}})
	rel := seedExtMessages(t, client, "release", "", []pageMsgSpec{{msg: "Ship it\n\nnotes\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"v1.0.0\"; prerelease=\"true\"; v=\"0.1.0\"", ts: 1000}})
	seedExtMessages(t, client, "release", rel[0], []pageMsgSpec{{msg: "Ship it\n\nnotes\n\nGitMsg: ext=\"release\"; type=\"release\"; edits=\"#commit:" + rel[0][:12] + "@gitmsg/release\"; tag=\"v1.0.0\"; v=\"0.1.0\"", ts: 1100}})
	issue := seedExtMessages(t, client, "pm", "", []pageMsgSpec{{msg: "Crash on start\n\nbody\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; assignees=\"carol@example.com\"; v=\"0.1.0\"", ts: 1000}})
	seedExtMessages(t, client, "pm", issue[0], []pageMsgSpec{{msg: "Crash on start\n\nbody\n\nGitMsg: ext=\"pm\"; type=\"issue\"; edits=\"#commit:" + issue[0][:12] + "@gitmsg/pm\"; state=\"open\"; v=\"0.1.0\"", ts: 1100}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	if page := getKey(t, client, "i/"+pr[0][:12]+".html"); strings.Contains(page, ">draft<") || !strings.Contains(page, ">open<") {
		t.Errorf("a pull request after the ready edit must show open and no draft:\n%s", page)
	}
	if list := getKey(t, client, "prs/index.html"); strings.Contains(list, ">draft<") {
		t.Errorf("the pull request row must show no draft:\n%s", list)
	}
	if page := getKey(t, client, "i/"+rel[0][:12]+".html"); strings.Contains(page, "prerelease") || !strings.Contains(page, "v1.0.0") {
		t.Errorf("a release edited to no prerelease must show a stable release:\n%s", page)
	}
	if page := getKey(t, client, "i/"+issue[0][:12]+".html"); strings.Contains(page, "chip-assignee") || !strings.Contains(page, "Crash on start") {
		t.Errorf("an issue edited to no assignee must show none:\n%s", page)
	}
}

// pageEdit is a social edit of root with a subject.
func pageEdit(root, subject string) string {
	return subject + "\n\nbody\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:" + root[:12] + "@gitmsg/social\"; v=\"0.1.0\""
}

// sameSecondEdits returns two edits of root at one time whose first commit has the higher hash when higherFirst, the subject of the higher hash and that of the lower.
func sameSecondEdits(t *testing.T, root string, higherFirst bool) ([]pageMsgSpec, string, string) {
	t.Helper()
	for n := 0; ; n++ {
		first, second := pageEdit(root, fmt.Sprintf("Edit one %d", n)), pageEdit(root, "Edit two")
		a, _ := makePageCommit(t, root, "Ada", "ada@example.com", first, 1500)
		b, _ := makePageCommit(t, a, "Ada", "ada@example.com", second, 1500)
		if (a > b) == higherFirst {
			specs := []pageMsgSpec{{msg: first, ts: 1500}, {msg: second, ts: 1500}}
			if higherFirst {
				return specs, fmt.Sprintf("Edit one %d", n), "Edit two"
			}
			return specs, "Edit two", fmt.Sprintf("Edit one %d", n)
		}
	}
}

// TestSitePages_currentVersionOrder: the page of an item shows the edit with the later author time, then the higher hash, in each order on the branch.
func TestSitePages_currentVersionOrder(t *testing.T) {
	cases := map[string]func(root string) ([]pageMsgSpec, string, string){
		"same second, higher hash first": func(root string) ([]pageMsgSpec, string, string) {
			return sameSecondEdits(t, root, true)
		},
		"same second, higher hash last": func(root string) ([]pageMsgSpec, string, string) {
			return sameSecondEdits(t, root, false)
		},
		"earlier time placed later": func(root string) ([]pageMsgSpec, string, string) {
			return []pageMsgSpec{{msg: pageEdit(root, "Later time"), ts: 1600}, {msg: pageEdit(root, "Earlier time"), ts: 1500}}, "Later time", "Earlier time"
		},
	}
	for name, build := range cases {
		client, _ := testClient(t)
		seedPagesConfig(t, client, pagesTestSite())
		root := seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "Original subject\n\nbody", ts: 1000}})[0]
		specs, want, notWant := build(root)
		seedSocialMessages(t, client, root, specs)
		if pending, _ := buildPages(t, client); pending {
			t.Fatalf("%s: unexpected pending", name)
		}
		page := getKey(t, client, "i/"+root[:12]+".html")
		if !strings.Contains(page, want) || strings.Contains(page, notWant) {
			t.Errorf("%s: the page must show %q", name, want)
		}
	}
}

// TestSitePages_dropsOrphanEdit: an edit whose original is absent has no page and no row.
func TestSitePages_dropsOrphanEdit(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	shas := seedSocialMessages(t, client, "", []pageMsgSpec{
		{msg: "Standing post\n\nbody", ts: 1000},
		{msg: "Orphan edit\n\nbody\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:0123456789ab@gitmsg/social\"; v=\"0.1.0\"", ts: 1100},
	})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	list := getKey(t, client, "posts/index.html")
	if !strings.Contains(list, "Standing post") || strings.Contains(list, "Orphan edit") {
		t.Errorf("the list must show the post and not the orphan edit:\n%s", list)
	}
	if keyExists(client, "i/"+shas[1][:12]+".html") {
		t.Error("an orphan edit must have no page")
	}
}

func TestSitePages_ThreadCapTruncation(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	prevReplies, prevBytes := sitePageMaxReplies, sitePageMaxThreadBytes
	defer func() { sitePageMaxReplies, sitePageMaxThreadBytes = prevReplies, prevBytes }()
	sitePageMaxReplies = 3

	shas := seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "Capped thread\n\nbody", ts: 1000}})
	root := shas[0]
	parent := root
	for i := 0; i < 5; i++ {
		out := seedSocialMessages(t, client, parent, []pageMsgSpec{{msg: socialComment(fmt.Sprintf("reply %d", i), root), ts: int64(1010 + i)}})
		parent = out[0]
	}
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	page := getKey(t, client, "i/"+root[:12]+".html")
	if !strings.Contains(page, `<p class="notice">2 more replies not shown.</p>`) {
		t.Error("reply cap: expected a '2 more replies not shown.' notice")
	}
	if !strings.Contains(page, "reply 2") || strings.Contains(page, "reply 3") {
		t.Error("reply cap: only the first three replies inline")
	}

	// Byte cap: with a tiny thread budget the tail truncates even below the
	// reply-count cap.
	sitePageMaxReplies = prevReplies
	sitePageMaxThreadBytes = 8
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/", "title": "Regen"})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	page = getKey(t, client, "i/"+root[:12]+".html")
	if !strings.Contains(page, "more replies") {
		t.Error("byte cap: expected a truncation marker")
	}
}

func TestSitePages_IncrementalDeltaPartition(t *testing.T) {
	client, bucket := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	shas := seedSocialMessages(t, client, "", []pageMsgSpec{
		{msg: "Thread root\n\nroot body", ts: 1000},
		{msg: "Bystander post\n\nuntouched", ts: 1001},
	})
	rootSha, bystander := shas[0], shas[1]
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	rootKey, bystanderKey := "i/"+rootSha[:12]+".html", "i/"+bystander[:12]+".html"
	rootPuts, byPuts := bucket.PutCount(rootKey), bucket.PutCount(bystanderKey)
	frontPuts := bucket.PutCount(sitePagesFrontKey)

	// Delta: one reply to the root + one new top-level post.
	out := seedSocialMessages(t, client, bystander, []pageMsgSpec{
		{msg: socialComment("Fresh reply body", rootSha), author: "Bob", email: "bob@example.com", ts: 1010},
		{msg: "New root post\n\nnew body", ts: 1011},
	})
	newRoot := out[1]
	if pending, state := buildPages(t, client); pending || state != sitePagesStateOn {
		t.Fatalf("incremental pending=%v state=%q", pending, state)
	}
	if bucket.PutCount(rootKey) != rootPuts+1 {
		t.Error("the replied-to root's page must be regenerated once")
	}
	if bucket.PutCount(bystanderKey) != byPuts {
		t.Error("an unaffected item's page must not be rewritten")
	}
	if bucket.PutCount(sitePagesFrontKey) != frontPuts+1 {
		t.Error("the front page must be rewritten once")
	}
	if !strings.Contains(getKey(t, client, rootKey), "Fresh reply body") {
		t.Error("the regenerated root page must inline the new reply (bodies from the corpus)")
	}
	if !keyExists(client, "i/"+newRoot[:12]+".html") {
		t.Error("the new top-level post must get its own page")
	}
	manifest, _ := readSitePagesManifest(client, "")
	tip := strings.TrimSpace(getKey(t, client, "refs/heads/gitmsg/social"))
	if manifest.Ext["social"] != tip {
		t.Error("the manifest must record the consumed tip")
	}
	if _, found := readSiteCounts(t, client); !found {
		t.Error("the incremental pass must write the sidebar counts")
	}
}

func TestSitePages_BootstrapCursorResume(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	prev := sitePagesBudget
	defer func() { sitePagesBudget = prev }()
	sitePagesBudget = 3

	specs := make([]pageMsgSpec, 0, 8)
	for i := 0; i < 8; i++ {
		specs = append(specs, pageMsgSpec{msg: fmt.Sprintf("budgeted post %d", i), ts: int64(1000 + i)})
	}
	seedSocialMessages(t, client, "", specs)
	pending, state := buildPages(t, client)
	if !pending || state != "" {
		t.Fatalf("first budgeted pass: pending=%v state=%q, want true/\"\"", pending, state)
	}
	manifest, _ := readSitePagesManifest(client, "")
	if manifest == nil || manifest.Cursor == nil || manifest.Cursor.Done["social"] != 3 {
		t.Fatalf("cursor = %+v, want done social=3", manifest.Cursor)
	}
	if _, found := readSiteCounts(t, client); !found {
		t.Error("a pass that the budget cuts must write the counts of its complete item index")
	}
	// The head list claims only what exists: the newest three.
	head := getKey(t, client, "posts/index.html")
	if !strings.Contains(head, "budgeted post 7") || strings.Contains(head, "budgeted post 0") {
		t.Error("partial bootstrap: list must claim only the generated newest prefix")
	}
	// Two more passes finish the set.
	for i := 0; i < 2; i++ {
		pending, state = buildPages(t, client)
	}
	if pending || state != sitePagesStateOn {
		t.Fatalf("bootstrap must complete after three passes, pending=%v state=%q", pending, state)
	}
	manifest, _ = readSitePagesManifest(client, "")
	if manifest.Cursor != nil {
		t.Error("completed bootstrap must clear the cursor")
	}
	if _, found := readSiteCounts(t, client); !found {
		t.Error("a completed bootstrap must write the sidebar counts")
	}
	for i := 0; i < 8; i++ {
		if !strings.Contains(getKey(t, client, "posts/index.html"), fmt.Sprintf("budgeted post %d", i)) {
			t.Errorf("post %d missing after completion", i)
		}
	}
}

func TestSitePages_SitemapCoverageAndIndexMode(t *testing.T) {
	client, _ := testClient(t)
	// A path with XML-special characters pins loc escaping.
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/a&b/", "title": "Sitemap"})
	specs := make([]pageMsgSpec, 0, 5)
	for i := 0; i < 5; i++ {
		specs = append(specs, pageMsgSpec{msg: fmt.Sprintf("sitemap post %d", i), ts: int64(1000 + i)})
	}
	shas := seedSocialMessages(t, client, "", specs)
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	sitemap := getKey(t, client, sitePagesSitemapKey)
	if strings.Contains(sitemap, "a&b") || !strings.Contains(sitemap, "a&amp;b") {
		t.Error("sitemap locs must be XML-escaped")
	}
	// Only the four empty type lists drop out; posts and the commits list stay.
	if got := strings.Count(sitemap, "<url>"); got != 8 {
		t.Errorf("sitemap has %d urls, want 8 (root + 5 pages + posts + commits)", got)
	}
	for _, sha := range shas {
		if !strings.Contains(sitemap, "/i/"+sha[:12]+".html</loc>") {
			t.Errorf("sitemap must cover i/%s.html", sha[:12])
		}
	}
	for _, dir := range []string{"posts", siteCommitsDir} {
		if !strings.Contains(sitemap, "/"+dir+"/index.html</loc>") {
			t.Errorf("sitemap must cover %s/index.html", dir)
		}
	}
	for _, dir := range []string{"issues", "prs", "releases", "memos"} {
		if strings.Contains(sitemap, "/"+dir+"/index.html</loc>") {
			t.Errorf("empty list %s/index.html must stay out of the sitemap", dir)
		}
		if !keyExists(client, dir+"/index.html") {
			t.Errorf("empty list %s/index.html must still be generated", dir)
		}
	}
	if !strings.Contains(sitemap, "<lastmod>1970-01-01</lastmod>") {
		t.Error("lastmod must be W3C dates")
	}

	// Index mode under a lowered part size: sealed parts + head + index.
	prev := siteSitemapPartSize
	defer func() { siteSitemapPartSize = prev }()
	siteSitemapPartSize = 2
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/a&b/", "title": "Sitemap2"})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	index := getKey(t, client, sitePagesSitemapKey)
	if !strings.Contains(index, "<sitemapindex") {
		t.Fatal("sitemap.xml must become an index past the part size")
	}
	for _, part := range []string{"sitemap-1.xml", "sitemap-2.xml", sitePagesSitemapHeadKey} {
		if !strings.Contains(index, part+"</loc>") {
			t.Errorf("index must reference %s", part)
		}
	}
	urls := 0
	for _, part := range []string{"sitemap-1.xml", "sitemap-2.xml", sitePagesSitemapHeadKey} {
		urls += strings.Count(getKey(t, client, part), "<url>")
	}
	if urls != 8 {
		t.Errorf("parts cover %d urls, want 8", urls)
	}
	for _, part := range []string{"sitemap-1.xml", "sitemap-2.xml"} {
		if strings.Contains(getKey(t, client, part), "index.html</loc>") {
			t.Errorf("list pages must never land in sealed part %s", part)
		}
	}
	if siteCacheControl("sitemap-1.xml") != objstore.CacheControlImmutable {
		t.Error("sealed sitemap parts must be immutable-cached")
	}
	if siteCacheControl(sitePagesSitemapHeadKey) != "" || siteCacheControl(sitePagesSitemapKey) != "" {
		t.Error("sitemap head/index must revalidate")
	}
}

func TestSitePages_OldMarkerDoesNotMaskPagesBootstrap(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "marker post"}})
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite: %v", err)
	}
	// Simulate an older binary's pass: pages wiped, marker stamped WITHOUT a
	// pages field at the current shell version and digest.
	if err := client.Delete(sitePagesManifestKey); err != nil {
		t.Fatal(err)
	}
	digest, err := objstore.RefsHeadDigest(client, "")
	if err != nil {
		t.Fatal(err)
	}
	old, _ := json.Marshal(map[string]any{"version": sitePushStateVersion, "shellVersion": mustSiteVersion(t), "refsDigest": digest})
	if err := client.Put(sitePushStateKey, old); err != nil {
		t.Fatal(err)
	}
	if up, _ := siteMaintenanceUpToDate(client, "", mustSiteVersion(t), objstore.SiteOverride{}); up {
		t.Fatal("a pages-unaware marker must not report up-to-date")
	}
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("recovery rebuildSite: %v", err)
	}
	if !keyExists(client, sitePagesManifestKey) {
		t.Error("the pass after an old-format marker must regenerate the pages")
	}
	if state, ok := readSitePushState(client, ""); !ok || state.Pages != sitePagesStateOn {
		t.Errorf("recovered marker pages state = %q ok=%v, want on", state.Pages, ok)
	}
}

// pagesFrontReadme is the fixture README: the shape a real one has (a hero div
// with a logo and a badge row, headings, a list, a relative link, a fence) plus
// a pasted <script>, so the generated front page can be asserted against all of
// it at once.
const pagesFrontReadme = `<div align="center">
  <img src="docs/logo.svg" width="120" alt="Project logo">
  <img src="https://img.example.com/badge.svg" alt="build badge">
  <h1>Readme Title</h1>
</div>

## Section One

readme paragraph text with **strong** and ` + "`code`" + `.

- first item
- second item with a [relative link](docs/GUIDE.md) and an [anchor](#section-one)

<script>alert('xss')</script>
`

// pagesFrontRepo builds a one-commit repo carrying a root README and returns
// its directory with the sha of that commit: the local odb the front page reads
// its file listing and README out of, and the sha a bucket ref must name for
// those reads to happen at all.
func pagesFrontRepo(t *testing.T) (dir, head string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir = t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "T")
	run("config", "user.email", "t@example.com")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(pagesFrontReadme), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-q", "-m", "readme")
	return dir, run("rev-parse", "HEAD")
}

// TestSitePages_FrontHome pins the front page as the app's home landing, in the
// order the booted home render repaints it: the code block, then the README. The
// bucket carries the default branch at the local commit, so both sources agree
// and the body is the one the app renders.
func TestSitePages_FrontHome(t *testing.T) {
	dir, _ := pagesFrontRepo(t)
	writeRepoFiles(t, dir, map[string]string{"GUIDE.md": "# Guide\n"})
	gitRun(t, dir, "add", "GUIDE.md")
	gitRun(t, dir, "commit", "-q", "--amend", "--no-edit")
	head := gitRun(t, dir, "rev-parse", "HEAD")

	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "readme fixture post"}})
	if err := client.Put("refs/heads/main", []byte(head+"\n")); err != nil {
		t.Fatal(err)
	}
	refs := pagesRefs(client, t)
	if err := updateSiteItemsIndex(client, "", "social", refs["refs/heads/gitmsg/social"], nil); err != nil {
		t.Fatal(err)
	}
	src := objstore.NewLocalCommitSource("", dir)
	defer src.Close()
	if pending, _, err := rebuildSitePages(client, "", pagesRefs(client, t), "main", src, nil, objstore.SiteOverride{}); err != nil || pending {
		t.Fatalf("rebuildSitePages: pending=%v err=%v", pending, err)
	}
	front := getKey(t, client, sitePagesFrontKey)
	if !strings.Contains(front, `<section class="readme">`) || !strings.Contains(front, "readme paragraph text") {
		t.Error("front page must carry the README section")
	}
	if strings.Contains(front, `class="notice"`) {
		t.Error("a small README must not be marked truncated")
	}
	if !strings.Contains(front, `<a class="chip" href="https://example.com/index.html#branch:main">⎇ main</a> <a class="home-commit" href="https://example.com/index.html#commit:`+head[:12]+`@main"><span class="home-row-subject">readme</span> <span class="meta"><span class="author" title="t@example.com">T</span> · <span class="reltime"`) {
		t.Error("the head line must carry the branch chip, then the tip commit as one link")
	}
	if !strings.Contains(front, `<a class="home-row" href="https://example.com/index.html#file:README.md@main"><span class="gs-icon tree-icon"><svg `) || !strings.Contains(front, `</svg></span><span class="home-row-subject">README.md</span></a>`) {
		t.Error("the code block must list the root files as one-line links with the type icon")
	}
	if !strings.Contains(front, `<a class="home-row" href="https://example.com/f/GUIDE.html">`) {
		t.Error("a root file with a page must link its page")
	}
	if i, j := strings.Index(front, `class="home-section"`), strings.Index(front, "readme paragraph text"); i < 0 || j < 0 || j < i {
		t.Error("the README must render after the code block")
	}
	if strings.Contains(front, "readme fixture post") {
		t.Error("the front page carries no activity rows")
	}
}

// TestSitePages_FrontReadmeRendered: the front page serves the README as
// RENDERED HTML, not as its own source. This is what a crawler indexes and what
// a no-JS reader gets, and before pre-rendering the first indexable content on
// the front page was literally `&lt;div align=&#34;center&#34;&gt;` and `## Section One`.
func TestSitePages_FrontReadmeRendered(t *testing.T) {
	dir, head := pagesFrontRepo(t)

	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "readme fixture post"}})
	if err := client.Put("refs/heads/main", []byte(head+"\n")); err != nil {
		t.Fatal(err)
	}
	refs := pagesRefs(client, t)
	if err := updateSiteItemsIndex(client, "", "social", refs["refs/heads/gitmsg/social"], nil); err != nil {
		t.Fatal(err)
	}
	src := objstore.NewLocalCommitSource("", dir)
	defer src.Close()
	if pending, _, err := rebuildSitePages(client, "", pagesRefs(client, t), "main", src, nil, objstore.SiteOverride{}); err != nil || pending {
		t.Fatalf("rebuildSitePages: pending=%v err=%v", pending, err)
	}
	// Asserted on the README SECTION, not the full page: the page's own boot
	// hooks are script tags, and this case is about what the README turned into.
	front := getKey(t, client, sitePagesFrontKey)
	start := strings.Index(front, `<section class="readme">`)
	if start < 0 {
		t.Fatal("front page carries no README section")
	}
	if strings.Contains(front[:start], "<h1") {
		t.Error("front page must carry no heading of its own above the README")
	}
	readme := front[start : start+strings.Index(front[start:], "</section>")]
	for _, want := range []string{
		`<div align="center">`,                     // the hero survives the allowlist
		"<h1>Readme Title</h1>",                    // its raw <h1> too
		`<h2 id="md-section-one">Section One</h2>`, // an ATX heading, addressable
		"<strong>strong</strong>", "<code>code</code>",
		"<li>first item</li>",
		`<img src="https://img.example.com/badge.svg" alt="build badge" loading="lazy" referrerpolicy="no-referrer">`, // absolute badge stays an image
		"Project logo", // the repo-relative logo degrades to its alt text
		`<a href="https://example.com/index.html#file:docs/GUIDE.md@main">relative link</a>`,
		`<a href="#md-section-one">anchor</a>`, // the README's own anchor resolves with no script running
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("rendered README must carry %q", want)
		}
	}
	for _, absent := range []string{
		"&lt;div align=", "## Section One", "**strong**", "- first item", // no raw markup as text
		"docs/logo.svg", // no src a bucket cannot serve
		"<script", "alert(",
	} {
		if strings.Contains(readme, absent) {
			t.Errorf("rendered README must not carry %q", absent)
		}
	}
}

// TestSitePages_FrontReadmeLinksPages: the front page README links a document that the same push publishes.
func TestSitePages_FrontReadmeLinksPages(t *testing.T) {
	dir, head := pagesFileRepo(t, map[string]string{
		"README.md": "# Readme\n\n[guide](GUIDE.md#Usage) [code](main.go)\n",
		"GUIDE.md":  "# Guide\n\n## Usage\n",
		"main.go":   "package main\n",
	})
	client, _ := testClient(t)
	buildFilePages(t, client, dir, head, pagesTestSite())
	front := getKey(t, client, sitePagesFrontKey)
	if !strings.Contains(front, `<a href="https://example.com/f/GUIDE.html#md-usage">guide</a>`) {
		t.Error("the README must link the page that the same push publishes")
	}
	if !strings.Contains(front, `<a href="https://example.com/index.html#file:main.go@main">code</a>`) {
		t.Error("a link to a path with no page must keep the app route")
	}
}

// TestSitePages_FrontHomeIgnoresLocalBranch: the file listing and the README
// come from the BUCKET's tip for the default branch, never from the local ref of
// the same name. The local repo here carries main with a README; the bucket does
// not carry the branch at all, so the page must thin out rather than advertise
// files and a README behind app links that resolve against a tree the bucket
// cannot serve (`gitsocial push --site-only` pushes no data of its own, so a local
// branch ahead of the bucket is the ordinary case).
func TestSitePages_FrontHomeIgnoresLocalBranch(t *testing.T) {
	dir, _ := pagesFrontRepo(t)

	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "readme fixture post"}})
	refs := pagesRefs(client, t)
	if _, ok := refs["refs/heads/main"]; ok {
		t.Fatal("the bucket must not carry the default branch for this case")
	}
	if err := updateSiteItemsIndex(client, "", "social", refs["refs/heads/gitmsg/social"], nil); err != nil {
		t.Fatal(err)
	}
	src := objstore.NewLocalCommitSource("", dir)
	defer src.Close()
	if pending, _, err := rebuildSitePages(client, "", pagesRefs(client, t), "main", src, nil, objstore.SiteOverride{}); err != nil || pending {
		t.Fatalf("rebuildSitePages: pending=%v err=%v", pending, err)
	}
	front := getKey(t, client, sitePagesFrontKey)
	if strings.Contains(front, `#file:`) {
		t.Error("the front page listed files the bucket has no tip for; the listing must come from the bucket tip, not the local ref")
	}
	if strings.Contains(front, "readme paragraph text") {
		t.Error("the front page carried a README the bucket has no tip for")
	}
	// The head line still stands: the chip names the branch, and no tip commit is claimed.
	if !strings.Contains(front, `<a class="chip" href="https://example.com/index.html#branch:main">⎇ main</a>`) {
		t.Error("front page must still carry the default-branch chip")
	}
	if strings.Contains(front, `class="home-commit"`) {
		t.Error("the front page named a tip commit the bucket has no branch for")
	}
}

// atomFeedDoc mirrors the Atom feed shape for round-trip parsing in the tests.
type atomFeedDoc struct {
	XMLName  xml.Name `xml:"feed"`
	ID       string   `xml:"id"`
	Title    string   `xml:"title"`
	Subtitle string   `xml:"subtitle"`
	Updated  string   `xml:"updated"`
	Links    []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Entries []atomFeedEntry `xml:"entry"`
}

// atomFeedEntry mirrors one Atom entry for round-trip parsing in the tests.
type atomFeedEntry struct {
	Title     string `xml:"title"`
	ID        string `xml:"id"`
	Updated   string `xml:"updated"`
	Published string `xml:"published"`
	Author    struct {
		Name string `xml:"name"`
	} `xml:"author"`
	Category struct {
		Term string `xml:"term,attr"`
	} `xml:"category"`
	Link struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Content struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"content"`
}

// feedLink returns the href of the feed-level link with the given rel.
func feedLink(f atomFeedDoc, rel string) string {
	for _, l := range f.Links {
		if l.Rel == rel {
			return l.Href
		}
	}
	return ""
}

// feedEntryByTitle finds a parsed feed entry by its title.
func feedEntryByTitle(t *testing.T, f atomFeedDoc, title string) atomFeedEntry {
	t.Helper()
	for _, e := range f.Entries {
		if e.Title == title {
			return e
		}
	}
	t.Fatalf("feed entry %q not found", title)
	return atomFeedEntry{}
}

func TestSitePages_AtomFeed(t *testing.T) {
	client, bucket := testClient(t)
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/", "title": "Feed Test", "description": "a & b feed"})
	hostile := "Bad <subject> & \"quotes\""
	shas := seedSocialMessages(t, client, "", []pageMsgSpec{
		{msg: "Apple post\n\nbody", ts: 1000},
		{msg: hostile + "\n\n<b>bold</b> & stuff", author: "Eve <x>", ts: 1010},
		{msg: "Cherry post\n\nbody", ts: 1020},
		{msg: "Date post\n\nbody line one\nline two\n\npara two", ts: 1030},
		{msg: "Subject only post", ts: 1035},
		{msg: "Long post\n\n" + strings.Repeat("x", siteFeedBodyMax+1000), ts: 1036},
	})
	// Retract Cherry so it is excluded from the feed.
	retract := "GitMsg: ext=\"social\"; edits=\"#commit:" + shas[2][:12] + "@gitmsg/social\"; retracted=\"true\"; v=\"0.1.0\""
	seedSocialMessages(t, client, shas[5], []pageMsgSpec{{msg: retract, ts: 1040}})

	// A memo item (newest of all) must be excluded from the feed.
	msha, mloose := makePageCommit(t, "", "Mem", "mem@example.com", "Memo entry\n\nmemo body", 1050)
	if err := client.Put("objects/"+msha[:2]+"/"+msha[2:], mloose); err != nil {
		t.Fatal(err)
	}
	if err := client.Put("refs/heads/gitmsg/memo", []byte(msha+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := updateSiteItemsIndex(client, "", "memo", msha, nil); err != nil {
		t.Fatal(err)
	}

	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}

	raw := getKey(t, client, sitePagesFeedKey)
	if strings.Contains(raw, "<subject>") || strings.Contains(raw, "Memo entry") || strings.Contains(raw, "Cherry post") {
		t.Errorf("feed carries excluded/unescaped content:\n%s", raw)
	}
	if !strings.Contains(raw, "Bad &lt;subject&gt; &amp; &quot;quotes&quot;") {
		t.Error("hostile subject must be XML-escaped in the feed")
	}
	var f atomFeedDoc
	if err := xml.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatalf("feed is not well-formed XML: %v", err)
	}
	if f.ID != "https://example.com/" || f.Title != "Feed Test" || f.Subtitle != "a & b feed" {
		t.Errorf("feed metadata wrong: id=%q title=%q subtitle=%q", f.ID, f.Title, f.Subtitle)
	}
	if feedLink(f, "self") != "https://example.com/feed.xml" || feedLink(f, "alternate") != "https://example.com/" {
		t.Errorf("feed self/alternate links wrong: %+v", f.Links)
	}
	if len(f.Entries) != 5 {
		t.Fatalf("feed has %d entries, want 5 (Cherry retracted, memo excluded)", len(f.Entries))
	}
	// Newest-first: Long (1036), Subject only (1035), Date (1030), hostile
	// (1010), Apple (1000).
	wantTitles := []string{"Long post", "Subject only post", "Date post", hostile, "Apple post"}
	for i, want := range wantTitles {
		if f.Entries[i].Title != want {
			t.Errorf("feed entry %d title = %q, want %q", i, f.Entries[i].Title, want)
		}
	}
	e := f.Entries[2]
	if e.ID != "https://example.com/i/"+shas[3][:12]+".html" || e.ID != e.Link.Href || e.Link.Rel != "alternate" {
		t.Errorf("entry id/link wrong: id=%q link=%+v", e.ID, e.Link)
	}
	if e.Category.Term != "post" || e.Author.Name == "" {
		t.Errorf("entry category/author wrong: term=%q author=%q", e.Category.Term, e.Author.Name)
	}
	if _, err := time.Parse(time.RFC3339, e.Updated); err != nil {
		t.Errorf("entry updated %q not RFC3339: %v", e.Updated, err)
	}
	if _, err := time.Parse(time.RFC3339, f.Updated); err != nil {
		t.Errorf("feed updated %q not RFC3339: %v", f.Updated, err)
	}
	// The feed's <updated> is the newest ENTRY's activity (Long, 1036), not the
	// memo's newer timestamp.
	if want := time.Unix(1036, 0).UTC().Format(time.RFC3339); f.Updated != want {
		t.Errorf("feed updated = %q, want the newest entry's activity %q", f.Updated, want)
	}

	// Entry content: the item's own body as escaped <p>/<br> HTML (subject
	// stripped), double-escaped in the raw XML.
	if e.Content.Type != "html" || e.Content.Value != "<p>body line one<br>line two</p><p>para two</p>" {
		t.Errorf("content wrong: type=%q value=%q", e.Content.Type, e.Content.Value)
	}
	if strings.Contains(raw, "<p>body") || strings.Contains(raw, "<b>bold") {
		t.Error("content must not carry literal HTML in the raw XML")
	}
	// An XML/HTML-special body is escaped INSIDE the content HTML (one XML
	// unescape by the parser leaves escaped-HTML text, never markup).
	if got := feedEntryByTitle(t, f, hostile).Content.Value; got != "<p>&lt;b&gt;bold&lt;/b&gt; &amp; stuff</p>" {
		t.Errorf("hostile body content = %q, want the inner-escaped form", got)
	}
	// A subject-only item carries no content element.
	if got := feedEntryByTitle(t, f, "Subject only post").Content.Value; got != "" {
		t.Errorf("subject-only entry must omit content, got %q", got)
	}
	// An over-cap body truncates with a marker paragraph.
	long := feedEntryByTitle(t, f, "Long post").Content.Value
	if !strings.HasPrefix(long, "<p>xxxx") || !strings.HasSuffix(long, "<p>Truncated. The full item is in the repository.</p>") {
		t.Errorf("long body must truncate with a marker, got %d bytes ending %q", len(long), long[max(0, len(long)-40):])
	}
	if len(long) > siteFeedBodyMax+100 {
		t.Errorf("truncated content is %d bytes, want ~%d", len(long), siteFeedBodyMax)
	}

	// Autodiscovery: every generated page carries the alternate feed link with
	// an ABSOLUTE href (a relative one resolves to garbage once gs-upgrade.js
	// hash-rewrites the location).
	discovery := `<link rel="alternate" type="application/atom+xml" title="Feed Test" href="https://example.com/feed.xml">`
	front := getKey(t, client, sitePagesFrontKey)
	if !strings.Contains(front, discovery) {
		t.Error("front page missing the absolute Atom autodiscovery link")
	}
	item := getKey(t, client, "i/"+shas[0][:12]+".html")
	if !strings.Contains(item, discovery) {
		t.Error("item page missing the absolute Atom autodiscovery link")
	}
	if head := getKey(t, client, "posts/index.html"); !strings.Contains(head, discovery) {
		t.Error("list head page missing the absolute Atom autodiscovery link")
	}

	// No-op reclaim pass (no tips moved) must not rewrite the feed.
	feedPuts := bucket.PutCount(sitePagesFeedKey)
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending on reclaim pass")
	}
	if bucket.PutCount(sitePagesFeedKey) != feedPuts {
		t.Error("a no-op pass must not rewrite feed.xml")
	}

	// Incremental append: a new top-level post chained off the current social tip
	// must add a feed entry and rewrite feed.xml.
	socialTip := strings.TrimSpace(getKey(t, client, "refs/heads/gitmsg/social"))
	seedSocialMessages(t, client, socialTip, []pageMsgSpec{{msg: "Elder post\n\nelder body", ts: 1070}})
	if pending, state := buildPages(t, client); pending || state != sitePagesStateOn {
		t.Fatalf("incremental pending=%v state=%q", pending, state)
	}
	if bucket.PutCount(sitePagesFeedKey) <= feedPuts {
		t.Error("an item-appending push must rewrite feed.xml")
	}
	f = atomFeedDoc{}
	if err := xml.Unmarshal([]byte(getKey(t, client, sitePagesFeedKey)), &f); err != nil {
		t.Fatalf("incremental feed not well-formed: %v", err)
	}
	if got := feedEntryByTitle(t, f, "Elder post").Content.Value; got != "<p>elder body</p>" {
		t.Errorf("appended post content = %q, want its body", got)
	}
	// The incremental pass builds from metadata: an entry OUTSIDE the delta must
	// still carry content (its body fetched back from the corpus).
	if got := feedEntryByTitle(t, f, "Apple post").Content.Value; got != "<p>body</p>" {
		t.Errorf("non-delta entry content = %q, want its corpus body", got)
	}
}

func TestSitePages_AtomFeedCap(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	specs := make([]pageMsgSpec, 0, sitePagesFeedSize+5)
	for i := 0; i < sitePagesFeedSize+5; i++ {
		specs = append(specs, pageMsgSpec{msg: fmt.Sprintf("feed post %03d", i), ts: int64(1000 + i)})
	}
	seedSocialMessages(t, client, "", specs)
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	var f atomFeedDoc
	if err := xml.Unmarshal([]byte(getKey(t, client, sitePagesFeedKey)), &f); err != nil {
		t.Fatalf("feed not well-formed: %v", err)
	}
	if len(f.Entries) != sitePagesFeedSize {
		t.Fatalf("feed has %d entries, want the cap %d", len(f.Entries), sitePagesFeedSize)
	}
	// Newest-first: the cap keeps the newest, drops the oldest five.
	newest := fmt.Sprintf("feed post %03d", sitePagesFeedSize+4)
	if f.Entries[0].Title != newest {
		t.Errorf("first entry = %q, want newest %q", f.Entries[0].Title, newest)
	}
	for _, e := range f.Entries {
		if e.Title == "feed post 000" {
			t.Error("the oldest post must be dropped by the cap")
		}
	}
}

func TestSitePages_TypeFeeds(t *testing.T) {
	client, bucket := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "Social one\n\npost body", ts: 1000}})
	issues := seedExtMessages(t, client, "pm", "", []pageMsgSpec{{msg: "Issue one\n\nissue body", ts: 1010}})
	seedExtMessages(t, client, "memo", "", []pageMsgSpec{{msg: "Memo one\n\nmemo body", ts: 1020}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}

	// Isolation: each type feed carries only its own extension's items.
	posts := getKey(t, client, "posts/feed.xml")
	if !strings.Contains(posts, "Social one") || strings.Contains(posts, "Issue one") || strings.Contains(posts, "Memo one") {
		t.Errorf("posts feed must carry only posts:\n%s", posts)
	}
	issuesFeed := getKey(t, client, "issues/feed.xml")
	if !strings.Contains(issuesFeed, "Issue one") || strings.Contains(issuesFeed, "Social one") {
		t.Errorf("issues feed must carry only issues:\n%s", issuesFeed)
	}
	// Memos get a type feed even though the main feed excludes them.
	if memos := getKey(t, client, "memos/feed.xml"); !strings.Contains(memos, "Memo one") {
		t.Error("memos feed must carry the memo")
	}
	main := getKey(t, client, sitePagesFeedKey)
	if strings.Contains(main, "Memo one") || !strings.Contains(main, "Issue one") || !strings.Contains(main, "Social one") {
		t.Error("main feed must interleave posts+issues and still exclude memos")
	}

	// A type feed's identity block and body content.
	var f atomFeedDoc
	if err := xml.Unmarshal([]byte(issuesFeed), &f); err != nil {
		t.Fatalf("issues feed not well-formed: %v", err)
	}
	if f.ID != "https://example.com/issues/feed.xml" || f.Title != "Issues · Pages Test" {
		t.Errorf("issues feed identity wrong: id=%q title=%q", f.ID, f.Title)
	}
	if feedLink(f, "self") != "https://example.com/issues/feed.xml" || feedLink(f, "alternate") != "https://example.com/issues/index.html" {
		t.Errorf("issues feed self/alternate links wrong: %+v", f.Links)
	}
	entry := feedEntryByTitle(t, f, "Issue one")
	if entry.Category.Term != "issue" || entry.Content.Value != "<p>issue body</p>" {
		t.Errorf("issues feed entry wrong: term=%q content=%q", entry.Category.Term, entry.Content.Value)
	}

	// A type with no items still gets a well-formed empty feed at epoch.
	f = atomFeedDoc{}
	if err := xml.Unmarshal([]byte(getKey(t, client, "prs/feed.xml")), &f); err != nil {
		t.Fatalf("prs feed not well-formed: %v", err)
	}
	if len(f.Entries) != 0 || f.Updated != "1970-01-01T00:00:00Z" {
		t.Errorf("empty prs feed wrong: %d entries, updated %q", len(f.Entries), f.Updated)
	}

	// Item pages and the front page carry only the global autodiscovery link.
	typeLink := `title="Issues · Pages Test" href="https://example.com/issues/feed.xml"`
	if front := getKey(t, client, sitePagesFrontKey); strings.Contains(front, "issues/feed.xml") {
		t.Error("the front page must carry only the global feed link")
	}
	itemPage := getKey(t, client, "i/"+issues[0][:12]+".html")
	if strings.Contains(itemPage, "issues/feed.xml") || !strings.Contains(itemPage, `href="https://example.com/feed.xml"`) {
		t.Error("an item page must carry only the global feed link")
	}
	if head := getKey(t, client, "issues/index.html"); !strings.Contains(head, typeLink) {
		t.Error("the issues list head must advertise its type feed")
	}

	// Incremental: an issues-only push rewrites issues/feed.xml and the main
	// feed, never the other type feeds.
	mainPuts, issuesPuts := bucket.PutCount(sitePagesFeedKey), bucket.PutCount("issues/feed.xml")
	postsPuts, memosPuts := bucket.PutCount("posts/feed.xml"), bucket.PutCount("memos/feed.xml")
	seedExtMessages(t, client, "pm", issues[0], []pageMsgSpec{{msg: "Issue two\n\nsecond body", ts: 1030}})
	if pending, state := buildPages(t, client); pending || state != sitePagesStateOn {
		t.Fatalf("incremental pending=%v state=%q", pending, state)
	}
	if bucket.PutCount("issues/feed.xml") != issuesPuts+1 || bucket.PutCount(sitePagesFeedKey) != mainPuts+1 {
		t.Error("an issues push must rewrite the issues feed and the main feed once")
	}
	if bucket.PutCount("posts/feed.xml") != postsPuts || bucket.PutCount("memos/feed.xml") != memosPuts {
		t.Error("an issues push must not rewrite unaffected type feeds")
	}
	f = atomFeedDoc{}
	if err := xml.Unmarshal([]byte(getKey(t, client, "issues/feed.xml")), &f); err != nil {
		t.Fatalf("incremental issues feed not well-formed: %v", err)
	}
	if got := feedEntryByTitle(t, f, "Issue two").Content.Value; got != "<p>second body</p>" {
		t.Errorf("incremental issues entry content = %q, want its body", got)
	}
}

// guardOutcome builds the post-push hook's input for a push that moved the social branch to tip.
func guardOutcome(t *testing.T, client *objstore.Client, tip string) objstore.PushOutcome {
	t.Helper()
	return objstore.PushOutcome{
		Client:     client,
		Refs:       pagesRefs(client, t),
		Updates:    map[string]string{"refs/heads/gitmsg/social": tip},
		ManifestOK: true,
	}
}

func TestPostPushMaintenance_PublishGuard(t *testing.T) {
	// No pushed guard: a plain git push must leave the bucket clean (no shell,
	// no artifacts) even though refs moved.
	client, _ := testClient(t)
	shas := seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "helper post"}})
	PostPushMaintenance(gitmsg.Workspace{}, guardOutcome(t, client, shas[0]), "", nil, nil)
	for _, key := range []string{siteVersionKey, "index.html", siteItemsManifestKey("social")} {
		if keyExists(client, key) {
			t.Errorf("guard off: the hook must not write %s", key)
		}
	}

	// Guard pushed: the same plain push creates the shell and maintains the
	// artifacts.
	client2, _ := testClient(t)
	shas2 := seedSocialMessages(t, client2, "", []pageMsgSpec{{msg: "helper post"}})
	seedPagesConfig(t, client2, map[string]any{"publish": "true"})
	PostPushMaintenance(gitmsg.Workspace{}, guardOutcome(t, client2, shas2[0]), "", nil, nil)
	for _, key := range []string{siteVersionKey, "index.html", siteItemsManifestKey("social")} {
		if !keyExists(client2, key) {
			t.Errorf("guard on: the hook must write %s", key)
		}
	}
}

// TestSitePages_ForeignRootKeysSurvive pins the foreign-root-key guarantee:
// every site maintenance sweep is name-listed (or scoped to a reserved page
// namespace), so deployment-owned root objects — an installer script, release
// artifact objects under artifacts/ — survive a full push including a pages
// regen AND a pages-disable cleanup cycle, byte-identical.
func TestSitePages_ForeignRootKeysSurvive(t *testing.T) {
	client, _ := testClient(t)
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "first post"}, {msg: "second post"}})
	if err := client.Put("HEAD", []byte("ref: refs/heads/main\n")); err != nil {
		t.Fatal(err)
	}
	foreign := map[string]string{
		"install.sh":                    "#!/bin/sh\necho foreign installer\n",
		"artifacts/v0.0.1/dummy.tar.gz": "dummy artifact bytes \x00\x01\x02\xff",
	}
	for key, body := range foreign {
		if err := client.Put(key, []byte(body)); err != nil {
			t.Fatalf("seed foreign key %s: %v", key, err)
		}
	}
	assertForeignIntact := func(stage string) {
		t.Helper()
		for key, want := range foreign {
			got, err := client.Get(key)
			if err != nil {
				t.Errorf("%s: foreign key %s deleted: %v", stage, key, err)
				continue
			}
			if string(got) != want {
				t.Errorf("%s: foreign key %s modified: got %q, want %q", stage, key, got, want)
			}
		}
	}
	// The dumb-HTTP transport keys (info/refs, objects/info/packs) live in the
	// reserved info/ and objects/info/ namespaces; site maintenance writes them
	// but no sweep may delete them, or a bucket-served repo goes uncloneable.
	assertDumbTransportPresent := func(stage string) {
		t.Helper()
		for _, key := range []string{infoRefsKey, packsKey} {
			if !keyExists(client, key) {
				t.Errorf("%s: dumb-http transport key %s missing (a sweep deleted it?)", stage, key)
			}
		}
	}

	// Full push with the page layer on: shell upload, items index, pages regen.
	seedPagesConfig(t, client, pagesTestSite())
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite pages-on: %v", err)
	}
	if !keyExists(client, sitePagesManifestKey) {
		t.Fatal("pages regen did not run (no pages manifest)")
	}
	assertForeignIntact("pages regen")
	assertDumbTransportPresent("pages regen")

	// Pages-disable cleanup cycle: the sweep deletes every page-layer key.
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "false", "url": "https://example.com/", "title": "Pages Test"})
	if _, err := testSitePass(client, objstore.SiteOverride{}, nil, ""); err != nil {
		t.Fatalf("rebuildSite disable: %v", err)
	}
	if keyExists(client, sitePagesManifestKey) {
		t.Fatal("disable sweep incomplete (pages manifest survived)")
	}
	assertForeignIntact("pages-disable cleanup")
	assertDumbTransportPresent("pages-disable cleanup")
}

// TestSitePageIcon: every generated page must declare an icon, and that icon
// must resolve without a bucket key. A page with no <link rel="icon"> makes the
// browser request /favicon.ico at the ORIGIN root, which under a bucket prefix
// is outside the site entirely — a 404 no push can ever heal, and on R2 a 27 KB
// error body on every page view.
func TestSitePageIcon(t *testing.T) {
	shell, err := siteFiles.ReadFile("assets/index.html")
	if err != nil {
		t.Fatalf("read embedded shell: %v", err)
	}
	// The default is lifted from the shell itself, so the SPA and the generated
	// pages cannot drift apart. If the shell's icon link is ever reshaped, this
	// is what catches it rather than an icon-less page set shipping unnoticed.
	if sitePagesDefaultIcon == "" {
		t.Fatal("no icon href extracted from the embedded shell")
	}
	if !strings.Contains(string(shell), string(sitePagesDefaultIcon)) {
		t.Error("the pages' default icon is not the shell's own icon")
	}
	if !strings.HasPrefix(string(sitePagesDefaultIcon), "data:image/") {
		t.Errorf("the default icon needs a bucket key: %.40s", sitePagesDefaultIcon)
	}

	if icon, repoIcon := sitePageIcons("favicon.png", "../"); string(icon) != "../favicon.png" || repoIcon != icon {
		t.Errorf("a relative favicon is not joined to the page's base: icon=%.40s repoIcon=%.40s", icon, repoIcon)
	}
	if icon, repoIcon := sitePageIcons("https://example.com/i.png", "../"); string(icon) != "https://example.com/i.png" || repoIcon != icon {
		t.Errorf("an absolute favicon URL is not passed through: icon=%.40s repoIcon=%.40s", icon, repoIcon)
	}
	if icon, repoIcon := sitePageIcons("../evil.png", "../"); icon != sitePagesDefaultIcon || repoIcon != "" {
		t.Errorf("a favicon that fails re-validation is stamped instead of falling back: icon=%.40s repoIcon=%.40s", icon, repoIcon)
	}
	if icon, repoIcon := sitePageIcons("", "../"); icon != sitePagesDefaultIcon || repoIcon != "" {
		t.Errorf("an unset favicon leaves the page with no icon: icon=%.40s repoIcon=%.40s", icon, repoIcon)
	}
}

// TestSitePageIconRendered: the head template actually emits the icon link, and
// html/template does not rewrite the data: URI to its failsafe (it rewrites a
// plain string in a URL attribute, which is why the field is typed).
func TestSitePageIconRendered(t *testing.T) {
	site := sitePageSiteFor(SiteCustomization{Title: "Demo", Favicon: "favicon.png"}, "https://example.com/")
	icon, _ := sitePageIcons(site.Favicon, "../")
	page, err := renderSitePage("list", siteListPageData{Chrome: sitePageChrome{Title: "t", Icon: icon, Base: "../"}})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	want := `<link rel="icon" href="../favicon.png">`
	if !strings.Contains(string(page), want) {
		t.Errorf("rendered page missing %s\n%.400s", want, page)
	}
	// The default is an svg+xml data URI full of quotes and percent escapes;
	// html/template rewrites a plain string here to "#ZgotmplZ", which would ship
	// an icon link that resolves to the page itself.
	def, err := renderSitePage("list", siteListPageData{Chrome: sitePageChrome{Title: "t", Icon: sitePagesDefaultIcon, Base: "../"}})
	if err != nil {
		t.Fatalf("render default: %v", err)
	}
	if strings.Contains(string(def), "ZgotmplZ") {
		t.Error("the default icon was rewritten to the template failsafe")
	}
	if !strings.Contains(string(def), `<link rel="icon" href="data:image/svg`) {
		t.Errorf("rendered default icon link missing\n%.400s", def)
	}
}

// pageTitleOf extracts a rendered page's <title> text.
func pageTitleOf(t *testing.T, page string) string {
	t.Helper()
	start := strings.Index(page, "<title>")
	end := strings.Index(page, "</title>")
	if start < 0 || end < start {
		t.Fatalf("page carries no <title>:\n%.300s", page)
	}
	return page[start+len("<title>") : end]
}

// TestSitePages_CrawlHygiene: tombstones and empty lists keep their pages but
// leave the sitemap, descriptions are markdown-stripped, titles are unique.
// TestSitePages_releaseHeadCarriesTagAndVersionChip asserts a release row and item page head with the tag alone, and carry one version chip at the front of their chip row.
func TestSitePages_releaseHeadCarriesTagAndVersionChip(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	header := func(tag, version string) string {
		return "\n\nnotes\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"" + tag + "\"; version=\"" + version + "\"; v=\"0.1.0\""
	}
	rel := seedExtMessages(t, client, "release", "", []pageMsgSpec{
		{msg: "Ship the rewrite" + header("v2.0.0", "2.0.0"), ts: 2000},
		{msg: "Nightly build" + header("nightly", "1.3.0"), ts: 2100},
	})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	list := getKey(t, client, "releases/index.html")
	if !strings.Contains(list, `<a class="subject" href="../i/`+rel[0][:12]+`.html">v2.0.0</a></div>`) {
		t.Errorf("a tagged release row must head with the tag and no version chip:\n%s", list)
	}
	if !strings.Contains(list, `<div class="card-chips"><span class="chip">v1.3.0</span> </div>
<div class="card-head"><a class="subject" href="../i/`+rel[1][:12]+`.html">nightly</a></div>`) {
		t.Errorf("a named tag must lead its chip row with the version, the title alone after it:\n%s", list)
	}
	if strings.Count(list, "v2.0.0") != 1 || strings.Count(list, "2.0.0") != 1 {
		t.Errorf("the version renders twice on the releases list:\n%s", list)
	}
	page := getKey(t, client, "i/"+rel[1][:12]+".html")
	if strings.Count(page, `<div class="card-head"><h1 class="subject"><a href="../index.html#tag:nightly">nightly</a></h1></div>`) != 1 || !strings.Contains(page, `<div class="card-chips"><span class="chip">v1.3.0</span>`) || strings.Count(page, "v1.3.0") != 1 {
		t.Errorf("a release page must head with its tag alone and lead its chip row with one version chip:\n%s", page)
	}
	if strings.Contains(page, "tag nightly") {
		t.Error("the meta line must not repeat the tag the heading carries")
	}
}

func TestSitePages_CrawlHygiene(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/", "title": "Crawl"})
	markdown := "## What changed\n\n- **bold** item with `code` and a [link](https://example.com/x)\n\n**Full Changelog**: https://example.com/c"
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "Release notes\n\n" + markdown, ts: 1000}})
	release := func(subject, tag string) string {
		return subject + "\n\nnotes\n\nGitMsg: ext=\"release\"; type=\"release\"; tag=\"" + tag + "\"; v=\"0.1.0\""
	}
	// Three v1.0.0 releases: two share a day (short ref separates them), one does not.
	rel := seedExtMessages(t, client, "release", "", []pageMsgSpec{
		{msg: release("v1.0.0", "v1.0.0"), ts: 2000},
		{msg: release("v1.0.0", "v1.0.0"), ts: 2000},
		{msg: release("v1.0.0", "v1.0.0"), ts: 90000000},
		{msg: release("v2.0.0", "v2.0.0"), ts: 2100},
		{msg: release("v3.0.0", "v3.0.0"), ts: 2200},
	})
	retract := "GitMsg: ext=\"release\"; edits=\"#commit:" + rel[4][:12] + "@gitmsg/release\"; retracted=\"true\"; v=\"0.1.0\""
	seedExtMessages(t, client, "release", rel[4], []pageMsgSpec{{msg: retract, ts: 2300}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	sitemap := getKey(t, client, sitePagesSitemapKey)

	// The tombstone: page served, noindex,follow, out of the sitemap.
	tomb := getKey(t, client, "i/"+rel[4][:12]+".html")
	if !strings.Contains(tomb, "was retracted by its author") {
		t.Errorf("retracted release page is not a tombstone:\n%.400s", tomb)
	}
	if !strings.Contains(tomb, `<meta name="robots" content="noindex,follow">`) {
		t.Errorf("tombstone must carry noindex,follow:\n%.600s", tomb)
	}
	if got := pageTitleOf(t, tomb); got != "retracted release v3.0.0 · Crawl" {
		t.Errorf("tombstone title = %q, want the tag in it", got)
	}
	if strings.Contains(sitemap, "/i/"+rel[4][:12]+".html</loc>") {
		t.Error("a retracted root must not be submitted in the sitemap")
	}
	live := getKey(t, client, "i/"+rel[3][:12]+".html")
	if strings.Contains(live, `name="robots"`) {
		t.Error("a live item page must carry no robots meta")
	}
	if !strings.Contains(sitemap, "/i/"+rel[3][:12]+".html</loc>") {
		t.Error("a live item page must be submitted in the sitemap")
	}

	// Three pages titled v1.0.0 become three distinct titles.
	wantTitles := map[string]string{
		rel[0]: "v1.0.0 · 1970-01-01 · #commit:" + rel[0][:12] + " · Crawl",
		rel[1]: "v1.0.0 · 1970-01-01 · #commit:" + rel[1][:12] + " · Crawl",
		rel[2]: "v1.0.0 · 1972-11-07 · Crawl",
		rel[3]: "v2.0.0 · Crawl",
	}
	for sha, want := range wantTitles {
		if got := pageTitleOf(t, getKey(t, client, "i/"+sha[:12]+".html")); got != want {
			t.Errorf("i/%s.html title = %q, want %q", sha[:12], got, want)
		}
	}

	// Empty type lists: generated, sidebar-linked, unsubmitted, headed with the nav label.
	for dir, label := range map[string]string{"issues": "Issues", "prs": "Pull Requests", "memos": "Memos"} {
		page := getKey(t, client, dir+"/index.html")
		if !strings.Contains(page, "<h1>"+label+"</h1>") || !strings.HasPrefix(pageTitleOf(t, page), label+" · ") {
			t.Errorf("%s/index.html must head and title with %q", dir, label)
		}
		if strings.Contains(sitemap, "/"+dir+"/index.html</loc>") {
			t.Errorf("empty list %s/index.html must stay out of the sitemap", dir)
		}
	}
	for _, dir := range []string{"posts", "releases"} {
		if !strings.Contains(sitemap, "/"+dir+"/index.html</loc>") {
			t.Errorf("non-empty list %s/index.html must be in the sitemap", dir)
		}
	}

	// Descriptions carry prose, not markup.
	post := getKey(t, client, "i/"+pagesRefs(client, t)["refs/heads/gitmsg/social"][:12]+".html")
	desc := post[strings.Index(post, `<meta name="description" content="`)+len(`<meta name="description" content="`):]
	desc = desc[:strings.Index(desc, `">`)]
	for _, markup := range []string{"**", "`", "](", "##", "- "} {
		if strings.Contains(desc, markup) {
			t.Errorf("description carries markdown %q: %s", markup, desc)
		}
	}
	if !strings.Contains(desc, "What changed") || !strings.Contains(desc, "bold item with code and a link") || !strings.Contains(desc, "Full Changelog: https://example.com/c") {
		t.Errorf("description lost its prose: %s", desc)
	}

	// No two generated pages share a title.
	keys, err := client.List("")
	if err != nil {
		t.Fatalf("list bucket: %v", err)
	}
	titles := map[string]string{}
	pages := 0
	for _, key := range keys {
		if !strings.HasSuffix(key, ".html") {
			continue
		}
		pages++
		title := pageTitleOf(t, getKey(t, client, key))
		if other, dup := titles[title]; dup {
			t.Errorf("%s and %s share the title %q", other, key, title)
		}
		titles[title] = key
	}
	if pages < 12 {
		t.Fatalf("only %d generated pages were checked for title collisions", pages)
	}
}

// TestSitePages_emptyListNoindex asserts a list head page with no visible entry carries noindex,follow and stays out of the sitemap, and a list with an entry carries no robots tag.
func TestSitePages_emptyListNoindex(t *testing.T) {
	client, _ := testClient(t)
	seedPagesConfig(t, client, pagesTestSite())
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "A post", ts: 1000}})
	issue := seedExtMessages(t, client, "pm", "", []pageMsgSpec{{msg: "Gone soon\n\nGitMsg: ext=\"pm\"; type=\"issue\"; v=\"0.1.0\"", ts: 1100}})
	retract := "GitMsg: ext=\"pm\"; edits=\"#commit:" + issue[0][:12] + "@gitmsg/pm\"; retracted=\"true\"; v=\"0.1.0\""
	seedExtMessages(t, client, "pm", issue[0], []pageMsgSpec{{msg: retract, ts: 1200}})
	if pending, _ := buildPages(t, client); pending {
		t.Fatal("unexpected pending")
	}
	sitemap := getKey(t, client, sitePagesSitemapKey)
	for _, dir := range []string{"issues", "prs", "memos", "releases"} {
		if page := getKey(t, client, dir+"/index.html"); !strings.Contains(page, `<meta name="robots" content="noindex,follow">`) {
			t.Errorf("empty list %s/index.html must carry noindex,follow", dir)
		}
		if strings.Contains(sitemap, "/"+dir+"/index.html</loc>") {
			t.Errorf("empty list %s/index.html must stay out of the sitemap", dir)
		}
	}
	if page := getKey(t, client, "posts/index.html"); strings.Contains(page, `name="robots"`) {
		t.Error("a list with an entry must carry no robots meta")
	}
}

// pagesTestRoot builds one root item of ext from its message and header fields, its sha the digit repeated.
func pagesTestRoot(ext, digit, message string, fields map[string]string) *sitePageItem {
	sha := strings.Repeat(digit, 40)
	msg := &sitePageMsg{Ext: ext, SHA: sha, Short: sha[:12], Author: "Ada", Email: "ada@example.com", TS: 1700000000, Message: message, Header: &protocol.Header{Ext: ext, Fields: fields}}
	return &sitePageItem{Msg: msg, Resolved: msg}
}

// TestSitePages_refsLinkPages asserts a ref to a root item links its page from a relation chip, a stacked chip, a header row, a quote's hash and a reply's hash, on an item page and a list row; a code commit, a tag and a label keep the route of the app.
func TestSitePages_refsLinkPages(t *testing.T) {
	target := pagesTestRoot("pm", "a", "Target issue", map[string]string{"type": "issue"})
	ref := "#commit:" + target.Msg.Short + "@gitmsg/pm"
	code := "#commit:" + strings.Repeat("c", 12) + "@main"
	linking := pagesTestRoot("pm", "b", "Linking issue", map[string]string{"type": "issue", "blocks": ref, "related": code, "supersedes": ref, "labels": "kind/bug"})
	quoted := "My take\n\nGitMsg: ext=\"social\"; type=\"quote\"; original=\"" + ref + "\"; v=\"0.1.0\"\nGitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Bob\"; email=\"bob@example.com\"; time=\"2026-01-02T03:04:05Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Target issue"
	quote := pagesTestRoot("social", "d", quoted, map[string]string{"type": "quote", "original": ref})
	release := pagesTestRoot("release", "e", "Ship\n\nnotes", map[string]string{"type": "release", "tag": "v1.0.0"})
	target.Replies = []*sitePageItem{pagesTestRoot("social", "f", "A reply", map[string]string{"type": "comment", "original": ref})}
	under := pagesTestRoot("review", "1", "Base change", map[string]string{"type": "pull-request"})
	stacked := pagesTestRoot("review", "2", "Stacked change", map[string]string{"type": "pull-request", "depends-on": "#commit:" + under.Msg.Short + "@gitmsg/review"})
	roots := map[string][]*sitePageItem{"pm": {target, linking}, "review": {under, stacked}, "social": {quote}, "release": {release}}
	titles, types := siteItemPageTitles(roots, nil), siteRefTypes(roots)
	render := func(it *sitePageItem, list sitePageList) string {
		page, err := renderSitePage("item", buildSiteItemPage(it, list, sitePageSite{Title: "Refs", URL: "https://example.com/"}, titles, types, nil, nil))
		if err != nil {
			t.Fatalf("render item page: %v", err)
		}
		return string(page)
	}
	pageHref := "../i/" + target.Msg.Short + ".html"
	linkPage := render(linking, sitePageLists[0])
	if !regexp.MustCompile(`<a class="[^"]*" href="` + regexp.QuoteMeta(pageHref) + `"[^>]*>[^<]*Target issue</a>`).MatchString(linkPage) {
		t.Errorf("a relation chip must link the page of its target:\n%s", linkPage)
	}
	if !strings.Contains(linkPage, `<dt>supersedes</dt><dd><a href="`+pageHref+`">`+ref+`</a></dd>`) {
		t.Errorf("a header row must link the page of its target:\n%s", linkPage)
	}
	if !strings.Contains(render(quote, sitePageLists[2]), `<a class="hash" href="`+pageHref+`">`+target.Msg.Short+`</a>`) {
		t.Error("a quote's hash must link the page of the quoted root")
	}
	if !strings.Contains(render(target, sitePageLists[0]), `<a class="hash" href="`+pageHref+`">`+strings.Repeat("f", 12)+`</a>`) {
		t.Error("a reply's hash must link the page of its root, which carries the reply")
	}
	rowHrefs := map[string]bool{}
	for _, chip := range buildSiteListEntry(linking, titles, types, siteEntryCounts{}, nil).Chips {
		rowHrefs[chip.Href] = true
	}
	if !rowHrefs[pageHref] {
		t.Errorf("a list row's relation chip must link the page of its target: %v", rowHrefs)
	}
	if !rowHrefs["../index.html"+code] || !strings.Contains(linkPage, `href="../index.html`+code+`"`) {
		t.Errorf("a code commit must keep the route of the app:\n%s", linkPage)
	}
	if !strings.Contains(linkPage, `href="`+sitePageSearchHref("label", "kind/bug")+`"`) {
		t.Errorf("a label must keep its search route:\n%s", linkPage)
	}
	if stackPage := render(stacked, sitePageLists[1]); !regexp.MustCompile(`<a class="[^"]*" href="\.\./i/` + under.Msg.Short + `\.html"[^>]*>[^<]*stacked</a>`).MatchString(stackPage) {
		t.Errorf("a stacked chip must link the page of the pull request under it:\n%s", stackPage)
	}
	if !strings.Contains(render(release, sitePageLists[3]), `<a href="../index.html#tag:v1.0.0">v1.0.0</a>`) {
		t.Error("a tag must keep the route of the app")
	}
}

// pagesTestRender renders one root's item page; titles names the roots that have a page.
func pagesTestRender(t *testing.T, it *sitePageItem, list sitePageList, titles map[string]string) string {
	t.Helper()
	page, err := renderSitePage("item", buildSiteItemPage(it, list, sitePageSite{URL: "https://example.com/"}, titles, nil, nil, nil))
	if err != nil {
		t.Fatalf("render item page: %v", err)
	}
	return string(page)
}

// TestSitePages_bodyStaysEscaped asserts no markup from a body reaches the page: a script tag and an anchor render as text, and a ref beside them still links.
func TestSitePages_bodyStaysEscaped(t *testing.T) {
	other := strings.Repeat("b", 12)
	body := "Subject\n\n<script>alert(1)</script> and <a>a link</a> near #commit:" + other + "@gitmsg/pm"
	it := pagesTestRoot("pm", "a", body, map[string]string{"type": "issue"})
	page := pagesTestRender(t, it, sitePageLists[0], map[string]string{it.Msg.Short: "Subject", other: "Other"})
	page = strings.Replace(strings.Replace(page, sitePagesBootScript, "", 1), string(sitePagesShellScript), "", 1)
	if strings.Contains(page, "<script>") || strings.Contains(page, "<a>a link</a>") {
		t.Errorf("markup from the body reached the page:\n%s", page)
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt; and &lt;a&gt;a link&lt;/a&gt; near ") {
		t.Errorf("the body must render as escaped text:\n%s", page)
	}
	if want := `<a class="hash" href="../i/` + other + `.html">#commit:` + other + `@gitmsg/pm</a>`; !strings.Contains(page, want) {
		t.Errorf("the ref beside the markup must link:\nwant %s\ngot %s", want, page)
	}
}

// TestSitePages_refHrefTargets asserts a ref to a root item with a page links its page, on the item and in a reply, and any other ref links the route of the app.
func TestSitePages_refHrefTargets(t *testing.T) {
	other, reply := strings.Repeat("b", 12), strings.Repeat("c", 12)
	body := "Subject\n\nSee #commit:" + other + "@gitmsg/pm, #commit:" + reply + "@gitmsg/social, #commit:1234567 and #branch:main."
	it := pagesTestRoot("pm", "a", body, map[string]string{"type": "issue"})
	comment := pagesTestRoot("social", "c", "Also #commit:"+other+"@gitmsg/pm", map[string]string{"type": "comment", "original": "#commit:" + it.Msg.Short + "@gitmsg/pm"})
	it.Replies = []*sitePageItem{comment}
	page := pagesTestRender(t, it, sitePageLists[0], map[string]string{it.Msg.Short: "Subject", other: "Other"})
	for _, want := range []string{
		`<a class="hash" href="../i/` + other + `.html">#commit:` + other + `@gitmsg/pm</a>`,
		`<a class="hash" href="https://example.com/index.html#commit:` + reply + `@gitmsg/social">#commit:` + reply + `@gitmsg/social</a>`,
		`<a class="hash" href="https://example.com/index.html#commit:1234567">#commit:1234567</a>`,
		`<a class="hash" href="https://example.com/index.html#branch:main">#branch:main</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("ref anchor missing:\nwant %s\ngot %s", want, page)
		}
	}
	if n := strings.Count(page, `href="../i/`+other+`.html"`); n != 2 {
		t.Errorf("the ref links its page %d times, want once in the body and once in the reply", n)
	}
}

// TestSitePages_externalURLNofollow asserts a bare URL in a body carries rel="nofollow ugc" and a ref anchor carries no rel.
func TestSitePages_externalURLNofollow(t *testing.T) {
	it := pagesTestRoot("social", "a", "Subject\n\nRead https://example.com/docs. and #tag:v1.0", map[string]string{"type": "post"})
	page := pagesTestRender(t, it, sitePageLists[2], map[string]string{it.Msg.Short: "Subject"})
	for _, want := range []string{
		`<a href="https://example.com/docs" rel="nofollow ugc">https://example.com/docs</a>. and `,
		`<a class="hash" href="https://example.com/index.html#tag:v1.0">#tag:v1.0</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("body link missing:\nwant %s\ngot %s", want, page)
		}
	}
	if strings.Count(page, "nofollow") != 1 {
		t.Errorf("nofollow appears %d times, want once on the URL alone", strings.Count(page, "nofollow"))
	}
}

// TestSitePages_branchPairLinks asserts the branch pair chip of a pull request page links the branch log of this repository and a browsable fork head its URL, labels a branch of another repository by resolve.BranchLabel, and a head that names no branch stays as written.
func TestSitePages_branchPairLinks(t *testing.T) {
	for _, c := range []struct{ name, head, want string }{
		{"a branch of this repository", "#branch:feature/x", `<span class="chip chip-ref">⎇ <a href="../index.html#branch:feature/x">feature/x</a> → <a href="../index.html#branch:main">main</a></span>`},
		{"a browsable fork head", "https://example.com/fork#branch:feature", `<span class="chip chip-ref">⎇ <a href="https://example.com/fork#branch:feature" title="https://example.com/fork#branch:feature" rel="noopener">example.com/fork:feature</a> → <a href="../index.html#branch:main">main</a></span>`},
		{"a nested fork head", "https://gitlab.com/group/sub/deep/app#branch:feature", `<span class="chip chip-ref">⎇ <a href="https://gitlab.com/group/sub/deep/app#branch:feature" title="https://gitlab.com/group/sub/deep/app#branch:feature" rel="noopener">gitlab.com/group/sub/deep/app:feature</a> → <a href="../index.html#branch:main">main</a></span>`},
		{"a fork head that is no URL", "s3://fake.example.com/other-demo#branch:feature", `<span class="chip chip-ref">⎇ fake.example.com/other-demo:feature → <a href="../index.html#branch:main">main</a></span>`},
		{"a head that names no branch", "#commit:abc123456789", `<span class="chip chip-ref">⎇ #commit:abc123456789 → <a href="../index.html#branch:main">main</a></span>`},
		{"no head", "", `<span class="chip chip-ref">⎇ ? → <a href="../index.html#branch:main">main</a></span>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			it := pagesTestRoot("review", "a", "Rework the walk", map[string]string{"type": "pull-request", "base": "#branch:main", "head": c.head})
			page := pagesTestRender(t, it, sitePageLists[1], map[string]string{it.Msg.Short: "Rework the walk"})
			if !strings.Contains(page, c.want) {
				t.Errorf("branch pair missing:\nwant %s\ngot %s", c.want, page[strings.Index(page, `<div class="detail-meta">`):][:400])
			}
		})
	}
}

// TestSitePages_relationChips asserts an item page names each closed issue by the subject of its page, a list row caps the relation at three chips and a "+n" chip that opens the page, and the page shows every chip.
func TestSitePages_relationChips(t *testing.T) {
	refs := make([]string, 0, 5)
	for _, c := range "bcdef" {
		refs = append(refs, "#commit:"+strings.Repeat(string(c), 12)+"@gitmsg/pm")
	}
	it := pagesTestRoot("review", "a", "Close five", map[string]string{"type": "pull-request", "closes": strings.Join(refs, ", ")})
	page := pagesTestRender(t, it, sitePageLists[1], map[string]string{it.Msg.Short: "Close five", strings.Repeat("b", 12): "Fix the walk"})
	if want := `<a class="chip chip-ref" href="../index.html#commit:bbbbbbbbbbbb@gitmsg/pm" title="#commit:bbbbbbbbbbbb@gitmsg/pm">closes ☐ Fix the walk</a>`; !strings.Contains(page, want) || strings.Count(page, "closes ☐") != 5 || strings.Contains(page, ">+2<") {
		t.Errorf("want five closes chips, the first named by its page subject:\n%s", page[strings.Index(page, `<div class="detail-meta">`):][:1200])
	}
	labels := make([]string, 0, 4)
	for _, chip := range buildSiteListEntry(it, nil, nil, siteEntryCounts{}, nil).Chips {
		labels = append(labels, chipLabelText(chip))
	}
	want := []string{"closes ☐ bbbbbbbbbbbb", "closes ☐ cccccccccccc", "closes ☐ dddddddddddd", "+2"}
	if strings.Join(labels, ",") != strings.Join(want, ",") {
		t.Errorf("row chips = %q, want %q", labels, want)
	}
	if more := buildSiteListEntry(it, nil, nil, siteEntryCounts{}, nil).Chips[3].Href; more != "../i/"+it.Msg.Short+".html" {
		t.Errorf("the +n chip opens %q, want the item page", more)
	}
}

// TestSiteListSubjects_entryNamesItsListItems asserts a list row names a reference to a standing item of its own list by the indexed subject, and any other by its short hash.
func TestSiteListSubjects_entryNamesItsListItems(t *testing.T) {
	parent := pagesTestRoot("pm", "b", "", map[string]string{"type": "issue"})
	parent.Msg.Subject = "Fix the **walk**"
	gone := pagesTestRoot("pm", "c", "", map[string]string{"type": "issue", "retracted": "true"})
	gone.Msg.Subject, gone.Retracted = "Gone", true
	child := pagesTestRoot("pm", "a", "Child", map[string]string{"type": "issue", "parent": "#commit:bbbbbbbbbbbb@gitmsg/pm", "blocks": "#commit:cccccccccccc@gitmsg/pm"})
	labels := make([]string, 0, 2)
	for _, chip := range buildSiteListEntry(child, siteListSubjects([]*sitePageItem{child, parent, gone}), nil, siteEntryCounts{}, nil).Chips {
		labels = append(labels, chipLabelText(chip))
	}
	if want := "☐ Fix the walk,blocks ☐ cccccccccccc"; strings.Join(labels, ",") != want {
		t.Errorf("row chips = %q, want %q", labels, want)
	}
}

// TestSiteRefTypes_chipTakesTheTypeGlyph asserts a reference to a pm item shows the glyph of its target's type, and the issue glyph when the type is not known.
func TestSiteRefTypes_chipTakesTheTypeGlyph(t *testing.T) {
	sprint := pagesTestRoot("pm", "b", "Sprint 1", map[string]string{"type": "sprint"})
	comment := pagesTestRoot("social", "a", "On the sprint", map[string]string{"type": "comment", "original": "#commit:bbbbbbbbbbbb@gitmsg/pm"})
	types := siteRefTypes(map[string][]*sitePageItem{"pm": {sprint}, "social": {comment}})
	for _, c := range []struct {
		types map[string]string
		want  string
	}{{types, "◷"}, {nil, "☐"}} {
		if chips := siteItemChips(comment, nil, c.types, "", 0); len(chips) != 1 || chips[0].Icon != c.want {
			t.Errorf("chips = %+v, want one chip with %q", chips, c.want)
		}
	}
}

// chipLabelText words a chip as the reader sees it: its lead, then its label.
func chipLabelText(c sitePageChip) string {
	return strings.TrimSpace(sitePageChipLead(c) + " " + c.Label)
}

// TestSiteRowHead_bodyOnlyQuote asserts a quote whose first line is a quote block renders its row with that line from its index entry, the same row an attached body gives.
func TestSiteRowHead_bodyOnlyQuote(t *testing.T) {
	message := "> quoted\n\nMy take on it\n\nGitMsg: ext=\"social\"; type=\"quote\"; original=\"#commit:bbbbbbbbbbbb@gitmsg/social\"; v=\"0.1.0\""
	sha := strings.Repeat("a", 40)
	entry := metaOf(walkedItem{SHA: sha, Author: "Ada", Email: "ada@example.com", TS: 1700000000, Header: extractHeaderLine(message), Message: message})
	indexed := &sitePageMsg{Ext: "social", SHA: sha, Short: sha[:12], Author: entry.Author, Email: entry.Email, TS: entry.TS, Subject: entry.Subject, Text: entry.Text, Header: protocol.ParseHeader(entry.Header)}
	attached := *indexed
	attached.Message = message
	for name, msg := range map[string]*sitePageMsg{"index entry": indexed, "attached body": &attached} {
		row := buildSiteListEntry(&sitePageItem{Msg: msg, Resolved: msg}, nil, nil, siteEntryCounts{}, nil)
		if !row.BodyOnly || row.Text != "> quoted" {
			t.Errorf("%s: row = %+v, want a body-only row carrying %q", name, row, "> quoted")
		}
		page, err := renderSitePage("entries", []sitePageListEntry{row})
		if err != nil {
			t.Fatalf("render entries: %v", err)
		}
		if want := `<div class="body body-clamp">&gt; quoted</div>`; !strings.Contains(string(page), want) {
			t.Errorf("%s: row markup lacks %s:\n%s", name, want, page)
		}
	}
}

// TestSitePages_incrementalEqualsFull asserts a list page has the same rows after an incremental pass as after a full regen of the same messages, so a body-only row reads one text on both paths.
func TestSitePages_incrementalEqualsFull(t *testing.T) {
	quote := "> quoted line\n\nMy take on it\n\nGitMsg: ext=\"social\"; type=\"quote\"; original=\"s3://fake.example.com/other-demo#commit:cccccccccccc@gitmsg/social\"; v=\"0.1.0\""
	repost := "# Ada: Thread root\n\nGitMsg: ext=\"social\"; type=\"repost\"; original=\"#commit:cccccccccccc@gitmsg/social\"; v=\"0.1.0\""
	first := []pageMsgSpec{{msg: "Thread root\n\nroot body", ts: 1000}, {msg: quote, ts: 1001}, {msg: repost, ts: 1002}}
	full, _ := testClient(t)
	seedPagesConfig(t, full, pagesTestSite())
	shas := seedSocialMessages(t, full, "", first)
	delta := []pageMsgSpec{{msg: socialComment("Fresh reply body", shas[0]), author: "Bob", email: "bob@example.com", ts: 1010}, {msg: "New root post\n\nnew body", ts: 1011}}
	seedSocialMessages(t, full, shas[len(shas)-1], delta)
	if pending, _ := buildPages(t, full); pending {
		t.Fatal("full regen: unexpected pending")
	}
	incremental, _ := testClient(t)
	seedPagesConfig(t, incremental, pagesTestSite())
	seedSocialMessages(t, incremental, "", first)
	if pending, _ := buildPages(t, incremental); pending {
		t.Fatal("first pass: unexpected pending")
	}
	seedSocialMessages(t, incremental, shas[len(shas)-1], delta)
	if pending, state := buildPages(t, incremental); pending || state != sitePagesStateOn {
		t.Fatalf("incremental pass: pending=%v state=%q", pending, state)
	}
	want, got := getKey(t, full, "posts/index.html"), getKey(t, incremental, "posts/index.html")
	if !strings.Contains(want, "&gt; quoted line") || !strings.Contains(want, "# Ada: Thread root") {
		t.Errorf("the full regen's list lacks the body-only rows' first lines:\n%s", want)
	}
	if got != want {
		t.Errorf("the incremental pass's list differs from the full regen's:\n%s\nwant\n%s", got, want)
	}
}

// TestSiteFeed_incrementalEqualsFull asserts a feed has the same entries and content after an incremental pass as after a full regen of the same messages.
func TestSiteFeed_incrementalEqualsFull(t *testing.T) {
	first := []pageMsgSpec{{msg: "Thread root\n\nroot body", ts: 1000}, {msg: "Second post\n\nsecond body", ts: 1001}}
	full, _ := testClient(t)
	seedPagesConfig(t, full, pagesTestSite())
	shas := seedSocialMessages(t, full, "", first)
	delta := []pageMsgSpec{{msg: socialComment("Fresh reply body", shas[0]), author: "Bob", email: "bob@example.com", ts: 1010}, {msg: "New root post\n\nnew body", ts: 1011}}
	seedSocialMessages(t, full, shas[len(shas)-1], delta)
	if pending, _ := buildPages(t, full); pending {
		t.Fatal("full regen: unexpected pending")
	}
	incremental, _ := testClient(t)
	seedPagesConfig(t, incremental, pagesTestSite())
	seedSocialMessages(t, incremental, "", first)
	if pending, _ := buildPages(t, incremental); pending {
		t.Fatal("first pass: unexpected pending")
	}
	seedSocialMessages(t, incremental, shas[len(shas)-1], delta)
	if pending, state := buildPages(t, incremental); pending || state != sitePagesStateOn {
		t.Fatalf("incremental pass: pending=%v state=%q", pending, state)
	}
	for _, key := range []string{sitePagesFeedKey, "posts/" + sitePagesFeedKey} {
		want, got := getKey(t, full, key), getKey(t, incremental, key)
		if !strings.Contains(want, "second body") {
			t.Errorf("%s: the full regen's feed lacks the content of a root outside the delta:\n%s", key, want)
		}
		if got != want {
			t.Errorf("%s: the incremental pass's feed differs from the full regen's:\n%s\nwant\n%s", key, got, want)
		}
	}
}

// TestSitePageSidebar_mirrorsTheShell: the page sidebar carries the shell's nav in its order, a page link where a page exists and a shell link elsewhere.
func TestSitePageSidebar_mirrorsTheShell(t *testing.T) {
	labels := make([]string, 0, len(sitePagesShellNav))
	for _, item := range sitePagesShellNav {
		labels = append(labels, item.Label)
	}
	want := "Search Home Timeline Lists Issues Pull Requests Milestones Sprints Code Commits Branches Graph Tags Releases Memos Analytics Configuration"
	if got := strings.Join(labels, " "); got != want {
		t.Fatalf("shell nav = %q, want %q", got, want)
	}
	links := map[string]sitePageNavLink{}
	sections := make([]string, 0, 4)
	for _, g := range sitePageSidebar("../", "issues", true) {
		sections = append(sections, g.Section)
		for _, l := range g.Links {
			links[l.Label] = l
		}
	}
	if got := strings.Join(sections, ","); got != ",Social,Work,Repository," {
		t.Errorf("sections = %q, want the shell's four", got)
	}
	cases := map[string]sitePageNavLink{
		"Home":    {Href: "../index.html", Label: "Home", Glyph: "⌂"},
		"Issues":  {Href: "../issues/index.html", Label: "Issues", Glyph: "☐", Current: true},
		"Code":    {Href: "../f/index.html", Label: "Code", Glyph: "❯"},
		"Search":  {Href: "../index.html#/search", Label: "Search", Glyph: "⌕", App: true},
		"Sprints": {Href: "../index.html#/sprints", Label: "Sprints", Glyph: "◷", App: true},
	}
	for label, want := range cases {
		if got := links[label]; got != want {
			t.Errorf("%s = %+v, want %+v", label, got, want)
		}
	}
	for _, g := range sitePageSidebar("./", "", false) {
		for _, l := range g.Links {
			if l.Label == "Code" && (l.Href != "./index.html#/code" || !l.App) {
				t.Errorf("Code with no file pages = %+v, want the shell route", l)
			}
			if l.Label == "Home" && !l.Current {
				t.Error("the front page's Home is not current")
			}
		}
	}
}

// TestSiteEntryTallies_countsFromTheIndex asserts the counts other entries add to a row through buildSitePageThreads: the sub-issues of resolve.Hierarchy, a first-level child with root alone included, the members of resolve.Members, and none from a retracted entry; the latest verdict of a reviewer counts once.
func TestSiteEntryTallies_countsFromTheIndex(t *testing.T) {
	ref := func(tag string) string { return "#commit:" + tag + "@gitmsg/pm" }
	tallies := siteEntryTallies(buildSitePageThreads(map[string][]sitePageMsg{"pm": {
		threadMsg("pm", "aa0000000001", 100, `type="issue"`),
		threadMsg("pm", "bb0000000001", 110, `type="milestone"`),
		threadMsg("pm", "cc0000000001", 120, `type="issue"; milestone="`+ref("bb0000000001")+`"; sprint="`+ref("bb0000000001")+`"; root="`+ref("aa0000000001")+`"`),
		threadMsg("pm", "cc0000000002", 130, `type="issue"; milestone="`+ref("bb0000000001")+`"; parent="`+ref("cc0000000001")+`"; root="`+ref("aa0000000001")+`"`),
		threadMsg("pm", "cc0000000003", 140, `type="issue"; milestone="`+ref("bb0000000001")+`"; root="`+ref("aa0000000001")+`"`),
		threadMsg("pm", "dd0000000001", 150, `edits="`+ref("cc0000000003")+`"; retracted="true"`),
	}}))
	if got, want := tallies["aa0000000001"], (siteEntryCounts{Sub: 1}); got != want {
		t.Errorf("issue counts = %+v, want %+v", got, want)
	}
	if got, want := tallies["cc0000000001"], (siteEntryCounts{Sub: 1}); got != want {
		t.Errorf("child counts = %+v, want %+v", got, want)
	}
	if got := tallies["bb0000000001"].Issues; got != 3 {
		t.Errorf("milestone issues = %d, want 3", got)
	}
	verdict := func(digit, state string, ts int64) *sitePageItem {
		r := pagesTestRoot("review", digit, "", map[string]string{"type": "feedback", "review-state": state})
		r.Msg.TS = ts
		return r
	}
	if approved, changes := siteVerdicts([]*sitePageItem{verdict("1", "changes-requested", 1), verdict("2", "approved", 2)}); approved != 1 || changes != 0 {
		t.Errorf("verdicts = %d approved, %d changes requested, want the later approval alone", approved, changes)
	}
}

// TestSiteVerdicts_tieEachOrder asserts that on equal times the verdict with the higher hash counts, for each order of the replies, and that a retracted review does not count.
func TestSiteVerdicts_tieEachOrder(t *testing.T) {
	verdict := func(digit, state string) *sitePageItem {
		return pagesTestRoot("review", digit, "", map[string]string{"type": "feedback", "review-state": state})
	}
	low, high := verdict("1", "approved"), verdict("2", "changes-requested")
	for _, replies := range [][]*sitePageItem{{low, high}, {high, low}} {
		if approved, changes := siteVerdicts(replies); approved != 0 || changes != 1 {
			t.Errorf("verdicts of %s first = %d approved, %d changes requested, want the change request of the higher hash", replies[0].Msg.Short, approved, changes)
		}
	}
	retracted := verdict("3", "approved")
	retracted.Retracted = true
	if approved, changes := siteVerdicts([]*sitePageItem{low, high, retracted}); approved != 0 || changes != 1 {
		t.Errorf("verdicts with a retracted approval = %d approved, %d changes requested, want the retracted review left out", approved, changes)
	}
}

// TestSitePages_threadReplyShape asserts a thread reply puts its chip row before its clamped text, a suggestion as a state chip, and no reply-to or suggestion bit on its author line.
func TestSitePages_threadReplyShape(t *testing.T) {
	pr := pagesTestRoot("review", "a", "Rework the walk", map[string]string{"type": "pull-request", "head": "#branch:feature", "base": "#branch:main"})
	ref := "#commit:" + pr.Msg.Short + "@gitmsg/review"
	fb := pagesTestRoot("review", "b", "Use the shorter form", map[string]string{"type": "feedback", "pull-request": ref, "review-state": "changes-requested", "suggestion": "true", "file": "notes.txt", "new-line": "4"})
	answer := pagesTestRoot("social", "c", "Done", map[string]string{"type": "comment", "original": ref, "reply-to": "#commit:" + fb.Msg.Short + "@gitmsg/review"})
	answer.Depth = 1
	pr.Replies = []*sitePageItem{fb, answer}
	page := pagesTestRender(t, pr, sitePageLists[1], map[string]string{pr.Msg.Short: "Rework the walk"})
	want := `</span>
<div class="card-chips"><span class="chip state verdict-changes-requested">changes requested</span> <span class="chip state chip-suggestion">suggestion</span> <a class="chip chip-ref" href="../index.html#file:notes.txt@feature:L4">notes.txt:4</a> </div>
<div class="body body-clamp"><p>Use the shorter form</p>`
	if !strings.Contains(page, want) {
		t.Errorf("feedback reply shape missing:\nwant %s\ngot %s", want, page[strings.Index(page, `<div class="thread">`):])
	}
	for _, meta := range regexp.MustCompile(`<span class="meta">[^\n]*</span>\n`).FindAllString(page, -1) {
		if strings.Contains(meta, "reply to") || strings.Contains(meta, "suggestion") {
			t.Errorf("an author line carries a reply-to or suggestion bit: %s", meta)
		}
	}
	if !strings.Contains(page, `<div class="comment-row"><div class="thread-rail"><span class="rail-guide"></span></div><article class="card comment">`) {
		t.Errorf("the nested reply sits under its parent's rail:\n%s", page)
	}
}

// TestSitePages_itemCardIsAnArticle asserts a list entry, a reply and a retracted reply are each an article, as the item cards of the app are.
func TestSitePages_itemCardIsAnArticle(t *testing.T) {
	issue := pagesTestRoot("pm", "a", "Fix the walk", map[string]string{"type": "issue", "state": "closed"})
	ref := "#commit:" + issue.Msg.Short + "@gitmsg/pm"
	answer := pagesTestRoot("social", "b", "Done", map[string]string{"type": "comment", "original": ref})
	gone := pagesTestRoot("social", "c", "Gone", map[string]string{"type": "comment", "original": ref})
	gone.Retracted = true
	issue.Replies = []*sitePageItem{answer, gone}
	row, err := renderSitePage("entries", []sitePageListEntry{buildSiteListEntry(issue, nil, nil, siteEntryCounts{}, nil)})
	if err != nil {
		t.Fatalf("render entries: %v", err)
	}
	cards := regexp.MustCompile(`<(\w+) class="card[ "]`)
	for name, c := range map[string]struct {
		html  string
		count int
	}{"entry": {string(row), 1}, "replies": {pagesTestRender(t, issue, sitePageLists[0], map[string]string{issue.Msg.Short: "Fix the walk"}), 2}} {
		var elements []string
		for _, m := range cards.FindAllStringSubmatch(c.html, -1) {
			elements = append(elements, m[1])
		}
		if want := slices.Repeat([]string{"article"}, c.count); !slices.Equal(elements, want) || strings.Count(c.html, "</article>") != c.count {
			t.Errorf("%s: card elements = %q, want %q, each closed by </article>:\n%s", name, elements, want, c.html)
		}
	}
}

// TestSitePages_quoteBox asserts the page of a quote shows the quote box its card shows, from the GitMsg-Ref its message carries: the avatar, the glyph and the author line of the quoted item, then its text under the clamp.
func TestSitePages_quoteBox(t *testing.T) {
	original := "#commit:bbbbbbbbbbbb@gitmsg/social"
	message := "My take on it\n\nGitMsg: ext=\"social\"; type=\"quote\"; original=\"" + original + "\"; v=\"0.1.0\"\nGitMsg-Ref: ext=\"social\"; type=\"post\"; author=\"Bob\"; email=\"bob@example.com\"; time=\"2026-01-02T03:04:05Z\"; ref=\"" + original + "\"; v=\"0.1.0\"\n > the original post"
	quote := pagesTestRoot("social", "a", message, map[string]string{"type": "quote", "original": original})
	page := pagesTestRender(t, quote, sitePageLists[2], map[string]string{quote.Msg.Short: "My take on it"})
	want := regexp.MustCompile(`<div class="reply-quote dimmed"><div class="reply-quote-head meta"><span class="avatar av-\d+" title="Bob">B</span><span class="type-glyph tg-post" title="post">•</span><a class="author" href="[^"]+" title="bob@example.com">Bob</a> · <span class="reltime" title="2026-01-02 03:04 UTC">2026-01-02</span> · <a class="hash" href="../index.html#commit:bbbbbbbbbbbb@gitmsg/social">bbbbbbbbbbbb</a></div><div class="body reply-quote-body body-clamp"><p>the original post</p>`)
	if !want.MatchString(page) {
		t.Errorf("quote box missing:\n%s", page)
	}
	plain := pagesTestRoot("social", "c", "A post", map[string]string{"type": "post"})
	if strings.Contains(pagesTestRender(t, plain, sitePageLists[2], map[string]string{plain.Msg.Short: "A post"}), "reply-quote") {
		t.Error("a post that quotes nothing has no quote box")
	}
}

// TestSiteHeadSubject_versionWithV: the head and the version chip of a release label its version with one v (resolve.VersionLabel), and a version that is no version as it is.
func TestSiteHeadSubject_versionWithV(t *testing.T) {
	for _, c := range []struct{ version, want string }{{"v1.0.0", "v1.0.0"}, {"1.0.0", "v1.0.0"}, {"banana", "banana"}} {
		if got := siteHeadSubject("release", "", c.version, "x"); got != c.want {
			t.Errorf("siteHeadSubject(version %q) = %q, want %q", c.version, got, c.want)
		}
	}
	for _, c := range []struct{ version, head, want string }{{"v1.0.0", "release-1", "v1.0.0"}, {"1.0.0", "release-1", "v1.0.0"}, {"1.0.0", "v1.0.0", ""}, {"v1.0.0", "v1.0.0", ""}, {"", "v1.0.0", ""}} {
		if got := siteReleaseVersionChip(c.version, c.head); got != c.want {
			t.Errorf("siteReleaseVersionChip(%q, %q) = %q, want %q", c.version, c.head, got, c.want)
		}
	}
}

// TestSiteItemChips_refKey asserts a reference chip names its target by resolve.RefKey: a hash of 7 to 11 characters names none and shows the reference as written.
func TestSiteItemChips_refKey(t *testing.T) {
	it := pagesTestRoot("pm", "a", "Linking", map[string]string{"type": "issue", "refs": "#commit:abc1234@gitmsg/pm", "related": "#commit:bbbbbbbbbbbb@gitmsg/pm"})
	chips := siteItemChips(it, map[string]string{"abc1234": "Short", "bbbbbbbbbbbb": "Target"}, nil, "", 0)
	got := make([]string, 0, len(chips))
	for _, c := range chips {
		got = append(got, chipLabelText(c)+" "+c.Href)
	}
	if want := "refs ☐ #commit:abc1234@gitmsg/pm ../index.html#commit:abc1234@gitmsg/pm,related ☐ Target ../index.html#commit:bbbbbbbbbbbb@gitmsg/pm"; strings.Join(got, ",") != want {
		t.Errorf("chips = %q, want %q", got, want)
	}
}

// TestBuildSiteQuote_refSection asserts the quote box reads the section of resolve.RefSection and its text by protocol.UnquoteContent: a section of another repository with the same hash gives no box, and each quote line shows.
func TestBuildSiteQuote_refSection(t *testing.T) {
	ref := "#commit:" + strings.Repeat("b", 12) + "@gitmsg/social"
	quote := func(section, lines string) *sitePageReply {
		message := "A reply\n\nGitMsg: ext=\"social\"; type=\"comment\"; original=\"" + ref + "\"; v=\"0.1.0\"\nGitMsg-Ref: ext=\"social\"; type=\"post\"; author=\"Bob\"; email=\"bob@example.com\"; time=\"2025-01-20T10:00:00Z\"; ref=\"" + section + "\"; v=\"0.1.0\"\n" + lines
		return buildSiteQuote(pagesTestRoot("social", "a", message, map[string]string{"type": "comment", "original": ref}), func(r string) string { return r }, nil, nil)
	}
	if q := quote("https://forge.example/other/repo#commit:"+strings.Repeat("b", 12)+"@gitmsg/social", " > Other text"); q != nil {
		t.Errorf("a section of another repository gives a quote box: %+v", q.Paras)
	}
	if q := quote(ref, " > first\n plain\n > second"); q == nil || !strings.Contains(fmt.Sprint(q.Paras), "second") {
		t.Errorf("the quote box does not show each quote line: %+v", q)
	}
}

// TestSitePageAdoptedBit_refKey asserts the adopted bit names the repository of resolve.RefKey, and no bit for an adopts field of a hash of 7 to 11 characters.
func TestSitePageAdoptedBit_refKey(t *testing.T) {
	for _, c := range []struct{ adopts, want string }{
		{"https://forge.example/team/repo.git#commit:aaaaaaaaaaaa@gitmsg/pm", "adopted from https://forge.example/team/repo"},
		{"https://forge.example/team/repo#commit:aaaaaaa@gitmsg/pm", ""},
	} {
		bit, _ := sitePageAdoptedBit(pagesTestRoot("pm", "a", "Copy", map[string]string{"type": "issue", "adopts": c.adopts}))
		if bit.Text != c.want {
			t.Errorf("adopts %q: bit = %q, want %q", c.adopts, bit.Text, c.want)
		}
	}
}
