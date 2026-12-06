// site_pass_test.go - a site pass reads its config from the bucket, and the skip marker follows each change of a ref
package main

import (
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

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
