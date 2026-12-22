// site_forks_test.go - the fork pull request area: pack contents, the cap, the write order, the sweep, pack reuse, isolation and pending heads
package site

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// forkFixture pushes a three-commit workspace to a bucket and clones it bare as the fork, whose feature branch adds one commit and whose review branch holds a pull request with one edit.
func forkFixture(t *testing.T) (client *objstore.Client, bucket *membucket.Bucket, refs map[string]string, ws string, pull ForkPull) {
	t.Helper()
	ws = packTestRepo(t, 3)
	client, bucket = pushPackedBucketWith(t, ws, "refs/heads/main")
	var err error
	if refs, err = objstore.ReadRemoteRefs(client, ""); err != nil {
		t.Fatalf("read bucket refs: %v", err)
	}
	forkDir := t.TempDir()
	gitRun(t, forkDir, "clone", "-q", "--bare", ws, ".")
	work := t.TempDir()
	gitRun(t, work, "clone", "-q", forkDir, ".")
	if err := os.WriteFile(filepath.Join(work, "feature.txt"), []byte("feature\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, work, "checkout", "-q", "-b", "feature")
	gitRun(t, work, "add", "feature.txt")
	gitRun(t, work, "commit", "-qm", "feature work")
	gitRun(t, work, "push", "-q", "origin", "feature")
	head := gitRun(t, forkDir, "rev-parse", "refs/heads/feature")
	tree := gitRun(t, forkDir, "mktree", "--missing")
	canonical := gitRun(t, forkDir, "commit-tree", tree, "-m", "Fix the bug\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:feature\"; v=\"0.1.0\"")
	edit := gitRun(t, forkDir, "commit-tree", tree, "-m", "Fix the bug, again\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; edits=\"#commit:"+canonical+"\"; v=\"0.1.0\"")
	gitRun(t, forkDir, "update-ref", "refs/forks/x/gitmsg/review", edit)
	// The cache names a commit by its 12-character hash, and the area resolves it to the full sha.
	pull = ForkPull{Repo: "https://example.com/bob/repo", Dir: forkDir, Head: head, Commits: []string{canonical[:12], edit[:12]}}
	return client, bucket, refs, ws, pull
}

// sourceOf returns a source over the given pull requests.
func sourceOf(pulls ...ForkPull) ForkPullSource {
	return func() ([]ForkPull, error) { return pulls, nil }
}

// readForkManifest returns the area manifest, failing when it is absent.
func readForkManifest(t *testing.T, client *objstore.Client) siteForkManifest {
	t.Helper()
	var m siteForkManifest
	found, err := objstore.ReadCompressedJSON(client, siteForksManifestKey, &m)
	if err != nil || !found {
		t.Fatalf("read fork manifest: found=%v err=%v", found, err)
	}
	return m
}

// forkPackObjects returns the verify-pack listing of a pack of the area.
func forkPackObjects(t *testing.T, client *objstore.Client, gitDir, pack string) string {
	t.Helper()
	dir := t.TempDir()
	for _, ext := range []string{".idx", ".pack"} {
		data, err := client.Get(siteForksPackPrefix + pack + ext)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "p"+ext), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	return gitRun(t, gitDir, "verify-pack", "-v", filepath.Join(dir, "p.idx"))
}

// TestForkPack_olderManifestBuildsEachPack: the first pass over a manifest that an older binary wrote, which lists a new edit with the pack of the pass before, builds a pack that holds each listed commit.
func TestForkPack_olderManifestBuildsEachPack(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatal(err)
	}
	old := readForkManifest(t, client)
	tree := gitRun(t, pull.Dir, "mktree", "--missing")
	canonical := gitRun(t, pull.Dir, "rev-parse", pull.Commits[0])
	edit := gitRun(t, pull.Dir, "commit-tree", tree, "-m", "Fix the bug, third title\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; edits=\"#commit:"+canonical+"\"; v=\"0.1.0\"")
	pull.Commits = append(pull.Commits, edit[:12])
	src := objstore.NewLocalCommitSource(pull.Dir, "")
	entries := forkPullEntries(src, pull)
	src.Close()
	entries[0].Head, entries[0].Pack, entries[0].PackBytes = pull.Head, old.Items[0].Pack, old.Items[0].PackBytes
	data, err := objstore.CompressJSON(siteForkManifest{Version: siteForksVersion, Bytes: old.Bytes, Items: entries}, objstore.BrotliQualityFull)
	if err != nil {
		t.Fatal(err)
	}
	if err := objstore.PutCompressed(client, siteForksManifestKey, data, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatal(err)
	}
	m := readForkManifest(t, client)
	objects := forkPackObjects(t, client, pull.Dir, m.Items[0].Pack)
	for _, e := range m.Items {
		if !strings.Contains(objects, e.SHA) {
			t.Errorf("after the first pass over the manifest of an older binary, the pack %s (before %s) holds no listed commit %s", m.Items[0].Pack, old.Items[0].Pack, e.SHA)
		}
	}
}

// TestForkPack_holdsEachListedCommit: a new edit of a fork pull request with the same head is in the pack of the next pass, and a pass with the same set of commits reuses the pack.
func TestForkPack_holdsEachListedCommit(t *testing.T) {
	client, bucket, refs, _, pull := forkFixture(t)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatal(err)
	}
	tree := gitRun(t, pull.Dir, "mktree", "--missing")
	canonical := gitRun(t, pull.Dir, "rev-parse", pull.Commits[0])
	edit := gitRun(t, pull.Dir, "commit-tree", tree, "-m", "Fix the bug, third title\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; edits=\"#commit:"+canonical+"\"; v=\"0.1.0\"")
	pull.Commits = append(pull.Commits, edit[:12])
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatal(err)
	}
	m := readForkManifest(t, client)
	objects := forkPackObjects(t, client, pull.Dir, m.Items[0].Pack)
	for _, e := range m.Items {
		if !strings.Contains(objects, e.SHA) {
			t.Errorf("the pack %s holds no listed commit %s", m.Items[0].Pack, e.SHA)
		}
	}
	packKey := siteForksPackPrefix + m.Items[0].Pack + ".pack"
	before := bucket.PutCount(packKey)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", map[string]string{}, sourceOf(pull), nil); err != nil {
		t.Fatal(err)
	}
	if got := readForkManifest(t, client).Items[0].Pack; got != m.Items[0].Pack || bucket.PutCount(packKey) != before {
		t.Errorf("a pass with the same commits packs %s, want %s reused", got, m.Items[0].Pack)
	}
}

