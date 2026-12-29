// operations.go - Core git operations for commits, refs, and repository state
package git

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	recordSep = "\x1E"
	unitSep   = "\x1F"
	// EmptyTreeHash is git's well-known empty tree, the tree a new gitmsg branch starts from.
	EmptyTreeHash = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	emptyTree     = EmptyTreeHash
	// commitFormat is the log format that parseCommits reads: hash, author date, name, email, message and source ref.
	commitFormat = recordSep + "%h" + unitSep + "%ad" + unitSep + "%an" + unitSep + "%ae" + unitSep + "%B" + unitSep + "%S"
)

// IsRepository checks if the given directory is a git repository.
func IsRepository(workdir string) bool {
	_, err := ExecGit(workdir, []string{"rev-parse", "--git-dir"})
	return err == nil
}

// GetRootDir returns the root directory of the git repository.
func GetRootDir(workdir string) (string, error) {
	result, err := ExecGit(workdir, []string{"rev-parse", "--show-toplevel"})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Stdout), nil
}

// AbsoluteGitDir returns the absolute git directory of workdir, which is the own directory of a linked worktree and not the common one.
func AbsoluteGitDir(workdir string) (string, error) {
	result, err := ExecGit(workdir, []string{"rev-parse", "--absolute-git-dir"})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Stdout), nil
}

// GetUserName returns the configured git user name.
func GetUserName(workdir string) string {
	result, err := ExecGit(workdir, []string{"config", "user.name"})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(result.Stdout)
}

// GetGitConfig reads a git config value.
func GetGitConfig(workdir, key string) string {
	result, err := ExecGit(workdir, []string{"config", key})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(result.Stdout)
}

// LocalConfigValue reads a key of the local config of a repository alone, and an error when the local config does not set the key.
func LocalConfigValue(workdir, key string) (string, error) {
	result, err := ExecGit(workdir, []string{"config", "--local", "--get", key})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Stdout), nil
}

// SetLocalConfig sets a key in the local config of a repository.
func SetLocalConfig(workdir, key, value string) error {
	_, err := ExecGit(workdir, []string{"config", "--local", key, value})
	return err
}

// CommitAuthorEmail returns the author email of a commit, also of a merge commit.
func CommitAuthorEmail(workdir, rev string) (string, error) {
	result, err := ExecGit(workdir, []string{"log", "-1", "--no-show-signature", "--format=%ae", rev})
	if err != nil {
		return "", fmt.Errorf("read the author email: %w", err)
	}
	return strings.TrimSpace(result.Stdout), nil
}

// CommitHash returns the full hash of the commit that rev names.
func CommitHash(workdir, rev string) (string, error) {
	return execGitSimple(workdir, []string{"rev-parse", "--verify", "--end-of-options", rev + "^{commit}"})
}

// signerKeyBatchSize bounds the hashes of one git log, so the arguments stay under the limit of the system.
const signerKeyBatchSize = 500

// GetCommitSignerKeys returns the signer key of each of the hashes whose signature git checks as good (G, U or Y), by its full hash and by its 12-character prefix; each other commit has no entry, also a commit whose signature git cannot read.
func GetCommitSignerKeys(workdir string, hashes []string) (map[string]string, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(hashes))
	for start := 0; start < len(hashes); start += signerKeyBatchSize {
		end := min(start+signerKeyBatchSize, len(hashes))
		lines, err := signerKeyLines(workdir, hashes[start:end])
		if err != nil {
			return nil, fmt.Errorf("batch get signer keys %d-%d: %w", start, end, err)
		}
		for _, line := range lines {
			parts := strings.Split(strings.TrimSpace(line), unitSep)
			if len(parts) != 3 || !slices.Contains([]string{"G", "U", "Y"}, parts[1]) {
				continue
			}
			fullHash, key := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[2])
			if fullHash == "" || key == "" {
				continue
			}
			out[fullHash] = key
			if len(fullHash) >= 12 {
				out[fullHash[:12]] = key
			}
		}
	}
	return out, nil
}

// signerKeyLines returns the result lines of git for the hashes; when git ends with exit code 128 for the group it reads each half alone, and one hash has no line when git then reads the commit with no signature format. Each other failure is the error.
func signerKeyLines(workdir string, hashes []string) ([]string, error) {
	result, err := ExecGit(workdir, append([]string{"log", "--no-walk", "--format=%H" + unitSep + "%G?" + unitSep + "%GK"}, hashes...))
	if err == nil {
		return strings.Split(result.Stdout, "\n"), nil
	}
	var gitErr *GitError
	if !errors.As(err, &gitErr) || gitErr.Code != 128 {
		return nil, err
	}
	if len(hashes) == 1 {
		if _, probeErr := ExecGit(workdir, []string{"log", "--no-walk", "--format=%H", hashes[0]}); probeErr != nil {
			return nil, err
		}
		return nil, nil
	}
	first, err := signerKeyLines(workdir, hashes[:len(hashes)/2])
	if err != nil {
		return nil, err
	}
	second, err := signerKeyLines(workdir, hashes[len(hashes)/2:])
	if err != nil {
		return nil, err
	}
	return append(first, second...), nil
}

// MissingKeyIDs returns the key id of each of the hashes for which gpg reports that the keyring does not have the key (NO_PUBKEY of verify-commit), by the hash as given and by its 12-character prefix; each other commit has no entry.
func MissingKeyIDs(workdir string, hashes []string) (map[string]string, error) {
	out := make(map[string]string, len(hashes))
	for _, hash := range hashes {
		// verify-commit writes the gpg status on standard error and fails for each signature that is not good.
		result, err := ExecGit(workdir, []string{"verify-commit", "--raw", hash})
		var gitErr *GitError
		status := ""
		switch {
		case err == nil:
			status = result.Stderr
		case errors.As(err, &gitErr):
			status = gitErr.Stderr
		default:
			return nil, fmt.Errorf("verify commit %s: %w", hash, err)
		}
		for _, line := range strings.Split(status, "\n") {
			if fields := strings.Fields(line); len(fields) == 3 && fields[0] == "[GNUPG:]" && fields[1] == "NO_PUBKEY" {
				out[hash] = fields[2]
				if len(hash) >= 12 {
					out[hash[:12]] = fields[2]
				}
			}
		}
	}
	return out, nil
}

