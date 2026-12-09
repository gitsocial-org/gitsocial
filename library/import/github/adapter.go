// adapter.go - GitHub source adapter using gh CLI
package github

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	importpkg "github.com/gitsocial-org/gitsocial/library/import"
)

// userProfile holds a resolved GitHub user's display name and email.
type userProfile struct {
	name  string
	email string
}

// Adapter implements SourceAdapter for GitHub repositories.
type Adapter struct {
	owner          string
	repo           string
	profileMu      sync.Mutex             // guards userProfiles (prefetchUsers resolves concurrently)
	userProfiles   map[string]userProfile // login -> resolved profile cache
	emailOverrides map[string]string      // login -> email override
	token          string                 // GH_TOKEN of each gh child; empty keeps the login of gh
}

// New creates a GitHub adapter for the given owner/repo, with the token of the import or an empty one.
func New(owner, repo, token string) *Adapter {
	return &Adapter{owner: owner, repo: repo, token: token}
}

// Platform returns the platform identifier.
func (a *Adapter) Platform() string { return "github" }

// repoSlug returns the owner/repo slug the gh API takes.
func (a *Adapter) repoSlug() string { return a.owner + "/" + a.repo }

// FetchSocial fetches GitHub Discussions as social posts with comments.
func (a *Adapter) FetchSocial(opts importpkg.FetchOptions) (*importpkg.SocialPlan, error) {
	return a.fetchDiscussions(opts)
}

// execCommand builds the process that runs gh; tests replace it to drive the
// wrapper (including its retry and backoff) without the real CLI.
var execCommand = exec.Command

// retrySleep waits out the backoff between gh retries; tests replace it to
// record the delays instead of sleeping through them.
var retrySleep = time.Sleep

// gh executes a gh CLI command with retry on rate limit / server errors, with a token as GH_TOKEN of the child only.
func gh(token string, args ...string) ([]byte, error) {
	maxRetries := 3
	for attempt := 0; attempt <= maxRetries; attempt++ {
		cmd := execCommand("gh", args...)
		if token != "" {
			cmd.Env = append(os.Environ(), "GH_TOKEN="+token)
		}
		out, err := cmd.Output()
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				stderr := string(exitErr.Stderr)
				if attempt < maxRetries && isRetryableError(stderr) {
					wait := time.Duration(1<<uint(attempt)) * time.Second
					retrySleep(wait)
					continue
				}
				return nil, fmt.Errorf("gh %s: %s", strings.Join(args, " "), stderr)
			}
			return nil, fmt.Errorf("gh %s: %w", strings.Join(args, " "), err)
		}
		return out, nil
	}
	return nil, fmt.Errorf("gh %s: exhausted retries", strings.Join(args, " "))
}

// isRetryableError checks if a gh CLI error message indicates a retryable condition.
func isRetryableError(stderr string) bool {
	lower := strings.ToLower(stderr)
	return strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "abuse detection") ||
		strings.Contains(lower, "502") ||
		strings.Contains(lower, "503") ||
		strings.Contains(lower, "secondary rate")
}

// ghJSON executes gh with a token and unmarshals JSON output into dst.
func ghJSON(token string, dst interface{}, args ...string) error {
	out, err := gh(token, args...)
	if err != nil {
		return err
	}
	if len(out) == 0 {
		return nil
	}
	return json.Unmarshal(out, dst)
}

// loginToEmail converts a GitHub login to a noreply email address.
func loginToEmail(login string) string {
	if login == "" {
		return ""
	}
	return login + "@users.noreply.github.com"
}

// loginToName converts a GitHub login to a fallback display name.
func loginToName(login string) string {
	if login == "" {
		return ""
	}
	return "@" + login
}

// SetUserEmails sets email overrides for logins (highest priority in resolveUser).
func (a *Adapter) SetUserEmails(emails map[string]string) {
	a.emailOverrides = emails
}

// cachedProfile returns the cached profile for a login, if resolved already.
func (a *Adapter) cachedProfile(login string) (userProfile, bool) {
	a.profileMu.Lock()
	defer a.profileMu.Unlock()
	p, ok := a.userProfiles[login]
	return p, ok
}

// storeProfile records a resolved profile in the cache.
func (a *Adapter) storeProfile(login string, p userProfile) {
	a.profileMu.Lock()
	defer a.profileMu.Unlock()
	if a.userProfiles == nil {
		a.userProfiles = map[string]userProfile{}
	}
	a.userProfiles[login] = p
}

