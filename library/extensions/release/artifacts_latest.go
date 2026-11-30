// artifacts_latest.go - Read and repair artifacts/latest.txt of an s3 remote from the release records
package release

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// LatestResult reports artifacts/latest.txt of a remote: the version in the file, "" when absent, the version of the release records, whether the file names a version with objects and no record in the cache, and whether the update wrote the file.
type LatestResult struct {
	Remote     string
	Current    string
	Latest     string
	Unrecorded bool
	Written    bool
}

// ReadLatest returns the version in artifacts/latest.txt and the latest stable live release of the workspace that has objects under artifacts/<version>/.
func ReadLatest(ws gitmsg.Workspace, remote string) Result[LatestResult] {
	return checkLatest(ws, remote, false)
}

// UpdateLatest writes artifacts/latest.txt again with the version of ReadLatest, deletes it when no release has objects, writes nothing when it is correct, and refuses when the file names a version that has objects and no record in the cache.
func UpdateLatest(ws gitmsg.Workspace, remote string) Result[LatestResult] {
	return checkLatest(ws, remote, true)
}

// checkLatest reads artifacts/latest.txt and the release records; with update set it writes the file when the two differ, and refuses when the file names a version with objects and no record.
func checkLatest(ws gitmsg.Workspace, remote string, update bool) Result[LatestResult] {
	name, remoteURL, rerr := s3Remote(ws, remote)
	if rerr != nil {
		return result.ErrFrom[LatestResult](rerr)
	}
	env := objstore.HelperEnvFromOS()
	current, versions, err := objstore.ReadArtifactsLatest(remoteURL, env)
	if err != nil {
		return result.Err[LatestResult]("READ_FAILED", err.Error())
	}
	repoURL := ws.RepoURL
	items, err := GetReleaseItems(repoURL, "", "", 0)
	if err != nil {
		return result.Err[LatestResult]("QUERY_FAILED", err.Error())
	}
	inBucket := func(v string) bool { return slices.Contains(versions, v) }
	out := LatestResult{Remote: name, Current: current, Latest: latestVersion(items, inBucket)}
	if out.Current != "" && out.Current != out.Latest && inBucket(out.Current) {
		recorded, err := recordedVersions(repoURL)
		if err != nil {
			return result.Err[LatestResult]("QUERY_FAILED", err.Error())
		}
		out.Unrecorded = !recorded[out.Current]
	}
	if !update || out.Current == out.Latest {
		return result.Ok(out)
	}
	if out.Unrecorded {
		return result.Err[LatestResult]("NO_RECORD", fmt.Sprintf("the cache has no release record of %s: run gitsocial fetch, or create it with release create", out.Current))
	}
	if err := objstore.WriteArtifactsLatest(remoteURL, env, out.Latest); err != nil {
		return result.Err[LatestResult]("UPLOAD_FAILED", err.Error())
	}
	out.Written = true
	return result.Ok(out)
}

// LatestStableVersion returns the version of the latest stable live release of a repository by its records, "" for none; it does not read the bucket, so the version of a release is its version field, else its tag, each without a leading v.
func LatestStableVersion(repoURL protocol.RepoID) Result[string] {
	items, err := GetReleaseItems(repoURL, "", "", 0)
	if err != nil {
		return result.Err[string]("QUERY_FAILED", err.Error())
	}
	return result.Ok(latestVersion(items, nil))
}

// LatestNotice returns the sentence that names the repair of artifacts/latest.txt when a write changed the latest stable release, "" when it did not, when there was no stable release before, or when a read failed.
func LatestNotice(before, after Result[string]) string {
	if !before.Success || !after.Success || before.Data == "" || before.Data == after.Data {
		return ""
	}
	return fmt.Sprintf("the latest stable release is now %s and artifacts/latest.txt can still name %s. Run gitsocial release artifacts latest --update", orNone(after.Data), orNone(before.Data))
}

// orNone returns a version, or "none" for "".
func orNone(version string) string {
	if version == "" {
		return "none"
	}
	return version
}

// latestVersion returns the bucket version of the release of resolve.LatestRelease over the items that have a bucket version that installable admits, all items when it is nil; "" for none.
func latestVersion(items []ReleaseItem, installable func(string) bool) string {
	versions := make([]resolve.ReleaseVersion, 0, len(items))
	for _, item := range items {
		version, ok := bucketVersion(item, installable)
		if !ok {
			continue
		}
		versions = append(versions, resolve.ReleaseVersion{Version: version, Prerelease: item.Prerelease, Retracted: item.IsRetracted, Time: item.Timestamp.Unix(), Hash: item.Hash})
	}
	if i := resolve.LatestRelease(versions); i >= 0 {
		return versions[i].Version
	}
	return ""
}

// bucketVersion returns the version of a release under artifacts/: the first of its candidates that installable admits, or with installable nil the version field, else the tag.
func bucketVersion(item ReleaseItem, installable func(string) bool) (string, bool) {
	candidates := versionCandidates(item.Version, item.Tag)
	if installable == nil {
		return cmp.Or(candidates...), true
	}
	for _, candidate := range candidates {
		if candidate != "" && installable(candidate) {
			return candidate, true
		}
	}
	return "", false
}

// versionCandidates returns the versions under artifacts/ that a release can have: its version and its tag, each without a leading v, as findReleaseRecord matches a pushed version.
func versionCandidates(version, tag string) []string {
	return []string{BareVersion(version), BareVersion(tag)}
}

// BareVersion removes a leading v before a digit from a version (v1.2.3 becomes 1.2.3).
func BareVersion(version string) string {
	if len(version) > 1 && version[0] == 'v' && version[1] >= '0' && version[1] <= '9' {
		return version[1:]
	}
	return version
}

// s3Remote resolves a remote name, "" for the push remote, to its name and its s3 URL.
func s3Remote(ws gitmsg.Workspace, remote string) (string, string, *result.Error) {
	if remote == "" {
		remote = git.PushRemote(ws.Dir)
	}
	remoteURL := git.RemoteURL(ws.Dir, remote)
	if remoteURL == "" {
		return "", "", &result.Error{Code: "NOT_FOUND", Message: fmt.Sprintf("remote %q is not configured", remote)}
	}
	if !strings.HasPrefix(remoteURL, "s3://") {
		return "", "", &result.Error{Code: "NOT_S3", Message: fmt.Sprintf("remote %q is %s, not an s3 remote", remote, protocol.WithoutUserInformation(remoteURL))}
	}
	return remote, remoteURL, nil
}