// bucketSnapshot returns every key outside the fork area with its body.
func bucketSnapshot(t *testing.T, client *objstore.Client) map[string]string {
	t.Helper()
	keys, err := client.List("")
	if err != nil {
		t.Fatalf("list bucket: %v", err)
	}
	out := map[string]string{}
	for _, key := range keys {
		if strings.HasPrefix(key, siteForksPrefix) {
			continue
		}
		body, err := client.Get(key)
		if err != nil {
			t.Fatalf("get %s: %v", key, err)
		}
		out[key] = string(body)
	}
	return out
}

func TestSiteForks_packExcludesBucketObjects(t *testing.T) {
	client, _, refs, ws, pull := forkFixture(t)
	area, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil)
	if err != nil {
		t.Fatalf("writeSiteForks: %v", err)
	}
	m := readForkManifest(t, client)
	if len(m.Items) != 2 || len(m.Items[0].SHA) != 40 || !strings.HasPrefix(m.Items[0].SHA, pull.Commits[0]) || !strings.HasPrefix(m.Items[1].SHA, pull.Commits[1]) || m.Items[0].Repo != pull.Repo {
		t.Fatalf("manifest items = %+v, want the canonical then its edit for %s under full shas", m.Items, pull.Repo)
	}
	entry := m.Items[0]
	if entry.Head != pull.Head || entry.Pack == "" || entry.PackBytes == 0 || m.Bytes != entry.PackBytes || area.Count != 1 || area.Bytes != m.Bytes {
		t.Fatalf("canonical entry = %+v, area = %+v, want the head, its pack and the bytes", entry, area)
	}
	if m.Items[1].Pack != "" || m.Items[1].Head != "" || m.Items[0].Subject != "Fix the bug" || !strings.Contains(m.Items[1].Header, "edits=") {
		t.Errorf("entries carry the wrong fields: %+v", m.Items)
	}
	dir := t.TempDir()
	for _, ext := range []string{".pack", ".idx"} {
		key := siteForksPackPrefix + entry.Pack + ext
		if siteCacheControl(key) != objstore.CacheControlImmutable {
			t.Errorf("%s is not immutable", key)
		}
		data, err := client.Get(key)
		if err != nil {
			t.Fatalf("get %s: %v", key, err)
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Pack+ext), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if siteCacheControl(siteForksManifestKey) != "" {
		t.Error("the manifest must stay no-cache")
	}
	packed := map[string]bool{}
	for _, line := range strings.Split(gitRun(t, pull.Dir, "verify-pack", "-v", filepath.Join(dir, entry.Pack+".pack")), "\n") {
		if f := strings.Fields(line); len(f) >= 5 && len(f[0]) == 40 {
			packed[f[0]] = true
		}
	}
	for _, sha := range strings.Fields(gitRun(t, ws, "rev-list", "--objects", "main")) {
		if len(sha) == 40 && packed[sha] {
			t.Errorf("pack holds %s, which a bucket ref reaches", sha)
		}
	}
	for _, sha := range []string{pull.Head, m.Items[0].SHA, m.Items[1].SHA} {
		if !packed[sha] {
			t.Errorf("pack lacks %s", sha)
		}
	}
	// An empty repository resolves no delta base, so index-pack fails on a delta that reaches outside the pack.
	empty := t.TempDir()
	gitRun(t, empty, "init", "-q", "--bare")
	gitRun(t, empty, "index-pack", filepath.Join(dir, entry.Pack+".pack"))
}

