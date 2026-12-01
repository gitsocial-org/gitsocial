// url.go - Repository URL normalization and display name extraction
package protocol

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

type HostingService string

const (
	HostGitHub    HostingService = "github"
	HostGitLab    HostingService = "gitlab"
	HostBitbucket HostingService = "bitbucket"
	HostGitea     HostingService = "gitea"
	HostUnknown   HostingService = "unknown"
)

var knownProviders = map[string]HostingService{
	"github.com":    HostGitHub,
	"gitlab.com":    HostGitLab,
	"bitbucket.org": HostBitbucket,
	"codeberg.org":  HostGitea,
}

type RepoInfo struct {
	Owner string
	Repo  string
}

var sshPattern = regexp.MustCompile(`^git@([^:]+):([^/]+)/(.+)`)

// Address is a URL that git can contact, as it is stored; NormalizeURL of it is the identity.
type Address string

// RepoID is the identity of a repository: the key of a cache row, a commit key, a ref path and a comparison; local:<root> for a workspace with no remote.
type RepoID string

// IdentityOf returns the identity of an address.
func IdentityOf(address Address) RepoID { return NormalizeURL(string(address)) }

// AddressOfIdentity is the fallback address of a repository with no stored address: the identity as a URL.
func AddressOfIdentity(identity RepoID) Address { return Address(identity) }

// CredentialsNotStored is the line to the user when a writer removed the user information of an address.
const CredentialsNotStored = "credentials in the URL are not stored: use a git credential helper"

// StripUserInformation returns an address with the user information of a scheme:// URL other than ssh://, git+ssh://, ssh+git:// and s3:// removed, and true when it removed some; the last @ before the first /, ? or # ends the user information.
func StripUserInformation(address Address) (Address, bool) {
	text := string(address)
	idx := strings.Index(text, "://")
	if idx == -1 {
		return address, false
	}
	switch strings.ToLower(strings.TrimSpace(text[:idx])) {
	case "ssh", "git+ssh", "ssh+git", "s3":
		return address, false
	}
	rest := text[idx+3:]
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	at := strings.LastIndex(authority, "@")
	if at == -1 {
		return address, false
	}
	return Address(text[:idx+3] + rest[at+1:]), true
}

// WithoutUserInformation returns a URL for an output or a log line, with the user information that StripUserInformation removes removed.
func WithoutUserInformation(url string) string {
	address, _ := StripUserInformation(Address(url))
	return string(address)
}

// TextWithoutUserInformation returns a text for an output, such as an error that quotes a typed URL or reference, with each scheme:// URL in it as WithoutUserInformation gives it; a URL ends at a space.
func TextWithoutUserInformation(text string) string {
	var b strings.Builder
	for {
		idx := strings.Index(text, "://")
		if idx == -1 {
			b.WriteString(text)
			return b.String()
		}
		start := strings.LastIndexFunc(text[:idx], func(r rune) bool { return !isSchemeRune(r) }) + 1
		end := len(text)
		if space := strings.IndexFunc(text[idx+3:], unicode.IsSpace); space >= 0 {
			end = idx + 3 + space
		}
		b.WriteString(text[:start])
		b.WriteString(WithoutUserInformation(text[start:end]))
		text = text[end:]
	}
}

// isSchemeRune reports whether a rune can be part of a URL scheme.
func isSchemeRune(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' || r == '-' || r == '.')
}

// NormalizeURL returns a repository URL's identity: one repository has one identity, with no user information for a scheme:// URL other than an ssh one; a URL with nothing after its user information has none.
// A local: identity names one directory and stays as it is; s3 URLs fold through the grammar in s3.go. NormalizeURL(NormalizeURL(x)) == NormalizeURL(x).
func NormalizeURL(rawURL string) RepoID {
	if rawURL == "" {
		return ""
	}
	normalized := strings.TrimSpace(rawURL)
	if strings.HasPrefix(normalized, "local:") {
		return RepoID(normalized)
	}
	if strings.HasPrefix(strings.ToLower(normalized), "s3://") {
		return RepoID(normalizeS3URL(normalized))
	}

	if strings.HasPrefix(normalized, "git@") {
		normalized = sshPattern.ReplaceAllString(normalized, "https://$1/$2/$3")
	}
	stripped, removed := StripUserInformation(Address(normalized))
	normalized = string(stripped)
	if removed && strings.HasSuffix(normalized, "://") {
		return ""
	}

	idx := strings.Index(normalized, "://")
	if idx == -1 {
		return RepoID(trimRepoSuffixes(normalized))
	}
	scheme := strings.ToLower(normalized[:idx])
	switch scheme {
	case "javascript", "data", "vbscript", "ftp":
		return ""
	}
	rest := normalized[idx+3:]
	slashIdx := strings.Index(rest, "/")
	if slashIdx == -1 {
		return RepoID(scheme + "://" + trimRepoSuffixes(strings.ToLower(rest)))
	}
	return RepoID(scheme + "://" + strings.ToLower(rest[:slashIdx]) + trimRepoSuffixes(rest[slashIdx:]))
}

