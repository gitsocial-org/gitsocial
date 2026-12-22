// site_marks_test.go - Tests of the records of the signatures that a push checked
package site

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

const (
	marksToday   = "2026-06-30"
	marksPusher  = "pusher@example.test"
	marksRepoURL = protocol.RepoID("https://example.test/team/repo")
)

// marksGit runs git in the directory, and not in the GIT_DIR of a fixture, with an identity of the test and returns its trimmed output.
func marksGit(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.test"}, args...)...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_DIR=") || strings.HasPrefix(kv, "GIT_WORK_TREE=")
	})
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// marksRepo makes a repository with one empty commit on main for each message and returns its directory and the full hashes.
func marksRepo(t *testing.T, messages ...string) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	marksGit(t, dir, "", "init", "-q", "-b", "main")
	hashes := make([]string, 0, len(messages))
	for _, m := range messages {
		marksGit(t, dir, "", "commit", "-q", "--allow-empty", "-m", m)
		hashes = append(hashes, marksGit(t, dir, "", "rev-parse", "HEAD"))
	}
	return dir, hashes
}

// bucketWithSite puts the site config with publish and the main ref of the local tip into the bucket and returns the refs of the bucket.
func bucketWithSite(t *testing.T, client *objstore.Client, tip string) map[string]string {
	t.Helper()
	seedPagesConfig(t, client, map[string]any{"publish": "true"})
	if err := client.Put("refs/heads/main", []byte(tip+"\n")); err != nil {
		t.Fatal(err)
	}
	return pagesRefs(client, t)
}

// marksInputs is a pass of the pusher over the refs with the facts and the day.
func marksInputs(client *objstore.Client, dir string, refs map[string]string, facts map[string]Mark, today string, notes *[]string) passInputs {
	src := objstore.NewLocalCommitSource(filepath.Join(dir, ".git"), dir)
	return passInputs{client: client, refs: refs, src: src, ws: gitmsg.Workspace{RepoURL: marksRepoURL, Email: marksPusher, Today: today},
		marks: func(repo protocol.RepoID) (map[string]Mark, error) {
			if repo != marksRepoURL {
				return nil, nil
			}
			return facts, nil
		},
		note: func(msg string, _, _ int) { *notes = append(*notes, msg) }}
}

// runMarks runs the step and returns its notes.
func runMarks(t *testing.T, in passInputs) []string {
	t.Helper()
	var notes []string
	in.note = func(msg string, _, _ int) { notes = append(notes, msg) }
	syncSiteMarks(in)
	in.src.Close()
	return notes
}

// readRecords returns the records of the bucket by full hash.
func readRecords(t *testing.T, client *objstore.Client) map[string]siteMarkCheck {
	t.Helper()
	records, _, err := readSiteMarks(client, "")
	if err != nil {
		t.Fatalf("readSiteMarks: %v", err)
	}
	return records
}

// seedRecords writes the records as the file of the bucket.
func seedRecords(t *testing.T, client *objstore.Client, records map[string]siteMarkCheck) {
	t.Helper()
	if err := writeSiteMarks(client, "", records, nil); err != nil {
		t.Fatalf("writeSiteMarks: %v", err)
	}
}

// attested is the fact of a positive forge binding to the email.
func attested(email string) Mark { return Mark{Email: email, Source: "forge_gpg", Host: "github.com"} }

// pusherCheck is the check that the pusher writes on the day of the tests for the fact.
func pusherCheck(m Mark) siteMarkCheck {
	return siteMarkCheck{By: marksPusher, On: marksToday, Source: m.Source, Host: m.Host, Email: m.Email}
}

// TestSyncMarks_onlyAttestedPushedCommits: a record is written only for a commit that a bucket ref reaches, that the local object database has and that the source gives as attested.
func TestSyncMarks_onlyAttestedPushedCommits(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "one", "two", "three")
	marksGit(t, dir, "", "switch", "-q", "-c", "local")
	marksGit(t, dir, "", "commit", "-q", "--allow-empty", "-m", "not pushed")
	unpushed := marksGit(t, dir, "", "rev-parse", "HEAD")
	refs := map[string]string{"refs/heads/main": h[1], "refs/heads/other": strings.Repeat("e", 40)}
	facts := map[string]Mark{h[0][:12]: attested("ann@example.test"), h[1][:12]: {Denied: true}, h[2][:12]: attested("ann@example.test"), unpushed[:12]: attested("ann@example.test"), "eeeeeeeeeeee": attested("ann@example.test")}
	var notes []string
	if got := runMarks(t, marksInputs(client, dir, refs, facts, marksToday, &notes)); len(got) != 0 {
		t.Fatalf("notes = %v", got)
	}
	want := map[string]siteMarkCheck{h[0]: pusherCheck(attested("ann@example.test"))}
	if got := readRecords(t, client); !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

