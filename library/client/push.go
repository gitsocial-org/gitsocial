// push.go - the push sequence the thin clients run: the data push, then the site rebuild
package client

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"

	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// Options configures a push. Zero value = default behavior (reason-based
// data push + site for s3 remotes).
type Options struct {
	DryRun      bool   // preview only, touch nothing
	NoCode      bool   // skip code branches (default branch + open-PR heads)
	NoSite      bool   // skip the site step (overrides config)
	SiteOnly    bool   // rebuild only the site, no data push; any failure is an error
	AllBranches bool   // send every local branch (refs/heads/*), not just reasoned
	Full        bool   // detach a thin fork relationship: upload everything the bucket lacks
	Force       bool   // force each transfer of the data push, for a remote that is a copy of the workspace
	CacheDir    string // the cache directory of the fork repositories; "" publishes no fork pull request
}

// SiteOutcome is the site step's result in a push. Published is true
// when the site step ran successfully; Skipped names why it didn't run (empty
// when it ran); Err holds a site failure that did NOT fail the data push (the
// data push still succeeded). Error mirrors Err as a string for JSON
// consumers (error itself doesn't serialize).
type SiteOutcome struct {
	Published bool `json:"published"`
	// Complete is false when the site published but a bootstrap still owes work
	// a later pass must finish, so a partial mirror is reported rather than
	// reading as a finished publish.
	Complete bool   `json:"complete"`
	Skipped  string `json:"skipped,omitempty"`
	Error    string `json:"error,omitempty"`
	Err      error  `json:"-"`
	// ForkPulls is the fork pull request area the site step maintains, nil when the forkPullRequests key is off.
	ForkPulls *site.ForkPullArea `json:"forkPullRequests,omitempty"`
}

// Result combines the data-push result with the site outcome and whether the
// remote was empty before this push (the first push to it).
type Result struct {
	Push      *gitmsg.PushResult `json:"push"`
	Site      SiteOutcome        `json:"site"`
	EmptyBoot bool               `json:"emptyBoot"`
	LFSOutcome
}

// LFSOutcome is the LFS step of a push: the objects that the artifact refs name, the count not sent and the cause.
type LFSOutcome struct {
	LFSObjects int    `json:"lfsObjects"`
	LFSUnsent  int    `json:"lfsUnsent"`
	LFSError   string `json:"lfsError,omitempty"`
}

// ResolveRemotes returns the remotes a push targets: the named ones, else the defaults.
func ResolveRemotes(ws gitmsg.Workspace, args []string) ([]string, git.PushResolution) {
	if len(args) > 0 {
		return args, git.PushConfigured
	}
	return git.ResolvePushRemotes(ws.Dir)
}

