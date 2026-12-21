// site_marks_test.go - Tests of the records of the checked signatures that each entry of a site pass writes to a bucket
package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
)

// marksKey is the key of the records of a bucket under the prefix repo/.
const marksKey = "repo/.gitsocial/site/verified.json"

// signedEmptyCommit makes an SSH key and a signed empty commit on the current branch of the repository, and returns its full hash and the SHA256 fingerprint of the key.
func signedEmptyCommit(t *testing.T, dir string, env []string) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen")
	}
	key := filepath.Join(t.TempDir(), "key")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	out, err := exec.Command("ssh-keygen", "-lf", key+".pub").Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) < 2 {
		t.Fatalf("ssh-keygen -lf: %v, %q", err, out)
	}
	gitIn(t, dir, env, "-c", "gpg.format=ssh", "-c", "user.signingkey="+key, "commit", "-q", "-S", "--allow-empty", "-m", "signed")
	return strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "HEAD")), fields[1]
}

// openTestCache opens the cache directory in the test process until the cleanup or the next open.
func openTestCache(t *testing.T, cacheDir string) {
	t.Helper()
	cache.Reset()
	t.Cleanup(cache.Reset)
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
}

// bindKey writes into the cache directory a positive forge binding of the key to the email.
func bindKey(t *testing.T, cacheDir, fingerprint, email string) {
	t.Helper()
	openTestCache(t, cacheDir)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, 'forge_gpg', 'example.test', 1, ?)`, fingerprint, email, time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
	cache.Reset()
}

// bindCommit writes into the cache directory the row of the commit of the workspace with its signer key and a positive forge binding of the key to the git author email.
func bindCommit(t *testing.T, dir, cacheDir, hash, fingerprint, email string) {
	t.Helper()
	openTestCache(t, cacheDir)
	key := fingerprint
	row := cache.Commit{Hash: hash[:12], RepoURL: gitmsg.ReadWorkspace(dir).RepoURL, Branch: "main", AuthorName: "CLI Test", AuthorEmail: email, Message: "signed", Timestamp: time.Now(), SignerKey: &key}
	if err := cache.InsertCommits([]cache.Commit{row}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	bindKey(t, cacheDir, fingerprint, email)
}

// commitRows returns the count of the commit rows of the cache directory.
func commitRows(t *testing.T, cacheDir string) int {
	t.Helper()
	openTestCache(t, cacheDir)
	defer cache.Reset()
	n, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits`).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("count the commit rows: %v", err)
	}
	return n
}