func TestSiteForks_packCap(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	work := t.TempDir()
	gitRun(t, work, "clone", "-q", "-b", "feature", pull.Dir, ".")
	big := make([]byte, siteForkPackCap+1<<20)
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "big.bin"), big, 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, work, "add", "big.bin")
	gitRun(t, work, "commit", "-qm", "a large head")
	gitRun(t, work, "push", "-q", "origin", "feature")
	pull.Head = gitRun(t, pull.Dir, "rev-parse", "refs/heads/feature")
	area, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil)
	if err != nil {
		t.Fatalf("writeSiteForks: %v", err)
	}
	m := readForkManifest(t, client)
	if len(m.Items) != 2 || !m.Items[0].TooLarge || m.Items[0].Pack != "" || m.Items[0].Head != pull.Head || m.Bytes != 0 || area.Bytes != 0 || area.Count != 1 {
		t.Errorf("manifest = %+v, area = %+v, want a tooLarge entry with no pack", m, area)
	}
	if keys, _ := client.List(siteForksPackPrefix); len(keys) != 0 {
		t.Errorf("a pack over the cap was written: %v", keys)
	}
}

func TestSiteForks_manifestLast(t *testing.T) {
	client, bucket, refs, _, pull := forkFixture(t)
	bucket.FailPut(siteForksManifestKey)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err == nil {
		t.Fatal("a refused manifest write must fail the step")
	}
	keys, _ := client.List(siteForksPackPrefix)
	if len(keys) != 2 {
		t.Fatalf("packs before the manifest: got %v, want the pack and its index", keys)
	}
	if _, _, err := client.HeadObject(siteForksManifestKey); err == nil {
		t.Fatal("the manifest was written although its write was refused")
	}
}

func TestSiteForks_sweep(t *testing.T) {
	client, bucket, refs, _, pull := forkFixture(t)
	for _, key := range []string{siteForksPackPrefix + "pack-stale.pack", siteForksPackPrefix + "pack-stale.idx"} {
		if err := client.Put(key, []byte("old")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatalf("writeSiteForks: %v", err)
	}
	m := readForkManifest(t, client)
	keys, _ := client.List(siteForksPackPrefix)
	sort.Strings(keys)
	want := []string{siteForksPackPrefix + m.Items[0].Pack + ".idx", siteForksPackPrefix + m.Items[0].Pack + ".pack"}
	if strings.Join(keys, " ") != strings.Join(want, " ") {
		t.Errorf("packs after the sweep = %v, want %v", keys, want)
	}
	// A second pass finds the pack in the bucket and writes it no second time.
	before := bucket.PutCount(want[1])
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatalf("second writeSiteForks: %v", err)
	}
	if bucket.PutCount(want[1]) != before {
		t.Error("a pack the bucket has was uploaded again")
	}
}