// Init initializes a new git repository in the given directory.
func Init(workdir string, initialBranch string) error {
	args := []string{"init"}
	if initialBranch != "" {
		args = append(args, "-b", initialBranch)
	}
	_, err := ExecGit(workdir, args)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrGitInit, err)
	}
	return nil
}

type GetCommitsOptions struct {
	Branch      string
	Limit       int
	Skip        int // the count of commits of the walk to pass before the first one that is read
	Since       *time.Time
	Until       *time.Time
	All         bool
	StateRefs   bool // with All, the walk also reads the refs under refs/gitmsg/
	IncludeRefs []string
	// Exclude drops each hash and its ancestors from the walk (git log ^<hash>),
	// skipping hashes the repository no longer has.
	Exclude []string
	// Hashes reads these commits with no walk; Branch, All and IncludeRefs are then ignored.
	Hashes []string
}

// GetCommits retrieves commits from the repository with filtering options; a failed git log gives no commit and no error.
func GetCommits(workdir string, opts *GetCommitsOptions) ([]Commit, error) {
	commits, _, err := ReadCommits(workdir, opts)
	if err != nil {
		slog.Debug("get commits", "error", err, "workdir", workdir)
		return []Commit{}, nil
	}
	return commits, nil
}

// ReadCommits reads commits as GetCommits does, and returns the count of records that git gave, a record that does not parse included, and the error of git.
func ReadCommits(workdir string, opts *GetCommitsOptions) ([]Commit, int, error) {
	if opts == nil {
		opts = &GetCommitsOptions{}
	}

	args := []string{"log"}

	if len(opts.Hashes) > 0 {
		args = append(args, "--no-walk")
		args = append(args, opts.Hashes...)
	} else if opts.All {
		// Exclude tags so a commit's `%S` source ref resolves to the branch that
		// reaches it, not whichever tag git happens to scan first. Otherwise
		// every ancestor of a tag gets attributed to `refs/tags/X` and stored
		// with branch="tags/X" instead of "main", duplicating commits on the
		// timeline once the same hash later resyncs under a branch.
		args = append(args, allRefs(opts.StateRefs)...)
	} else {
		branch := opts.Branch
		if branch == "" {
			branch = "HEAD"
		}
		_, err := ExecGit(workdir, []string{"rev-parse", "--verify", "--quiet", branch})
		if err == nil {
			args = append(args, branch)
		}
		if len(opts.IncludeRefs) > 0 {
			args = append(args, opts.IncludeRefs...)
		}
		if len(args) == 1 {
			return []Commit{}, 0, nil
		}
	}

	if len(opts.Exclude) > 0 {
		// --ignore-missing keeps the walk alive when an excluded tip was gc'd away.
		args = append(args, "--ignore-missing")
		for _, h := range opts.Exclude {
			args = append(args, "^"+h)
		}
	}
	if opts.Limit > 0 {
		args = append(args, fmt.Sprintf("--max-count=%d", opts.Limit))
	}
	if opts.Skip > 0 {
		args = append(args, fmt.Sprintf("--skip=%d", opts.Skip))
	}
	args = append(args,
		"--format="+commitFormat,
		"--abbrev=12",
		"--no-merges",
		"--date=iso-strict",
	)

	if opts.Since != nil {
		// A full timestamp: git reads a bare date at the current clock time, which drops commits made earlier today.
		args = append(args, fmt.Sprintf("--since=%s", opts.Since.Format(time.RFC3339)))
	}
	if opts.Until != nil {
		// Until names the last day of the window; git includes the commit at the second it gets.
		until := opts.Until.Add(24*time.Hour - time.Second).UTC()
		args = append(args, fmt.Sprintf("--until=%s", until.Format(time.RFC3339)))
	}

	timeout := gitTimeout
	if opts.Limit == 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, err := ExecGitContext(ctx, workdir, args)
	if err != nil {
		return []Commit{}, 0, err
	}
	records := 0
	for _, record := range commitRecords(result.Stdout) {
		if strings.TrimSpace(record) != "" {
			records++
		}
	}
	return parseCommits(result.Stdout), records, nil
}

// parseCommits reads the output of commitFormat; the message is between the fourth and the last unit separator, so a separator in the message stays in it.
func parseCommits(out string) []Commit {
	entries := commitRecords(out)
	commits := make([]Commit, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, unitSep, 5)
		if len(parts) < 5 {
			continue
		}
		last := strings.LastIndex(parts[4], unitSep)
		if last < 0 {
			continue
		}
		timestamp, err := time.Parse(time.RFC3339, strings.TrimSpace(parts[1]))
		if err != nil {
			slog.Debug("parse commit timestamp", "error", err, "hash", strings.TrimSpace(parts[0]))
		}
		commits = append(commits, Commit{
			Hash:      strings.TrimSpace(parts[0]),
			Timestamp: timestamp,
			Author:    strings.TrimSpace(parts[2]),
			Email:     strings.TrimSpace(parts[3]),
			Message:   parts[4][:last],
			Refname:   strings.TrimSpace(parts[4][last+1:]),
		})
	}
	return commits
}

// commitRecords splits the output of the commit format into one text for each commit; a record separator in a message stays in the message.
func commitRecords(out string) []string {
	var records []string
	for _, part := range strings.Split(out, recordSep) {
		if len(records) > 0 && !startsRecord(part) {
			records[len(records)-1] += recordSep + part
			continue
		}
		records = append(records, part)
	}
	return records
}

// startsRecord reports whether a text starts with a hash of 12 or more lowercase hex characters and a unit separator, as a record of the commit format does.
func startsRecord(text string) bool {
	end := strings.Index(text, unitSep)
	if end < 12 {
		return false
	}
	return strings.Trim(text[:end], "0123456789abcdef") == ""
}

// CreateCommit creates a new commit and returns its hash.
func CreateCommit(workdir string, opts CommitOptions) (string, error) {
	if opts.Parent != "" {
		hash, err := CommitTree(workdir, TreeCommit{Tree: emptyTree, Parents: []string{opts.Parent}, Message: opts.Message, Signing: Unsigned})
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrGitCommit, err)
		}
		return hash, nil
	}

	result, err := ExecGit(workdir, []string{"status", "--porcelain"})
	if err != nil {
		return "", err
	}

	if !opts.AllowEmpty && result.Stdout == "" {
		return "", ErrNoChanges
	}

	_, err = ExecGit(workdir, []string{"add", "-A"})
	if err != nil {
		return "", err
	}

	args := []string{"commit", "-m", opts.Message}
	if opts.AllowEmpty {
		args = append(args, "--allow-empty")
	}

	_, err = ExecGit(workdir, args)
	if err != nil {
		return "", err
	}

	hash, err := execGitSimple(workdir, []string{"rev-parse", "--short=12", "HEAD"})
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(hash), nil
}

