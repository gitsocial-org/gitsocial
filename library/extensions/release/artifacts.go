// artifacts.go - Artifact storage on git refs
package release

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

const lfsThreshold = 1 << 20 // 1MB

// AddArtifacts commits files to refs/gitmsg/release/<version>/artifacts.
func AddArtifacts(ws gitmsg.Workspace, version string, filePaths []string) Result[ArtifactResult] {
	workdir := ws.Dir
	files := make(map[string][]byte, len(filePaths)+1)
	infos := make([]ArtifactInfo, 0, len(filePaths))
	var checksumLines strings.Builder
	for _, fp := range filePaths {
		data, err := os.ReadFile(fp)
		if err != nil {
			return result.Err[ArtifactResult]("READ_FAILED", fmt.Sprintf("read %s: %s", fp, err))
		}
		name := filepath.Base(fp)
		hash := sha256.Sum256(data)
		hexHash := fmt.Sprintf("%x", hash)
		if len(data) > lfsThreshold {
			if err := git.StoreLFSObject(workdir, hexHash, data); err != nil {
				log.Warn("lfs store failed, using raw blob", "file", name, "error", err)
				files[name] = data
			} else {
				files[name] = git.FormatLFSPointer(hexHash, int64(len(data)))
				log.Info("storing artifact via LFS", "file", name, "size", len(data))
				if !git.IsLFSAvailable() {
					log.Warn("git-lfs not installed; LFS objects may not push correctly")
				}
			}
		} else {
			files[name] = data
		}
		infos = append(infos, ArtifactInfo{Filename: name, Size: int64(len(data)), SHA256: hexHash})
		fmt.Fprintf(&checksumLines, "%s  %s\n", hexHash, name)
	}
	files["SHA256SUMS"] = []byte(checksumLines.String())
	ref := "refs/gitmsg/release/" + version + "/artifacts"
	msg := fmt.Sprintf("Add artifacts for %s", version)
	_, err := git.CommitFiles(workdir, ref, msg, files)
	if err != nil {
		return result.Err[ArtifactResult]("COMMIT_FAILED", err.Error())
	}
	return result.Ok(ArtifactResult{Version: version, Files: infos})
}

// ListArtifacts returns artifact info from the artifact ref, falling back to
// the release record's artifacts field for externally hosted releases
// (artifact-url set, GITRELEASE.md §3.2).
func ListArtifacts(ws gitmsg.Workspace, version string) Result[[]ArtifactInfo] {
	workdir := ws.Dir
	ref := "refs/gitmsg/release/" + version + "/artifacts"
	res, err := git.ExecGit(workdir, []string{"ls-tree", "-l", ref})
	if err != nil {
		if names := externalArtifactNames(gitmsg.ResolveRepoURL(workdir), version); len(names) > 0 {
			infos := make([]ArtifactInfo, 0, len(names))
			for _, name := range names {
				infos = append(infos, ArtifactInfo{Filename: name})
			}
			return result.Ok(infos)
		}
		return result.Err[[]ArtifactInfo]("NOT_FOUND", fmt.Sprintf("no artifacts for version %s", version))
	}
	checksums := readChecksums(ws, ref)
	var infos []ArtifactInfo
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		name := parts[1]
		if name == "SHA256SUMS" {
			continue
		}
		infos = append(infos, ArtifactInfo{Filename: name, SHA256: checksums[name], Size: artifactSize(ws, ref, name, parts[0])})
	}
	return result.Ok(infos)
}

// artifactSize returns the size of an artifact from its ls-tree -l entry; a blob small enough to be an LFS pointer gives the size that the pointer names.
func artifactSize(ws gitmsg.Workspace, ref, name, entry string) int64 {
	workdir := ws.Dir
	fields := strings.Fields(entry)
	if len(fields) < 4 {
		return 0
	}
	size, _ := strconv.ParseInt(fields[3], 10, 64)
	if size < 1024 {
		if content, err := git.GetFileContent(workdir, ref, name); err == nil {
			if _, lfsSize, ok := git.ParseLFSPointer([]byte(content)); ok {
				return lfsSize
			}
		}
	}
	return size
}

// threeColumnSize matches the size that an older SHA256SUMS has as a third column.
var threeColumnSize = regexp.MustCompile(`  \d+$`)

