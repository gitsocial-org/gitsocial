// site_pass_test.go - a site pass reads its config from the bucket, and the skip marker follows each change of a ref
package main

import (
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// runPush runs gitsocial push in a child process and returns its output and its error, for a push that a test expects to fail.
func runPush(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	push := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", t.TempDir(), "push"}, args...)...)
	push.Env = env
	out, err := push.CombinedOutput()
	return string(out), err
}

// siteKeys returns the keys of the bucket that a site pass writes: the shell, the site artifacts and the fork area.
func siteKeys(f *s3Fixture) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.objects {
		if k == "repo/index.html" || strings.HasPrefix(k, "repo/.gitsocial/site/") || strings.HasPrefix(k, "repo/.gitsocial/forks/") {
			keys = append(keys, k)
		}
	}
	return keys
}

// TestS3Fixture_digestFollowsAnObject: the list answer of the fixture carries the ETag of each key, so the digest of the skip marker changes when a ref changes its value.
func TestS3Fixture_digestFollowsAnObject(t *testing.T) {
	fixture := &s3Fixture{bucket: "digest-bucket", objects: map[string][]byte{}}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	client, err := objstore.NewClient(objstore.Config{Endpoint: server.URL, Bucket: "digest-bucket", Region: "us-east-1", AccessKey: "k", SecretKey: "s", PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	fixture.putObject("repo/refs/heads/main", []byte(strings.Repeat("a", 40)+"\n"))
	before, err := objstore.RefsHeadDigest(client, "repo/")
	if err != nil {
		t.Fatal(err)
	}
	fixture.putObject("repo/refs/heads/main", []byte(strings.Repeat("b", 40)+"\n"))
	after, err := objstore.RefsHeadDigest(client, "repo/")
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Error("the digest of the refs did not change when a ref changed its value")
	}
}

// TestSitePass_configOfTheBucket: push --site-only reads publish and forkPullRequests from the config that the bucket holds, so a change that is not pushed has no effect in each direction.
func TestSitePass_configOfTheBucket(t *testing.T) {
	cases := []struct {
		name      string
		pushed    map[string]string
		local     map[string]string
		published bool
		forks     bool
	}{
		{"publishTrueNotPushed", map[string]string{"title": "T"}, map[string]string{"publish": "true"}, false, false},
		{"publishFalseNotPushed", map[string]string{"publish": "true"}, map[string]string{"publish": "false"}, true, false},
		{"forkPullRequestsTrueNotPushed", map[string]string{"publish": "true"}, map[string]string{"forkPullRequests": "true"}, true, false},
		{"forkPullRequestsFalseNotPushed", map[string]string{"publish": "true", "forkPullRequests": "true"}, map[string]string{"forkPullRequests": "false"}, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, cacheDir, fixture, env := newPushBucket(t)
			for k, v := range c.pushed {
				mustRunCLI(t, dir, cacheDir, "config", "site", "set", k, v)
			}
			mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
			pushToBucket(t, dir, env, "bucket")
			for k, v := range c.local {
				mustRunCLI(t, dir, cacheDir, "config", "site", "set", k, v)
			}
			before := len(siteKeys(fixture))
			out, err := runPush(t, dir, env, "--site-only", "bucket")
			if c.published != (err == nil) {
				t.Fatalf("push --site-only: error %v, want published %v\n%s", err, c.published, out)
			}
			if !c.published {
				if !strings.Contains(out, "gitsocial push") {
					t.Errorf("push --site-only output = %q, want the error to name gitsocial push", out)
				}
				if keys := siteKeys(fixture); before != 0 || len(keys) != 0 {
					t.Errorf("push --site-only wrote %v to a bucket whose config has no publish", keys)
				}
			}
			if _, ok := fixture.object("repo/.gitsocial/forks/manifest.json"); ok != c.forks {
				t.Errorf("the fork area manifest exists = %v, want %v by the config of the bucket\n%s", ok, c.forks, out)
			}
		})
	}
}

// siteSnapshot returns the content of each site key of the bucket.
func siteSnapshot(f *s3Fixture) map[string]string {
	snapshot := map[string]string{}
	for _, k := range siteKeys(f) {
		data, _ := f.object(k)
		snapshot[k] = string(data)
	}
	return snapshot
}