// CreateCommitOnBranch commits a message onto a branch, carrying the tree of the branch tip, and returns the first 12 characters of the hash.
func CreateCommitOnBranch(workdir string, c BranchCommit) (string, error) {
	branchRef := "refs/heads/" + c.Branch
	commit := TreeCommit{Tree: emptyTree, Message: c.Message, AuthorTime: c.AuthorTime, Signing: c.Signing}
	refError := "create branch reference"
	// One rev-parse gives the tip and its tree; a branch with no tip starts from the empty tree.
	if result, err := ExecGit(workdir, []string{"rev-parse", "--revs-only", branchRef, branchRef + "^{tree}", "--"}); err == nil && result.Stdout != "" {
		lines := strings.Fields(result.Stdout)
		if len(lines) != 2 {
			return "", fmt.Errorf("%w: read the branch tree", ErrGitCommit)
		}
		// The message replaces the commit, never the files: a code branch keeps its tree.
		commit.Tree, commit.Parents = lines[1], []string{lines[0]}
		refError = "update branch reference"
	}
	commitHash, err := CommitTree(workdir, commit)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrGitCommit, err)
	}
	if _, err := ExecGit(workdir, []string{"update-ref", branchRef, commitHash}); err != nil {
		return "", fmt.Errorf("%w: %s", ErrGitCommit, refError)
	}
	return shortHash(commitHash), nil
}

// shortHash returns the first 12 characters of a commit hash, or the hash when it is shorter.
func shortHash(hash string) string {
	if len(hash) >= 12 {
		return hash[:12]
	}
	return hash
}

// ReadRef reads the value of a git reference.
func ReadRef(workdir, ref string) (string, error) {
	return execGitSimple(workdir, []string{"rev-parse", "--short=12", ref})
}

// WriteRef updates a git reference to point to a value.
func WriteRef(workdir, ref, value string) error {
	_, err := ExecGit(workdir, []string{"update-ref", ref, value})
	return err
}

// WriteRefFrom points ref at value only while ref still points at old; an empty old requires an absent ref.
func WriteRefFrom(workdir, ref, value, old string) error {
	_, err := ExecGit(workdir, []string{"update-ref", ref, value, old})
	return err
}

// CreateBranch creates a branch at start; a start that is a remote-tracking branch also sets the upstream of the branch.
func CreateBranch(workdir, branch, start string) error {
	_, err := ExecGit(workdir, []string{"branch", branch, start})
	return err
}

// FastForward moves the checked-out branch, the index and the work tree to rev; a branch that cannot fast-forward is an error.
func FastForward(workdir, rev string) error {
	_, err := ExecGit(workdir, []string{"merge", "--ff-only", rev})
	return err
}

// IsAncestor reports whether ancestor is an ancestor of descendant; each failure of git, also a missing object, gives false.
func IsAncestor(workdir, ancestor, descendant string) bool {
	_, err := ExecGit(workdir, []string{"merge-base", "--is-ancestor", ancestor, descendant})
	return err == nil
}

// GetCurrentBranch returns the name of the current branch.
func GetCurrentBranch(workdir string) (string, error) {
	return execGitSimple(workdir, []string{"rev-parse", "--abbrev-ref", "HEAD"})
}

// BranchRef returns the full ref of a local branch when it exists, else the name as given, because a short name that a tag also has reads the tag.
func BranchRef(workdir, branch string) string {
	if strings.HasPrefix(branch, "refs/") {
		return branch
	}
	ref := "refs/heads/" + branch
	if _, err := ExecGit(workdir, []string{"rev-parse", "--verify", "--quiet", ref}); err != nil {
		return branch
	}
	return ref
}

// CheckedOutBranch returns the name of the checked-out branch from its full ref, or "" for a detached head.
func CheckedOutBranch(workdir string) string {
	ref, err := execGitSimple(workdir, []string{"symbolic-ref", "-q", "HEAD"})
	name, ok := strings.CutPrefix(ref, "refs/heads/")
	if err != nil || !ok {
		return ""
	}
	return name
}

// GetCommit retrieves a single commit by its hash.
func GetCommit(workdir, hash string) (*Commit, error) {
	commits, err := GetCommits(workdir, &GetCommitsOptions{
		Branch: hash,
		Limit:  1,
	})
	if err != nil {
		return nil, err
	}
	if len(commits) == 0 {
		return nil, nil
	}
	return &commits[0], nil
}

// GetUnpushedCommits returns hashes of commits not yet pushed to the push remote.
func GetUnpushedCommits(workdir, branch string) (map[string]struct{}, error) {
	hashes, _, err := UnpushedOfBranches(workdir, []string{branch})
	if err != nil {
		slog.Debug("unpushed of a branch", "error", err, "branch", branch)
		return map[string]struct{}{}, nil
	}
	return hashes, nil
}

// UnpushedOfBranches returns the 12-character commits that the branches reach and their tracking refs on the push remote do not, with each branch that has both, in two git processes after those of PushRemote for each count of branches.
func UnpushedOfBranches(workdir string, branches []string) (map[string]struct{}, map[string]bool, error) {
	hashes, read := map[string]struct{}{}, map[string]bool{}
	if len(branches) == 0 {
		return hashes, read, nil
	}
	remote := PushRemote(workdir)
	args := []string{"for-each-ref", "--format=%(refname)"}
	for _, branch := range branches {
		args = append(args, "refs/heads/"+branch, "refs/remotes/"+remote+"/"+branch)
	}
	result, err := ExecGit(workdir, args)
	if err != nil {
		return hashes, read, err
	}
	refs := map[string]bool{}
	for _, ref := range splitNonEmpty(result.Stdout) {
		refs[ref] = true
	}
	include, exclude := []string{"rev-list", "--abbrev-commit", "--abbrev=12"}, []string{"--not"}
	for _, branch := range branches {
		local, tracking := "refs/heads/"+branch, "refs/remotes/"+remote+"/"+branch
		if read[branch] || !refs[local] || !refs[tracking] {
			continue
		}
		read[branch] = true
		include, exclude = append(include, local), append(exclude, tracking)
	}
	if len(read) == 0 {
		return hashes, read, nil
	}
	result, err = ExecGit(workdir, append(include, exclude...))
	if err != nil {
		return hashes, read, err
	}
	for _, h := range splitNonEmpty(result.Stdout) {
		hashes[h] = struct{}{}
	}
	return hashes, read, nil
}

