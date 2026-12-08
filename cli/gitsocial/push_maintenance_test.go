// push_maintenance_test.go - the maintenance of the helper covers each transfer of one gitsocial push
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// newPushBucket returns a workspace with the remote bucket on an s3 fixture, the fixture and the environment of git.
func newPushBucket(t *testing.T) (string, string, *s3Fixture, []string) {
	dir, cacheDir, fixture, env, _ := newCountedPushBucket(t)
	return dir, cacheDir, fixture, env
}

// newCountedPushBucket is newPushBucket with the count of the info/refs writes, one for each maintenance pass of the helper.
func newCountedPushBucket(t *testing.T) (string, string, *s3Fixture, []string, *atomic.Int64) {
	t.Helper()
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	fixture := &s3Fixture{bucket: "push-bucket", objects: map[string][]byte{}}
	passes := &atomic.Int64{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/push-bucket/repo/info/refs" {
			passes.Add(1)
		}
		fixture.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, os.Environ())
	gitIn(t, dir, env, "remote", "add", "bucket", s3FixtureRemote(server.URL, "push-bucket/repo"))
	return dir, cacheDir, fixture, env, passes
}

// pushToBucket runs gitsocial push in a child process, so git starts the helper of the binary.
func pushToBucket(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	push := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", t.TempDir(), "push"}, args...)...)
	push.Env = env
	out, err := push.CombinedOutput()
	if err != nil {
		t.Fatalf("gitsocial push %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// bucketRef returns the value of one ref of the bucket from the stdout of git ls-remote, with no line of the helper.
func bucketRef(t *testing.T, dir string, env []string, ref string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "ls-remote", "bucket", ref)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-remote bucket %s: %v", ref, err)
	}
	sha, _, _ := strings.Cut(string(out), "\t")
	return strings.TrimSpace(sha)
}

// TestPush_itemsOfEachPushedBranch: after one gitsocial push of new commits on two data branches, with and without a state ref change, the tip of each items manifest is the bucket ref of its branch.
func TestPush_itemsOfEachPushedBranch(t *testing.T) {
	for _, stateRef := range []bool{false, true} {
		name := "dataBranchesOnly"
		if stateRef {
			name = "withAStateRef"
		}
		t.Run(name, func(t *testing.T) {
			dir, cacheDir, fixture, env := newPushBucket(t)
			mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
			mustRunCLI(t, dir, cacheDir, "social", "post", "first post")
			mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "first issue")
			pushToBucket(t, dir, env, "bucket")
			mustRunCLI(t, dir, cacheDir, "social", "post", "second post")
			mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "second issue")
			if stateRef {
				mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow")
			}
			out := pushToBucket(t, dir, env, "bucket")
			for _, ext := range []string{"social", "pm"} {
				ref := bucketRef(t, dir, env, "refs/heads/gitmsg/"+ext)
				body, ok := fixture.object("repo/.gitsocial/site/items/" + ext + "/manifest.json")
				raw, err := objstore.BrotliDecompress(body)
				var manifest struct {
					Tip string `json:"tip"`
				}
				if !ok || err != nil || json.Unmarshal(raw, &manifest) != nil {
					t.Fatalf("the bucket has no items manifest of %s: %q", ext, body)
				}
				if ref == "" || manifest.Tip != ref {
					t.Errorf("the items manifest of %s has the tip %s, want the bucket ref %s\n%s", ext, manifest.Tip, ref, out)
				}
			}
		})
	}
}

// TestPush_maintenanceOfACodeOnlyPush: a gitsocial push of only a code commit runs the maintenance of the helper, so info/refs names the new tip.
func TestPush_maintenanceOfACodeOnlyPush(t *testing.T) {
	dir, _, fixture, env := newPushBucket(t)
	pushToBucket(t, dir, env, "--no-site", "bucket")
	gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "code work")
	tip := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "main"))
	pushToBucket(t, dir, env, "--no-site", "bucket")
	if got := bucketRef(t, dir, env, "refs/heads/main"); got != tip {
		t.Fatalf("precondition: the bucket main = %q, want the new commit %s", got, tip)
	}
	if refs, _ := fixture.object("repo/info/refs"); !strings.Contains(string(refs), tip+"\trefs/heads/main") {
		t.Errorf("after a gitsocial push of a code commit info/refs = %q, want the new tip %s of main", refs, tip)
	}
}

