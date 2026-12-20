// well_known_test.go - A key under .well-known of a bucket: the headers of its upload and its bytes after each site pass
package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

// wellKnownKey is the key of the domain file in the bucket of a test, under the prefix repo.
const wellKnownKey = "repo/.well-known/gitmsg-id.json"

// TestRemotePut_wellKnownHeaders: remote put of the domain file to the push remote sends Content-Type application/json and Cache-Control no-cache, and the bucket holds its bytes.
func TestRemotePut_wellKnownHeaders(t *testing.T) {
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	fixture := &s3Fixture{bucket: "push-bucket", objects: map[string][]byte{}}
	var mu sync.Mutex
	var headers http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/push-bucket/"+wellKnownKey {
			mu.Lock()
			headers = r.Header.Clone()
			mu.Unlock()
		}
		fixture.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, os.Environ())
	gitIn(t, dir, env, "remote", "add", "bucket", s3FixtureRemote(server.URL, "push-bucket/repo"))
	document := []byte(`{"identities":{"ann":{"key":"ssh-ed25519 AAAA"}}}` + "\n")
	file := filepath.Join(t.TempDir(), "gitmsg-id.json")
	if err := os.WriteFile(file, document, 0o644); err != nil {
		t.Fatal(err)
	}
	put := exec.Command(cliBinary(t), "-C", dir, "--cache-dir", t.TempDir(), "remote", "put", ".well-known/gitmsg-id.json", file)
	put.Env = env
	if out, err := put.CombinedOutput(); err != nil {
		t.Fatalf("remote put: %v\n%s", err, out)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := headers.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type of the PUT = %q, want application/json", got)
	}
	if got := headers.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control of the PUT = %q, want no-cache", got)
	}
	if data, ok := fixture.object(wellKnownKey); !ok || !bytes.Equal(data, document) {
		t.Errorf("the bucket holds %q, %v, want the bytes of the file", data, ok)
	}
}

// TestSitePass_keepsAWellKnownKey: a push with the pages on, a push that turns the pages off and push --site-only each keep the domain file of the bucket with equal bytes.
func TestSitePass_keepsAWellKnownKey(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	document := []byte(`{"identities":{"ann":{"key":"ssh-ed25519 AAAA"}}}` + "\n")
	fixture.putObject(wellKnownKey, document)
	kept := func(step string) {
		t.Helper()
		if data, ok := fixture.object(wellKnownKey); !ok || !bytes.Equal(data, document) {
			t.Errorf("after %s the bucket holds %q, %v, want the domain file", step, data, ok)
		}
	}
	for _, pair := range [][2]string{{"publish", "true"}, {"pages", "true"}, {"url", "https://example.invalid"}} {
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", pair[0], pair[1])
	}
	mustRunCLI(t, dir, cacheDir, "social", "post", "a post")
	out := pushToBucket(t, dir, env, "bucket")
	if _, ok := fixture.object("repo/.gitsocial/site/pages.json"); !ok {
		t.Fatalf("the push with the pages on wrote no pages\n%s", out)
	}
	kept("a push with the pages on")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "pages", "false")
	out = pushToBucket(t, dir, env, "bucket")
	if _, ok := fixture.object("repo/.gitsocial/site/pages.json"); ok {
		t.Fatalf("the push with the pages off kept the pages\n%s", out)
	}
	kept("a push with the pages off")
	pushToBucket(t, dir, env, "--site-only", "bucket")
	kept("push --site-only")
}