// UnpushedOnBranch returns hashes of commits reachable from the local branch
// that are not present on any branch of remote ("" resolves via PushRemote).
// Unlike GetUnpushedCommits, it also counts a never-pushed branch (one with no
// <remote>/<branch> tracking ref) so a PR head that has never reached the
// remote is still detected. A branch that doesn't exist locally yields an
// empty set (rev-list errors).
func UnpushedOnBranch(workdir, branch, remote string) (map[string]struct{}, error) {
	if remote == "" {
		remote = PushRemote(workdir)
	}
	result, err := ExecGit(workdir, []string{"rev-list", "--abbrev-commit", "--abbrev=12", BranchRef(workdir, branch), "--not", "--remotes=" + remote + "/*"})
	if err != nil {
		slog.Debug("rev-list unpushed-on-branch", "error", err, "branch", branch)
		return map[string]struct{}{}, nil
	}
	hashes := make(map[string]struct{})
	for _, h := range strings.Split(result.Stdout, "\n") {
		h = strings.TrimSpace(h)
		if h != "" {
			hashes[h] = struct{}{}
		}
	}
	return hashes, nil
}

// GetAllUnpushedCommits returns hashes of every local commit the push remote
// doesn't have, across all local branches and tags. Used by views that aggregate
// items spanning multiple branches (e.g. timeline mixing gitmsg/* items with
// feature-branch commits).
func GetAllUnpushedCommits(workdir string) (map[string]struct{}, error) {
	result, err := ExecGit(workdir, []string{
		"rev-list", "--abbrev-commit", "--abbrev=12",
		"--branches", "--tags", "--not", "--remotes=" + PushRemote(workdir) + "/*",
	})
	if err != nil {
		slog.Debug("rev-list all unpushed", "error", err)
		return map[string]struct{}{}, nil
	}
	hashes := make(map[string]struct{})
	for _, h := range strings.Split(result.Stdout, "\n") {
		h = strings.TrimSpace(h)
		if h != "" {
			hashes[h] = struct{}{}
		}
	}
	return hashes, nil
}

// GetCommitHashes returns the non-merge commits that refs reach and exclude does not, newest first, up to limit when it is set.
func GetCommitHashes(workdir string, refs, exclude []string, limit int) ([]string, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	args := []string{"rev-list", "--no-merges", "--abbrev-commit", "--abbrev=12"}
	if limit > 0 {
		args = append(args, fmt.Sprintf("--max-count=%d", limit))
	}
	args = append(args, refs...)
	for _, ref := range exclude {
		args = append(args, "^"+ref)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	result, err := ExecGitContext(ctx, workdir, args)
	if err != nil {
		return nil, fmt.Errorf("rev-list: %w", err)
	}
	return strings.Fields(result.Stdout), nil
}

// MergeCommits returns the full hash of each merge commit that refs/heads/ and refs/remotes/origin/ reach.
func MergeCommits(workdir string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	result, err := ExecGitContext(ctx, workdir, []string{"rev-list", "--merges", "--branches", "--remotes=origin"})
	if err != nil {
		return nil, fmt.Errorf("rev-list merges: %w", err)
	}
	return strings.Fields(result.Stdout), nil
}

// BranchCommitHashes returns the 12-character hash of each commit that refs/heads/<branch> or refs/remotes/origin/<branch> reaches, with one git process; a branch that neither ref has gives an empty set.
func BranchCommitHashes(workdir, branch string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	result, err := ExecGitContext(ctx, workdir, []string{"rev-list", "--ignore-missing", "refs/heads/" + branch, "refs/remotes/origin/" + branch})
	if err != nil {
		return nil, fmt.Errorf("rev-list %s: %w", branch, err)
	}
	hashes := make(map[string]bool)
	for _, h := range strings.Fields(result.Stdout) {
		if len(h) >= 12 {
			hashes[h[:12]] = true
		}
	}
	return hashes, nil
}

// GetCommitGraph returns each commit that refs reach and exclude does not, newest first, as its full hash, its abbreviated hash and its parents; the revisions go through stdin.
func GetCommitGraph(workdir string, refs, exclude []string) ([][]string, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	var revs strings.Builder
	for _, ref := range refs {
		revs.WriteString(ref + "\n")
	}
	for _, ref := range exclude {
		revs.WriteString("^" + ref + "\n")
	}
	out, err := execGitWithStdin(workdir, []string{"log", "--format=%H %h %P", "--abbrev=12", "--stdin"}, revs.String())
	if err != nil {
		return nil, fmt.Errorf("log graph: %w", err)
	}
	lines := strings.Split(out, "\n")
	graph := make([][]string, 0, len(lines))
	for _, line := range lines {
		if fields := strings.Fields(line); len(fields) >= 2 {
			graph = append(graph, fields)
		}
	}
	return graph, nil
}

// allRefs returns the refs of the All walk: each ref but HEAD, a remote HEAD and a tag, and a state ref under refs/gitmsg/ only with stateRefs.
func allRefs(stateRefs bool) []string {
	var args []string
	if !stateRefs {
		args = append(args, "--exclude=refs/gitmsg/*")
	}
	return append(args, "--exclude=HEAD", "--exclude=refs/remotes/*/HEAD", "--exclude=refs/tags/*", "--all")
}

// GetAllCommitHashes returns the hash of each commit that the All walk of GetCommits reads: no merge commit, and no commit that only a tag or a state ref reaches.
func GetAllCommitHashes(workdir string) (map[string]bool, error) {
	result, err := ExecGit(workdir, append([]string{"rev-list", "--abbrev-commit", "--abbrev=12", "--no-merges"}, allRefs(false)...))
	if err != nil {
		return nil, fmt.Errorf("rev-list all: %w", err)
	}
	hashes := make(map[string]bool)
	for _, h := range strings.Split(result.Stdout, "\n") {
		h = strings.TrimSpace(h)
		if h != "" {
			hashes[h] = true
		}
	}
	return hashes, nil
}

// GetCommitSources returns the ref that the All walk of GetCommits gives each commit, by its 12-character hash.
func GetCommitSources(workdir string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	result, err := ExecGitContext(ctx, workdir, append([]string{"log", "--source", "--abbrev=12", "--format=%h %S", "--no-merges"}, allRefs(false)...))
	if err != nil {
		return nil, fmt.Errorf("log sources: %w", err)
	}
	sources := make(map[string]string)
	for _, line := range strings.Split(result.Stdout, "\n") {
		if hash, ref, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			sources[hash] = ref
		}
	}
	return sources, nil
}

