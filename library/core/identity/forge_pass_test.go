// forge_pass_test.go - Tests of the forge pass of a repository: the sample of a pair, the due pairs and the rows of the answers
package identity

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// passForge answers each request of the commits API with its answer function, ErrNotFound with none, and records each hash that it was asked for.
type passForge struct {
	host   string
	answer func(ctx context.Context, sha string) (*forge.CommitVerification, error)
	mu     sync.Mutex
	asked  []string
}

func (f *passForge) Host() string         { return f.host }
func (f *passForge) SigningLogin() string { return "" }
func (f *passForge) SigningEmail() string { return "" }

func (f *passForge) FetchGPGKeys(context.Context, string) (string, error) {
	return "", forge.ErrNotFound
}

func (f *passForge) FetchCommitVerification(ctx context.Context, _, _, sha string) (*forge.CommitVerification, error) {
	f.mu.Lock()
	f.asked = append(f.asked, sha)
	f.mu.Unlock()
	if f.answer == nil {
		return nil, forge.ErrNotFound
	}
	return f.answer(ctx, sha)
}

// requests returns the hashes that the forge was asked for, in their order.
func (f *passForge) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// boundAnswer is a verified answer whose author and committer are alice.
func boundAnswer() *forge.CommitVerification {
	return &forge.CommitVerification{Verified: true, AuthorEmail: "alice@example.test", CommitterEmail: "alice@example.test", AccountID: "42"}
}

// passRepo opens a new cache, registers the forge on a host of the test, and returns a repository and its URL on that host.
func passRepo(t *testing.T, f *passForge) (string, protocol.RepoID) {
	t.Helper()
	setupTestCache(t)
	f.host = strings.ToLower(strings.NewReplacer("/", "-", " ", "-", "_", "-").Replace(t.Name())) + ".pass.example.test"
	forge.Register(f)
	return signingTestRepo(t, "alice@example.test"), protocol.RepoID("https://" + f.host + "/team/repo")
}

// passRow writes the row of a commit under its first 12 characters with the signer key and the author email at the time.
func passRow(t *testing.T, repoURL protocol.RepoID, hash, email, key string, at time.Time) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: hash[:min(12, len(hash))], RepoURL: repoURL, Branch: "main", AuthorName: "Signer", AuthorEmail: email, Message: "m", Timestamp: at, SignerKey: &key}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
}

// signedRow writes a commit signed with the key file, with the author and committer at the time, and its row with the key of the pair, and returns its full hash.
func signedRow(t *testing.T, dir string, repoURL protocol.RepoID, keyFile, pairKey, author, committer string, at time.Time) string {
	t.Helper()
	hash := testutil.SSHSignedCommitAs(t, dir, keyFile, author, committer, fmt.Sprintf("%s %d", author, at.UnixNano()), at)
	passRow(t, repoURL, hash, author, pairKey, at)
	return hash
}

// forgeRows returns the forge_api rows of the pair, any host.
func forgeRows(signerKey, email string) []Binding {
	var out []Binding
	for _, b := range loadBindings(NormalizeEmail(email), NormalizeSignerKey(signerKey)) {
		if b.Source == SourceForgeAPI {
			out = append(out, b)
		}
	}
	return out
}

// TestCheckForges_sampleIsACommitOfTheDirectory: the request names the full hash of the commit of the pair that the directory holds by an unambiguous name, with the pair email as author and committer and the key of the pair; an ambiguous name, an absent commit, a commit of another author and a name that now gives a commit of another key send no request.
func TestCheckForges_sampleIsACommitOfTheDirectory(t *testing.T) {
	f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) {
		return boundAnswer(), nil
	}}
	dir, repoURL := passRepo(t, f)
	keyFile, key := testutil.SSHKey(t)
	otherFile, _ := testutil.SSHKey(t)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	good := signedRow(t, dir, repoURL, keyFile, key, "alice@example.test", "alice@example.test", start)
	other := testutil.SSHSignedCommitAs(t, dir, keyFile, "bob@example.test", "bob@example.test", "bob", start)
	passRow(t, repoURL, other, "alice@example.test", key, start.Add(time.Minute))
	signedRow(t, dir, repoURL, otherFile, key, "alice@example.test", "alice@example.test", start.Add(2*time.Minute))
	passRow(t, repoURL, "0123456789ab", "alice@example.test", key, start.Add(3*time.Minute))
	write := func(body string) string {
		cmd := exec.Command("git", "-C", dir, "hash-object", "-t", "commit", "-w", "--stdin")
		cmd.Stdin = strings.NewReader(body)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("write a commit: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	if a, b := write(testutil.SharedPrefixCommitA), write(testutil.SharedPrefixCommitB); a[:12] != b[:12] {
		t.Fatalf("precondition: %s and %s share no prefix of 12 characters", a, b)
	} else {
		passRow(t, repoURL, a, "alice@example.test", key, start.Add(4*time.Minute))
	}
	CheckForges(dir, repoURL)
	if got := f.requests(); !slices.Equal(got, []string{good}) {
		t.Errorf("requests = %v, want only the full hash %s", got, good)
	}
	if !IsVerified(key, "alice@example.test") {
		t.Error("the pair has no binding after the answer")
	}
}

