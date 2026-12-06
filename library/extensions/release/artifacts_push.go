// artifacts_push.go - Push release artifacts to an s3 remote's bucket
// (GITRELEASE.md §3.2 external storage): plain objects at
// artifacts/<version>/<basename>, an artifacts/latest.txt marker for the
// newest non-prerelease version, and an artifact-url catch-up on the release
// record.
package release

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/objstore"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"

	"github.com/gitsocial-org/gitsocial/library/core/site"
)

// ArtifactPushResult reports what an artifact push did: the uploaded files,
// the derived artifact base URL, and whether latest.txt / the release record
// were updated.
type ArtifactPushResult struct {
	Version        string
	Remote         string
	BaseURL        string
	Files          []ArtifactInfo
	LatestAdvanced bool
	RecordUpdated  bool
}

// PushArtifacts uploads the artifact files of the release that a text names to the bucket of the s3 remote at artifacts/<version>/<basename>, the version of releaseVersion (remote "" resolves like `gitsocial push`) and stops on ambiguousRelease, advances artifacts/latest.txt when the version is a newer non-prerelease, and sets artifact-url on the release record (setRecordArtifactURL); a second push of a version overwrites its objects.
func PushArtifacts(ws gitmsg.Workspace, text string, filePaths []string, remote string) Result[ArtifactPushResult] {
	if len(filePaths) == 0 {
		return result.Err[ArtifactPushResult]("INVALID_ARGS", "no artifact files given")
	}
	files := make(map[string][]byte, len(filePaths))
	infos := make([]ArtifactInfo, 0, len(filePaths))
	for _, fp := range filePaths {
		data, err := os.ReadFile(fp)
		if err != nil {
			return result.Err[ArtifactPushResult]("READ_FAILED", fmt.Sprintf("read %s: %s", fp, err))
		}
		name := filepath.Base(fp)
		if _, exists := files[name]; exists {
			return result.Err[ArtifactPushResult]("INVALID_ARGS", fmt.Sprintf("duplicate artifact filename %q", name))
		}
		files[name] = data
		infos = append(infos, ArtifactInfo{Filename: name, Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	if aerr := ambiguousRelease(ws.RepoURL, text); aerr != nil {
		return result.ErrFrom[ArtifactPushResult](aerr)
	}
	remote, remoteURL, rerr := s3Remote(ws, remote)
	if rerr != nil {
		return result.ErrFrom[ArtifactPushResult](rerr)
	}
	siteURL := effectiveSiteURL(ws, remote)
	if siteURL == "" {
		return result.Err[ArtifactPushResult]("NO_SITE_URL", fmt.Sprintf("no site url for remote %q: run gitsocial config site set url <url>", remote))
	}
	version, record := releaseVersion(ws.RepoURL, text)
	baseURL := siteURL + objstore.ArtifactsPrefix + version
	// A release that its record marks as a prerelease does not become the latest.
	prerelease := record != nil && record.Prerelease
	advanced, err := objstore.PushArtifactObjects(remoteURL, objstore.HelperEnvFromOS(), version, files, func(current string) bool {
		return advancesLatest(current, version, prerelease)
	})
	if err != nil {
		return result.Err[ArtifactPushResult]("UPLOAD_FAILED", err.Error())
	}
	updated, err := setRecordArtifactURL(ws, record, siteURL+objstore.ArtifactsPrefix, baseURL)
	if err != nil {
		return result.Err[ArtifactPushResult]("RECORD_EDIT_FAILED", fmt.Sprintf("artifacts uploaded, artifact-url not set on the release record: %s", err))
	}
	return result.Ok(ArtifactPushResult{
		Version:        version,
		Remote:         remote,
		BaseURL:        baseURL,
		Files:          infos,
		LatestAdvanced: advanced,
		RecordUpdated:  updated,
	})
}

// effectiveSiteURL resolves the remote's effective site base URL: the
// per-remote override (remote.<name>.gitsocial-site-url) when valid, else the
// workspace site config's url — the same precedence the site push applies.
func effectiveSiteURL(ws gitmsg.Workspace, remote string) string {
	cfg, err := site.ReadWorkspaceSiteCustomization(ws)
	if err != nil {
		log.Warn("read site config", "error", err)
	}
	siteURL := cfg.URL
	if out, err := git.ExecGit(ws.Dir, []string{"config", "--get", "remote." + remote + "." + objstore.SiteOverrideURLKey}); err == nil {
		if norm, ok := site.NormalizeSiteURL(strings.TrimSpace(out.Stdout)); ok {
			siteURL = norm
		}
	}
	return siteURL
}

// setRecordArtifactURL sets artifact-url on the release record of a push when the record has none, or names another key under the artifacts root of the same bucket; no record, the same URL or a URL of another place is a no-op. Returns whether the record was edited.
func setRecordArtifactURL(ws gitmsg.Workspace, item *ReleaseItem, artifactsRoot, baseURL string) (bool, error) {
	if item == nil {
		return false, nil
	}
	if current := strings.TrimRight(item.ArtifactURL, "/"); current == baseURL || (current != "" && !strings.HasPrefix(current, artifactsRoot)) {
		return false, nil
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
	res := EditRelease(ws, ref, EditReleaseOptions{ArtifactURL: &baseURL})
	if !res.Success {
		return false, fmt.Errorf("edit release %s: %s", resolve.VersionOf(item.Tag, item.Version), res.Error.Message)
	}
	return true, nil
}

// advancesLatest reports whether the push of a version rewrites artifacts/latest.txt, whose content is current, "" when absent: resolve.LatestRelease names the pushed version over the current one, which keeps an equal version.
func advancesLatest(current, version string, prerelease bool) bool {
	return resolve.LatestRelease([]resolve.ReleaseVersion{{Version: strings.TrimSpace(current), Time: 1}, {Version: version, Prerelease: prerelease}}) == 1
}
