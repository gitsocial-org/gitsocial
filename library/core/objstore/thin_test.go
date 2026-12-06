// thin_test.go - Tests for the push relationship of a thin fork and the upstream document of its bucket
package objstore

import (
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/objstore/membucket"
)

// TestThinRelationship_noUserInformation: an upstream that older code stored with user information is read, published and printed with none.
func TestThinRelationship_noUserInformation(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "config", "remote.origin."+ThinConfigKey, "true")
	gitRun(t, dir, "config", "remote.origin."+UpstreamConfigKey, "https://user:tok@example.invalid/o/r.git")
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	if thin, url := thinRelationship("origin"); !thin || url != "https://example.invalid/o/r.git" {
		t.Errorf("thinRelationship() = %v, %q, want thin against the upstream with no user information", thin, url)
	}
}

// thinTestPins is the frontier that an earlier thin push recorded.
var thinTestPins = []thinPin{{Ref: "refs/heads/main", SHA: shaA}}

// readThinTestDoc reads the upstream document of a test bucket.
func readThinTestDoc(t *testing.T, client *Client, prefix string) *thinUpstreamDoc {
	t.Helper()
	doc, err := readThinUpstream(client, prefix)
	if err != nil || doc == nil {
		t.Fatalf("readThinUpstream() = %v, %v, want a document", doc, err)
	}
	return doc
}

// TestPublishThinUpstream_keepsThePinsOverAnOldURL: a push with no pins over a document whose URL has a token writes the URL with none and keeps the pins.
func TestPublishThinUpstream_keepsThePinsOverAnOldURL(t *testing.T) {
	client, _ := testClient(t)
	if err := writeThinUpstream(client, "", thinUpstreamDoc{Version: thinUpstreamVersion, URL: "https://user:tok@example.invalid/o/r.git", Pins: thinTestPins}); err != nil {
		t.Fatal(err)
	}
	h := &remoteHelper{client: client}
	h.publishThinUpstream("https://example.invalid/o/r.git")
	doc := readThinTestDoc(t, client, "")
	if doc.URL != "https://example.invalid/o/r.git" || !reflect.DeepEqual(doc.Pins, thinTestPins) {
		t.Errorf("document = %+v, want the URL with no user information and the pins %+v", doc, thinTestPins)
	}
}

// TestPublishThinUpstream_sameURLWritesNothing: a push with no pins over the same URL writes nothing, and a push with new pins writes them.
func TestPublishThinUpstream_sameURLWritesNothing(t *testing.T) {
	client, bucket := testClient(t)
	url := "https://example.invalid/o/r.git"
	if err := writeThinUpstream(client, "", thinUpstreamDoc{Version: thinUpstreamVersion, URL: url, Pins: thinTestPins}); err != nil {
		t.Fatal(err)
	}
	h := &remoteHelper{client: client}
	h.publishThinUpstream(url)
	if n := bucket.PutCount(thinUpstreamKey); n != 1 {
		t.Errorf("%s stored %d times, want 1: a push with no pins over the same URL writes nothing", thinUpstreamKey, n)
	}
	newPins := []thinPin{{Ref: "refs/heads/main", SHA: shaB}}
	h.thinPins = newPins
	h.publishThinUpstream(url)
	if doc := readThinTestDoc(t, client, ""); !reflect.DeepEqual(doc.Pins, newPins) {
		t.Errorf("pins = %+v, want the new pins %+v", doc.Pins, newPins)
	}
}

// TestPublishThinUpstream_changedUpstreamDropsThePins: a push with no pins over a document of another upstream writes its URL with no pins.
func TestPublishThinUpstream_changedUpstreamDropsThePins(t *testing.T) {
	client, _ := testClient(t)
	if err := writeThinUpstream(client, "", thinUpstreamDoc{Version: thinUpstreamVersion, URL: "https://user:tok@example.invalid/old/r.git", Pins: thinTestPins}); err != nil {
		t.Fatal(err)
	}
	h := &remoteHelper{client: client}
	h.publishThinUpstream("https://example.invalid/new/r.git")
	if doc := readThinTestDoc(t, client, ""); doc.URL != "https://example.invalid/new/r.git" || len(doc.Pins) != 0 {
		t.Errorf("document = %+v, want the new URL with no pins", doc)
	}
}

// TestThinUpstream_readersGiveNoUserInformation: each reader of a document whose URL has a token gives the URL with none.
func TestThinUpstream_readersGiveNoUserInformation(t *testing.T) {
	srv := httptest.NewServer(membucket.New())
	t.Cleanup(srv.Close)
	t.Setenv("GITSOCIAL_S3_ACCESS_KEY", "k")
	t.Setenv("GITSOCIAL_S3_SECRET_KEY", "s")
	remoteURL := "s3://" + strings.TrimPrefix(srv.URL, "http://") + "/b/repo"
	client, prefix, err := ClientForRemote(remoteURL, HelperEnv{})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeThinUpstream(client, prefix, thinUpstreamDoc{Version: thinUpstreamVersion, URL: "https://user:tok@127.0.0.1:1/dead.git", Pins: thinTestPins}); err != nil {
		t.Fatal(err)
	}
	want := "https://127.0.0.1:1/dead.git"
	if got, err := ThinUpstreamURL(client, prefix); err != nil || got != want {
		t.Errorf("ThinUpstreamURL() = %q, %v, want %q", got, err, want)
	}
	if got, pins, userInformation, err := ThinUpstream(remoteURL, HelperEnv{}); err != nil || got != want || pins != 1 || !userInformation {
		t.Errorf("ThinUpstream() = %q, %d, %v, %v, want %q, 1, true", got, pins, userInformation, err, want)
	}
	dir := packTestRepo(t, 1)
	h := &remoteHelper{client: client, prefix: prefix, workdir: dir}
	_, err = h.ensureUpstreamLocal()
	if h.upstreamURL != want || err == nil || strings.Contains(err.Error(), "tok") {
		t.Errorf("ensureUpstreamLocal() upstream = %q, error = %v, want %q and an error with no user information", h.upstreamURL, err, want)
	}
}