// ExportArtifact reads an artifact from the release ref and writes it to destPath.
// It resolves LFS pointers locally first, then falls back to remote fetch via the
// Batch API. When the ref has no such file but the release record carries an
// artifact-url (GITRELEASE.md §3.2), the artifact is downloaded from
// `<artifact-url>/<filename>` instead.
func ExportArtifact(repoDir, repoURL, version, filename, destPath string) Result[string] {
	ref := "refs/gitmsg/release/" + version + "/artifacts"
	content, err := git.GetFileContent(repoDir, ref, filename)
	if err != nil {
		if baseURL := externalArtifactURL(repoURL, version); baseURL != "" {
			return exportExternalArtifact(baseURL, filename, destPath)
		}
		return result.Err[string]("NOT_FOUND", fmt.Sprintf("artifact %s not found in %s: %s", filename, version, err))
	}
	data := []byte(content)
	if oid, size, ok := git.ParseLFSPointer(data); ok {
		if lfsData, lfsErr := git.ReadLFSObject(repoDir, oid); lfsErr == nil {
			data = lfsData
		} else if repoURL != "" {
			lfsData, fetchErr := git.FetchLFSObject(repoURL, oid, size)
			if fetchErr != nil {
				return result.Err[string]("LFS_UNAVAILABLE", fmt.Sprintf("artifact %s is stored in LFS but could not be downloaded: %s", filename, fetchErr))
			}
			data = lfsData
			_ = git.StoreLFSObject(repoDir, oid, data)
		} else {
			return result.Err[string]("LFS_UNAVAILABLE", fmt.Sprintf("artifact %s is stored in LFS but not available locally", filename))
		}
	}
	destPath = uniquePath(destPath)
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return result.Err[string]("WRITE_FAILED", fmt.Sprintf("write artifact: %s", err))
	}
	return result.Ok(destPath)
}

// externalArtifactURL returns the artifact-url of the release record of a repository for a version, "" for no record or no URL.
func externalArtifactURL(repoURL, version string) string {
	item := findReleaseRecord(repoURL, version)
	if item == nil {
		return ""
	}
	return item.ArtifactURL
}

// externalArtifactNames returns the release record's artifact filenames for an
// externally hosted version (nil when there is no record or no artifact-url).
func externalArtifactNames(repoURL, version string) []string {
	item := findReleaseRecord(repoURL, version)
	if item == nil || item.ArtifactURL == "" {
		return nil
	}
	return text.SplitCSV(item.Artifacts)
}

// exportExternalArtifact downloads `<artifact-url>/<filename>` over HTTP and
// writes it to destPath (GITRELEASE.md §3.2 external storage).
func exportExternalArtifact(baseURL, filename, destPath string) Result[string] {
	fullURL := resolve.AssetURL(baseURL, filename)
	if fullURL == "" {
		return result.Err[string]("DOWNLOAD_FAILED", fmt.Sprintf("artifact-url %q is not an http or https URL", baseURL))
	}
	resp, err := http.Get(fullURL)
	if err != nil {
		return result.Err[string]("DOWNLOAD_FAILED", fmt.Sprintf("download %s: %s", fullURL, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result.Err[string]("DOWNLOAD_FAILED", fmt.Sprintf("download %s: HTTP %d", fullURL, resp.StatusCode))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return result.Err[string]("DOWNLOAD_FAILED", fmt.Sprintf("download %s: %s", fullURL, err))
	}
	destPath = uniquePath(destPath)
	if err := os.WriteFile(destPath, data, 0o644); err != nil {
		return result.Err[string]("WRITE_FAILED", fmt.Sprintf("write artifact: %s", err))
	}
	return result.Ok(destPath)
}

// uniquePath appends (1), (2), etc. if the path already exists.
func uniquePath(path string) string {
	if _, err := os.Stat(path); err != nil {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(candidate); err != nil {
			return candidate
		}
	}
}

// FormatSize formats a byte count as a human-readable string.
func FormatSize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(bytes)/float64(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/float64(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(bytes)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

// readChecksums reads the SHA256SUMS blob of the artifact ref into a map from filename to hash; each line is "<hash>  <name>".
func readChecksums(ws gitmsg.Workspace, ref string) map[string]string {
	workdir := ws.Dir
	out, err := git.ExecGit(workdir, []string{"show", ref + ":SHA256SUMS"})
	if err != nil {
		return nil
	}
	hashes := make(map[string]string)
	for _, line := range strings.Split(out.Stdout, "\n") {
		hash, name, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if !ok {
			continue
		}
		hashes[threeColumnSize.ReplaceAllString(name, "")] = hash
	}
	return hashes
}