func TestSiteForks_reusesPriorPack(t *testing.T) {
	client, bucket, refs, _, pull := forkFixture(t)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatalf("writeSiteForks: %v", err)
	}
	first := readForkManifest(t, client).Items[0].Pack
	packKey := siteForksPackPrefix + first + ".pack"
	// With no tip to exclude, a rebuild would pack every commit under another name; the unchanged head keeps its pack.
	before := bucket.PutCount(packKey)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", map[string]string{}, sourceOf(pull), nil); err != nil {
		t.Fatalf("second writeSiteForks: %v", err)
	}
	if got := readForkManifest(t, client).Items[0].Pack; got != first || bucket.PutCount(packKey) != before {
		t.Errorf("second pass pack = %s (puts %d), want %s reused (puts %d)", got, bucket.PutCount(packKey), first, before)
	}
	// A pack gone from the bucket is built again.
	if err := client.Delete(packKey); err != nil {
		t.Fatal(err)
	}
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", map[string]string{}, sourceOf(pull), nil); err != nil {
		t.Fatalf("third writeSiteForks: %v", err)
	}
	got := readForkManifest(t, client).Items[0].Pack
	if got == first || !bucketHasForkPack(client, "", got) {
		t.Errorf("third pass pack = %s, want a new pack the bucket has", got)
	}
}

func TestSiteForks_isolation(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	before := bucketSnapshot(t, client)
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatalf("writeSiteForks: %v", err)
	}
	after := bucketSnapshot(t, client)
	if len(before) != len(after) {
		t.Fatalf("keys outside the area changed: %d before, %d after", len(before), len(after))
	}
	for key, body := range before {
		if after[key] != body {
			t.Errorf("%s changed", key)
		}
	}
	for key := range after {
		if _, ok := before[key]; !ok {
			t.Errorf("%s was written outside the area", key)
		}
	}
}

func TestSiteForks_pendingHead(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	fetched := pull.Head
	pull.Head = ""
	area, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil)
	if err != nil {
		t.Fatalf("writeSiteForks: %v", err)
	}
	m := readForkManifest(t, client)
	if len(m.Items) != 2 || !m.Items[0].Pending || m.Items[0].Pack != "" || m.Items[0].Head != "" || area.Count != 1 || area.Bytes != 0 {
		t.Errorf("manifest = %+v, area = %+v, want a pending entry", m, area)
	}
	if keys, _ := client.List(siteForksPackPrefix); len(keys) != 0 {
		t.Errorf("a pending head wrote packs: %v", keys)
	}
	pull.Head = fetched
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, sourceOf(pull), nil); err != nil {
		t.Fatalf("second writeSiteForks: %v", err)
	}
	if m := readForkManifest(t, client); m.Items[0].Pending || m.Items[0].Pack == "" {
		t.Errorf("the fetched head was not written: %+v", m.Items[0])
	}
	if _, err := writeSiteForks(gitmsg.Workspace{}, client, "", refs, nil, nil); err != nil {
		t.Fatalf("writeSiteForks without a source: %v", err)
	}
	if m := readForkManifest(t, client); len(m.Items) != 0 || m.Bytes != 0 || m.Version != siteForksVersion {
		t.Errorf("manifest without a source = %+v, want no items", m)
	}
}

// noteCollector returns a note function and the notes it receives.
func noteCollector() (func(string), *[]string) {
	notes := &[]string{}
	return func(msg string) { *notes = append(*notes, msg) }, notes
}

