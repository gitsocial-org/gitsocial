// github_test.go - Tests for the GitHub forge adapter against a local HTTP server
package forge

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// newTestGitHub points a GitHub adapter at a local server standing in for both
// the web and API hosts, using the adapter's own unexported endpoint fields.
func newTestGitHub(t *testing.T, handler http.HandlerFunc) *gitHubForge {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &gitHubForge{host: "github.com", api: srv.URL, web: srv.URL, client: srv.Client()}
}

// newTestKeyring builds a throwaway OpenPGP key and returns it armored, in
// binary form, and its uppercase fingerprint.
func newTestKeyring(t *testing.T, name, email string) (armored, binary []byte, fingerprint string) {
	t.Helper()
	entity, err := openpgp.NewEntity(name, "", email, nil)
	if err != nil {
		t.Fatalf("NewEntity: %v", err)
	}
	var raw bytes.Buffer
	if err := entity.Serialize(&raw); err != nil {
		t.Fatalf("serialize public key: %v", err)
	}
	var armoredBuf bytes.Buffer
	w, err := armor.Encode(&armoredBuf, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatalf("armor encode: %v", err)
	}
	if _, err := w.Write(raw.Bytes()); err != nil {
		t.Fatalf("armor write: %v", err)
	}
	w.Close()
	return armoredBuf.Bytes(), raw.Bytes(), strings.ToUpper(hex.EncodeToString(entity.PrimaryKey.Fingerprint))
}

// fetchKeys fetches the key block of the user and parses it.
func fetchKeys(g *gitHubForge, user string) ([]GPGKey, error) {
	block, err := g.FetchGPGKeys(context.Background(), user)
	if err != nil {
		return nil, err
	}
	return ParseGPGKeys(block)
}

func TestGitHubFetchGPGKeys(t *testing.T) {
	armored, binary, fingerprint := newTestKeyring(t, "Alice", "alice@example.com")

	t.Run("armored", func(t *testing.T) {
		g := newTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/alice.gpg" {
				t.Errorf("path = %q, want /alice.gpg", r.URL.Path)
			}
			w.Write(armored)
		})
		keys, err := fetchKeys(g, "alice")
		if err != nil {
			t.Fatalf("FetchGPGKeys() error = %v", err)
		}
		if len(keys) != 1 {
			t.Fatalf("FetchGPGKeys() = %d keys, want 1", len(keys))
		}
		if keys[0].Fingerprint != fingerprint {
			t.Errorf("Fingerprint = %q, want %q", keys[0].Fingerprint, fingerprint)
		}
		if len(keys[0].Emails) != 1 || keys[0].Emails[0] != "alice@example.com" {
			t.Errorf("Emails = %v, want [alice@example.com]", keys[0].Emails)
		}
		if len(keys[0].Subkeys) != 1 {
			t.Errorf("Subkeys = %v, want the encryption subkey", keys[0].Subkeys)
		}
	})

	t.Run("binary", func(t *testing.T) {
		g := newTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) { w.Write(binary) })
		keys, err := fetchKeys(g, "alice")
		if err != nil {
			t.Fatalf("FetchGPGKeys() error = %v", err)
		}
		if len(keys) != 1 || keys[0].Fingerprint != fingerprint {
			t.Errorf("FetchGPGKeys() = %+v, want the same key as the armored form", keys)
		}
	})

	t.Run("http error", func(t *testing.T) {
		g := newTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "no such user", http.StatusNotFound)
		})
		if _, err := fetchKeys(g, "ghost"); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
			t.Errorf("FetchGPGKeys() error = %v, want an HTTP 404 error", err)
		}
	})

	t.Run("garbage body", func(t *testing.T) {
		g := newTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("not a key"))
		})
		if _, err := fetchKeys(g, "alice"); err == nil || !strings.Contains(err.Error(), "parse keyring") {
			t.Errorf("FetchGPGKeys() error = %v, want a keyring parse error", err)
		}
	})

	t.Run("empty account", func(t *testing.T) {
		g := newTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) {})
		keys, err := fetchKeys(g, "nokeys")
		if err != nil {
			t.Fatalf("FetchGPGKeys() error = %v", err)
		}
		if len(keys) != 0 {
			t.Errorf("FetchGPGKeys() = %v, want no keys for an empty body", keys)
		}
	})
}

const commitVerificationJSON = `{
  "commit": {"author": {"email": "Alice@Example.COM"}, "committer": {"email": "Bob@Example.COM"}, "verification": {"verified": true, "reason": "valid"}},
  "author": {"login": "alice", "id": 4242}
}`