// mapsEqual compares two maps of records.
func mapsEqual(a, b map[string]siteMarkCheck) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// TestSyncMarks_sharedPrefixGetsNoRecord: a pushed commit whose first 12 characters also name another object of the local object database gets no record; the key of a record is the full hash.
func TestSyncMarks_sharedPrefixGetsNoRecord(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "one")
	marksGit(t, dir, "", "hash-object", "-t", "tree", "-w", "--stdin")
	a := marksGit(t, dir, testutil.SharedPrefixCommitA, "hash-object", "-t", "commit", "-w", "--stdin")
	b := marksGit(t, dir, testutil.SharedPrefixCommitB, "hash-object", "-t", "commit", "-w", "--stdin")
	if a[:12] != b[:12] || a == b {
		t.Fatalf("precondition: %s and %s share no prefix of 12 characters", a, b)
	}
	refs := map[string]string{"refs/heads/main": h[0], "refs/heads/a": a}
	facts := map[string]Mark{a[:12]: attested("ann@example.test"), h[0][:12]: attested("ann@example.test")}
	var notes []string
	runMarks(t, marksInputs(client, dir, refs, facts, marksToday, &notes))
	got := readRecords(t, client)
	if _, ok := got[a]; ok {
		t.Errorf("the commit with a shared prefix has a record: %v", got)
	}
	if _, ok := got[h[0]]; !ok || len(h[0]) != 40 {
		t.Errorf("records = %v, want the record of %s under its full hash", got, h[0])
	}
}

// TestSyncMarks_sharedPrefixWithARefGetsNoRecord: a ref named as the 12 characters of two commits does not turn the guard off, so neither commit gets the record of the one fact.
func TestSyncMarks_sharedPrefixWithARefGetsNoRecord(t *testing.T) {
	client, _ := testClient(t)
	dir, _ := marksRepo(t)
	marksGit(t, dir, "", "hash-object", "-t", "tree", "-w", "--stdin")
	a := marksGit(t, dir, testutil.SharedPrefixCommitA, "hash-object", "-t", "commit", "-w", "--stdin")
	b := marksGit(t, dir, testutil.SharedPrefixCommitB, "hash-object", "-t", "commit", "-w", "--stdin")
	marksGit(t, dir, "", "tag", a[:12], a)
	refs := map[string]string{"refs/heads/a": a, "refs/heads/b": b}
	var notes []string
	if got := runMarks(t, marksInputs(client, dir, refs, map[string]Mark{a[:12]: attested("ann@example.test")}, marksToday, &notes)); len(got) != 0 {
		t.Fatalf("notes = %v", got)
	}
	if got := readRecords(t, client); len(got) != 0 {
		t.Errorf("records = %v, want none for the two commits of one prefix", got)
	}
}

// TestSyncMarks_recordNamesItsEmail: a record names the email of the fact, and a record of the bucket with another email gets the check of the pusher.
func TestSyncMarks_recordNamesItsEmail(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "one", "two")
	seedRecords(t, client, map[string]siteMarkCheck{h[1]: {By: "other@example.test", On: "2026-06-29", Source: "dns", Email: "mallory@example.test"}})
	facts := map[string]Mark{h[0][:12]: attested("ann@example.test"), h[1][:12]: {Email: "bob@example.test", Source: "dns"}}
	var notes []string
	runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[1]}, facts, marksToday, &notes))
	want := map[string]siteMarkCheck{h[0]: pusherCheck(facts[h[0][:12]]), h[1]: pusherCheck(facts[h[1][:12]])}
	if got := readRecords(t, client); !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