// AllRemotes returns every configured remote name in alphabetical order, for a push that targets them all.
func AllRemotes(ws gitmsg.Workspace) ([]string, error) {
	remotes, err := git.ListRemotes(ws.Dir)
	if err != nil {
		return nil, fmt.Errorf("list remotes: %w", err)
	}
	names := make([]string, 0, len(remotes))
	for _, r := range remotes {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	return names, nil
}

// Preview returns the offline push preview for one remote.
func Preview(ws gitmsg.Workspace, remote string, opts Options) (*gitmsg.PushPreview, error) {
	codeBranches := resolveCodeBranches(ws, opts.NoCode, remote)
	return gitmsg.GetPushPreview(ws.Dir, codeBranches, remote, opts.AllBranches)
}

// resolveCodeBranches returns the reason-based code branches to publish against
// the resolved remote, or nil when code is opted out. Centralized so CLI/TUI agree.
func resolveCodeBranches(ws gitmsg.Workspace, noCode bool, remote string) map[string]int {
	if noCode {
		return nil
	}
	branches, _ := review.CodeBranchesToPush(ws, remote)
	return branches
}

// Push runs the data push, then (for s3 remotes not opted out) rebuilds the
// browser site. onBranch reports coarse per-branch push progress (nil = none);
// siteProgress reports site-upload progress (nil = none). The data push and the
// site step share one operation from the caller's view, but their failure modes
// differ: a data-push error is returned as err (nothing published); a site error
// after a good data push lands in Result.Site.Err (the push still succeeded).
func Push(ws gitmsg.Workspace, remote string, opts Options, onBranch gitmsg.PushBranchProgress, siteProgress objstore.Progress) (*Result, error) {
	return push(ws, remote, opts, onBranch, siteProgress, artifactLFSScan(ws))
}

// push is Push with the read of the artifact refs that the remotes of one push share.
func push(ws gitmsg.Workspace, remote string, opts Options, onBranch gitmsg.PushBranchProgress, siteProgress objstore.Progress, scan func() ([]string, int)) (*Result, error) {
	if opts.SiteOnly {
		return rebuildSiteOnly(ws, remote, opts, siteProgress)
	}
	res := &Result{EmptyBoot: gitmsg.RemoteIsEmpty(ws.Dir, remote)}

	// --full detaches a thin fork relationship. Clearing the config FIRST makes
	// the push below upload its whole delta and rewrite the ref advertisement;
	// objstore.PushFull afterwards carries what no push moves (the objects earlier
	// thin pushes left to upstream, and the bucket's thin marker).
	if opts.Full && !opts.DryRun {
		clearThinRelationship(ws, remote)
	}

	// Real push (not dry-run) against an s3 remote: reconcile the tracking refs
	// to the bucket's actual state before counting, so a recreated/drifted bucket
	// does not skip branches. A listing failure leaves the existing counting in
	// place, which the next push repairs.
	if !opts.DryRun {
		reconcileTrackingRefs(ws, remote)
	}

	// Counted after the reconcile above, which is what the reconcile is for: the
	// count reads the tracking refs, so a bucket emptied or rewound since the
	// last push must be counted against what the bucket actually holds now, not
	// against the tracking refs the last push wrote.
	codeBranches := resolveCodeBranches(ws, opts.NoCode, remote)

	pushResult, err := gitmsg.PushWithProgress(ws.Dir, opts.DryRun, codeBranches, remote, opts.AllBranches, opts.Force, onBranch)
	if err != nil {
		return nil, err
	}
	res.Push = pushResult

	if opts.Full && !opts.DryRun && strings.HasPrefix(pushResult.RemoteURL, "s3://") {
		if err := objstore.PushFull(pushResult.RemoteURL, objstore.HelperEnvFromOS(), ws.Dir, siteProgress); err != nil {
			return nil, fmt.Errorf("detach thin fork %s: %w", pushResult.RemoteURL, err)
		}
	}

	if !opts.DryRun {
		res.LFSOutcome = pushLFS(ws, remote, strings.HasPrefix(pushResult.RemoteURL, "s3://"), scan, onBranch)
	}
	res.Site = rebuildSite(ws, remote, pushResult.RemoteURL, opts, siteProgress)
	return res, nil
}

// PushLFSObjects sends the LFS objects of the artifact refs to each remote that is not an s3 remote, with one read of the refs; the outcome adds the objects not sent of all the remotes.
func PushLFSObjects(ws gitmsg.Workspace, remotes []string) LFSOutcome {
	scan := artifactLFSScan(ws)
	var total LFSOutcome
	for _, remote := range remotes {
		out := pushLFS(ws, remote, strings.HasPrefix(git.RemoteURL(ws.Dir, remote), "s3://"), scan, nil)
		total.LFSObjects = max(total.LFSObjects, out.LFSObjects)
		total.LFSUnsent += out.LFSUnsent
		if out.LFSError != "" {
			total.LFSError = out.LFSError
		}
	}
	return total
}

// artifactLFSScan returns a function that reads the artifact refs that hold an LFS pointer one time, for all the remotes of a push.
func artifactLFSScan(ws gitmsg.Workspace) func() ([]string, int) {
	return sync.OnceValues(func() ([]string, int) { return release.ArtifactLFSRefs(ws) })
}

// pushLFS sends the LFS objects of the artifact refs to one remote; an s3 remote gives no outcome, and a missing git-lfs or a failed upload gives the count not sent and the cause with no error.
func pushLFS(ws gitmsg.Workspace, remote string, s3Remote bool, scan func() ([]string, int), onStep gitmsg.PushBranchProgress) LFSOutcome {
	if s3Remote {
		return LFSOutcome{}
	}
	refs, count := scan()
	if count == 0 {
		return LFSOutcome{}
	}
	if onStep != nil {
		onStep(fmt.Sprintf("LFS objects: sending %d", count), 0, 0)
	}
	out := LFSOutcome{LFSObjects: count}
	if err := git.PushLFS(context.Background(), ws.Dir, remote, refs); err != nil {
		out.LFSUnsent, out.LFSError = count, lfsErrorText(err)
	}
	return out
}

// lfsErrorText returns one line for a failed upload: the deadline, a missing git-lfs, else the last line of its stderr, then of its stdout, that is no hint and no progress.
func lfsErrorText(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "the upload timed out after 15 minutes: push again"
	}
	if !git.IsLFSAvailable() {
		return "git-lfs is not installed: install it, then push again"
	}
	var gitErr *git.GitError
	if errors.As(err, &gitErr) {
		for _, output := range []string{gitErr.Stderr, gitErr.Stdout} {
			if line := lastLFSLine(output); line != "" {
				return protocol.TextWithoutUserInformation(line)
			}
		}
	}
	return protocol.TextWithoutUserInformation(err.Error())
}