// GetMergeBase returns the best common ancestor between two branches.
func GetMergeBase(workdir, base, head string) (string, error) {
	out, err := execGitSimple(workdir, []string{"merge-base", base, head})
	if err != nil {
		return "", fmt.Errorf("merge-base %s %s: %w", base, head, err)
	}
	return strings.TrimSpace(out), nil
}

// MergeBranches merges the head branch into the base branch via plumbing
// commands (merge-tree, CommitTree, update-ref). Never invokes
// `git merge`, so the user's working tree is not touched even when they
// happen to be checked out on the base branch — consistent with
// SquashMerge / RebaseMerge / ForceMerge.
func MergeBranches(workdir, base, head string, signing Signing) (string, error) {
	return MergeBranchesNamed(workdir, base, head, head, signing)
}

// MergeBranchesNamed is MergeBranches with headName for the head branch in the merge commit subject and in the conflict error.
func MergeBranchesNamed(workdir, base, head, headName string, signing Signing) (string, error) {
	if IsAncestor(workdir, "refs/heads/"+base, "refs/heads/"+head) {
		headHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + head})
		if err != nil {
			return "", fmt.Errorf("resolve head branch: %w", err)
		}
		headHash = strings.TrimSpace(headHash)
		_, err = ExecGit(workdir, []string{"update-ref", "refs/heads/" + base, headHash})
		if err != nil {
			return "", fmt.Errorf("fast-forward %s: %w", base, err)
		}
		return headHash, nil
	}

	// Non-fast-forward: 3-way merge via plumbing
	treeResult, err := ExecGit(workdir, []string{"merge-tree", "--write-tree", "refs/heads/" + base, "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("merge conflicts between %s and %s", base, headName)
	}
	tree := strings.TrimSpace(treeResult.Stdout)

	baseHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + base})
	if err != nil {
		return "", fmt.Errorf("resolve base branch: %w", err)
	}
	headHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("resolve head branch: %w", err)
	}

	msg := fmt.Sprintf("Merge branch '%s' into %s", headName, base)
	hash, err := CommitTree(workdir, TreeCommit{Tree: tree, Parents: []string{strings.TrimSpace(baseHash), strings.TrimSpace(headHash)}, Message: msg, Signing: signing})
	if err != nil {
		return "", fmt.Errorf("create merge commit: %w", err)
	}

	_, err = ExecGit(workdir, []string{"update-ref", "refs/heads/" + base, hash})
	if err != nil {
		return "", fmt.Errorf("update %s ref: %w", base, err)
	}
	return hash, nil
}

// ListLocalBranches returns local branch names sorted by most recent commit, excluding gitmsg internal branches.
func ListLocalBranches(workdir string) ([]string, error) {
	result, err := ExecGit(workdir, []string{"for-each-ref", "--format=%(refname:short)", "--sort=-committerdate", "refs/heads/"})
	if err != nil {
		return nil, fmt.Errorf("list local branches: %w", err)
	}
	if result.Stdout == "" {
		return nil, nil
	}
	lines := strings.Split(result.Stdout, "\n")
	branches := make([]string, 0, len(lines))
	for _, line := range lines {
		name := strings.TrimSpace(line)
		if name == "" || strings.HasPrefix(name, "gitmsg/") {
			continue
		}
		branches = append(branches, name)
	}
	return branches, nil
}

// ListRefs returns all refs in a gitmsg namespace.
func ListRefs(workdir, namespace string) ([]string, error) {
	cleanNamespace := strings.TrimPrefix(namespace, "refs/gitmsg/")
	pattern := "refs/gitmsg/"
	if cleanNamespace != "" {
		pattern = "refs/gitmsg/" + cleanNamespace
	}

	result, err := ExecGit(workdir, []string{"for-each-ref", "--format=%(refname)", pattern})
	if err != nil {
		slog.Debug("list refs", "error", err, "pattern", pattern)
		return []string{}, nil
	}

	if result.Stdout == "" {
		return []string{}, nil
	}

	var refs []string
	for _, ref := range strings.Split(result.Stdout, "\n") {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			refs = append(refs, strings.TrimPrefix(ref, "refs/gitmsg/"))
		}
	}
	return refs, nil
}

// ValidatePushPreconditions checks if push is safe to perform.
func ValidatePushPreconditions(workdir, remoteName, branch string) error {
	if remoteName == "" {
		remoteName = "origin"
	}

	_, err := ExecGit(workdir, []string{"symbolic-ref", "-q", "HEAD"})
	if err != nil {
		return ErrDetachedHead
	}

	result, err := ExecGit(workdir, []string{"remote"})
	if err != nil {
		return fmt.Errorf("%w: list remotes", ErrGitRemote)
	}

	remotes := strings.Split(result.Stdout, "\n")
	found := false
	for _, r := range remotes {
		if strings.TrimSpace(r) == remoteName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("%w: no '%s' remote configured", ErrGitRemote, remoteName)
	}

	_, err = ExecGit(workdir, []string{"rev-parse", "--verify", "--quiet", "refs/heads/" + branch})
	if err != nil {
		return fmt.Errorf("%w: branch '%s' does not exist locally", ErrBranch, branch)
	}

	originBranchRef := remoteName + "/" + branch
	_, err = ExecGit(workdir, []string{"rev-parse", "--verify", "--quiet", originBranchRef})
	if err == nil {
		result, err := ExecGit(workdir, []string{"rev-list", "--left-right", "--count", originBranchRef + "..." + branch})
		if err == nil && result.Stdout != "" {
			parts := strings.Split(result.Stdout, "\t")
			if len(parts) == 2 {
				var behind, ahead int
				if _, err := fmt.Sscanf(parts[0], "%d", &behind); err != nil {
					slog.Debug("parse behind count", "error", err, "value", parts[0])
				}
				if _, err := fmt.Sscanf(parts[1], "%d", &ahead); err != nil {
					slog.Debug("parse ahead count", "error", err, "value", parts[1])
				}
				if behind > 0 && ahead > 0 {
					return fmt.Errorf("%w: '%s' is %d ahead and %d behind %s",
						ErrDiverged, branch, ahead, behind, remoteName)
				}
			}
		}
	}

	return nil
}