// TestCheckForges_noSampleNoRequest: a pair whose commits all have a committer that is not the author sends no request and gets no row.
func TestCheckForges_noSampleNoRequest(t *testing.T) {
	f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) {
		return boundAnswer(), nil
	}}
	dir, repoURL := passRepo(t, f)
	keyFile, key := testutil.SSHKey(t)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i := 0; i < 2; i++ {
		signedRow(t, dir, repoURL, keyFile, key, "alice@example.test", "maintainer@example.test", start.Add(time.Duration(i)*time.Minute))
	}
	CheckForges(dir, repoURL)
	if got := f.requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	if rows := forgeRows(key, "alice@example.test"); len(rows) != 0 {
		t.Errorf("forge rows = %+v, want none", rows)
	}
}

// TestCheckForges_asksEachDuePairOnce: a pass asks each due pair one time by its full hash and a pair with a positive forge row of any age not at all; the next pass asks none.
func TestCheckForges_asksEachDuePairOnce(t *testing.T) {
	f := &passForge{answer: func(_ context.Context, sha string) (*forge.CommitVerification, error) {
		return boundAnswer(), nil
	}}
	dir, repoURL := passRepo(t, f)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	var want []string
	keys := map[string]string{}
	for i, email := range []string{"alice@example.test", "bob@example.test", "carol@example.test"} {
		keyFile, key := testutil.SSHKey(t)
		keys[email] = key
		hash := signedRow(t, dir, repoURL, keyFile, key, email, email, start.Add(time.Duration(i)*time.Minute))
		if email != "carol@example.test" {
			want = append(want, hash)
		}
	}
	insertTestBinding(t, &Binding{KeyFingerprint: keys["carol@example.test"], Email: "carol@example.test", Source: SourceForgeGPG, ForgeHost: f.host, ResolvedAt: time.Now().Add(-30 * 24 * time.Hour), Verified: true})
	CheckForges(dir, repoURL)
	got := f.requests()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("requests = %v, want one for each due pair by its full hash: %v", got, want)
	}
	if !IsVerified(keys["alice@example.test"], "alice@example.test") {
		t.Error("the answer of alice gives no binding")
	}
	if rows := forgeRows(keys["bob@example.test"], "bob@example.test"); len(rows) != 1 || rows[0].Verified {
		t.Errorf("forge rows of bob = %+v, want one denial", rows)
	}
	CheckForges(dir, repoURL)
	if again := f.requests(); len(again) != len(want) {
		t.Errorf("requests of the second pass = %v, want none", again[len(want):])
	}
}