func TestGitHubFetchCommitVerification(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "test-token")

	var gotPath, gotAccept, gotVersion, gotAuth string
	g := newTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAccept = r.Header.Get("Accept")
		gotVersion = r.Header.Get("X-GitHub-Api-Version")
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(commitVerificationJSON))
	})

	v, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc123456789")
	if err != nil {
		t.Fatalf("FetchCommitVerification() error = %v", err)
	}
	if gotPath != "/repos/owner/repo/commits/abc123456789" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAccept != "application/vnd.github+json" || gotVersion != "2022-11-28" {
		t.Errorf("headers: Accept = %q, X-GitHub-Api-Version = %q", gotAccept, gotVersion)
	}
	if gotAuth != "Bearer test-token" {
		t.Errorf("Authorization = %q, want the env token", gotAuth)
	}
	if !v.Verified {
		t.Error("Verified = false, want true")
	}
	if v.AuthorEmail != "alice@example.com" || v.CommitterEmail != "bob@example.com" {
		t.Errorf("AuthorEmail = %q, CommitterEmail = %q, want each lowercased", v.AuthorEmail, v.CommitterEmail)
	}
	if v.AccountLogin != "alice" || v.AccountID != "4242" {
		t.Errorf("account = %q/%q, want alice/4242", v.AccountLogin, v.AccountID)
	}
}