// TestSyncMarks_secondCacheKeepsTheRecords: a pass with a cache that has no binding, or no fact of the recorded commits, keeps each record and writes no key.
func TestSyncMarks_secondCacheKeepsTheRecords(t *testing.T) {
	client, bucket, puts := avatarTestClient(t)
	dir, h := marksRepo(t, "one", "two")
	records := map[string]siteMarkCheck{h[0]: {By: "first@example.test", On: "2026-06-20", Source: "dns", Email: "ann@example.test"}}
	seedRecords(t, client, records)
	refs := map[string]string{"refs/heads/main": h[1]}
	for _, facts := range []map[string]Mark{nil, {h[1][:12]: {Denied: true}}} {
		before, gets := len(puts()), bucket.GetCount(siteMarksKey)
		var notes []string
		runMarks(t, marksInputs(client, dir, refs, facts, marksToday, &notes))
		if got := puts()[before:]; len(got) != 0 {
			t.Errorf("facts %v: puts = %v, want none", facts, got)
		}
		if facts == nil && bucket.GetCount(siteMarksKey) != gets {
			t.Error("a cache with no fact read the file of the bucket")
		}
		if got := readRecords(t, client); !mapsEqual(got, records) {
			t.Errorf("facts %v: records = %v, want %v", facts, got, records)
		}
	}
}

// TestSyncMarks_denialDeletes: a denial deletes the dns record of another pusher and keeps a forge record of any age.
func TestSyncMarks_denialDeletes(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "one", "two")
	forge := siteMarkCheck{By: "other@example.test", On: "2026-03-31", Source: "forge_api", Host: "github.com", Email: "bob@example.test"}
	seedRecords(t, client, map[string]siteMarkCheck{
		h[0]: {By: "other@example.test", On: "2026-06-20", Source: "dns", Email: "ann@example.test"},
		h[1]: forge,
	})
	facts := map[string]Mark{h[0][:12]: {Denied: true}, h[1][:12]: {Denied: true}}
	var notes []string
	runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[1]}, facts, marksToday, &notes))
	if got, want := readRecords(t, client), map[string]siteMarkCheck{h[1]: forge}; !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

// TestSyncMarks_dates: a record of any age stays with its by and its on, also for a commit with no fact; a record with an on after today gets the check of the pusher; a record whose day does not parse ends, and an attested commit then gets the check of the pusher.
func TestSyncMarks_dates(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "young", "old", "later", "expired", "unparsed", "unparsed no fact", "new")
	fact := attested("ann@example.test")
	other := func(on string) siteMarkCheck {
		return siteMarkCheck{By: "other@example.test", On: on, Source: "forge_gpg", Host: "github.com", Email: "ann@example.test"}
	}
	seedRecords(t, client, map[string]siteMarkCheck{h[0]: other("2026-06-01"), h[1]: other("2026-05-30"), h[2]: other("2026-07-01"), h[3]: other("2026-03-31"), h[4]: other("someday"), h[5]: other("someday")})
	facts := map[string]Mark{h[0][:12]: fact, h[1][:12]: fact, h[2][:12]: fact, h[4][:12]: fact, h[6][:12]: fact}
	var notes []string
	runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[6]}, facts, marksToday, &notes))
	want := map[string]siteMarkCheck{h[0]: other("2026-06-01"), h[1]: other("2026-05-30"), h[2]: pusherCheck(fact), h[3]: other("2026-03-31"), h[4]: pusherCheck(fact), h[6]: pusherCheck(fact)}
	if got := readRecords(t, client); !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