// TestCheckForges_deniedPairWaits: a denied pair is not due for 7 days, is due at once with a sample newer than its denial but not with a sample after now, and the pairs with no row are first, the newest sample first, then the denied pairs, the oldest denial first.
func TestCheckForges_deniedPairWaits(t *testing.T) {
	f := &passForge{}
	dir, repoURL := passRepo(t, f)
	now := time.Now().Truncate(time.Second)
	type pair struct {
		email          string
		sample, denied time.Duration
		due            bool
	}
	pairs := []pair{
		{"waits@example.test", -5 * 24 * time.Hour, -3 * 24 * time.Hour, false},
		{"old@example.test", -10 * 24 * time.Hour, -8 * 24 * time.Hour, true},
		{"newer@example.test", -time.Hour, -3 * 24 * time.Hour, true},
		{"future@example.test", time.Hour, -24 * time.Hour, false},
		{"none1@example.test", -3 * time.Hour, 0, true},
		{"none2@example.test", -2 * time.Hour, 0, true},
		{"older@example.test", -20 * 24 * time.Hour, -9 * 24 * time.Hour, true},
	}
	hashes := map[string]string{}
	for _, p := range pairs {
		keyFile, key := testutil.SSHKey(t)
		hashes[p.email] = signedRow(t, dir, repoURL, keyFile, key, p.email, p.email, now.Add(p.sample))
		if p.denied != 0 {
			insertTestBinding(t, &Binding{KeyFingerprint: key, Email: p.email, Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: now.Add(p.denied)})
		}
	}
	due, err := forgeDuePairs(dir, repoURL, f.host, time.Now())
	if err != nil {
		t.Fatalf("forgeDuePairs: %v", err)
	}
	order := make([]string, 0, len(due))
	for _, d := range due {
		order = append(order, d.email)
	}
	if want := []string{"none2@example.test", "none1@example.test", "older@example.test", "old@example.test", "newer@example.test"}; !slices.Equal(order, want) {
		t.Errorf("due pairs = %v, want %v", order, want)
	}
	CheckForges(dir, repoURL)
	got := f.requests()
	for _, p := range pairs {
		if asked := slices.Contains(got, hashes[p.email]); asked != p.due {
			t.Errorf("%s asked = %v, want %v", p.email, asked, p.due)
		}
	}
}

// TestCheckForges_noAnswerStopsThePass: a forge with no answer ends the pass with one "no answer" row and no denial, and a pass within 1 hour sends no request.
func TestCheckForges_noAnswerStopsThePass(t *testing.T) {
	f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) {
		return nil, fmt.Errorf("rate limit: %w", forge.ErrNoAnswer)
	}}
	dir, repoURL := passRepo(t, f)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	var keys []string
	for i := 0; i < 8; i++ {
		email := fmt.Sprintf("signer%d@example.test", i)
		keyFile, key := testutil.SSHKey(t)
		keys = append(keys, key)
		signedRow(t, dir, repoURL, keyFile, key, email, email, start.Add(time.Duration(i)*time.Minute))
	}
	CheckForges(dir, repoURL)
	if n := len(f.requests()); n == 0 || n > 4 {
		t.Errorf("requests = %d, want the requests of the 4 workers at most", n)
	}
	if !hostGaveNoAnswer(f.host) {
		t.Error("no \"no answer\" row of the host")
	}
	for i, key := range keys {
		if rows := forgeRows(key, fmt.Sprintf("signer%d@example.test", i)); len(rows) != 0 {
			t.Errorf("forge rows of signer %d = %+v, want none", i, rows)
		}
	}
	before := len(f.requests())
	CheckForges(dir, repoURL)
	if n := len(f.requests()); n != before {
		t.Errorf("requests of the pass within 1 hour = %d, want none", n-before)
	}
}

// TestCheckForges_endOfTimeWritesNothing: a pass whose context ends during a request ends with it, with no row of the pair and no "no answer" row.
func TestCheckForges_endOfTimeWritesNothing(t *testing.T) {
	f := &passForge{answer: func(ctx context.Context, sha string) (*forge.CommitVerification, error) {
		<-ctx.Done()
		return nil, fmt.Errorf("verify %s: %w: %w", sha, forge.ErrNoAnswer, ctx.Err())
	}}
	dir, repoURL := passRepo(t, f)
	keyFile, key := testutil.SSHKey(t)
	signedRow(t, dir, repoURL, keyFile, key, "alice@example.test", "alice@example.test", time.Now().Add(-time.Hour))
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	checkForges(ctx, dir, repoURL)
	if took := time.Since(start); took > 3*time.Second || len(f.requests()) != 1 {
		t.Errorf("pass = %v with requests %v, want one request that ends with the context", took, f.requests())
	}
	if rows := forgeRows(key, "alice@example.test"); len(rows) != 0 {
		t.Errorf("forge rows = %+v, want none", rows)
	}
	if hostGaveNoAnswer(f.host) {
		t.Error("the end of the context wrote a \"no answer\" row")
	}
}