// GetCommitMessage returns the full message of a commit.
func GetCommitMessage(workdir, hash string) (string, error) {
	return execGitSimple(workdir, []string{"log", "-1", "--format=%B", hash})
}

// GetCommitRange retrieves commits in the range base..head.
// Uses --first-parent to exclude upstream commits brought in via merges
// (e.g., when a fork merged upstream master into their PR branch).
func GetCommitRange(workdir, base, head string) ([]Commit, error) {
	args := []string{
		"log",
		base + ".." + head,
		"--format=" + commitFormat,
		"--abbrev=12",
		"--no-merges",
		"--first-parent",
		"--date=iso-strict",
	}
	result, err := ExecGit(workdir, args)
	if err != nil {
		slog.Debug("get commit range", "error", err, "base", base, "head", head)
		return []Commit{}, nil
	}
	return parseCommits(result.Stdout), nil
}

// DeleteRef removes a git reference.
func DeleteRef(workdir, ref string) error {
	_, err := ExecGit(workdir, []string{"update-ref", "-d", ref})
	return err
}

// CreateCommitTree writes an unsigned commit of the empty tree with the message and the parent, when it is set, and returns its full hash.
func CreateCommitTree(workdir, message, parent string) (string, error) {
	commit := TreeCommit{Tree: emptyTree, Message: message, Signing: Unsigned}
	if parent != "" {
		commit.Parents = []string{parent}
	}
	return CommitTree(workdir, commit)
}

// BranchExists checks if a branch exists in the repository.
func BranchExists(workdir, branch string) bool {
	_, err := ExecGit(workdir, []string{"rev-parse", "--verify", "refs/heads/" + branch})
	return err == nil
}

// CommitExists reports whether a commit object is present in the repository.
func CommitExists(workdir, rev string) bool {
	if rev == "" {
		return false
	}
	_, err := ExecGit(workdir, []string{"cat-file", "-e", rev + "^{commit}"})
	return err == nil
}

// KnownDefaultBranch gives the default branch among the names: the origin HEAD target when the names hold it, then main, then master, else empty.
func KnownDefaultBranch(names []string, originHead string) string {
	for _, name := range []string{originHead, "main", "master"} {
		if name != "" && slices.Contains(names, name) {
			return name
		}
	}
	return ""
}

// DefaultBranch returns the known default branch among the local branches, never the checked-out one; an origin HEAD that names a gitmsg/* branch does not count.
func DefaultBranch(workdir string) (string, error) {
	result, err := ExecGit(workdir, []string{"for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads/"})
	if err != nil {
		return "", fmt.Errorf("list local branches: %w", err)
	}
	originHead := ""
	if out, err := execGitSimple(workdir, []string{"symbolic-ref", "--short", "refs/remotes/origin/HEAD"}); err == nil {
		originHead = strings.TrimPrefix(strings.TrimSpace(out), "origin/")
	}
	if strings.HasPrefix(originHead, "gitmsg/") {
		originHead = ""
	}
	return KnownDefaultBranch(splitNonEmpty(result.Stdout), originHead), nil
}

// CommitFiles creates a commit with real file content on a ref.
func CommitFiles(workdir, ref, message string, files map[string][]byte) (string, error) {
	var mktreeInput strings.Builder
	for name, data := range files {
		blobHash, err := execGitWithStdin(workdir, []string{"hash-object", "-w", "--stdin"}, string(data))
		if err != nil {
			return "", fmt.Errorf("hash-object %s: %w", name, err)
		}
		fmt.Fprintf(&mktreeInput, "100644 blob %s\t%s\n", blobHash, name)
	}
	treeHash, err := execGitWithStdin(workdir, []string{"mktree"}, mktreeInput.String())
	if err != nil {
		return "", fmt.Errorf("mktree: %w", err)
	}
	commit := TreeCommit{Tree: treeHash, Message: message, Signing: Unsigned}
	parentHash, err := execGitSimple(workdir, []string{"rev-parse", "--verify", ref})
	if err == nil && parentHash != "" {
		commit.Parents = []string{strings.TrimSpace(parentHash)}
	}
	commitHash, err := CommitTree(workdir, commit)
	if err != nil {
		return "", fmt.Errorf("commit-tree: %w", err)
	}
	if _, err := ExecGit(workdir, []string{"update-ref", ref, commitHash}); err != nil {
		return "", fmt.Errorf("update-ref %s: %w", ref, err)
	}
	return shortHash(commitHash), nil
}

// RangeDiff runs git range-diff between two commit ranges. Handles the
// degenerate case where one range is empty (BaseTip == HeadTip — common for
// PRs created against a branch that hadn't diverged yet) by synthesizing
// range-diff-format output: `git range-diff A..A B..C` is rejected by git
// itself with "fatal: need two commit ranges", but downstream consumers
// (interdiff view, PatchesEqual) need a coherent answer.
func RangeDiff(workdir, oldBase, oldHead, newBase, newHead string) (string, error) {
	oldEmpty := oldBase == oldHead
	newEmpty := newBase == newHead
	if oldEmpty && newEmpty {
		return "", nil
	}
	if oldEmpty || newEmpty {
		return synthesizeRangeDiff(workdir, oldBase, oldHead, newBase, newHead)
	}
	result, err := ExecGit(workdir, []string{"range-diff", oldBase + ".." + oldHead, newBase + ".." + newHead})
	if err != nil {
		return "", fmt.Errorf("range-diff: %w", err)
	}
	return result.Stdout, nil
}

