// github.go - GitHub forge adapter (.gpg endpoint + commits REST API)
package forge

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// gitHubForge implements Forge against api.github.com and github.com endpoints.
type gitHubForge struct {
	host   string
	api    string
	web    string
	client *http.Client
}

// NewGitHub builds a GitHub adapter rooted at github.com.
func NewGitHub() Forge {
	return &gitHubForge{
		host:   "github.com",
		api:    "https://api.github.com",
		web:    "https://github.com",
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

// Host returns the forge host this adapter answers for.
func (g *gitHubForge) Host() string { return g.host }

// SigningLogin returns the login whose key block holds the key that GitHub signs web commits and merges with.
func (g *gitHubForge) SigningLogin() string { return "web-flow" }

// SigningEmail returns the committer email of a commit that GitHub signs.
func (g *gitHubForge) SigningEmail() string { return "noreply@github.com" }

// The size limits of an answer: a key block, and a body of the commits API.
const (
	keyBlockLimit   = 4 << 20
	commitBodyLimit = 1 << 20
)

// FetchGPGKeys downloads <user>.gpg and returns the key block as text, armored or binary; ParseGPGKeys reads it.
func (g *gitHubForge) FetchGPGKeys(ctx context.Context, user string) (string, error) {
	body, err := g.get(ctx, g.web+"/"+user+".gpg", nil, keyBlockLimit)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// get sends a GET request and returns the body of a 200 answer, at most limit bytes; another answer gives the typed error of its status.
func (g *gitHubForge) get(ctx context.Context, url string, header http.Header, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	for name, values := range header {
		req.Header[name] = values
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w: %w", url, ErrNoAnswer, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0" {
		return nil, fmt.Errorf("rate-limited: %s: %w", url, ErrNoAnswer)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("read body: %w: %w", ErrNoAnswer, err)
	}
	return body, nil
}

// statusError returns the error of an answer that is not 200: ErrNotFound for 404 and 422, ErrNoAnswer for 401, 403, 429 and 5xx.
func statusError(url string, status int) error {
	switch {
	case status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return fmt.Errorf("fetch %s: HTTP %d: %w", url, status, ErrNotFound)
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500:
		return fmt.Errorf("fetch %s: HTTP %d: %w", url, status, ErrNoAnswer)
	}
	return fmt.Errorf("fetch %s: HTTP %d", url, status)
}

// FetchCommitVerification calls GET /repos/{owner}/{repo}/commits/{sha} and
// returns the verification block + author identity.
func (g *gitHubForge) FetchCommitVerification(ctx context.Context, owner, repo, sha string) (*CommitVerification, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/commits/%s", g.api, owner, repo, sha)
	header := http.Header{}
	header.Set("Accept", "application/vnd.github+json")
	header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token := resolveGitHubToken(ctx); token != "" {
		header.Set("Authorization", "Bearer "+token)
	}
	body, err := g.get(ctx, url, header, commitBodyLimit)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Commit struct {
			Author struct {
				Email string `json:"email"`
			} `json:"author"`
			Committer struct {
				Email string `json:"email"`
			} `json:"committer"`
			Verification struct {
				Verified bool   `json:"verified"`
				Reason   string `json:"reason"`
			} `json:"verification"`
		} `json:"commit"`
		Author *struct {
			Login string `json:"login"`
			ID    int64  `json:"id"`
		} `json:"author"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode response: %w: %w", ErrNoAnswer, err)
	}
	if reason := payload.Commit.Verification.Reason; reason == "gpgverify_unavailable" || reason == "gpgverify_error" {
		return nil, fmt.Errorf("verify %s: %w", url, ErrNoAnswer)
	}
	v := &CommitVerification{
		Verified:       payload.Commit.Verification.Verified,
		AuthorEmail:    resolve.PersonKey(payload.Commit.Author.Email),
		CommitterEmail: resolve.PersonKey(payload.Commit.Committer.Email),
	}
	if payload.Author != nil {
		v.AccountLogin = payload.Author.Login
		v.AccountID = fmt.Sprintf("%d", payload.Author.ID)
	}
	return v, nil
}

// gitHubTokenKeep is how long the adapter keeps the result of gh auth token.
const gitHubTokenKeep = 5 * time.Minute

// gitHubToken is the result of the last gh auth token with the time of its read.
var gitHubToken struct {
	sync.Mutex
	value string
	at    time.Time
}

// resolveGitHubToken returns GITHUB_TOKEN, else GH_TOKEN, read at each call, else the result of gh auth token, kept for 5 minutes; a gh that the context ends gives "" and keeps nothing.
func resolveGitHubToken(ctx context.Context) string {
	if t := os.Getenv("GITHUB_TOKEN"); t != "" {
		return t
	}
	if t := os.Getenv("GH_TOKEN"); t != "" {
		return t
	}
	gitHubToken.Lock()
	defer gitHubToken.Unlock()
	if !gitHubToken.at.IsZero() && time.Since(gitHubToken.at) < gitHubTokenKeep {
		return gitHubToken.value
	}
	cmd := exec.CommandContext(ctx, "gh", "auth", "token")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return ""
	}
	value := ""
	if err == nil {
		value = strings.TrimSpace(string(out))
	}
	gitHubToken.value, gitHubToken.at = value, time.Now()
	return value
}

// ParseGPGKeys reads an armored or binary key block and returns one
// GPGKey per primary key, carrying every UID email.
func ParseGPGKeys(block string) ([]GPGKey, error) {
	entities, err := readKeyRing([]byte(block))
	if err != nil {
		return nil, err
	}
	out := make([]GPGKey, 0, len(entities))
	for _, entity := range entities {
		if entity.PrimaryKey == nil {
			continue
		}
		fp := strings.ToUpper(hex.EncodeToString(entity.PrimaryKey.Fingerprint))
		gk := GPGKey{Fingerprint: fp}
		for name, ident := range entity.Identities {
			email := uidEmail(name, ident)
			if email == "" || resolve.HasPerson(gk.Emails, email) {
				continue
			}
			gk.Emails = append(gk.Emails, email)
		}
		for _, sub := range entity.Subkeys {
			if sub.PublicKey == nil {
				continue
			}
			gk.Subkeys = append(gk.Subkeys, strings.ToUpper(hex.EncodeToString(sub.PublicKey.Fingerprint)))
		}
		out = append(out, gk)
	}
	return out, nil
}

// uidEmail extracts the key of the email (resolve.PersonKey) from an OpenPGP UID, falling back to
// parsing the canonical "Name (comment) <email>" string when the structured
// UserId record lacks an Email.
func uidEmail(uidKey string, ident *openpgp.Identity) string {
	if ident != nil && ident.UserId != nil {
		if e := resolve.PersonKey(ident.UserId.Email); e != "" {
			return e
		}
	}
	if i := strings.Index(uidKey, "<"); i >= 0 {
		if j := strings.Index(uidKey[i:], ">"); j > 0 {
			return resolve.PersonKey(uidKey[i+1 : i+j])
		}
	}
	return ""
}

// init registers the GitHub forge adapter.
func init() {
	Register(NewGitHub())
}