func TestSiteForks_offDeletesArea(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	on := SiteCustomization{Publish: "true", ForkPullRequests: "true"}
	note, notes := noteCollector()
	if area := maintainSiteForks(gitmsg.Workspace{}, client, "", refs, on, sourceOf(pull), nil, note); area == nil || area.Count != 1 {
		t.Fatalf("area with the key on = %+v, want one pull request", area)
	}
	before := bucketSnapshot(t, client)
	off := SiteCustomization{Publish: "true"}
	if area := maintainSiteForks(gitmsg.Workspace{}, client, "", refs, off, sourceOf(pull), nil, note); area != nil {
		t.Errorf("area with the key off = %+v, want none", area)
	}
	if keys, _ := client.List(siteForksPrefix); len(keys) != 0 {
		t.Errorf("keys left after the key went off: %v", keys)
	}
	if len(*notes) != 0 {
		t.Errorf("notes = %v, want none", *notes)
	}
	after := bucketSnapshot(t, client)
	if len(after) != len(before) {
		t.Errorf("keys outside the area changed: %d before, %d after", len(before), len(after))
	}
	// With the key off and no area, the pass writes nothing.
	maintainSiteForks(gitmsg.Workspace{}, client, "", refs, off, sourceOf(pull), nil, note)
	if keys, _ := client.List(siteForksPrefix); len(keys) != 0 {
		t.Errorf("the key off wrote %v", keys)
	}
}

func TestSiteForks_lockFreezesArea(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	on := SiteCustomization{Publish: "true", ForkPullRequests: "true"}
	note, notes := noteCollector()
	maintainSiteForks(gitmsg.Workspace{}, client, "", refs, on, sourceOf(pull), nil, note)
	if err := client.Put(siteForksLockKey, []byte("frozen\n")); err != nil {
		t.Fatal(err)
	}
	frozen := bucketSnapshot(t, client)
	for key := range frozen {
		if !strings.HasPrefix(key, siteForksPrefix) {
			delete(frozen, key)
		}
	}
	keys, _ := client.List(siteForksPrefix)
	for _, key := range keys {
		body, _ := client.Get(key)
		frozen[key] = string(body)
	}
	pull.Head = ""
	area := maintainSiteForks(gitmsg.Workspace{}, client, "", refs, on, sourceOf(pull), nil, note)
	if area == nil || area.Count != 1 || area.Bytes == 0 {
		t.Errorf("area under the lock = %+v, want the frozen manifest's count and bytes", area)
	}
	if maintainSiteForks(gitmsg.Workspace{}, client, "", refs, SiteCustomization{Publish: "true"}, sourceOf(pull), nil, note) != nil {
		t.Error("the key off under the lock reports an area")
	}
	if len(*notes) != 2 || !strings.Contains((*notes)[0], "locked") {
		t.Errorf("notes = %v, want one lock note per pass", *notes)
	}
	keys, _ = client.List(siteForksPrefix)
	if len(keys) != len(frozen) {
		t.Fatalf("keys under the lock = %v, want the frozen %d", keys, len(frozen))
	}
	for _, key := range keys {
		body, _ := client.Get(key)
		if frozen[key] != string(body) {
			t.Errorf("%s changed under the lock", key)
		}
	}
}

// forkMarks returns a source with the facts of the repository of the pull request.
func forkMarks(repo protocol.RepoID, facts map[string]Mark) MarkSource {
	return func(r protocol.RepoID) (map[string]Mark, error) {
		if r != repo {
			return nil, nil
		}
		return facts, nil
	}
}

// forkChecks returns the check of each entry of the manifest by its sha, nil for none.
func forkChecks(t *testing.T, client *objstore.Client) map[string]*siteMarkCheck {
	t.Helper()
	out := map[string]*siteMarkCheck{}
	for _, e := range readForkManifest(t, client).Items {
		out[e.SHA] = e.Check
	}
	return out
}

