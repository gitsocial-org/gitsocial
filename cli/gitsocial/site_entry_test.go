// site_entry_test.go - each entry path of a site pass gives the same bucket
package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// entryBucket adds a remote on a new s3 fixture to a workspace and returns the fixture.
func entryBucket(t *testing.T, dir, name string) (*s3Fixture, []string) {
	t.Helper()
	fixture := &s3Fixture{bucket: name, objects: map[string][]byte{}}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, os.Environ())
	gitIn(t, dir, env, "remote", "add", name, s3FixtureRemote(server.URL, name+"/repo"))
	return fixture, env
}

// bucketDifferences returns each key whose presence or body differs between two buckets.
func bucketDifferences(a, b *s3Fixture) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	var keys []string
	for k, v := range a.objects {
		if w, ok := b.objects[k]; !ok || string(w) != string(v) {
			keys = append(keys, k)
		}
	}
	for k := range b.objects {
		if _, ok := a.objects[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// TestSitePass_eachEntryGivesOneBucket: on the same refs and with one cache, a plain git push, a gitsocial push and a git push with no site hook then push --site-only give the same keys with the same bodies, the record of a signed commit with a binding too, with the page layer on, also after a deleted data branch and a new shell version.
func TestSitePass_eachEntryGivesOneBucket(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, kv := range [][2]string{{"publish", "true"}, {"pages", "true"}, {"url", "https://example.com/"}, {"title", "Entries"}} {
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", kv[0], kv[1])
	}
	mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "an issue")
	if err := os.WriteFile(dir+"/README.md", []byte("# Entries\n\nThe front page.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, nil, "add", "README.md")
	gitIn(t, dir, nil, "commit", "-q", "-m", "readme")
	gitIn(t, dir, nil, "tag", "v1")
	signed, fingerprint := signedEmptyCommit(t, dir, nil)
	bindCommit(t, dir, cacheDir, signed, fingerprint, "cli-test@test.com")
	command, env := entryBucket(t, dir, "command")
	pushWithCache(t, dir, cacheDir, env, "command")
	var refspecs []string
	for _, line := range strings.Split(strings.TrimSpace(gitIn(t, dir, env, "ls-remote", "command")), "\n") {
		if _, ref, ok := strings.Cut(line, "\t"); ok && ref != "HEAD" && !strings.HasSuffix(ref, "^{}") {
			refspecs = append(refspecs, ref+":"+ref)
		}
	}
	hook, hookEnv := entryBucket(t, dir, "hook")
	hookEnv = append(hookEnv, "GITSOCIAL_CACHE_DIR="+cacheDir)
	gitIn(t, dir, hookEnv, append([]string{"push", "-q", "hook"}, refspecs...)...)
	step, stepEnv := entryBucket(t, dir, "step")
	gitIn(t, dir, stepEnv, append([]string{"-c", "gitsocial.pushSite=false", "push", "-q", "step"}, refspecs...)...)
	pushWithCache(t, dir, cacheDir, stepEnv, "--site-only", "step")
	if _, ok := hook.object("repo/.gitsocial/site/site-config.json"); !ok {
		t.Fatal("precondition: the plain git push ran no site pass")
	}
	if records := bucketRecords(t, hook); records[signed] != "cli-test@test.com" {
		t.Fatalf("precondition: the plain git push wrote no record of the signed commit: %v", records)
	}
	compare := func(row string) {
		if diff := bucketDifferences(hook, command); len(diff) != 0 {
			t.Errorf("%s: a plain git push and a gitsocial push differ at %v", row, diff)
		}
		if diff := bucketDifferences(hook, step); len(diff) != 0 {
			t.Errorf("%s: a plain git push and push --site-only differ at %v", row, diff)
		}
		if diff := bucketDifferences(command, step); len(diff) != 0 {
			t.Errorf("%s: a gitsocial push and push --site-only differ at %v", row, diff)
		}
	}
	compare("the first push")
	// The second row runs the writers under a condition: the delete of a lost data branch and the upload and sweep of a new shell version.
	gitIn(t, dir, nil, "branch", "-q", "-D", "gitmsg/pm")
	for _, f := range []*s3Fixture{hook, command, step} {
		f.putObject("repo/.gitsocial/site/version", []byte("an older shell\n"))
	}
	gitIn(t, dir, hookEnv, "push", "-q", "hook", ":refs/heads/gitmsg/pm")
	gitIn(t, dir, env, "-c", "gitsocial.pushSite=false", "push", "-q", "command", ":refs/heads/gitmsg/pm")
	pushWithCache(t, dir, cacheDir, env, "command")
	gitIn(t, dir, stepEnv, "-c", "gitsocial.pushSite=false", "push", "-q", "step", ":refs/heads/gitmsg/pm")
	pushWithCache(t, dir, cacheDir, stepEnv, "--site-only", "step")
	if _, ok := hook.object("repo/.gitsocial/site/items/pm/manifest.json"); ok {
		t.Fatal("precondition: the plain git push kept the items index of the deleted gitmsg/pm")
	}
	if body, _ := hook.object("repo/.gitsocial/site/version"); string(body) == "an older shell\n" {
		t.Fatal("precondition: the plain git push uploaded no new shell")
	}
	compare("a deleted data branch and a new shell version")
}

// TestSitePass_deletedBranch: push --site-only deletes the items index of a data branch that the bucket lost, as the hook does.
func TestSitePass_deletedBranch(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "an issue")
	pushToBucket(t, dir, env, "bucket")
	manifest := "repo/.gitsocial/site/items/pm/manifest.json"
	gitIn(t, dir, env, "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", ":refs/heads/gitmsg/pm")
	if _, ok := fixture.object(manifest); !ok {
		t.Fatal("precondition: the push with no site hook deleted the items manifest of pm")
	}
	pushToBucket(t, dir, env, "--site-only", "bucket")
	if _, ok := fixture.object(manifest); ok {
		t.Error("after push --site-only the bucket still has the items manifest of the deleted gitmsg/pm")
	}
}

// TestSitePass_statsOfTheDefaultBranch: from a checkout of another branch, a site pass writes the commit times of the default branch of the bucket only.
func TestSitePass_statsOfTheDefaultBranch(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "second on main")
	gitIn(t, dir, env, "switch", "-q", "-c", "feature")
	gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "feature work")
	gitIn(t, dir, env, "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "main", "feature", "refs/gitmsg/*:refs/gitmsg/*")
	pushToBucket(t, dir, env, "--site-only", "bucket")
	body, ok := fixture.object("repo/.gitsocial/site/stats.json")
	raw, err := objstore.BrotliDecompress(body)
	var stats struct {
		Branch  string `json:"branch"`
		Commits int    `json:"commits"`
	}
	if !ok || err != nil || json.Unmarshal(raw, &stats) != nil {
		t.Fatalf("the bucket has no stats: %q", body)
	}
	if stats.Branch != "main" || stats.Commits != 2 {
		t.Errorf("stats = %+v, want the branch main with its 2 commits", stats)
	}
}

// TestSitePass_siteOnlyRepairsTheShell: push --site-only puts back a shell file that the bucket lost, also when the skip marker matches.
func TestSitePass_siteOnlyRepairsTheShell(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	pushToBucket(t, dir, env, "bucket")
	lost := ""
	fixture.mu.Lock()
	for k := range fixture.objects {
		if strings.HasPrefix(k, "repo/.gitsocial/site/shell/") && strings.HasSuffix(k, "/gs-app.js") {
			lost = k
			delete(fixture.objects, k)
		}
	}
	fixture.mu.Unlock()
	if lost == "" {
		t.Fatal("precondition: the push wrote no shell file gs-app.js")
	}
	pushToBucket(t, dir, env, "--site-only", "bucket")
	if _, ok := fixture.object(lost); !ok {
		t.Errorf("push --site-only did not put back the lost shell file %s", lost)
	}
}

// TestSitePass_frontPageOfEachEntry: with the page layer on, index.html is the generated front page after a plain git push, a gitsocial push and push --site-only.
func TestSitePass_frontPageOfEachEntry(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, kv := range [][2]string{{"publish", "true"}, {"pages", "true"}, {"url", "https://example.com/"}} {
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", kv[0], kv[1])
	}
	mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
	front := func(f *s3Fixture, after string) {
		t.Helper()
		if body, _ := f.object("repo/index.html"); !strings.Contains(string(body), `id="gs-page"`) {
			t.Errorf("after %s, index.html is not the generated front page", after)
		}
	}
	command, env := entryBucket(t, dir, "command")
	pushToBucket(t, dir, env, "command")
	front(command, "a gitsocial push")
	pushToBucket(t, dir, env, "--site-only", "command")
	front(command, "push --site-only")
	hook, hookEnv := entryBucket(t, dir, "hook")
	gitIn(t, dir, hookEnv, "push", "-q", "hook", "main", "gitmsg/social", "refs/gitmsg/*:refs/gitmsg/*")
	front(hook, "a plain git push")
}
