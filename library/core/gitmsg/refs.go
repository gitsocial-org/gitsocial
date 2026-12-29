// refs.go - Git ref operations for GitMsg protocol data
package gitmsg

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

type UnpushedCounts struct {
	Posts int `json:"posts"`
	Lists int `json:"lists"`
}

// GetUnpushedCounts returns counts of posts and lists not yet on remote
// ("" resolves via git.PushRemote).
func GetUnpushedCounts(workdir, branch, remote string) (*UnpushedCounts, error) {
	counts := &UnpushedCounts{}
	if remote == "" {
		remote = git.PushRemote(workdir)
	}

	if branch != "" {
		result, err := git.ExecGit(workdir, []string{
			"rev-list", "--count",
			remote + "/" + branch + ".." + branch,
		})
		if err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(result.Stdout)); err == nil {
				counts.Posts = n
			} else {
				slog.Debug("parse unpushed count", "error", err, "output", result.Stdout)
			}
		} else {
			// Remote branch doesn't exist yet - all local commits are unpushed
			result, err = git.ExecGit(workdir, []string{"rev-list", "--count", branch})
			if err == nil {
				if n, err := strconv.Atoi(strings.TrimSpace(result.Stdout)); err == nil {
					counts.Posts = n
				} else {
					slog.Debug("parse unpushed count fallback", "error", err, "output", result.Stdout)
				}
			}
		}
	}

	localRefs, err := getLocalGitMsgRefs(workdir)
	if err != nil {
		return counts, nil
	}

	remoteRefs, err := getRemoteGitMsgRefs(workdir, remote)
	if err != nil {
		remoteRefs = make(map[string]string)
	}

	for ref, localHash := range localRefs {
		remoteHash, exists := remoteRefs[ref]
		if !exists || localHash != remoteHash {
			if strings.Contains(ref, "/lists/") {
				counts.Lists++
			}
		}
	}

	return counts, nil
}

// UnpushedItems gives the test of the unpushed mark of an item: its commit is of the workspace, on the branch, and no branch of the push remote has it; git is read one time, at the first commit of the workspace, so one goroutine uses the test.
func UnpushedItems(ws Workspace, branch string) func(protocol.CommitKey) bool {
	var set map[string]struct{}
	read := false
	return func(key protocol.CommitKey) bool {
		if key.RepoURL != ws.RepoURL {
			return false
		}
		if !read {
			set, _ = git.UnpushedOnBranch(ws.Dir, "refs/heads/"+branch, "") // a git error gives no mark
			read = true
		}
		_, unpushed := set[key.Hash]
		return unpushed
	}
}

// getLocalGitMsgRefs returns all local gitmsg refs with their hashes.
func getLocalGitMsgRefs(workdir string) (map[string]string, error) {
	result, err := git.ExecGit(workdir, []string{
		"for-each-ref",
		"--format=%(refname) %(objectname)",
		"refs/gitmsg/",
	})
	if err != nil {
		return nil, err
	}

	return parseRefOutput(result.Stdout), nil
}

// TrackingRefPrefix returns the local namespace mirroring the remote's
// refs/gitmsg/* state refs, as last seen by a push or fetch. It sits outside
// refs/remotes/<remote>/: there the gitmsg/<ext> branch tracking refs
// (e.g. .../gitmsg/release) block child mirrors (.../gitmsg/release/0.1.0/artifacts)
// with git's directory/file ref conflict, so those mirrors could never be
// written and their refs read as unpushed. The push-path tracking-ref
// reconcile reads it too.
func TrackingRefPrefix(remote string) string {
	return "refs/gitsocial/tracking/" + remote + "/gitmsg/"
}

// TrackingRefspec returns the fetch refspec that mirrors the remote's
// refs/gitmsg/* state refs into the tracking namespace the offline push
// preview reads (see TrackingRefPrefix).
func TrackingRefspec(remote string) string {
	return "+refs/gitmsg/*:" + TrackingRefPrefix(remote) + "*"
}

// TrackingRef maps a remote gitmsg ref (refs/gitmsg/X) to the local tracking
// ref that mirrors it (see TrackingRefPrefix). Exposed for the push-path reconcile
// that syncs tracking refs to the bucket's actual state.
func TrackingRef(remote, gitmsgRef string) string {
	return TrackingRefPrefix(remote) + strings.TrimPrefix(gitmsgRef, "refs/gitmsg/")
}

// getRemoteGitMsgRefs returns the remote's gitmsg state refs from the local tracking namespace, with no network call.
func getRemoteGitMsgRefs(workdir, remote string) (map[string]string, error) {
	refs := make(map[string]string)
	result, err := git.ExecGit(workdir, []string{
		"for-each-ref",
		"--format=%(refname) %(objectname)",
		TrackingRefPrefix(remote),
	})
	if err != nil {
		return refs, err
	}
	for ref, hash := range parseRefOutput(result.Stdout) {
		if local := strings.TrimPrefix(ref, TrackingRefPrefix(remote)); local != ref {
			refs["refs/gitmsg/"+local] = hash
		}
	}
	return refs, nil
}

// FetchWorkspaceStateRefs fetches the state refs of remote into the workspace and returns the value read after them, since they can change the forks.
func FetchWorkspaceStateRefs(ws Workspace, remote string) (Workspace, error) {
	err := FetchStateRefs(ws.Dir, remote)
	return ReadWorkspace(ws.Dir), err
}