// lastLFSLine returns the last line of an output of git-lfs that is not empty, not a hint and not a progress line.
func lastLFSLine(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" && !strings.HasPrefix(line, "hint:") && !strings.HasPrefix(line, "Uploading LFS objects:") {
			return line
		}
	}
	return ""
}

// PushAll pushes to every remote in order, continuing past a failure into one error.
func PushAll(ws gitmsg.Workspace, remotes []string, opts Options, onRemote func(remote string), onBranch func(remote, branch string, done, total int), siteProgress objstore.Progress) ([]Result, error) {
	results := make([]Result, 0, len(remotes))
	var failures []string
	scan := artifactLFSScan(ws)
	for _, remote := range remotes {
		if onRemote != nil {
			onRemote(remote)
		}
		var branchProgress gitmsg.PushBranchProgress
		if onBranch != nil {
			branchProgress = func(branch string, done, total int) { onBranch(remote, branch, done, total) }
		}
		result, err := push(ws, remote, opts, branchProgress, siteProgress, scan)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", remote, err))
			continue
		}
		results = append(results, *result)
	}
	if len(failures) > 0 {
		return results, fmt.Errorf("push failed for %s", strings.Join(failures, "; "))
	}
	return results, nil
}

// clearThinRelationship removes the thin flag from a remote, so every later push
// to it is a full one. The upstream URL is left recorded: it is history, not a
// switch.
func clearThinRelationship(ws gitmsg.Workspace, remote string) {
	_, _ = git.ExecGit(ws.Dir, []string{"config", "--unset", "remote." + remote + "." + objstore.ThinConfigKey})
}

// rebuildSiteOnly runs only the site step (`gitsocial push --site-only`),
// sending no refs. A full push treats the site as a best-effort tail; here a
// missing or non-s3 remote, the site.publish guard being off, and any upload
// failure are errors. A dry run stays offline and reports the site skipped.
func rebuildSiteOnly(ws gitmsg.Workspace, remote string, opts Options, progress objstore.Progress) (*Result, error) {
	remoteURL := git.RemoteURL(ws.Dir, remote)
	if remoteURL == "" {
		return nil, fmt.Errorf("remote %q is not configured", remote)
	}
	res := &Result{Push: &gitmsg.PushResult{Remote: remote, RemoteURL: protocol.WithoutUserInformation(remoteURL)}}
	if opts.DryRun {
		res.Site = SiteOutcome{Skipped: "dry-run"}
		return res, nil
	}
	if !strings.HasPrefix(remoteURL, "s3://") {
		return nil, fmt.Errorf("remote %q is %s, not an s3 remote", remote, protocol.WithoutUserInformation(remoteURL))
	}
	published, complete, area, err := PublishSite(ws, remoteURL, opts.CacheDir, objstore.ReadSiteOverride(ws.Dir, remote), progress, forkPullSource(ws, opts.CacheDir))
	if err != nil {
		return nil, fmt.Errorf("rebuild site at %s: %w", remoteURL, err)
	}
	if !published {
		return nil, errors.New("the config of the bucket has no site.publish: set it with config site set, then gitsocial push")
	}
	res.Site = SiteOutcome{Published: true, Complete: complete, ForkPulls: area}
	return res, nil
}