// trimRepoSuffixes drops trailing whitespace, slashes and .git suffixes until none is left.
func trimRepoSuffixes(path string) string {
	for {
		trimmed := strings.TrimRight(strings.TrimRightFunc(path, unicode.IsSpace), "/")
		trimmed = strings.TrimSuffix(trimmed, ".git")
		if trimmed == path {
			return path
		}
		path = trimmed
	}
}

// ExtractDomain extracts the domain from a repository URL.
func ExtractDomain(rawURL string) string {
	normalized := NormalizeURL(rawURL)
	if normalized == "" {
		return ""
	}
	parsed, err := url.Parse(string(normalized))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Host)
}

// DetectHost identifies the git hosting service from a URL.
func DetectHost(rawURL string) HostingService {
	domain := ExtractDomain(rawURL)
	if domain == "" {
		return HostUnknown
	}
	if provider, ok := knownProviders[domain]; ok {
		return provider
	}
	switch {
	case strings.Contains(domain, "gitlab"):
		return HostGitLab
	case strings.Contains(domain, "bitbucket"):
		return HostBitbucket
	case strings.Contains(domain, "gitea"), strings.Contains(domain, "codeberg"):
		return HostGitea
	default:
		return HostUnknown
	}
}

// ParseRepo extracts owner and repo name from a URL. For s3:// remotes the
// bucket stands in for the owner and the last prefix segment for the repo
// (config query params are not part of the name).
func ParseRepo(rawURL string) *RepoInfo {
	normalized := NormalizeURL(rawURL)
	if normalized == "" {
		return nil
	}
	parsed, err := url.Parse(string(normalized))
	if err != nil {
		return nil
	}
	if parsed.Scheme == "s3" {
		// Endpoint host form: the bucket is the first path segment.
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if segments[0] == "" {
			return nil
		}
		return &RepoInfo{Owner: segments[0], Repo: segments[len(segments)-1]}
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 2 {
		return nil
	}
	return &RepoInfo{Owner: parts[0], Repo: parts[1]}
}

// GetDisplayName returns the repository name for display.
func GetDisplayName(rawURL string) string {
	url := rawURL
	if idx := strings.Index(url, "#"); idx != -1 {
		url = url[:idx]
	}
	info := ParseRepo(url)
	if info == nil {
		return rawURL
	}
	return info.Repo
}

// GetFullDisplayName returns owner/repo for display.
func GetFullDisplayName(rawURL string) string {
	url := rawURL
	if idx := strings.Index(url, "#"); idx != -1 {
		url = url[:idx]
	}
	info := ParseRepo(url)
	if info == nil {
		return rawURL
	}
	return info.Owner + "/" + info.Repo
}

// IdentityWithoutScheme returns an identity for a label: the part after its scheme://, and a local: identity or a path as it is.
func IdentityWithoutScheme(identity RepoID) string {
	if _, rest, ok := strings.Cut(string(identity), "://"); ok {
		return rest
	}
	return string(identity)
}

// BranchURL generates host-specific branch/tree URL for web viewing
func BranchURL(repoURL, branch string) string {
	baseURL := NormalizeURL(repoURL)
	if baseURL == "" {
		return ""
	}
	if branch == "" {
		branch = "main"
	}
	switch DetectHost(repoURL) {
	case HostGitLab:
		return string(baseURL) + "/-/tree/" + branch
	case HostBitbucket:
		return string(baseURL) + "/src/" + branch
	case HostGitea:
		return string(baseURL) + "/src/branch/" + branch
	default:
		return string(baseURL) + "/tree/" + branch
	}
}

// FileURL generates a host-specific URL for viewing a file in the web UI.
func FileURL(repoURL, branch, filePath string) string {
	baseURL := NormalizeURL(repoURL)
	if baseURL == "" || filePath == "" {
		return ""
	}
	if branch == "" {
		branch = "HEAD"
	}
	filePath = strings.TrimPrefix(filePath, "/")
	switch DetectHost(repoURL) {
	case HostGitHub:
		return string(baseURL) + "/raw/" + branch + "/" + filePath
	case HostGitLab:
		return string(baseURL) + "/-/blob/" + branch + "/" + filePath
	case HostBitbucket:
		return string(baseURL) + "/raw/" + branch + "/" + filePath
	case HostGitea:
		return string(baseURL) + "/raw/branch/" + branch + "/" + filePath
	default:
		return string(baseURL) + "/raw/" + branch + "/" + filePath
	}
}

// CommitURL generates host-specific commit URL for web viewing
func CommitURL(repoURL, hash string) string {
	if hash == "" {
		return ""
	}
	baseURL := NormalizeURL(repoURL)
	if baseURL == "" {
		return ""
	}
	switch DetectHost(repoURL) {
	case HostGitLab:
		return string(baseURL) + "/-/commit/" + hash
	case HostBitbucket:
		return string(baseURL) + "/commits/" + hash
	default:
		return string(baseURL) + "/commit/" + hash
	}
}