// lookupUser fetches a user's profile via the API (one call), falling back to
// @login / noreply email. Does not touch the cache.
func (a *Adapter) lookupUser(login string) userProfile {
	var user struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	p := userProfile{name: loginToName(login), email: loginToEmail(login)}
	if err := ghJSON(a.token, &user, "api", "users/"+login); err == nil {
		if user.Name != "" {
			p.name = user.Name
		}
		if user.Email != "" {
			p.email = user.Email
		}
	}
	if override, ok := a.emailOverrides[login]; ok {
		p.email = override
	}
	return p
}

// storeQueryProfile caches the profile a GraphQL author carries whole; a missing name or email leaves the lookup to resolveUser.
func (a *Adapter) storeQueryProfile(author ghAuthor) {
	if author.Login == "" || author.Name == "" || author.Email == "" {
		return
	}
	if _, ok := a.cachedProfile(author.Login); ok {
		return
	}
	email := author.Email
	if override, ok := a.emailOverrides[author.Login]; ok {
		email = override
	}
	a.storeProfile(author.Login, userProfile{name: author.Name, email: email})
}

// resolveUser looks up a GitHub user's profile, caching the result.
func (a *Adapter) resolveUser(login string) userProfile {
	if login == "" {
		return userProfile{}
	}
	if p, ok := a.cachedProfile(login); ok {
		return p
	}
	p := a.lookupUser(login)
	a.storeProfile(login, p)
	return p
}

// prefetchUsers resolves uncached logins with bounded concurrency so plan
// building isn't one sequential API call per unique committer.
func (a *Adapter) prefetchUsers(logins []string) {
	const maxConcurrent = 8
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for _, login := range logins {
		if login == "" || seen[login] {
			continue
		}
		seen[login] = true
		if _, ok := a.cachedProfile(login); ok {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(l string) {
			defer wg.Done()
			defer func() { <-sem }()
			a.storeProfile(l, a.lookupUser(l))
		}(login)
	}
	wg.Wait()
}

// resolveUserEmail returns the resolved email for a GitHub login.
func (a *Adapter) resolveUserEmail(login string) string {
	return a.resolveUser(login).email
}

// CountItems returns exact totals for each importable type via GraphQL + REST.
func (a *Adapter) CountItems(opts importpkg.FetchOptions) (importpkg.ItemCounts, error) {
	counts := importpkg.ItemCounts{Issues: -1, PRs: -1, Releases: -1, Discussions: -1}
	state := opts.State
	if state == "" || state == "all" {
		state = ""
	}
	// Issues + PRs + Discussions via single GraphQL query
	var issueFilter, prFilter string
	switch state {
	case "open":
		issueFilter = "(states: OPEN)"
		prFilter = "(states: OPEN)"
	case "closed":
		issueFilter = "(states: CLOSED)"
		prFilter = "(states: CLOSED)"
	case "merged":
		prFilter = "(states: MERGED)"
	}
	var fields []string
	if state != "merged" {
		fields = append(fields, fmt.Sprintf("issues%s { totalCount }", issueFilter))
	}
	fields = append(fields, fmt.Sprintf("pullRequests%s { totalCount }", prFilter))
	fields = append(fields, "discussions { totalCount }")
	query := fmt.Sprintf(`{ repository(owner: %q, name: %q) { %s } }`,
		a.owner, a.repo, strings.Join(fields, " "))
	var resp struct {
		Data struct {
			Repository struct {
				Issues       struct{ TotalCount int } `json:"issues"`
				PullRequests struct{ TotalCount int } `json:"pullRequests"`
				Discussions  struct{ TotalCount int } `json:"discussions"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := ghJSON(a.token, &resp, "api", "graphql", "-f", "query="+query); err == nil {
		repo := resp.Data.Repository
		if state != "merged" {
			counts.Issues = repo.Issues.TotalCount
		}
		counts.PRs = repo.PullRequests.TotalCount
		counts.Discussions = repo.Discussions.TotalCount
	}
	// Releases via REST (GraphQL can't filter out drafts)
	var allReleases []struct {
		Draft bool `json:"draft"`
	}
	if err := ghJSON(a.token, &allReleases, "api", "--paginate", fmt.Sprintf("repos/%s/releases?per_page=100", a.repoSlug())); err == nil {
		n := 0
		for _, r := range allReleases {
			if !r.Draft {
				n++
			}
		}
		counts.Releases = n
	}
	return counts, nil
}

// CheckGH verifies that gh CLI is installed and authenticated, by its login or by the token of the import.
func CheckGH(token string) error {
	_, err := exec.LookPath("gh")
	if err != nil {
		return fmt.Errorf("gh CLI not found: install it from https://cli.github.com")
	}
	if _, err := gh(token, "auth", "status"); err != nil {
		return fmt.Errorf("gh is not authenticated: run gh auth login")
	}
	return nil
}