func TestGitHubFetchCommitVerification_errors(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "test-token")

	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr string
	}{
		{
			name: "rate limited",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.WriteHeader(http.StatusForbidden)
			},
			wantErr: "rate-limited",
		},
		{
			name: "forbidden but not rate limited",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", "37")
				w.WriteHeader(http.StatusForbidden)
			},
			wantErr: "HTTP 403",
		},
		{
			name:    "not found",
			handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
			wantErr: "HTTP 404",
		},
		{
			name:    "malformed json",
			handler: func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("{oops")) },
			wantErr: "decode response",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := newTestGitHub(t, tt.handler)
			_, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("FetchCommitVerification() error = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestGitHubFetchCommitVerification_anonymousAuthor(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "test-token")
	g := newTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"commit": {"author": {"email": "bob@example.com"}, "verification": {"verified": false}}, "author": null}`))
	})
	v, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc")
	if err != nil {
		t.Fatalf("FetchCommitVerification() error = %v", err)
	}
	if v.Verified || v.AccountLogin != "" || v.AccountID != "" {
		t.Errorf("got %+v, want an unverified result with no account", v)
	}
}

func TestResolveGitHubToken(t *testing.T) {
	t.Run("GITHUB_TOKEN wins", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "primary")
		t.Setenv("GH_TOKEN", "secondary")
		if got := resolveGitHubToken(context.Background()); got != "primary" {
			t.Errorf("resolveGitHubToken() = %q, want primary", got)
		}
	})
	t.Run("GH_TOKEN fallback", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GH_TOKEN", "secondary")
		if got := resolveGitHubToken(context.Background()); got != "secondary" {
			t.Errorf("resolveGitHubToken() = %q, want secondary", got)
		}
	})
}

func TestNewGitHubDefaults(t *testing.T) {
	g, ok := NewGitHub().(*gitHubForge)
	if !ok {
		t.Fatal("NewGitHub() did not return a *gitHubForge")
	}
	if g.Host() != "github.com" || g.api != "https://api.github.com" || g.web != "https://github.com" {
		t.Errorf("NewGitHub() = %+v, want the github.com endpoints", g)
	}
}

func TestUIDEmail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, uid, want string
	}{
		{"angle bracket form", "Alice <Alice@Example.com>", "alice@example.com"},
		{"with comment", "Alice (work) <alice@example.com>", "alice@example.com"},
		{"no email", "Alice", ""},
		{"unterminated", "Alice <alice@example.com", ""},
	}
	for _, tt := range tests {
		if got := uidEmail(tt.uid, nil); got != tt.want {
			t.Errorf("%s: uidEmail(%q) = %q, want %q", tt.name, tt.uid, got, tt.want)
		}
	}
}

// noKeysBlock is the answer of the forge for an account with no GPG key.
const noKeysBlock = "-----BEGIN PGP PUBLIC KEY BLOCK-----\nNote: This user hasn't uploaded any GPG keys.\n\n\n=twTO\n-----END PGP PUBLIC KEY BLOCK-----\n"

// TestGitHub_typedErrors: each status of the forge, a transport error, a timeout, a commits API body that does not parse or is over its limit, and the reasons gpgverify_unavailable and gpgverify_error give their typed error; the block of an account with no key is no error, and a key block that does not parse is a block with no key and an untyped parse error.
func TestGitHub_typedErrors(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "test-token")
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	body := func(text string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) }
	}
	slow := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}
	tests := []struct {
		name          string
		handler       http.HandlerFunc
		keys, commits error
		badBlock      bool
	}{
		{"404", status(http.StatusNotFound), ErrNotFound, ErrNotFound, false},
		{"422", status(http.StatusUnprocessableEntity), ErrNotFound, ErrNotFound, false},
		{"401", status(http.StatusUnauthorized), ErrNoAnswer, ErrNoAnswer, false},
		{"403", status(http.StatusForbidden), ErrNoAnswer, ErrNoAnswer, false},
		{"429", status(http.StatusTooManyRequests), ErrNoAnswer, ErrNoAnswer, false},
		{"500", status(http.StatusInternalServerError), ErrNoAnswer, ErrNoAnswer, false},
		{"503", status(http.StatusServiceUnavailable), ErrNoAnswer, ErrNoAnswer, false},
		{"a timeout", slow, ErrNoAnswer, ErrNoAnswer, false},
		{"a body that does not parse", body("{oops"), nil, ErrNoAnswer, true},
		{"gpgverify_unavailable", body(`{"commit": {"verification": {"verified": false, "reason": "gpgverify_unavailable"}}}`), nil, ErrNoAnswer, true},
		{"gpgverify_error", body(`{"commit": {"verification": {"verified": false, "reason": "gpgverify_error"}}}`), nil, ErrNoAnswer, true},
		{"no keys", body(noKeysBlock), nil, ErrNoAnswer, false},
		{"an empty answer", body(""), nil, ErrNoAnswer, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := newTestGitHub(t, tt.handler)
			g.client.Timeout = 200 * time.Millisecond
			block, err := g.FetchGPGKeys(context.Background(), "alice")
			if tt.keys == nil && err != nil || tt.keys != nil && !errors.Is(err, tt.keys) {
				t.Errorf("FetchGPGKeys() error = %v, want %v", err, tt.keys)
			}
			keys, err := ParseGPGKeys(block)
			switch {
			case tt.badBlock && (err == nil || errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrNotFound)):
				t.Errorf("ParseGPGKeys() = %v, %v, want an untyped parse error", keys, err)
			case tt.keys == nil && !tt.badBlock && (err != nil || len(keys) != 0):
				t.Errorf("ParseGPGKeys() = %v, %v, want no key and no error", keys, err)
			}
			if _, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc"); !errors.Is(err, tt.commits) {
				t.Errorf("FetchCommitVerification() error = %v, want %v", err, tt.commits)
			}
		})
	}
	t.Run("a commits API body over its limit", func(t *testing.T) {
		padded := `{"pad": "` + strings.Repeat("x", 2<<20) + `", "commit": {"verification": {"verified": true}}, "author": {"login": "alice", "id": 1}}`
		g := newTestGitHub(t, body(padded))
		if v, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc"); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("FetchCommitVerification() = %+v, %v, want %v", v, err, ErrNoAnswer)
		}
	})
	t.Run("a transport error", func(t *testing.T) {
		g := newTestGitHub(t, status(http.StatusOK))
		closed := httptest.NewServer(http.NotFoundHandler())
		closed.Close()
		g.api, g.web = closed.URL, closed.URL
		if _, err := g.FetchGPGKeys(context.Background(), "alice"); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("FetchGPGKeys() error = %v, want %v", err, ErrNoAnswer)
		}
		if _, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc"); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("FetchCommitVerification() error = %v, want %v", err, ErrNoAnswer)
		}
	})
}

// TestGitHub_tokenReadOnce: with no token variable, a gh that the context of a request ends gives no kept result, many later requests start gh one time, and a variable that is set later is read at the next request.
func TestGitHub_tokenReadOnce(t *testing.T) {
	bin := t.TempDir()
	starts := filepath.Join(bin, "starts")
	script := "#!/bin/sh\necho start >> '" + starts + "'\nsleep \"$GH_TEST_SLEEP\"\necho gh-token\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	clearGitHubToken := func() {
		gitHubToken.Lock()
		defer gitHubToken.Unlock()
		gitHubToken.value, gitHubToken.at = "", time.Time{}
	}
	clearGitHubToken()
	t.Cleanup(clearGitHubToken)
	var mu sync.Mutex
	var auths []string
	g := newTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = w.Write([]byte(commitVerificationJSON))
	})
	count := func() int {
		data, _ := os.ReadFile(starts) // no file is no start
		return strings.Count(string(data), "start")
	}
	t.Setenv("GH_TEST_SLEEP", "2")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _ = g.FetchCommitVerification(ctx, "owner", "repo", "abc") // the context ends during gh
	// Under load the context can end before the script starts, so the count after it is 0 or 1.
	ended := count()
	t.Setenv("GH_TEST_SLEEP", "0")
	for i := 0; i < 3; i++ {
		if _, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc"); err != nil {
			t.Fatalf("FetchCommitVerification() error = %v", err)
		}
	}
	if n := count() - ended; n != 1 {
		t.Errorf("gh starts for three requests after an ended context = %d, want 1", n)
	}
	t.Setenv("GH_TOKEN", "env-token")
	if _, err := g.FetchCommitVerification(context.Background(), "owner", "repo", "abc"); err != nil {
		t.Fatalf("FetchCommitVerification() error = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"Bearer gh-token", "Bearer gh-token", "Bearer gh-token", "Bearer env-token"}; !slices.Equal(auths, want) {
		t.Errorf("Authorization headers = %v, want %v", auths, want)
	}
	if n := count() - ended; n != 1 {
		t.Errorf("gh starts after a variable = %d, want 1", n)
	}
}