// synthesizeRangeDiff produces range-diff-style output when one side of the
// comparison has no commits. Each commit on the non-empty side is rendered
// as `N: -------- > N: <sha> <subject>` (added) or `N: <sha> ... < N: --------`
// (removed), followed by its indented patch — matching the format `git
// range-diff` uses and the interdiff renderer expects.
func synthesizeRangeDiff(workdir, oldBase, oldHead, newBase, newHead string) (string, error) {
	var (
		fullRange string
		addedSide bool // true → commits go on the right (>); false → left (<)
	)
	if oldBase == oldHead {
		fullRange = newBase + ".." + newHead
		addedSide = true
	} else {
		fullRange = oldBase + ".." + oldHead
		addedSide = false
	}
	logRes, err := ExecGit(workdir, []string{"log", "--reverse", "--pretty=format:%h %s", fullRange})
	if err != nil {
		return "", fmt.Errorf("range-diff log: %w", err)
	}
	logOut := strings.TrimSpace(logRes.Stdout)
	if logOut == "" {
		return "", nil
	}
	var out strings.Builder
	for i, line := range strings.Split(logOut, "\n") {
		if line == "" {
			continue
		}
		sha, subj, _ := strings.Cut(line, " ")
		n := i + 1
		if addedSide {
			fmt.Fprintf(&out, "%d:  -------- > %d:  %s %s\n", n, n, sha, subj)
		} else {
			fmt.Fprintf(&out, "%d:  %s %s < %d:  --------\n", n, sha, subj, n)
		}
		diffRes, err := ExecGit(workdir, []string{"show", "--no-color", "--format=", sha})
		if err != nil {
			continue
		}
		for _, dl := range strings.Split(strings.TrimRight(diffRes.Stdout, "\n"), "\n") {
			out.WriteString("    ")
			out.WriteString(dl)
			out.WriteByte('\n')
		}
	}
	return out.String(), nil
}

// PatchesEqual uses range-diff to check if two patch series have identical content.
// Returns true if the patches are the same (e.g. pure rebase), false if code changed.
// Falls back to false (assume changed) if comparison fails.
func PatchesEqual(workdir, base1, head1, base2, head2 string) (bool, error) {
	output, err := RangeDiff(workdir, base1, head1, base2, head2)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(output) == "" {
		return true, nil
	}
	for _, line := range strings.Split(output, "\n") {
		if len(line) == 0 || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) >= 3 {
			op := parts[2]
			if op == "!" || op == "<" || op == ">" {
				return false, nil
			}
		}
	}
	return true, nil
}

// SquashMerge squashes all head commits into one commit on base.
func SquashMerge(workdir, base, head, message string, signing Signing) (string, error) {
	treeResult, err := ExecGit(workdir, []string{"merge-tree", "--write-tree", "refs/heads/" + base, "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("merge conflicts between %s and %s", base, head)
	}
	tree := strings.TrimSpace(treeResult.Stdout)
	baseHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + base})
	if err != nil {
		return "", fmt.Errorf("resolve base branch: %w", err)
	}
	hash, err := CommitTree(workdir, TreeCommit{Tree: tree, Parents: []string{strings.TrimSpace(baseHash)}, Message: message, Signing: signing})
	if err != nil {
		return "", fmt.Errorf("create squash commit: %w", err)
	}
	_, err = ExecGit(workdir, []string{"update-ref", "refs/heads/" + base, hash})
	if err != nil {
		return "", fmt.Errorf("update %s ref: %w", base, err)
	}
	return hash, nil
}

// RebaseMerge replays head commits onto base, then fast-forwards base.
func RebaseMerge(workdir, base, head string, signing Signing) (string, error) {
	ancestor, err := GetMergeBase(workdir, "refs/heads/"+base, "refs/heads/"+head)
	if err != nil {
		return "", fmt.Errorf("find merge base: %w", err)
	}
	result, err := ExecGit(workdir, []string{"rev-list", "--reverse", ancestor + ".." + "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("list commits: %w", err)
	}
	commits := splitNonEmpty(result.Stdout)
	if len(commits) == 0 {
		return "", fmt.Errorf("no commits to rebase")
	}
	baseHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + base})
	if err != nil {
		return "", fmt.Errorf("resolve base: %w", err)
	}
	parent := strings.TrimSpace(baseHash)
	for _, commitHash := range commits {
		msg, err := GetCommitMessage(workdir, commitHash)
		if err != nil {
			return "", fmt.Errorf("get commit message %s: %w", commitHash, err)
		}
		treeResult, err := ExecGit(workdir, []string{"merge-tree", "--write-tree", "--merge-base=" + commitHash + "^", parent, commitHash})
		if err != nil {
			return "", fmt.Errorf("merge-tree for commit %s: %w", commitHash, err)
		}
		tree := strings.TrimSpace(treeResult.Stdout)
		parent, err = CommitTree(workdir, TreeCommit{Tree: tree, Parents: []string{parent}, Message: strings.TrimSpace(msg), Signing: signing})
		if err != nil {
			return "", fmt.Errorf("commit-tree for %s: %w", commitHash, err)
		}
	}
	_, err = ExecGit(workdir, []string{"update-ref", "refs/heads/" + base, parent})
	if err != nil {
		return "", fmt.Errorf("update %s ref: %w", base, err)
	}
	return parent, nil
}

// ForceMerge creates a merge commit even when fast-forward is possible.
func ForceMerge(workdir, base, head string, signing Signing) (string, error) {
	treeResult, err := ExecGit(workdir, []string{"merge-tree", "--write-tree", "refs/heads/" + base, "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("merge conflicts between %s and %s", base, head)
	}
	tree := strings.TrimSpace(treeResult.Stdout)
	baseHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + base})
	if err != nil {
		return "", fmt.Errorf("resolve base branch: %w", err)
	}
	headHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("resolve head branch: %w", err)
	}
	msg := fmt.Sprintf("Merge branch '%s' into %s", head, base)
	hash, err := CommitTree(workdir, TreeCommit{Tree: tree, Parents: []string{strings.TrimSpace(baseHash), strings.TrimSpace(headHash)}, Message: msg, Signing: signing})
	if err != nil {
		return "", fmt.Errorf("create merge commit: %w", err)
	}
	_, err = ExecGit(workdir, []string{"update-ref", "refs/heads/" + base, hash})
	if err != nil {
		return "", fmt.Errorf("update %s ref: %w", base, err)
	}
	return hash, nil
}