// TestSyncMarks_unreachable: a record of a commit that no ref reaches is deleted only when each tip of the bucket is local and the clone is not shallow.
func TestSyncMarks_unreachable(t *testing.T) {
	dir, h := marksRepo(t, "one", "two", "three")
	lost := strings.Repeat("d", 40)
	fact := map[string]Mark{h[2][:12]: attested("ann@example.test")}
	record := siteMarkCheck{By: "other@example.test", On: "2026-06-20", Source: "dns", Email: "ann@example.test"}
	shallow := t.TempDir()
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+dir, shallow).CombinedOutput(); err != nil {
		t.Fatalf("clone --depth 1: %v\n%s", err, out)
	}
	for _, tt := range []struct {
		name      string
		dir       string
		refs      map[string]string
		wantKept  bool
		wantFresh bool
	}{
		{"each tip local", dir, map[string]string{"refs/heads/main": h[2]}, false, true},
		{"a tip that is not local", dir, map[string]string{"refs/heads/main": h[2], "refs/heads/gone": strings.Repeat("c", 40)}, true, true},
		{"a shallow clone", shallow, map[string]string{"refs/heads/main": h[2]}, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := testClient(t)
			seedRecords(t, client, map[string]siteMarkCheck{lost: record})
			var notes []string
			runMarks(t, marksInputs(client, tt.dir, tt.refs, fact, marksToday, &notes))
			got := readRecords(t, client)
			if _, kept := got[lost]; kept != tt.wantKept {
				t.Errorf("the record of a commit that no ref reaches kept = %v, want %v", kept, tt.wantKept)
			}
			if _, fresh := got[h[2]]; fresh != tt.wantFresh {
				t.Errorf("records = %v, want a record of the tip", got)
			}
		})
	}
}

// TestSyncMarks_noChangeNoWrite: equal records give equal bytes and no write, also on a later day.
func TestSyncMarks_noChangeNoWrite(t *testing.T) {
	client, _, puts := avatarTestClient(t)
	dir, h := marksRepo(t, "one", "two")
	facts := map[string]Mark{h[0][:12]: attested("ann@example.test"), h[1][:12]: {Email: "bob@example.test", Source: "dns"}}
	refs := map[string]string{"refs/heads/main": h[1]}
	var notes []string
	runMarks(t, marksInputs(client, dir, refs, facts, marksToday, &notes))
	first, ok := readSiteMarksBody(t, client)
	if !ok {
		t.Fatal("precondition: the first pass wrote no file")
	}
	before := len(puts())
	runMarks(t, marksInputs(client, dir, refs, facts, "2026-08-01", &notes))
	if got := puts()[before:]; len(got) != 0 {
		t.Errorf("a second pass with the same records wrote %v", got)
	}
	if second, _ := readSiteMarksBody(t, client); second != first {
		t.Errorf("the file changed:\n%s\nwant\n%s", second, first)
	}
}

// readSiteMarksBody returns the decoded JSON of the file of the bucket.
func readSiteMarksBody(t *testing.T, client *objstore.Client) (string, bool) {
	t.Helper()
	_, raw, err := readSiteMarks(client, "")
	if err != nil {
		t.Fatalf("readSiteMarks: %v", err)
	}
	return string(raw), raw != nil
}

// TestSyncMarks_lastRecordDeletesTheKey: a pass that leaves no record deletes the key, and the next full pass writes a site-config.json with no name of the file.
func TestSyncMarks_lastRecordDeletesTheKey(t *testing.T) {
	client, bucket := testClient(t)
	dir, h := marksRepo(t, "one")
	refs := bucketWithSite(t, client, h[0])
	var notes []string
	in := marksInputs(client, dir, refs, map[string]Mark{h[0][:12]: {Email: "ann@example.test", Source: "dns"}}, marksToday, &notes)
	in.cfg = SiteCustomization{Publish: "true"}
	if _, _, _, err := sitePass(in); err != nil {
		t.Fatal(err)
	}
	if cfg := readPublishedConfig(t, bucket); cfg.Verified == "" {
		t.Fatalf("precondition: the config names no file: %+v", cfg)
	}
	in = marksInputs(client, dir, refs, map[string]Mark{h[0][:12]: {Denied: true}}, marksToday, &notes)
	in.cfg = SiteCustomization{Publish: "true"}
	if _, _, _, err := sitePass(in); err != nil {
		t.Fatal(err)
	}
	if _, ok := bucket.Object(siteMarksKey); ok {
		t.Error("the key is in the bucket with no record left")
	}
	if cfg := readPublishedConfig(t, bucket); cfg.Verified != "" {
		t.Errorf("the config names the file %q with no record left", cfg.Verified)
	}
	if len(notes) != 0 {
		t.Errorf("notes = %v", notes)
	}
}