// TestCheckForges_notFoundAsksTheOldestSample: ErrNotFound asks one more commit, the oldest sample of the pair; a pair whose two commits the forge does not hold gets a denial, and a pair with one sample sends one request.
func TestCheckForges_notFoundAsksTheOldestSample(t *testing.T) {
	var found string
	f := &passForge{}
	f.answer = func(_ context.Context, sha string) (*forge.CommitVerification, error) {
		if sha == found {
			return boundAnswer(), nil
		}
		return nil, fmt.Errorf("HTTP 404: %w", forge.ErrNotFound)
	}
	dir, repoURL := passRepo(t, f)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	aliceFile, alice := testutil.SSHKey(t)
	var aliceHashes []string
	for i := 0; i < 3; i++ {
		aliceHashes = append(aliceHashes, signedRow(t, dir, repoURL, aliceFile, alice, "alice@example.test", "alice@example.test", start.Add(time.Duration(i)*time.Minute)))
	}
	found = aliceHashes[0]
	bobFile, bob := testutil.SSHKey(t)
	var bobHashes []string
	for i := 0; i < 3; i++ {
		bobHashes = append(bobHashes, signedRow(t, dir, repoURL, bobFile, bob, "bob@example.test", "bob@example.test", start.Add(time.Duration(i)*time.Minute)))
	}
	daveFile, dave := testutil.SSHKey(t)
	daveHash := signedRow(t, dir, repoURL, daveFile, dave, "dave@example.test", "dave@example.test", start)
	CheckForges(dir, repoURL)
	asked := func(hashes []string) []string {
		var out []string
		for _, h := range f.requests() {
			if slices.Contains(hashes, h) {
				out = append(out, h)
			}
		}
		return out
	}
	if got, want := asked(aliceHashes), []string{aliceHashes[2], aliceHashes[0]}; !slices.Equal(got, want) {
		t.Errorf("requests of alice = %v, want the newest, then the oldest: %v", got, want)
	}
	if !IsVerified(alice, "alice@example.test") {
		t.Error("the found commit of alice gives no binding")
	}
	if got, want := asked(bobHashes), []string{bobHashes[2], bobHashes[0]}; !slices.Equal(got, want) {
		t.Errorf("requests of bob = %v, want the newest, then the oldest: %v", got, want)
	}
	if rows := forgeRows(bob, "bob@example.test"); len(rows) != 1 || rows[0].Verified {
		t.Errorf("forge rows of bob = %+v, want one denial", rows)
	}
	if got := asked([]string{daveHash}); len(got) != 1 {
		t.Errorf("requests of dave = %v, want one", got)
	}
	if rows := forgeRows(dave, "dave@example.test"); len(rows) != 1 || rows[0].Verified {
		t.Errorf("forge rows of dave = %+v, want one denial", rows)
	}
}

// TestCheckForges_eachRequestLeavesARow: a pair with a positive dns row and an answer that does not bind, and pairs with an error of no type, get a denial, so 3 passes ask each pair one time.
func TestCheckForges_eachRequestLeavesARow(t *testing.T) {
	t.Run("a positive dns row", func(t *testing.T) {
		withDNSEnabled(t)
		f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) {
			return &forge.CommitVerification{}, nil
		}}
		dir, repoURL := passRepo(t, f)
		keyFile, key := testutil.SSHKey(t)
		signedRow(t, dir, repoURL, keyFile, key, "bob@example.test", "bob@example.test", time.Now().Add(-time.Hour))
		positiveDNSRow(t, key, "bob@example.test")
		for i := 0; i < 3; i++ {
			CheckForges(dir, repoURL)
		}
		if got := f.requests(); len(got) != 1 {
			t.Errorf("requests of 3 passes = %v, want one", got)
		}
		if rows := forgeRows(key, "bob@example.test"); len(rows) != 1 || rows[0].Verified {
			t.Errorf("forge rows = %+v, want one denial", rows)
		}
		if !IsVerified(key, "bob@example.test") {
			t.Error("the positive dns row gives no binding after the denial")
		}
	})
	t.Run("an error of no type", func(t *testing.T) {
		f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) { return nil, fmt.Errorf("HTTP 400") }}
		dir, repoURL := passRepo(t, f)
		start := time.Now().Add(-time.Hour).Truncate(time.Second)
		for i := 0; i < 3; i++ {
			email := fmt.Sprintf("signer%d@example.test", i)
			keyFile, key := testutil.SSHKey(t)
			signedRow(t, dir, repoURL, keyFile, key, email, email, start.Add(time.Duration(i)*time.Minute))
		}
		for i := 0; i < 3; i++ {
			CheckForges(dir, repoURL)
		}
		if got := f.requests(); len(got) != 3 {
			t.Errorf("requests of 3 passes = %d, want 3", len(got))
		}
	})
}