// changedKeys returns the keys whose content differs between two snapshots.
func changedKeys(before, after map[string]string) []string {
	var keys []string
	for k, v := range after {
		if before[k] != v {
			keys = append(keys, k)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// publishedBucket gives a workspace whose bucket has a site with publish and one post, and the snapshot of its site keys after a second post that is not pushed.
func publishedBucket(t *testing.T) (string, *s3Fixture, []string, map[string]string) {
	t.Helper()
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, dir, cacheDir, "social", "post", "the first post")
	pushToBucket(t, dir, env, "bucket")
	before := siteSnapshot(fixture)
	mustRunCLI(t, dir, cacheDir, "social", "post", "the second post")
	return dir, fixture, env, before
}

// TestSitePass_commandLineStopsTheHook: a git push with -c gitsocial.pushSite=false sends the refs and runs no site hook, also when the GIT_CONFIG_COUNT pair of serve sets it to true.
func TestSitePass_commandLineStopsTheHook(t *testing.T) {
	dir, fixture, env, before := publishedBucket(t)
	refsBefore, _ := fixture.object("repo/info/refs")
	serveEnv := git.AppendConfigEnv(append([]string(nil), env...), [2]string{"gitsocial.pushSite", "true"})
	gitIn(t, dir, serveEnv, "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "gitmsg/social")
	if changed := changedKeys(before, siteSnapshot(fixture)); len(changed) != 0 {
		t.Errorf("a push with gitsocial.pushSite=false on the command line changed the site keys %v", changed)
	}
	local := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "refs/heads/gitmsg/social"))
	if got := bucketRef(t, dir, env, "refs/heads/gitmsg/social"); got != local {
		t.Errorf("the bucket ref = %s, want %s", got, local)
	}
	if refsAfter, _ := fixture.object("repo/info/refs"); string(refsAfter) == string(refsBefore) || !strings.Contains(string(refsAfter), local) {
		t.Error("info/refs did not follow the push")
	}
}

// TestSitePass_noSiteThenPush: push --no-site sends the refs and changes no site key, and the next push with no flag publishes the items that the site does not have.
func TestSitePass_noSiteThenPush(t *testing.T) {
	dir, fixture, env, before := publishedBucket(t)
	refsBefore, _ := fixture.object("repo/info/refs")
	pushToBucket(t, dir, env, "--no-site", "bucket")
	if changed := changedKeys(before, siteSnapshot(fixture)); len(changed) != 0 {
		t.Errorf("push --no-site changed the site keys %v", changed)
	}
	local := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "refs/heads/gitmsg/social"))
	if got := bucketRef(t, dir, env, "refs/heads/gitmsg/social"); got != local {
		t.Errorf("the bucket ref after push --no-site = %s, want %s", got, local)
	}
	if refsAfter, _ := fixture.object("repo/info/refs"); string(refsAfter) == string(refsBefore) {
		t.Error("info/refs did not follow push --no-site")
	}
	out := pushToBucket(t, dir, env, "bucket")
	published := false
	for _, k := range changedKeys(before, siteSnapshot(fixture)) {
		published = published || strings.HasPrefix(k, "repo/.gitsocial/site/items/social/")
	}
	if !published {
		t.Errorf("the push after push --no-site did not publish the new post\n%s", out)
	}
}

// TestSitePass_siteOnlyWinsOverPushSite: push --site-only publishes also when the git config has gitsocial.pushSite=false, which stops only the site of a push that sends refs.
func TestSitePass_siteOnlyWinsOverPushSite(t *testing.T) {
	dir, fixture, env, before := publishedBucket(t)
	gitIn(t, dir, env, "config", "gitsocial.pushSite", "false")
	pushToBucket(t, dir, env, "bucket")
	if changed := changedKeys(before, siteSnapshot(fixture)); len(changed) != 0 {
		t.Errorf("a push with gitsocial.pushSite=false changed the site keys %v", changed)
	}
	if out := pushToBucket(t, dir, env, "--site-only", "bucket"); !strings.Contains(out, "Site: published") {
		t.Errorf("push --site-only with gitsocial.pushSite=false did not publish\n%s", out)
	}
	if len(changedKeys(before, siteSnapshot(fixture))) == 0 {
		t.Error("push --site-only with gitsocial.pushSite=false changed no site key")
	}
}