// TestSitePass_marksFailureStopsNothing: a source that fails, a file that does not parse and a write that fails each give one note; the pass is complete and the file is as before.
func TestSitePass_marksFailureStopsNothing(t *testing.T) {
	dir, h := marksRepo(t, "one")
	refs := map[string]string{"refs/heads/main": h[0]}
	facts := map[string]Mark{h[0][:12]: attested("ann@example.test")}
	for _, tt := range []struct {
		name  string
		setup func(in *passInputs, bucket *membucket.Bucket)
	}{
		{"a source that fails", func(in *passInputs, _ *membucket.Bucket) {
			in.marks = func(protocol.RepoID) (map[string]Mark, error) { return nil, errors.New("the cache is closed") }
		}},
		{"a file that does not parse", func(_ *passInputs, bucket *membucket.Bucket) {
			bucket.Seed(siteMarksKey, []byte("{not json"))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, bucket := testClient(t)
			var notes []string
			in := marksInputs(client, dir, refs, facts, marksToday, &notes)
			in.cfg = SiteCustomization{Publish: "true"}
			tt.setup(&in, bucket)
			before, _ := bucket.Object(siteMarksKey)
			_, complete, _, err := sitePass(in)
			if err != nil || !complete {
				t.Fatalf("pass = complete %v, %v; want a complete pass", complete, err)
			}
			if n := countMarkNotes(notes); n != 1 {
				t.Errorf("notes = %v, want one note of the step", notes)
			}
			if after, _ := bucket.Object(siteMarksKey); after != before {
				t.Errorf("the file changed: %q, want %q", after, before)
			}
		})
	}
	t.Run("a write that fails", func(t *testing.T) {
		client, bucket := testClient(t)
		var notes []string
		in := marksInputs(client, dir, refs, facts, marksToday, &notes)
		in.cfg = SiteCustomization{Publish: "true"}
		bucket.FailPut(siteMarksKey)
		_, complete, _, err := sitePass(in)
		if err != nil || !complete {
			t.Fatalf("pass = complete %v, %v; want a complete pass", complete, err)
		}
		if n := countMarkNotes(notes); n != 1 {
			t.Errorf("notes = %v, want one note of the step", notes)
		}
		if _, ok := bucket.Object(siteMarksKey); ok {
			t.Error("the bucket has the file after a write that fails")
		}
	})
}

// countMarkNotes counts the notes of the marks step.
func countMarkNotes(notes []string) int {
	n := 0
	for _, note := range notes {
		if strings.HasPrefix(note, "signature records: ") {
			n++
		}
	}
	return n
}

// TestRebuild_marksMoveMarker: a changed file moves the skip digest, the next full pass names its digest in site-config.json, and a pass that the marker skips runs the step.
func TestRebuild_marksMoveMarker(t *testing.T) {
	client, bucket := testClient(t)
	dir, h := marksRepo(t, "one", "two")
	refs := bucketWithSite(t, client, h[1])
	var phases []string
	pass := func(facts map[string]Mark) bool {
		t.Helper()
		phases = nil
		in := marksInputs(client, dir, refs, facts, marksToday, &phases)
		in.cfg = SiteCustomization{Publish: "true"}
		in.progress = func(phase string, _, _ int) { phases = append(phases, phase) }
		in.note = in.progress
		if _, _, _, err := sitePass(in); err != nil {
			t.Fatal(err)
		}
		return slices.Contains(phases, "site up to date")
	}
	if pass(nil) || !pass(nil) {
		t.Fatal("the marker does not hold with no fact")
	}
	stamps := bucket.PutCount(sitePushStateKey)
	if pass(map[string]Mark{h[0][:12]: attested("ann@example.test")}) {
		t.Error("a new record left the marker in place")
	}
	if bucket.PutCount(sitePushStateKey) != stamps+1 {
		t.Error("the pass after the new record did not stamp the marker")
	}
	_, raw, _ := readSiteMarks(client, "")
	if cfg := readPublishedConfig(t, bucket); cfg.Verified == "" || cfg.Verified != digestOf(raw) {
		t.Errorf("site-config.json names %q, want the digest %s of the file", cfg.Verified, digestOf(raw))
	}
	if !pass(map[string]Mark{h[0][:12]: attested("ann@example.test")}) {
		t.Error("the marker does not hold after the pass")
	}
	// The refs and the marker are as before, so only the step can write the new record.
	pass(map[string]Mark{h[0][:12]: attested("ann@example.test"), h[1][:12]: attested("bob@example.test")})
	if _, ok := readRecords(t, client)[h[1]]; !ok {
		t.Error("a pass that the marker would skip did not run the step")
	}
}