// TestCheckForges_noDuePairReadsNoCommit: a pass in which each pair has a denial younger than 7 days and newer than its rows, or a positive forge row, starts no git process; a git on the PATH counts the calls.
func TestCheckForges_noDuePairReadsNoCommit(t *testing.T) {
	f := &passForge{}
	dir, repoURL := passRepo(t, f)
	start := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	deniedFile, denied := testutil.SSHKey(t)
	signedRow(t, dir, repoURL, deniedFile, denied, "denied@example.test", "denied@example.test", start)
	insertTestBinding(t, &Binding{KeyFingerprint: denied, Email: "denied@example.test", Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: time.Now().Add(-time.Hour)})
	boundFile, bound := testutil.SSHKey(t)
	signedRow(t, dir, repoURL, boundFile, bound, "bound@example.test", "bound@example.test", start)
	insertTestBinding(t, &Binding{KeyFingerprint: bound, Email: "bound@example.test", Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: time.Now().Add(-48 * time.Hour), Verified: true})
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\necho \"$*\" >> '" + calls + "'\nexec '" + gitPath + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	CheckForges(dir, repoURL)
	if data, err := os.ReadFile(calls); err == nil {
		t.Errorf("git calls of the pass:\n%s\nwant none", data)
	}
	if got := f.requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

// TestCheckForges_longHashSendsNoRequest: a signed commit of a SHA-256 repository, whose name has 64 characters, sends no request.
func TestCheckForges_longHashSendsNoRequest(t *testing.T) {
	f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) { return boundAnswer(), nil }}
	_, repoURL := passRepo(t, f)
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "--object-format=sha256", dir).CombinedOutput(); err != nil {
		t.Skipf("git cannot make a SHA-256 repository: %v\n%s", err, out)
	}
	keyFile, key := testutil.SSHKey(t)
	hash := signedRow(t, dir, repoURL, keyFile, key, "alice@example.test", "alice@example.test", time.Now().Add(-time.Hour))
	if len(hash) != 64 {
		t.Fatalf("precondition: the hash %s has %d characters", hash, len(hash))
	}
	CheckForges(dir, repoURL)
	if got := f.requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
}

// TestCheckForges_notFoundStopsAfterFivePairs: a pass stops after 5 pairs with no found commit, so most of 12 such pairs send no request.
func TestCheckForges_notFoundStopsAfterFivePairs(t *testing.T) {
	f := &passForge{}
	dir, repoURL := passRepo(t, f)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i := 0; i < 12; i++ {
		email := fmt.Sprintf("signer%d@example.test", i)
		keyFile, key := testutil.SSHKey(t)
		signedRow(t, dir, repoURL, keyFile, key, email, email, start.Add(time.Duration(i)*time.Minute))
	}
	CheckForges(dir, repoURL)
	if n := len(f.requests()); n < 5 || n > 8 {
		t.Errorf("requests = %d, want 5 and at most the 3 requests of the other workers", n)
	}
}

// TestCheckForges_denialKeepsAPositiveRow: an answer that does not bind writes no denial over a positive forge_api row of the host that another pass wrote during the request, of the full key or of its end.
func TestCheckForges_denialKeepsAPositiveRow(t *testing.T) {
	withDNSEnabled(t)
	var aliceKey string
	f := &passForge{}
	f.answer = func(_ context.Context, _ string) (*forge.CommitVerification, error) {
		insertTestBinding(t, &Binding{KeyFingerprint: aliceKey, Email: "alice@example.test", Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: time.Now(), Verified: true})
		return &forge.CommitVerification{}, nil
	}
	dir, repoURL := passRepo(t, f)
	aliceFile, alice := testutil.SSHKey(t)
	aliceKey = alice
	signedRow(t, dir, repoURL, aliceFile, alice, "alice@example.test", "alice@example.test", time.Now().Add(-time.Hour))
	CheckForges(dir, repoURL)
	if rows := forgeRows(alice, "alice@example.test"); len(rows) != 1 || !rows[0].Verified {
		t.Errorf("forge rows = %+v, want the positive row of the other pass", rows)
	}

	var bobKey string
	g := &passForge{}
	g.answer = func(context.Context, string) (*forge.CommitVerification, error) {
		insertTestBinding(t, &Binding{KeyFingerprint: bobKey[len(bobKey)-16:], Email: "bob@example.test", Source: SourceForgeAPI, ForgeHost: g.host, ResolvedAt: time.Now(), Verified: true})
		return &forge.CommitVerification{}, nil
	}
	dir, repoURL = passRepo(t, g)
	bobFile, bob := testutil.SSHKey(t)
	bobKey = bob
	signedRow(t, dir, repoURL, bobFile, bob, "bob@example.test", "bob@example.test", time.Now().Add(-time.Hour))
	CheckForges(dir, repoURL)
	if len(g.requests()) != 1 {
		t.Fatalf("requests = %v, want one", g.requests())
	}
	for _, b := range loadBindings("bob@example.test", bob) {
		if b.Source == SourceForgeAPI && !b.Verified {
			t.Errorf("rows = %+v, want no denial beside the positive forge_api row of the host that matches by the end of the key", b)
		}
	}
}