// RebaseBranch replays head commits onto base, updating head ref (not base).
func RebaseBranch(workdir, base, head string, signing Signing) (string, error) {
	ancestor, err := GetMergeBase(workdir, "refs/heads/"+base, "refs/heads/"+head)
	if err != nil {
		return "", fmt.Errorf("find merge base: %w", err)
	}
	result, err := ExecGit(workdir, []string{"rev-list", "--reverse", ancestor + ".." + "refs/heads/" + head})
	if err != nil {
		return "", fmt.Errorf("list commits: %w", err)
	}
	commits := splitNonEmpty(result.Stdout)
	if len(commits) == 0 {
		return "", fmt.Errorf("no commits to rebase")
	}
	baseHash, err := execGitSimple(workdir, []string{"rev-parse", "refs/heads/" + base})
	if err != nil {
		return "", fmt.Errorf("resolve base: %w", err)
	}
	parent := strings.TrimSpace(baseHash)
	for _, commitHash := range commits {
		msg, err := GetCommitMessage(workdir, commitHash)
		if err != nil {
			return "", fmt.Errorf("get commit message %s: %w", commitHash, err)
		}
		treeResult, err := ExecGit(workdir, []string{"merge-tree", "--write-tree", "--merge-base=" + commitHash + "^", parent, commitHash})
		if err != nil {
			return "", fmt.Errorf("merge-tree for commit %s: %w", commitHash, err)
		}
		tree := strings.TrimSpace(treeResult.Stdout)
		parent, err = CommitTree(workdir, TreeCommit{Tree: tree, Parents: []string{parent}, Message: strings.TrimSpace(msg), Signing: signing})
		if err != nil {
			return "", fmt.Errorf("commit-tree for %s: %w", commitHash, err)
		}
	}
	_, err = ExecGit(workdir, []string{"update-ref", "refs/heads/" + head, parent})
	if err != nil {
		return "", fmt.Errorf("update %s ref: %w", head, err)
	}
	return parent, nil
}

// GetBehindCount returns the number of commits head is behind base.
func GetBehindCount(workdir, base, head string) (int, error) {
	out, err := execGitSimple(workdir, []string{"rev-list", "--count", head + ".." + base})
	if err != nil {
		return 0, fmt.Errorf("rev-list count: %w", err)
	}
	var count int
	if _, err := fmt.Sscanf(strings.TrimSpace(out), "%d", &count); err != nil {
		slog.Debug("parse behind count", "error", err, "output", out)
	}
	return count, nil
}

// splitNonEmpty splits text into lines, dropping the blank ones.
func splitNonEmpty(s string) []string {
	var result []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}

// GetAuthorIdentity returns the configured git user name and email.
func GetAuthorIdentity(workdir string) (name, email string, err error) {
	n, err := execGitSimple(workdir, []string{"config", "user.name"})
	if err != nil {
		return "", "", fmt.Errorf("get user.name: %w", err)
	}
	e, err := execGitSimple(workdir, []string{"config", "user.email"})
	if err != nil {
		return "", "", fmt.Errorf("get user.email: %w", err)
	}
	return strings.TrimSpace(n), strings.TrimSpace(e), nil
}

// FastImportCommits creates empty-tree commits on a branch via git fast-import, commit i with the author time authorTimes[i] and the committer time of the clock, and returns the 12-char short hash of each.
func FastImportCommits(workdir, branch string, messages []string, authorTimes []time.Time) ([]string, error) {
	if len(messages) == 0 {
		return nil, nil
	}
	if len(authorTimes) != len(messages) {
		return nil, fmt.Errorf("fast-import: %d author times for %d messages", len(authorTimes), len(messages))
	}
	name, email, err := GetAuthorIdentity(workdir)
	if err != nil {
		return nil, fmt.Errorf("get author identity: %w", err)
	}
	branchRef := "refs/heads/" + branch
	var branchTip string
	result, err := ExecGit(workdir, []string{"rev-parse", "--verify", "--quiet", branchRef})
	if err == nil && result.Stdout != "" {
		branchTip = strings.TrimSpace(result.Stdout)
	}
	now := time.Now().Unix()
	var stream strings.Builder
	for i, msg := range messages {
		fmt.Fprintf(&stream, "commit %s\n", branchRef)
		fmt.Fprintf(&stream, "mark :%d\n", i+1)
		fmt.Fprintf(&stream, "author %s <%s> %d +0000\n", name, email, authorTimes[i].Unix())
		fmt.Fprintf(&stream, "committer %s <%s> %d +0000\n", name, email, now)
		fmt.Fprintf(&stream, "data %d\n%s\n", len(msg), msg)
		if i == 0 {
			if branchTip != "" {
				fmt.Fprintf(&stream, "from %s\n", branchTip)
			}
		} else {
			fmt.Fprintf(&stream, "from :%d\n", i)
		}
		stream.WriteString("\n")
	}
	marksFile, err := os.CreateTemp("", "gitmsg-marks-*")
	if err != nil {
		return nil, fmt.Errorf("create marks file: %w", err)
	}
	marksPath := marksFile.Name()
	if err := marksFile.Close(); err != nil {
		slog.Debug("close marks file", "error", err)
	}
	defer func() {
		if err := os.Remove(marksPath); err != nil && !os.IsNotExist(err) {
			slog.Debug("remove marks file", "error", err)
		}
	}()
	_, err = execGitWithStdin(workdir, []string{
		"fast-import", "--force", "--quiet",
		"--export-marks=" + marksPath,
	}, stream.String())
	if err != nil {
		return nil, fmt.Errorf("fast-import: %w", err)
	}
	marksData, err := os.ReadFile(marksPath)
	if err != nil {
		return nil, fmt.Errorf("read marks: %w", err)
	}
	hashes := make([]string, 0, len(messages))
	for _, line := range strings.Split(string(marksData), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " ", 2)
		if len(parts) != 2 {
			continue
		}
		sha := strings.TrimSpace(parts[1])
		if len(sha) >= 12 {
			hashes = append(hashes, sha[:12])
		}
	}
	if len(hashes) != len(messages) {
		return nil, fmt.Errorf("fast-import: expected %d hashes, got %d", len(messages), len(hashes))
	}
	return hashes, nil
}