// TestForkArea_checks: a fork entry carries the check of its own commit by the record rule against the manifest before; a check of any age keeps its day; a denial writes none and deletes a domain check; no fact keeps the check before, also of another pack version; a commit whose 12-character prefix names two objects of the fork gets none; the lock writes none and the key off deletes the area.
func TestForkArea_checks(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	canonical := gitRun(t, pull.Dir, "rev-parse", pull.Commits[0])
	edit := gitRun(t, pull.Dir, "rev-parse", pull.Commits[1])
	ann := attested("ann@example.test")
	pass := func(today string, facts map[string]Mark) map[string]*siteMarkCheck {
		t.Helper()
		ws := gitmsg.Workspace{Email: marksPusher, Today: today}
		if _, err := writeSiteForks(ws, client, "", refs, sourceOf(pull), forkMarks(pull.Repo, facts)); err != nil {
			t.Fatal(err)
		}
		return forkChecks(t, client)
	}
	got := pass(marksToday, map[string]Mark{canonical[:12]: ann, edit[:12]: {Denied: true}})
	if want := pusherCheck(ann); got[canonical] == nil || *got[canonical] != want || got[edit] != nil {
		t.Fatalf("checks = %v, want %+v for the canonical and none for the denied edit", got, want)
	}
	if got := pass("2026-07-10", map[string]Mark{canonical[:12]: ann}); got[canonical] == nil || got[canonical].On != marksToday {
		t.Errorf("a young check changed: %+v", got[canonical])
	}
	if got := pass("2026-08-01", map[string]Mark{canonical[:12]: ann}); got[canonical] == nil || got[canonical].On != marksToday {
		t.Errorf("a check of 32 days changed: %+v", got[canonical])
	}
	if got := pass("2026-09-01", nil); got[canonical] == nil || got[canonical].On != marksToday {
		t.Errorf("a pass with no fact dropped the check: %+v", got[canonical])
	}
	dns := Mark{Email: "ann@example.test", Source: "dns"}
	if got := pass("2026-11-01", map[string]Mark{edit[:12]: dns}); got[canonical] == nil || got[canonical].On != marksToday {
		t.Errorf("a check of 124 days changed: %+v", got[canonical])
	}
	bobDNS := Mark{Email: "bob@example.test", Source: "dns"}
	if got := pass("2026-11-01", map[string]Mark{canonical[:12]: bobDNS, edit[:12]: dns}); got[canonical] == nil || got[canonical].Source != "dns" {
		t.Fatalf("precondition: the check of the canonical is %+v, want a domain check", got[canonical])
	}
	if got := pass("2026-11-01", map[string]Mark{canonical[:12]: {Denied: true}, edit[:12]: dns}); got[edit] == nil || got[canonical] != nil {
		t.Fatalf("precondition: checks = %v, want one of the edit only", got)
	}
	if got := pass("2026-11-01", map[string]Mark{edit[:12]: {Denied: true}}); got[edit] != nil {
		t.Errorf("a denial kept the domain check of the edit: %+v", got[edit])
	}

	m := readForkManifest(t, client)
	m.PackVersion = siteForksPackVersion + 1
	check := pusherCheck(ann)
	m.Items[0].Check = &check
	data, err := objstore.CompressJSON(m, objstore.BrotliQualityFull)
	if err != nil {
		t.Fatal(err)
	}
	if err := objstore.PutCompressed(client, siteForksManifestKey, data, ""); err != nil {
		t.Fatal(err)
	}
	if got := pass("2026-07-01", nil); got[canonical] == nil || *got[canonical] != check {
		t.Errorf("a pass with no fact over a manifest of another pack version dropped the check: %+v", got[canonical])
	}

	gitRun(t, pull.Dir, "hash-object", "-t", "tree", "-w", "--stdin")
	a := marksGit(t, pull.Dir, testutil.SharedPrefixCommitA, "hash-object", "-t", "commit", "-w", "--stdin")
	marksGit(t, pull.Dir, testutil.SharedPrefixCommitB, "hash-object", "-t", "commit", "-w", "--stdin")
	shared := ForkPull{Repo: "https://example.com/carol/repo", Dir: pull.Dir, Commits: []string{a}}
	ws := gitmsg.Workspace{Email: marksPusher, Today: marksToday}
	if _, err := writeSiteForks(ws, client, "", refs, sourceOf(pull, shared), forkMarks(shared.Repo, map[string]Mark{a[:12]: ann})); err != nil {
		t.Fatal(err)
	}
	if got := forkChecks(t, client); got[a] != nil {
		t.Errorf("a commit with a shared prefix has the check %+v", got[a])
	}

	on := SiteCustomization{Publish: "true", ForkPullRequests: "true"}
	note, _ := noteCollector()
	if err := client.Put(siteForksLockKey, []byte("frozen\n")); err != nil {
		t.Fatal(err)
	}
	before, _ := client.Get(siteForksManifestKey)
	maintainSiteForks(ws, client, "", refs, on, sourceOf(pull), forkMarks(pull.Repo, map[string]Mark{edit[:12]: ann}), note)
	if after, _ := client.Get(siteForksManifestKey); string(after) != string(before) {
		t.Error("a pass under the lock wrote the manifest")
	}
	if err := client.Delete(siteForksLockKey); err != nil {
		t.Fatal(err)
	}
	maintainSiteForks(ws, client, "", refs, SiteCustomization{Publish: "true"}, sourceOf(pull), forkMarks(pull.Repo, map[string]Mark{edit[:12]: ann}), note)
	if keys, _ := client.List(siteForksPrefix); len(keys) != 0 {
		t.Errorf("the key off left %v", keys)
	}
}