// TestPush_maintenancePassesOfOnePush: one gitsocial push runs one maintenance pass of the helper, and two only when a tags transfer that sends a ref follows the last transfer that surely sends one.
func TestPush_maintenancePassesOfOnePush(t *testing.T) {
	cases := []struct {
		name    string
		change  func(t *testing.T, dir, cacheDir string, env []string)
		args    []string
		atLeast int64
		atMost  int64
	}{
		{"post", func(t *testing.T, dir, cacheDir string, env []string) {
			mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
		}, nil, 1, 1},
		{"code", func(t *testing.T, dir, cacheDir string, env []string) {
			gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "code work")
		}, nil, 1, 1},
		{"codePostAndStateRef", func(t *testing.T, dir, cacheDir string, env []string) {
			gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "code work")
			mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
			mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow")
		}, nil, 1, 1},
		{"allBranches", func(t *testing.T, dir, cacheDir string, env []string) {
			for _, b := range []string{"one", "two", "three"} {
				gitIn(t, dir, env, "branch", b)
			}
		}, []string{"--all-branches"}, 1, 1},
		{"allBranchesAndATag", func(t *testing.T, dir, cacheDir string, env []string) {
			for _, b := range []string{"one", "two", "three"} {
				gitIn(t, dir, env, "branch", b)
			}
			gitIn(t, dir, env, "tag", "v1")
		}, []string{"--all-branches"}, 1, 2},
		{"codeAndATag", func(t *testing.T, dir, cacheDir string, env []string) {
			gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "code work")
			gitIn(t, dir, env, "tag", "v1")
		}, nil, 2, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, cacheDir, _, env, passes := newCountedPushBucket(t)
			mustRunCLI(t, dir, cacheDir, "social", "post", "first post")
			pushToBucket(t, dir, env, "--no-site", "bucket")
			c.change(t, dir, cacheDir, env)
			passes.Store(0)
			out := pushToBucket(t, dir, env, append(append([]string{"--no-site"}, c.args...), "bucket")...)
			if got := passes.Load(); got < c.atLeast || got > c.atMost {
				t.Errorf("one gitsocial push ran %d maintenance passes, want %d to %d\n%s", got, c.atLeast, c.atMost, out)
			}
		})
	}
}

// TestPush_deletedDataBranchLosesItsItems: a push that deletes a data branch deletes the item index of that branch.
func TestPush_deletedDataBranchLosesItsItems(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "an issue")
	pushToBucket(t, dir, env, "bucket")
	manifest := "repo/.gitsocial/site/items/pm/manifest.json"
	if _, ok := fixture.object(manifest); !ok {
		t.Fatal("precondition: the push wrote no items manifest of pm")
	}
	gitIn(t, dir, env, "push", "bucket", ":refs/heads/gitmsg/pm")
	if _, ok := fixture.object(manifest); ok {
		t.Error("after the delete of gitmsg/pm the bucket still has its items manifest")
	}
}

// TestPush_oneForkPassForOnePush: one gitsocial push lists the fork area one time, in its site step, so the helper runs no site pass and opens no cache, which it opens only for the fork area; a plain git push still runs the pass in the helper.
func TestPush_oneForkPassForOnePush(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	fixture := &s3Fixture{bucket: "fork-bucket", objects: map[string][]byte{}}
	var listings atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "2" && r.URL.Query().Get("prefix") == "repo/.gitsocial/forks/" {
			listings.Add(1)
		}
		fixture.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, os.Environ())
	gitIn(t, dir, env, "remote", "add", "bucket", s3FixtureRemote(server.URL, "fork-bucket/repo"))
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "forkPullRequests", "true")
	mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
	out := pushToBucket(t, dir, env, "bucket")
	if got := listings.Load(); got != 1 {
		t.Errorf("one gitsocial push listed the fork area %d times, want 1\n%s", got, out)
	}
	mustRunCLI(t, dir, cacheDir, "social", "post", "another post")
	listings.Store(0)
	gitIn(t, dir, env, "push", "-q", "bucket", "gitmsg/social")
	if got := listings.Load(); got != 1 {
		t.Errorf("a plain git push listed the fork area %d times, want 1", got)
	}
}

// TestPush_failedLaterTransferRunsTheSiteStep: a push whose code transfer lands and whose tag transfer is refused runs the site step over the new code, prints its site line before the error and exits with the error.
func TestPush_failedLaterTransferRunsTheSiteStep(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	gitIn(t, dir, env, "tag", "v1")
	pushToBucket(t, dir, env, "bucket")
	if err := os.WriteFile(dir+"/a.txt", []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, env, "add", "a.txt")
	gitIn(t, dir, env, "commit", "-q", "-m", "second")
	gitIn(t, dir, env, "tag", "-f", "v1")
	marker, _ := fixture.object("repo/.gitsocial/site/push-state")
	code, _ := fixture.object("repo/.gitsocial/site/items/code/manifest.json")
	push := exec.Command(cliBinary(t), "-C", dir, "--cache-dir", cacheDir, "push", "bucket")
	push.Env = env
	out, err := push.CombinedOutput()
	if err == nil {
		t.Fatalf("precondition: the push of a changed tag succeeded:\n%s", out)
	}
	if strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "main")) != bucketRef(t, dir, env, "refs/heads/main") {
		t.Fatalf("precondition: the code transfer did not land:\n%s", out)
	}
	if now, _ := fixture.object("repo/.gitsocial/site/items/code/manifest.json"); string(now) == string(code) {
		t.Errorf("the failed push left the code index of the old main:\n%s", out)
	}
	if now, _ := fixture.object("repo/.gitsocial/site/push-state"); string(now) == string(marker) {
		t.Errorf("the failed push left the skip marker of the old refs:\n%s", out)
	}
	site, failed := strings.Index(string(out), "Site: published"), strings.Index(string(out), "error: push failed for bucket")
	if site < 0 || failed < site {
		t.Errorf("the output has no site line before the error:\n%s", out)
	}
}