// pagesSiteHash returns the site hash of the pages manifest of the bucket.
func pagesSiteHash(t *testing.T, client *objstore.Client) string {
	t.Helper()
	m, err := readSitePagesManifest(client, "")
	if err != nil || m == nil || m.SiteHash == "" {
		t.Fatalf("pages manifest = %v, %v", m, err)
	}
	return m.SiteHash
}

// readPublishedConfig returns the site-config.json of the bucket.
func readPublishedConfig(t *testing.T, bucket *membucket.Bucket) SiteCustomization {
	t.Helper()
	body, ok := bucket.Object(siteCustomizationKey)
	var cfg SiteCustomization
	if !ok || json.Unmarshal([]byte(body), &cfg) != nil {
		t.Fatalf("site-config.json = %q", body)
	}
	return cfg
}

// digestOf returns the first 12 hex characters of the sha256 of the bytes.
func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

// TestSitePages_marksWriteNoPage: a pass in which only the records change changes no page and no sitemap, and the site hash is equal.
func TestSitePages_marksWriteNoPage(t *testing.T) {
	client, bucket := testClient(t)
	seedSocialMessages(t, client, "", []pageMsgSpec{{msg: "a post"}})
	seedPagesConfig(t, client, map[string]any{"publish": "true", "pages": "true", "url": "https://example.com/"})
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	hashBefore, pagesBefore := pagesSiteHash(t, client), pageBodies(t, client, bucket)
	if len(pagesBefore) == 0 {
		t.Fatal("precondition: the first pass wrote no page")
	}
	seedRecords(t, client, map[string]siteMarkCheck{strings.Repeat("a", 40): {By: "other@example.test", On: marksToday, Source: "dns", Email: "ann@example.test"}})
	PostPushMaintenance(gitmsg.Workspace{}, hookOutcome(t, client), "", nil, nil)
	if cfg := readPublishedConfig(t, bucket); cfg.Verified == "" {
		t.Fatal("precondition: the full pass did not name the file")
	}
	pagesAfter := pageBodies(t, client, bucket)
	for key, body := range pagesBefore {
		if pagesAfter[key] != body {
			t.Errorf("the page %s changed", key)
		}
	}
	if len(pagesAfter) != len(pagesBefore) {
		t.Errorf("pages = %d, want %d", len(pagesAfter), len(pagesBefore))
	}
	if hashAfter := pagesSiteHash(t, client); hashAfter != hashBefore {
		t.Errorf("site hash = %s, want %s", hashAfter, hashBefore)
	}
}

// pageBodies returns the body of each page and sitemap of the bucket.
func pageBodies(t *testing.T, client *objstore.Client, bucket *membucket.Bucket) map[string]string {
	t.Helper()
	keys, err := client.List("")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, key := range keys {
		if strings.HasSuffix(key, ".html") || strings.HasPrefix(key, "sitemap") {
			out[key], _ = bucket.Object(key)
		}
	}
	return out
}

// TestSyncMarks_newerVersionIsKept: a file of a newer version than the binary is not written over and not deleted, and the step gives one note.
func TestSyncMarks_newerVersionIsKept(t *testing.T) {
	client, bucket := testClient(t)
	dir, h := marksRepo(t, "one")
	newer := `{"v":2,"checks":[],"commits":{}}`
	bucket.Seed(siteMarksKey, []byte(newer))
	var notes []string
	got := runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[0]}, map[string]Mark{h[0][:12]: attested("ann@example.test")}, marksToday, &notes))
	if body, ok := bucket.Object(siteMarksKey); !ok || body != newer {
		t.Errorf("the file of a newer version = %q, want it as before", body)
	}
	if countMarkNotes(got) != 1 {
		t.Errorf("notes = %v, want one note of the step", got)
	}
}