// PushStateRefs pushes refs/gitmsg/* to a remote; a repository with no state ref has nothing to push.
func PushStateRefs(workdir, remote string) error {
	refs, err := getLocalGitMsgRefs(workdir)
	if err != nil || len(refs) == 0 {
		return err
	}
	return git.PushRefspec(workdir, remote, "refs/gitmsg/*:refs/gitmsg/*")
}

// FetchStateRefs fetches the state refs of remote into its tracking namespace, applies them to refs/gitmsg/*, and clears the config memo of workdir.
func FetchStateRefs(workdir, remote string) error {
	if err := git.FetchRefspec(workdir, remote, TrackingRefspec(remote)); err != nil {
		return fmt.Errorf("fetch state refs: %w", err)
	}
	applyStateRefs(workdir, remote)
	invalidateExtConfigs(workdir)
	return nil
}

// applyStateRefs creates and fast-forwards each local state ref to its tracking ref, keeps a local tip that is ahead, and takes the remote tip in each other case.
func applyStateRefs(workdir, remote string) {
	prefix := TrackingRefPrefix(remote)
	// --no-prune keeps the local-only state refs under fetch.prune; exit 1 is a refused ref, which the loop decides.
	if _, err := git.ExecGit(workdir, []string{"fetch", "--no-prune", "--no-tags", "--no-write-fetch-head", ".", prefix + "*:refs/gitmsg/*"}); err != nil {
		slog.Debug("fast-forward state refs", "remote", remote, "error", err)
	}
	out, err := git.ExecGit(workdir, []string{"for-each-ref", "--format=%(refname) %(objectname)", prefix, "refs/gitmsg/"})
	if err != nil {
		slog.Warn("read state refs", "remote", remote, "error", err)
		return
	}
	refs := parseRefOutput(out.Stdout)
	for tracking, remoteTip := range refs {
		name, ok := strings.CutPrefix(tracking, prefix)
		if !ok {
			continue
		}
		ref := "refs/gitmsg/" + name
		localTip := refs[ref]
		if localTip == remoteTip {
			continue
		}
		if localTip != "" {
			if git.IsAncestor(workdir, remoteTip, localTip) {
				continue
			}
		}
		if err := git.WriteRefFrom(workdir, ref, remoteTip, localTip); err != nil {
			slog.Info("state ref not written, skipped", "ref", ref, "error", err)
			continue
		}
		if localTip != "" {
			slog.Warn("state ref diverged from the remote, took the remote tip", "ref", ref, "remote", remote, "dropped", localTip)
		}
	}
}

// parseRefOutput parses for-each-ref output into a map.
func parseRefOutput(output string) map[string]string {
	refs := make(map[string]string)
	if output == "" {
		return refs
	}

	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(line, " ", 2)
		if len(parts) == 2 {
			refs[parts[0]] = parts[1]
		}
	}

	return refs
}

// ReadStateRef returns the tip of a state ref, empty when the ref is absent, and whether its element is live: the tip has a message.
func ReadStateRef(workdir, ref string) (string, bool) {
	tip, err := git.ReadRef(workdir, ref)
	if err != nil {
		return "", false
	}
	msg, err := git.GetCommitMessage(workdir, tip)
	if err != nil {
		return tip, false
	}
	return tip, resolve.StateLive(msg)
}

// ReadStateTips reads each state ref under a prefix with the message of its tip, in the order of the ref names, in one for-each-ref; a tip that cannot be read fails the read.
func ReadStateTips(workdir, prefix string) ([]resolve.StateTip, error) {
	tips, _, err := readStateTips(workdir, prefix)
	return tips, err
}

// readStateTips is ReadStateTips with the stderr of git, which names a ref file that holds no hash while git exits 0.
func readStateTips(workdir, prefix string) ([]resolve.StateTip, string, error) {
	out, err := git.ExecGit(workdir, []string{"for-each-ref", "--format=%(refname)%00%(contents)%00", prefix})
	if err != nil {
		return nil, "", fmt.Errorf("read state refs %s: %w", prefix, err)
	}
	// A message has no NUL, so the fields alternate: a ref name after the newline of the record before it, then its message.
	fields := strings.Split(out.Stdout, "\x00")
	var tips []resolve.StateTip
	for i := 0; i+1 < len(fields); i += 2 {
		tips = append(tips, resolve.StateTip{Ref: strings.TrimPrefix(fields[i], "\n"), Message: fields[i+1]})
	}
	return tips, out.Stderr, nil
}

// AddStateRef writes message to a state ref that is not live, on top of its tombstone, and reports whether it wrote.
func AddStateRef(workdir, ref, message string) (bool, error) {
	tip, live := ReadStateRef(workdir, ref)
	if live {
		return false, nil
	}
	return true, writeStateCommit(workdir, ref, message, tip)
}

// RemoveStateRef adds a tombstone, a commit with an empty message, to a live state ref and reports whether it wrote.
func RemoveStateRef(workdir, ref string) (bool, error) {
	tip, live := ReadStateRef(workdir, ref)
	if !live {
		return false, nil
	}
	return true, writeStateCommit(workdir, ref, "", tip)
}

// writeStateCommit points ref at a new empty-tree commit with message, on top of parent when it is set.
func writeStateCommit(workdir, ref, message, parent string) error {
	hash, err := git.CreateCommitTree(workdir, message, parent)
	if err != nil {
		return fmt.Errorf("create state commit: %w", err)
	}
	if err := git.WriteRef(workdir, ref, hash); err != nil {
		return fmt.Errorf("write state ref: %w", err)
	}
	return nil
}