// TestCheckForges_skipsAPairAnsweredMeanwhile: a pair that gets a positive forge row after the pass read its pairs and before its request is not asked.
func TestCheckForges_skipsAPairAnsweredMeanwhile(t *testing.T) {
	var lastKey string
	f := &passForge{}
	f.answer = func(_ context.Context, _ string) (*forge.CommitVerification, error) {
		insertTestBinding(t, &Binding{KeyFingerprint: lastKey, Email: "last@example.test", Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: time.Now(), Verified: true})
		return &forge.CommitVerification{}, nil
	}
	dir, repoURL := passRepo(t, f)
	now := time.Now().Truncate(time.Second)
	for i := 0; i < 4; i++ {
		email := fmt.Sprintf("signer%d@example.test", i)
		keyFile, key := testutil.SSHKey(t)
		signedRow(t, dir, repoURL, keyFile, key, email, email, now.Add(-time.Duration(i+1)*time.Minute))
	}
	lastFile, last := testutil.SSHKey(t)
	lastKey = last
	lastHash := signedRow(t, dir, repoURL, lastFile, last, "last@example.test", "last@example.test", now.Add(-time.Hour))
	CheckForges(dir, repoURL)
	if got := f.requests(); len(got) != 4 || slices.Contains(got, lastHash) {
		t.Errorf("requests = %v, want the 4 other pairs and not %s", got, lastHash)
	}
}

// TestCheckForges_noForgeNoRow: a repository on a host with no forge adapter gets no forge row.
func TestCheckForges_noForgeNoRow(t *testing.T) {
	setupTestCache(t)
	dir := signingTestRepo(t, "alice@example.test")
	repoURL := protocol.RepoID("https://no-adapter-pass.example.test/team/repo")
	keyFile, key := testutil.SSHKey(t)
	signedRow(t, dir, repoURL, keyFile, key, "alice@example.test", "alice@example.test", time.Now().Add(-time.Hour))
	CheckForges(dir, repoURL)
	if rows := loadBindings("alice@example.test", key); len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
}

// TestCheckForges_storedBlockBindsADeniedPair: a stored key block of the login of a noreply email binds a pair with a fresh denial, with no request.
func TestCheckForges_storedBlockBindsADeniedPair(t *testing.T) {
	f := &passForge{answer: func(context.Context, string) (*forge.CommitVerification, error) {
		return &forge.CommitVerification{}, nil
	}}
	_, repoURL := passRepo(t, f)
	const email = "12345+ada@users.noreply.github.com"
	block, fingerprint, _ := testKeyBlock(t, "ada@example.test")
	if err := storeForgeBlock(f.host, "ada", block); err != nil {
		t.Fatalf("storeForgeBlock: %v", err)
	}
	passRow(t, repoURL, "abcdef123456", email, fingerprint, time.Now().Add(-time.Hour))
	insertTestBinding(t, &Binding{KeyFingerprint: fingerprint, Email: email, Source: SourceForgeAPI, ForgeHost: f.host, ResolvedAt: time.Now().Add(-24 * time.Hour)})
	CheckForges(t.TempDir(), repoURL)
	if got := f.requests(); len(got) != 0 {
		t.Errorf("requests = %v, want none", got)
	}
	if b := knownForgeBinding(fingerprint, email); b == nil || b.Source != SourceForgeGPG {
		t.Errorf("binding = %+v, want the forge_gpg binding", b)
	}
}