// TestForkArea_noEmailGetsNoCheck: a fact with no email, such as forge_signed or ForgeKey, gives an entry of the fork no check, and deletes the green check of an earlier push.
func TestForkArea_noEmailGetsNoCheck(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	canonical := gitRun(t, pull.Dir, "rev-parse", pull.Commits[0])
	ws := gitmsg.Workspace{Email: marksPusher, Today: marksToday}
	for i, fact := range []Mark{attested("ann@example.test"), {Source: "forge_signed", Host: "github.com"}, attested("ann@example.test"), {ForgeKey: true}} {
		if _, err := writeSiteForks(ws, client, "", refs, sourceOf(pull), forkMarks(pull.Repo, map[string]Mark{canonical[:12]: fact})); err != nil {
			t.Fatal(err)
		}
		if got := forkChecks(t, client)[canonical]; (i%2 == 0) != (got != nil) {
			t.Errorf("push %d with the fact %+v: check %+v", i+1, fact, got)
		}
	}
}

// TestForkArea_sharedPrefixGetsNoCheck: two entries of the fork whose hashes share 12 characters get no check from the fact of the prefix, also with a ref of the fork named as the prefix.
func TestForkArea_sharedPrefixGetsNoCheck(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	gitRun(t, pull.Dir, "hash-object", "-t", "tree", "-w", "--stdin")
	a := marksGit(t, pull.Dir, testutil.SharedPrefixCommitA, "hash-object", "-t", "commit", "-w", "--stdin")
	b := marksGit(t, pull.Dir, testutil.SharedPrefixCommitB, "hash-object", "-t", "commit", "-w", "--stdin")
	shared := ForkPull{Repo: "https://example.com/carol/repo", Dir: pull.Dir, Commits: []string{a, b}}
	ws := gitmsg.Workspace{Email: marksPusher, Today: marksToday}
	for _, tag := range []bool{false, true} {
		if tag {
			gitRun(t, pull.Dir, "tag", a[:12], a)
		}
		if _, err := writeSiteForks(ws, client, "", refs, sourceOf(shared), forkMarks(shared.Repo, map[string]Mark{a[:12]: attested("ann@example.test")})); err != nil {
			t.Fatal(err)
		}
		got := forkChecks(t, client)
		if _, listed := got[b]; !listed || got[a] != nil || got[b] != nil {
			t.Errorf("tag %v: checks = %v, want the two entries with no check", tag, got)
		}
	}
}

// TestSiteForks_factsFailureGivesOneNote: a source of the fork facts that fails gives one note of the step in the pass, and the area is written.
func TestSiteForks_factsFailureGivesOneNote(t *testing.T) {
	client, _, refs, _, pull := forkFixture(t)
	other := pull
	other.Repo = "https://example.com/carol/repo"
	failing := func(protocol.RepoID) (map[string]Mark, error) { return nil, errors.New("the cache is closed") }
	note, notes := noteCollector()
	on := SiteCustomization{Publish: "true", ForkPullRequests: "true"}
	area := maintainSiteForks(gitmsg.Workspace{Email: marksPusher, Today: marksToday}, client, "", refs, on, sourceOf(pull, other), failing, note)
	if area == nil || area.Count != 2 {
		t.Fatalf("area = %+v, want the two pull requests", area)
	}
	if countMarkNotes(*notes) != 1 || len(*notes) != 1 {
		t.Errorf("notes = %v, want one note of the step", *notes)
	}
}