// rebuildSite runs the site step for the resolved remote URL, deciding whether
// it applies. Non-s3 remotes, opt-outs, and repos without the site.publish
// guard are skipped with a reason; a dry run never touches the bucket. A site
// error is captured (warning), not returned, so it can't undo a successful data
// push.
func rebuildSite(ws gitmsg.Workspace, remote, remoteURL string, opts Options, progress objstore.Progress) SiteOutcome {
	if opts.NoSite {
		return SiteOutcome{Skipped: "--no-site"}
	}
	if !git.PushSiteEnabled(ws.Dir) {
		return SiteOutcome{Skipped: "config gitsocial.pushSite=false"}
	}
	if !strings.HasPrefix(remoteURL, "s3://") {
		return SiteOutcome{Skipped: "non-s3 remote"}
	}
	if opts.DryRun {
		return SiteOutcome{Skipped: "dry-run"}
	}
	published, complete, area, err := PublishSite(ws, remoteURL, opts.CacheDir, objstore.ReadSiteOverride(ws.Dir, remote), progress, forkPullSource(ws, opts.CacheDir))
	if errors.Is(err, objstore.ErrThinBucket) {
		// A thin fork bucket has no site by design; that is a skip, not a failure
		// (an explicit `--site-only` still errors, see rebuildSiteOnly).
		return SiteOutcome{Skipped: "thin fork bucket"}
	}
	if err != nil {
		return SiteOutcome{Err: err, Error: err.Error()}
	}
	if !published {
		return SiteOutcome{Skipped: "site.publish not enabled"}
	}
	return SiteOutcome{Published: true, Complete: complete, ForkPulls: area}
}

// PublishSite uploads the browser static site to an s3 bucket and refreshes the
// bucket HEAD + push-time stats. override carries the target remote's per-remote
// deployment overrides (url/publish/pages) so the site stamps this bucket's own
// values. cacheDir locates the avatar store, "" skips it. Shared by `gitsocial push` (via Push) and the explicit
// `gitsocial push --site-only` so their site wiring can't drift.
// published is false (no error) when the site.publish of the config that the
// bucket holds is not enabled, the only enabler for the static site. HEAD and stats are
// best-effort: a failure there does not fail the rebuild.
func PublishSite(ws gitmsg.Workspace, remoteURL, cacheDir string, override objstore.SiteOverride, progress objstore.Progress, forks site.ForkPullSource) (published, complete bool, area *site.ForkPullArea, err error) {
	published, complete, area, err = site.Rebuild(ws, remoteURL, objstore.HelperEnvFromOS(), cacheDir, override, progress, forks)
	if err != nil || !published {
		return published, complete, area, err
	}
	// Point the bucket HEAD at the repo's real default branch (not an assumed
	// "main"), and publish push-time stats (the default branch's commit count +
	// times) the browser can't cheaply derive. Best-effort: never fails the push.
	branch, times, err := defaultBranchStats(ws)
	if err != nil {
		log.Debug("site head and stats skipped", "error", err)
		return true, complete, area, nil
	}
	_ = site.SetRemoteHead(remoteURL, objstore.HelperEnvFromOS(), branch)
	stats := map[string]any{"branch": branch, "commits": len(times), "commitTimes": times}
	_ = site.WriteSiteStats(remoteURL, objstore.HelperEnvFromOS(), stats)
	return true, complete, area, nil
}

// forkPullSource returns the open fork pull requests of the workspace for the site, nil without a cache directory.
func forkPullSource(ws gitmsg.Workspace, cacheDir string) site.ForkPullSource {
	if cacheDir == "" {
		return nil
	}
	return func() ([]site.ForkPull, error) { return review.OpenForkPulls(ws, cacheDir) }
}

// defaultBranchStats returns the default branch and every regular commit's
// author time (unix seconds) on it — the served default branch in the bucket.
// The browser buckets these into the analytics activity chart with the same
// period logic it uses for items, and the count is len().
func defaultBranchStats(ws gitmsg.Workspace) (string, []int, error) {
	// The default branch, never the checked-out one: a push from a feature
	// branch must not repoint the bucket HEAD at a branch the bucket may lack.
	branch, err := git.GetDefaultBranch(ws.Dir)
	if err != nil {
		return "", nil, err
	}
	if branch == "" {
		return "", nil, errors.New("no default branch resolved")
	}
	lr, err := git.ExecGit(ws.Dir, []string{"log", "--format=%ct", "refs/heads/" + branch})
	if err != nil {
		return "", nil, err
	}
	fields := strings.Fields(lr.Stdout)
	times := make([]int, 0, len(fields))
	for _, f := range fields {
		if n, e := strconv.Atoi(f); e == nil {
			times = append(times, n)
		}
	}
	return branch, times, nil
}
