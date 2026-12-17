// remotes.go - Remote repository management and fetching
package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// FetchRemote fetches updates from a remote repository.
func FetchRemote(workdir, remoteName string, opts *FetchOptions) error {
	args := []string{"fetch", remoteName}

	if opts != nil {
		if opts.ShallowSince != "" {
			args = append(args, "--shallow-since="+opts.ShallowSince)
		}
		if opts.Depth > 0 {
			args = append(args, fmt.Sprintf("--depth=%d", opts.Depth))
		}
		if opts.Branch != "" {
			args = append(args, opts.Branch)
		}
		if opts.Jobs > 0 {
			args = append(args, fmt.Sprintf("--jobs=%d", opts.Jobs))
		}
	}

	_, err := ExecGit(workdir, args)
	return err
}

// RemoteKeysPattern matches the config keys of the fetch and push URLs of the remotes and of the rules that rewrite them, the keys that ParseRemotes reads.
const RemoteKeysPattern = `remote\..+\.(push)?url|url\..+\.(push)?insteadof`

// ListRemotes returns each remote of the config with its fetch URL and its push URL by the rule of ParseRemotes, sorted by name; a config with no remote, also of a directory that is no repository, gives an empty list.
func ListRemotes(workdir string) ([]Remote, error) {
	result, err := ExecGit(workdir, []string{"config", "-z", "--get-regexp", "^(" + RemoteKeysPattern + ")$"})
	var gitErr *GitError
	if errors.As(err, &gitErr) && gitErr.Code == 1 {
		return []Remote{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseRemotes(result.Stdout), nil
}

// ParseRemotes gives, from the output of git config -z --get-regexp, each remote that has a url, sorted by name, with the URLs that git uses: the fetch URL is the first url after the last empty one with url.<base>.insteadOf applied, and pushURL gives the push URL; a name that starts with a slash, a rule with no value and each other key are ignored.
func ParseRemotes(configOutput string) []Remote {
	urls, pushURLs := map[string][]string{}, map[string][]string{}
	var rewrites, pushRewrites [][2]string
	for _, entry := range strings.Split(configOutput, "\x00") {
		key, value, hasValue := strings.Cut(strings.TrimPrefix(entry, "\n"), "\n")
		if rest, ok := strings.CutPrefix(key, "url."); ok && hasValue {
			if base, ok := strings.CutSuffix(rest, ".insteadof"); ok {
				rewrites = append(rewrites, [2]string{base, value})
			} else if base, ok := strings.CutSuffix(rest, ".pushinsteadof"); ok {
				pushRewrites = append(pushRewrites, [2]string{base, value})
			}
			continue
		}
		rest, ok := strings.CutPrefix(key, "remote.")
		if !ok || strings.HasPrefix(rest, "/") {
			continue
		}
		if name, ok := strings.CutSuffix(rest, ".url"); ok {
			urls[name] = appendURL(urls[name], value)
		} else if name, ok := strings.CutSuffix(rest, ".pushurl"); ok {
			pushURLs[name] = appendURL(pushURLs[name], value)
		}
	}
	remotes := make([]Remote, 0, len(urls))
	for name, list := range urls {
		if len(list) == 0 {
			continue
		}
		fetchURL, _ := rewriteURL(list[0], rewrites)
		remotes = append(remotes, Remote{Name: name, URL: fetchURL, PushURL: pushURL(list, pushURLs[name], rewrites, pushRewrites)})
	}
	slices.SortFunc(remotes, func(a, b Remote) int { return strings.Compare(a.Name, b.Name) })
	return remotes
}

// appendURL adds a value to the URLs of a remote; an empty value clears the list, as in git.
func appendURL(list []string, value string) []string {
	if value == "" {
		return nil
	}
	return append(list, value)
}

// pushURL gives the first URL that git pushes to: the first pushurl with insteadOf applied, else the first url that a pushInsteadOf rule matches, else the fetch URL.
func pushURL(urls, pushURLs []string, rewrites, pushRewrites [][2]string) string {
	if len(pushURLs) > 0 {
		address, _ := rewriteURL(pushURLs[0], rewrites)
		return address
	}
	for _, url := range urls {
		if address, ok := rewriteURL(url, pushRewrites); ok {
			return address
		}
	}
	address, _ := rewriteURL(urls[0], rewrites)
	return address
}

// rewriteURL applies the longest rule prefix that matches, on a tie that of the base with the first line, as git does, and reports whether a rule matched.
func rewriteURL(address string, rewrites [][2]string) (string, bool) {
	firstLine := map[string]int{}
	for i, r := range rewrites {
		if _, ok := firstLine[r[0]]; !ok {
			firstLine[r[0]] = i
		}
	}
	rewrites = slices.Clone(rewrites)
	slices.SortStableFunc(rewrites, func(a, b [2]string) int { return firstLine[a[0]] - firstLine[b[0]] })
	best := -1
	for i, r := range rewrites {
		if strings.HasPrefix(address, r[1]) && (best < 0 || len(r[1]) > len(rewrites[best][1])) {
			best = i
		}
	}
	if best < 0 {
		return address, false
	}
	return rewrites[best][0] + strings.TrimPrefix(address, rewrites[best][1]), true
}

// GetRemoteDefaultBranch detects the default branch of a remote repository.
func GetRemoteDefaultBranch(workdir string, address protocol.Address) string {
	result, err := ExecGit(workdir, []string{"ls-remote", "--symref", string(address), "HEAD"})
	if err != nil {
		return "main"
	}

	for _, line := range strings.Split(result.Stdout, "\n") {
		if strings.HasPrefix(line, "ref: refs/heads/") {
			parts := strings.Split(line, "\t")
			if len(parts) > 0 {
				branch := strings.TrimPrefix(parts[0], "ref: refs/heads/")
				if branch != "" {
					return branch
				}
			}
		}
	}

	return "main"
}

// Clone clones the repository at url into dir, which is relative to workdir, under the deadline of ctx; blobless leaves each blob for git to fetch on demand.
func Clone(ctx context.Context, workdir, url, dir string, blobless bool) error {
	args := []string{"clone"}
	if blobless {
		args = append(args, "--filter=blob:none")
	}
	_, err := ExecGitContext(ctx, workdir, append(args, url, dir))
	return err
}

// PushRefspec pushes a refspec to a named remote.
func PushRefspec(workdir, remoteName, refspec string) error {
	_, err := ExecGit(workdir, []string{"push", remoteName, refspec})
	return err
}

// FetchRefspec fetches a specific refspec from a named remote.
func FetchRefspec(workdir, remoteName, refspec string) error {
	return fetchRefspec(workdir, remoteName, refspec)
}

// FetchRefspecPruned is FetchRefspec that also deletes each local ref of the refspec whose remote ref is gone.
func FetchRefspecPruned(workdir, remoteName, refspec string) error {
	return fetchRefspec(workdir, remoteName, refspec, "--prune")
}

// FetchRefspecFrom fetches a specific refspec from a remote address.
func FetchRefspecFrom(workdir string, address protocol.Address, refspec string) error {
	return fetchRefspec(workdir, string(address), refspec)
}

// fetchRefspec fetches a refspec from a remote name or URL, with no tags and with more flags.
func fetchRefspec(workdir, repository, refspec string, flags ...string) error {
	_, err := ExecGit(workdir, append([]string{"fetch", repository, refspec, "--no-tags"}, flags...))
	return err
}

// ListRemoteBranches returns the branch names available on a named remote.
func ListRemoteBranches(workdir, remoteName string) ([]string, error) {
	return listRemoteBranches(workdir, remoteName)
}

// ListRemoteBranchesAt returns the branch names available at a remote address.
func ListRemoteBranchesAt(workdir string, address protocol.Address) ([]string, error) {
	return listRemoteBranches(workdir, string(address))
}

// listRemoteBranches returns the branch names of a remote name or URL.
func listRemoteBranches(workdir, repository string) ([]string, error) {
	result, err := ExecGit(workdir, []string{"ls-remote", "--heads", repository})
	if err != nil {
		return nil, fmt.Errorf("ls-remote: %w", err)
	}
	if result.Stdout == "" {
		return nil, nil
	}
	var branches []string
	for _, line := range strings.Split(result.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			ref := parts[1]
			branch := strings.TrimPrefix(ref, "refs/heads/")
			if branch != ref {
				branches = append(branches, branch)
			}
		}
	}
	return branches, nil
}

// ReadBranchTips reads the local and remote-tracking tips of every branch under prefix in one for-each-ref.
func ReadBranchTips(workdir, prefix string) (map[string]string, map[string]map[string]string, error) {
	result, err := ExecGit(workdir, []string{
		"for-each-ref", "--format=%(refname) %(objectname)",
		"refs/heads/" + prefix, "refs/remotes/",
	})
	if err != nil {
		return nil, nil, fmt.Errorf("for-each-ref %s: %w", prefix, err)
	}
	local := make(map[string]string)
	remote := make(map[string]map[string]string)
	for _, line := range strings.Split(result.Stdout, "\n") {
		refname, hash, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		if branch, isLocal := strings.CutPrefix(refname, "refs/heads/"); isLocal {
			local[branch] = hash
			continue
		}
		rest, isRemote := strings.CutPrefix(refname, "refs/remotes/")
		if !isRemote {
			continue
		}
		at := strings.Index(rest, "/"+prefix)
		if at < 0 {
			continue
		}
		name, branch := rest[:at], rest[at+1:]
		if remote[name] == nil {
			remote[name] = make(map[string]string)
		}
		remote[name][branch] = hash
	}
	return local, remote, nil
}

// RefTips returns one line of the name and the object of each ref under the patterns, in the order of the ref names.
func RefTips(workdir string, patterns ...string) (string, error) {
	result, err := ExecGit(workdir, append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...))
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// RemoteTrackingBranches returns the name of each ref under refs/remotes/<remote>, HEAD and a name with a slash included, in the order of the ref names, for a remote name with no slash.
func RemoteTrackingBranches(workdir, remote string) ([]string, error) {
	result, err := ExecGit(workdir, []string{"for-each-ref", "--format=%(refname:strip=3)", "refs/remotes/" + remote})
	if err != nil {
		return nil, err
	}
	return strings.Fields(result.Stdout), nil
}

// BranchDiverged reports whether a branch and its remote-tracking branch each hold commits the other lacks.
func BranchDiverged(workdir, remoteName, branch string) (bool, error) {
	result, err := ExecGit(workdir, []string{
		"rev-list", "--left-right", "--count", remoteName + "/" + branch + "..." + branch,
	})
	if err != nil {
		return false, fmt.Errorf("rev-list %s: %w", branch, err)
	}
	counts := strings.Fields(result.Stdout)
	if len(counts) != 2 {
		return false, fmt.Errorf("rev-list %s: unexpected output %q", branch, result.Stdout)
	}
	behind, err := strconv.Atoi(counts[0])
	if err != nil {
		return false, fmt.Errorf("rev-list %s: read behind count: %w", branch, err)
	}
	ahead, err := strconv.Atoi(counts[1])
	if err != nil {
		return false, fmt.Errorf("rev-list %s: read ahead count: %w", branch, err)
	}
	return behind > 0 && ahead > 0, nil
}

// ReadRemoteRef reads a branch tip hash from a remote address using ls-remote.
func ReadRemoteRef(workdir string, address protocol.Address, branch string) (string, error) {
	result, err := ExecGit(workdir, []string{"ls-remote", string(address), "refs/heads/" + branch})
	if err != nil {
		return "", fmt.Errorf("ls-remote %s: %w", branch, err)
	}
	line := strings.TrimSpace(result.Stdout)
	if line == "" {
		return "", fmt.Errorf("branch %s not found on remote", branch)
	}
	parts := strings.Fields(line)
	if len(parts) < 1 {
		return "", fmt.Errorf("unexpected ls-remote output")
	}
	return parts[0], nil
}

// PushResolution names how the default push remotes were resolved.
type PushResolution string

const (
	// PushConfigured: the user named the remotes, as arguments or in git config.
	PushConfigured PushResolution = "configured"
	// PushOrigin: nothing configured, no s3 remote to prefer.
	PushOrigin PushResolution = "origin"
	// PushS3: nothing configured, one s3 remote.
	PushS3 PushResolution = "s3"
	// PushAmbiguous: nothing configured, several s3 remotes, the first alphabetically.
	PushAmbiguous PushResolution = "ambiguous"
	// PushStale: every configured name is missing, the heuristic took over.
	PushStale PushResolution = "stale"
)

// ResolvePushRemotes returns the remotes a default push reaches and why.
func ResolvePushRemotes(workdir string) ([]string, PushResolution) {
	remotes, err := ListRemotes(workdir)
	if err != nil {
		return []string{"origin"}, PushOrigin
	}
	exists := make(map[string]bool, len(remotes))
	for _, r := range remotes {
		exists[r.Name] = true
	}
	configured := ConfiguredPushRemotes(workdir)
	var valid []string
	for _, name := range configured {
		if exists[name] {
			valid = append(valid, name)
		}
	}
	if len(valid) > 0 {
		return valid, PushConfigured
	}
	name, reason := heuristicPushRemote(remotes)
	if len(configured) > 0 {
		reason = PushStale
	}
	return []string{name}, reason
}

// heuristicPushRemote picks origin, or the first remote with an s3 push URL alphabetically when origin has none.
func heuristicPushRemote(remotes []Remote) (string, PushResolution) {
	s3Name := ""
	s3Count := 0
	for _, r := range remotes {
		if !strings.HasPrefix(r.PushURL, "s3://") {
			continue
		}
		s3Count++
		if r.Name == "origin" {
			return "origin", PushOrigin
		}
		if s3Name == "" || r.Name < s3Name {
			s3Name = r.Name
		}
	}
	switch {
	case s3Name == "":
		return "origin", PushOrigin
	case s3Count >= 2:
		return s3Name, PushAmbiguous
	default:
		return s3Name, PushS3
	}
}

// PushRemote returns the single remote the single-remote paths publish to.
func PushRemote(workdir string) string {
	names, _ := ResolvePushRemotes(workdir)
	return names[0]
}

// ConfiguredPushRemotes returns every configured gitsocial.pushRemote value
// (git config --get-all), in config order, or nil when unset. The key is
// multi-valued so a publish can fan out to several buckets.
func ConfiguredPushRemotes(workdir string) []string {
	result, err := ExecGit(workdir, []string{"config", "--get-all", "gitsocial.pushRemote"})
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(result.Stdout, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// SetConfiguredPushRemotes replaces the multi-valued gitsocial.pushRemote config
// with the given names (per-clone, like remotes themselves). An empty list
// unsets the key entirely, reverting to the PushRemote heuristic.
func SetConfiguredPushRemotes(workdir string, names []string) error {
	// Clear the key first so a shorter list doesn't leave stale trailing values;
	// --unset-all on an unset key is a benign exit-5, tolerated.
	_, _ = ExecGit(workdir, []string{"config", "--unset-all", "gitsocial.pushRemote"})
	for _, name := range names {
		if _, err := ExecGit(workdir, []string{"config", "--add", "gitsocial.pushRemote", name}); err != nil {
			return fmt.Errorf("set gitsocial.pushRemote: %w", err)
		}
	}
	return nil
}

// AppendConfiguredPushRemote appends a remote to the gitsocial.pushRemote defaults, once.
func AppendConfiguredPushRemote(workdir, name string) error {
	configured := ConfiguredPushRemotes(workdir)
	for _, n := range configured {
		if n == name {
			return nil
		}
	}
	return SetConfiguredPushRemotes(workdir, append(configured, name))
}

// S3Remotes returns the names of the remotes with an s3 push URL, sorted alphabetically.
func S3Remotes(workdir string) []string {
	remotes, err := ListRemotes(workdir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(remotes))
	for _, r := range remotes {
		if strings.HasPrefix(r.PushURL, "s3://") {
			names = append(names, r.Name)
		}
	}
	sort.Strings(names)
	return names
}

// PushSiteEnabled reports whether this machine allows the site step of a
// gitsocial push at all. Reads git config gitsocial.pushSite through git's own
// --bool normalization (false/no/off/0 ⇒ off; unset or any other value ⇒ on).
// This is a per-machine force-off, never an enabler: the site itself is gated
// on the repo's site.publish config guard (default off).
func PushSiteEnabled(workdir string) bool {
	result, err := ExecGit(workdir, []string{"config", "--bool", "--get", "gitsocial.pushSite"})
	if err != nil {
		return true // unset (or unreadable) ⇒ default on
	}
	return strings.TrimSpace(result.Stdout) != "false"
}

// RemoteURL returns the fetch URL of a remote in ListRemotes, "" for no remote and for an empty or absent url.
func RemoteURL(workdir, name string) string {
	return findRemote(workdir, name).URL
}

// PushURL returns the push URL of a remote in ListRemotes, "" for no remote and for an empty or absent url: the target of a push and of each upload.
func PushURL(workdir, name string) string {
	return findRemote(workdir, name).PushURL
}

// findRemote returns a remote of ListRemotes by name, the empty value for no remote.
func findRemote(workdir, name string) Remote {
	remotes, err := ListRemotes(workdir)
	if err != nil {
		return Remote{}
	}
	for _, r := range remotes {
		if r.Name == name {
			return r
		}
	}
	return Remote{}
}

// PushTarget returns what a read that is part of a push gives to git as its repository: the name of a remote with one URL, else the push URL, with the environment entries that keep git from a second rewrite of it.
func PushTarget(workdir, name string) (string, []string) {
	remote := findRemote(workdir, name)
	if remote.PushURL == remote.URL {
		return name, nil
	}
	return remote.PushURL, configEnv([2]string{"url." + remote.PushURL + ".insteadOf", remote.PushURL})
}

// ListPushTarget returns the refs of the push target of a remote, as git ls-remote prints them.
func ListPushTarget(workdir, name string) (string, error) {
	repository, env := PushTarget(workdir, name)
	result, err := ExecGitContext(withCallEnv(context.Background(), env...), workdir, []string{"ls-remote", repository})
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// AddRemote adds a remote with its URL; a name that is configured is an error.
func AddRemote(workdir, name, url string) error {
	_, err := ExecGit(workdir, []string{"remote", "add", name, url})
	return err
}

// SetPushURL gives a remote a push URL of its own, in place of the push URLs that it has.
func SetPushURL(workdir, name, url string) error {
	_, err := ExecGit(workdir, []string{"remote", "set-url", "--push", name, url})
	return err
}

// RenameRemote renames a remote with its config section and its tracking refs.
func RenameRemote(workdir, oldName, newName string) error {
	_, err := ExecGit(workdir, []string{"remote", "rename", oldName, newName})
	return err
}

// RemoveRemote removes a remote with its config section and its tracking refs; a name that is not configured is an error.
func RemoveRemote(workdir, name string) error {
	_, err := ExecGit(workdir, []string{"remote", "remove", name})
	return err
}

// EnsureRemote points the named remote at address: it leaves a remote with that URL alone, else adds the remote, else re-points the section that git has, and gives the error of the add when the two fail.
func EnsureRemote(workdir, name string, address protocol.Address) error {
	url := string(address)
	if RemoteURL(workdir, name) == url {
		return nil
	}
	addErr := AddRemote(workdir, name, url)
	if addErr == nil {
		return nil
	}
	if _, err := ExecGit(workdir, []string{"remote", "set-url", name, url}); err != nil {
		return fmt.Errorf("add remote %s: %w", name, addErr)
	}
	return nil
}

// RemoteCanFilter asks the http helper of git for the protocol v2 capabilities of a remote, and reports whether its fetch applies a filter; a dumb server answers "fallback".
func RemoteCanFilter(workdir, remoteName, url string) (bool, error) {
	scheme, _, _ := strings.Cut(url, "://")
	out, err := execGitWithStdin(workdir, []string{"-c", "protocol.version=2", "remote-" + strings.ToLower(scheme), remoteName, url}, "stateless-connect git-upload-pack\n")
	if out == "fallback" {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return advertisesFilter(out), nil
}

// advertisesFilter reports whether the packet lines of a capability advertisement name filter for the fetch command.
func advertisesFilter(advertisement string) bool {
	for _, line := range strings.Split(advertisement, "\n") {
		if len(line) < 4 {
			continue
		}
		if value, ok := strings.CutPrefix(line[4:], "fetch="); ok && slices.Contains(strings.Fields(value), "filter") {
			return true
		}
	}
	return false
}