// bucketRecords returns the email of each record of the file of the bucket by full hash, none with no file.
func bucketRecords(t *testing.T, fixture *s3Fixture) map[string]string {
	t.Helper()
	body, ok := fixture.object(marksKey)
	if !ok {
		return nil
	}
	raw, err := objstore.BrotliDecompress(body)
	if err != nil {
		t.Fatalf("decompress %s: %v", marksKey, err)
	}
	var doc struct {
		V      int `json:"v"`
		Checks []struct {
			Email string `json:"email"`
		} `json:"checks"`
		Commits map[string]int `json:"commits"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.V != 1 {
		t.Fatalf("parse %s: %v: %s", marksKey, err, raw)
	}
	out := map[string]string{}
	for hash, i := range doc.Commits {
		out[hash] = doc.Checks[i].Email
	}
	return out
}

// pushWithCache runs gitsocial push with the cache directory in a child process.
func pushWithCache(t *testing.T, dir, cacheDir string, env []string, args ...string) {
	t.Helper()
	push := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", cacheDir, "push"}, args...)...)
	push.Env = env
	out, err := push.CombinedOutput()
	if err != nil {
		t.Fatalf("gitsocial push %v: %v\n%s", args, err, out)
	}
}

// TestPush_marksFollowTheGuards: a dry run, --no-site, a git push with no site hook, a bucket with no publish and a thin bucket get no file of records and write no cache row; a gitsocial push to a publishing bucket writes the record of the signed commit.
func TestPush_marksFollowTheGuards(t *testing.T) {
	dir, cacheDir, fixture, env := newPushBucket(t)
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	hash, fingerprint := signedEmptyCommit(t, dir, env)
	bindCommit(t, dir, cacheDir, hash, fingerprint, "cli-test@test.com")
	rows := commitRows(t, cacheDir)
	none := func(step string) {
		t.Helper()
		if _, ok := fixture.object(marksKey); ok {
			t.Errorf("%s wrote the records", step)
		}
		if n := commitRows(t, cacheDir); n != rows {
			t.Errorf("%s wrote %d cache rows", step, n-rows)
		}
	}
	pushWithCache(t, dir, cacheDir, env, "--dry-run", "bucket")
	none("a dry run")
	pushWithCache(t, dir, cacheDir, env, "--no-site", "bucket")
	none("push --no-site")
	gitIn(t, dir, append(env, "GITSOCIAL_CACHE_DIR="+cacheDir), "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "main", "refs/gitmsg/core/config")
	none("a git push with no site hook")
	pushWithCache(t, dir, cacheDir, env, "bucket")
	if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
		t.Errorf("records after gitsocial push = %v, want the record of %s", records, hash)
	}

	plain, plainCache, plainFixture, plainEnv := newPushBucket(t)
	plainHash, plainKey := signedEmptyCommit(t, plain, plainEnv)
	bindCommit(t, plain, plainCache, plainHash, plainKey, "cli-test@test.com")
	plainRows := commitRows(t, plainCache)
	pushWithCache(t, plain, plainCache, plainEnv, "bucket")
	if _, ok := plainFixture.object(marksKey); ok {
		t.Error("a bucket with no publish got the records")
	}
	if n := commitRows(t, plainCache); n != plainRows {
		t.Errorf("a push to a bucket with no publish wrote %d cache rows", n-plainRows)
	}

	tf := newThinFork(t)
	setCLIBucketEnv(t, tf)
	thinCache := t.TempDir()
	mustRunCLI(t, tf.forkDir, thinCache, "config", "site", "set", "publish", "true")
	thinHash, thinKey := signedEmptyCommit(t, tf.forkDir, tf.env)
	bindCommit(t, tf.forkDir, thinCache, thinHash, thinKey, "fork@test.com")
	thinRows := commitRows(t, thinCache)
	pushWithCache(t, tf.forkDir, thinCache, tf.env, "fork")
	if _, ok := tf.fixture.object("fork/.gitsocial/site/verified.json"); ok {
		t.Error("a thin bucket got the records")
	}
	if n := commitRows(t, thinCache); n != thinRows {
		t.Errorf("a push to a thin bucket wrote %d cache rows", n-thinRows)
	}
}

// dirFiles returns each file of a directory with its bytes, "absent" for no directory.
func dirFiles(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return "absent"
	}
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var b strings.Builder
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		b.WriteString(e.Name() + "\x00" + string(data) + "\x00")
	}
	return b.String()
}

// TestS3Helper_marksOpenTheCacheOnlyWhenItExists: the remote helper of a plain git push opens the cache for the records only through OpenCurrent; with no file, an older file, a held lock and an open error, the push and the pass are complete and the cache directory is as before, each failure with one note, and a cache of the present version gives the record.
func TestS3Helper_marksOpenTheCacheOnlyWhenItExists(t *testing.T) {
	fullTierOnly(t)
	for _, tt := range []struct {
		name     string
		setup    func(t *testing.T, cacheDir string) func()
		wantNote bool
	}{
		{"no file", func(t *testing.T, cacheDir string) func() { return func() {} }, false},
		{"an older file", func(t *testing.T, cacheDir string) func() {
			setCacheVersion(t, cacheDir, -1)
			return func() {}
		}, true},
		{"a held lock", func(t *testing.T, cacheDir string) func() {
			lock, err := os.OpenFile(filepath.Join(cacheDir, "cache.lock"), os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if err := holdExclusive(lock); err != nil {
				t.Skipf("no exclusive lock: %v", err)
			}
			return func() { lock.Close() }
		}, true},
		{"an open error", func(t *testing.T, cacheDir string) func() {
			if err := os.Chmod(cacheDir, 0o500); err != nil {
				t.Fatal(err)
			}
			return func() { _ = os.Chmod(cacheDir, 0o700) }
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, cacheDir, fixture, env := newPushBucket(t)
			mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
			hash, fingerprint := signedEmptyCommit(t, dir, env)
			helperCache := filepath.Join(t.TempDir(), "helper")
			if tt.name != "no file" {
				bindCommit(t, dir, helperCache, hash, fingerprint, "cli-test@test.com")
			}
			release := tt.setup(t, helperCache)
			before := dirFiles(t, helperCache)
			out := gitIn(t, dir, append(env, "GITSOCIAL_CACHE_DIR="+helperCache), "push", "bucket", "main", "refs/gitmsg/core/config")
			release()
			if after := dirFiles(t, helperCache); after != before {
				t.Errorf("the cache directory changed")
			}
			if _, ok := fixture.object("repo/.gitsocial/site/push-state"); !ok {
				t.Errorf("the pass is not complete:\n%s", out)
			}
			if n := strings.Count(out, "gitsocial s3: signature records: "); n != map[bool]int{true: 1, false: 0}[tt.wantNote] {
				t.Errorf("notes of the step = %d, want one for %v:\n%s", n, tt.wantNote, out)
			}
			if _, ok := fixture.object(marksKey); ok {
				t.Error("the push wrote records from a cache that it must not open")
			}
		})
	}
	t.Run("the present version", func(t *testing.T) {
		dir, cacheDir, fixture, env := newPushBucket(t)
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
		hash, fingerprint := signedEmptyCommit(t, dir, env)
		helperCache := filepath.Join(t.TempDir(), "helper")
		bindCommit(t, dir, helperCache, hash, fingerprint, "cli-test@test.com")
		gitIn(t, dir, append(env, "GITSOCIAL_CACHE_DIR="+helperCache), "push", "bucket", "main", "refs/gitmsg/core/config")
		if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
			t.Errorf("records = %v, want the record of %s", records, hash)
		}
	})
}

// setCacheVersion moves the user_version of the cache file of the directory by the step.
func setCacheVersion(t *testing.T, cacheDir string, step int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(cacheDir, "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = ` + strconv.Itoa(version+step)); err != nil {
		t.Fatal(err)
	}
}

// TestPush_newSignedCommitGetsItsRecord: a signed commit and then gitsocial push or push --site-only, with a binding of its key in the cache and no fetch, gives its record and sends no request.
func TestPush_newSignedCommitGetsItsRecord(t *testing.T) {
	var requests atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	for _, args := range [][]string{{"bucket"}, {"--site-only", "bucket"}} {
		dir, cacheDir, fixture, env := newPushBucket(t)
		mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
		hash, fingerprint := signedEmptyCommit(t, dir, env)
		bindKey(t, cacheDir, fingerprint, "cli-test@test.com")
		if args[0] == "--site-only" {
			gitIn(t, dir, env, "-c", "gitsocial.pushSite=false", "push", "-q", "bucket", "main", "refs/gitmsg/core/config")
		}
		pushWithCache(t, dir, cacheDir, append(env, "HTTPS_PROXY="+proxy.URL, "HTTP_PROXY="+proxy.URL), args...)
		if records := bucketRecords(t, fixture); records[hash] != "cli-test@test.com" {
			t.Errorf("push %v: records = %v, want the record of the new signed commit %s", args, records, hash)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("the pushes sent %d requests", n)
	}
}