// TestSyncMarks_olderVersionReadsAsAbsent: a file of an older version or with a version that is no number reads as absent, so the step writes the records of its facts only.
func TestSyncMarks_olderVersionReadsAsAbsent(t *testing.T) {
	dir, h := marksRepo(t, "one", "two")
	fact := attested("ann@example.test")
	for _, version := range []string{`0`, `"1"`} {
		client, bucket := testClient(t)
		bucket.Seed(siteMarksKey, []byte(`{"v":`+version+`,"checks":[{"by":"other@example.test","on":"2026-06-29","source":"dns","host":"","email":"bob@example.test"}],"commits":{"`+h[0]+`":0}}`))
		var notes []string
		if got := runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[1]}, map[string]Mark{h[1][:12]: fact}, marksToday, &notes)); len(got) != 0 {
			t.Fatalf("version %s: notes = %v", version, got)
		}
		if got, want := readRecords(t, client), map[string]siteMarkCheck{h[1]: pusherCheck(fact)}; !mapsEqual(got, want) {
			t.Errorf("version %s: records = %v, want %v", version, got, want)
		}
	}
}

// TestSyncMarks_laterDayIsDeleted: a record with a day more than one day after today is deleted at a write, also when its commit has no fact.
func TestSyncMarks_laterDayIsDeleted(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "later", "attested")
	seedRecords(t, client, map[string]siteMarkCheck{h[0]: {By: "other@example.test", On: "2999-01-01", Source: "dns", Email: "ann@example.test"}})
	fact := attested("ann@example.test")
	var notes []string
	runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[1]}, map[string]Mark{h[1][:12]: fact}, marksToday, &notes))
	if got, want := readRecords(t, client), map[string]siteMarkCheck{h[1]: pusherCheck(fact)}; !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

// TestMergeMarkRecords_emptyEmailStays: a forge_signed record of no email stays for the same fact at each age, and the record of another source or of an email gets the check of the pusher.
func TestMergeMarkRecords_emptyEmailStays(t *testing.T) {
	const a, b, c, d = "a000000000000000000000000000000000000001", "b000000000000000000000000000000000000002", "c000000000000000000000000000000000000003", "d000000000000000000000000000000000000004"
	signed := Mark{Source: "forge_signed", Host: "github.com"}
	young := siteMarkCheck{By: "other@example.test", On: "2026-06-20", Source: "forge_signed", Host: "github.com"}
	old := siteMarkCheck{By: "other@example.test", On: "2026-01-30", Source: "forge_signed", Host: "github.com"}
	records := map[string]siteMarkCheck{a: young, b: old, c: young, d: {By: "other@example.test", On: "2026-06-20", Source: "forge_gpg", Host: "github.com", Email: "ann@example.test"}}
	facts := map[string]Mark{a[:12]: signed, b[:12]: signed, c[:12]: attested("ann@example.test"), d[:12]: signed}
	got := mergeMarkRecords(records, facts, []string{a, b, c, d}, nil, true, marksPusher, marksToday)
	want := map[string]siteMarkCheck{a: young, b: old, c: pusherCheck(facts[c[:12]]), d: pusherCheck(signed)}
	if !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}

// TestSyncMarks_forgeKeyDeletesAPersonRecord: the ForgeKey fact deletes a record with an email of each source and writes none; a forge_signed record stays, and a commit with no fact keeps its record.
func TestSyncMarks_forgeKeyDeletesAPersonRecord(t *testing.T) {
	client, _ := testClient(t)
	dir, h := marksRepo(t, "dns", "forge", "signed", "no fact", "no record")
	person := func(source string) siteMarkCheck {
		return siteMarkCheck{By: "other@example.test", On: "2026-06-20", Source: source, Host: "github.com", Email: "ann@example.test"}
	}
	signed := siteMarkCheck{By: "other@example.test", On: "2026-06-20", Source: "forge_signed", Host: "github.com"}
	seedRecords(t, client, map[string]siteMarkCheck{h[0]: person("dns"), h[1]: person("forge_api"), h[2]: signed, h[3]: person("forge_gpg")})
	forgeKey := Mark{ForgeKey: true}
	facts := map[string]Mark{h[0][:12]: forgeKey, h[1][:12]: forgeKey, h[2][:12]: forgeKey, h[4][:12]: forgeKey}
	var notes []string
	runMarks(t, marksInputs(client, dir, map[string]string{"refs/heads/main": h[4]}, facts, marksToday, &notes))
	if got, want := readRecords(t, client), map[string]siteMarkCheck{h[2]: signed, h[3]: person("forge_gpg")}; !mapsEqual(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
}
