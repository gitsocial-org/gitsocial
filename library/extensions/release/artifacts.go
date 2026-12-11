// artifacts.go - Artifact storage on git refs
package release

import (
	"crypto/sha256"
	"errors"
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
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

const lfsThreshold = 1 << 20 // 1MB

// AddArtifacts commits files to refs/gitmsg/release/<version>/artifacts, the version of releaseVersion for a text, and stops on ambiguousRelease; a ref that older code wrote under another form stays.
func AddArtifacts(ws gitmsg.Workspace, text string, filePaths []string) Result[ArtifactResult] {
	if aerr := ambiguousRelease(ws.RepoURL, text); aerr != nil {
		return result.ErrFrom[ArtifactResult](aerr)
	}
	version, _ := releaseVersion(ws.RepoURL, text)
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
			if err := git.StoreLFSObject(ws.Dir, hexHash, data); err != nil {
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
	msg := fmt.Sprintf("Add artifacts for %s", version)
	_, err := git.CommitFiles(ws.Dir, artifactRefName(version), msg, files)
	if err != nil {
		return result.Err[ArtifactResult]("COMMIT_FAILED", err.Error())
	}
	return result.Ok(ArtifactResult{Version: version, Files: infos})
}

// ListArtifacts returns the artifacts of the release that a text names from its artifact ref (readArtifactRef), else the artifacts field of a release record with an artifact-url (GITRELEASE.md §3.2).
func ListArtifacts(ws gitmsg.Workspace, text string) Result[[]ArtifactInfo] {
	version, item := releaseVersion(ws.RepoURL, text)
	return listArtifacts(ws, version, item)
}

// listArtifacts returns the artifacts of the release of a version and its record, nil for none, as ListArtifacts does.
func listArtifacts(ws gitmsg.Workspace, version string, item *ReleaseItem) Result[[]ArtifactInfo] {
	ref := readArtifactRef(ws.Dir, version, tagOf(item))
	res, err := git.ExecGit(ws.Dir, []string{"ls-tree", "-l", ref})
	if err != nil {
		if names := externalArtifactNames(item); len(names) > 0 {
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
	fields := strings.Fields(entry)
	if len(fields) < 4 {
		return 0
	}
	size, _ := strconv.ParseInt(fields[3], 10, 64)
	if size < 1024 {
		if content, err := git.GetFileContent(ws.Dir, ref, name); err == nil {
			if _, lfsSize, ok := git.ParseLFSPointer([]byte(content)); ok {
				return lfsSize
			}
		}
	}
	return size
}

// ArtifactLFSRefs returns the artifact refs that hold an LFS pointer at the top of their tree and the count of the objects that the pointers name, with two git processes for any count of refs.
func ArtifactLFSRefs(ws gitmsg.Workspace) ([]string, int) {
	res, err := git.ExecGit(ws.Dir, []string{"for-each-ref", "--format=%(refname)", "refs/gitmsg/release/"})
	if err != nil {
		log.Warn("read artifact refs", "error", err)
		return nil, 0
	}
	var artifactRefs []string
	for _, ref := range strings.Fields(res.Stdout) {
		if strings.HasSuffix(ref, "/artifacts") {
			artifactRefs = append(artifactRefs, ref)
		}
	}
	if len(artifactRefs) == 0 {
		return nil, 0
	}
	args := []string{"grep", "-z", "-n", "-I", "-E", "--no-color", "--max-depth=0", "--all-match",
		"-e", "^version https://git-lfs\\.github\\.com/spec/v1$", "-e", "^oid sha256:", "-e", "^size [0-9]+$"}
	grep, err := git.ExecGit(ws.Dir, append(args, artifactRefs...))
	if err != nil {
		var gitErr *git.GitError
		if !errors.As(err, &gitErr) || gitErr.Code != 1 {
			log.Warn("read artifact pointers", "error", err)
		}
		return nil, 0
	}
	return pointerRefs(grep.Stdout)
}

// pointerRefs reads the output of git grep -z -n over the artifact refs: a file whose first line is the LFS version line, with an oid and a size, is a pointer.
func pointerRefs(output string) ([]string, int) {
	lines := map[string][]string{}
	var files []string
	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(line, "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[1] == "1" {
			files = append(files, parts[0])
		}
		lines[parts[0]] = append(lines[parts[0]], parts[2])
	}
	var refs []string
	oids := map[string]bool{}
	for _, file := range files {
		oid, _, ok := git.ParseLFSPointer([]byte(strings.Join(lines[file], "\n")))
		ref, _, _ := strings.Cut(file, ":")
		if !ok {
			continue
		}
		oids[oid] = true
		if len(refs) == 0 || refs[len(refs)-1] != ref {
			refs = append(refs, ref)
		}
	}
	return refs, len(oids)
}

// threeColumnSize matches the size that an older SHA256SUMS has as a third column.
var threeColumnSize = regexp.MustCompile(`  \d+$`)

// ExportArtifact writes an artifact of the release that a text names to destPath from its artifact ref (readArtifactRef): an LFS object from the local store, else from address, and a file the ref lacks from the artifact-url of the record (GITRELEASE.md §3.2).
func ExportArtifact(repoDir string, repoURL protocol.RepoID, address protocol.Address, text, filename, destPath string) Result[string] {
	version, item := releaseVersion(repoURL, text)
	return exportArtifact(repoDir, address, version, item, filename, destPath)
}

// ExportArtifacts writes the named files, or each artifact of ListArtifacts when names is empty, of the release that a text names to destDir with one lookup of the release, and calls done with each name and its result; the count is the number of names.
func ExportArtifacts(ws gitmsg.Workspace, text string, names []string, destDir string, done func(name string, res Result[string])) Result[int] {
	version, item := releaseVersion(ws.RepoURL, text)
	if len(names) == 0 {
		list := listArtifacts(ws, version, item)
		if !list.Success {
			return result.ErrFrom[int](list.Error)
		}
		for _, info := range list.Data {
			names = append(names, info.Filename)
		}
	}
	for _, name := range names {
		done(name, exportArtifact(ws.Dir, ws.Address, version, item, name, filepath.Join(destDir, name)))
	}
	return result.Ok(len(names))
}

// exportArtifact writes an artifact of the release of a version and its record, nil for none, to destPath, as ExportArtifact does.
func exportArtifact(repoDir string, address protocol.Address, version string, item *ReleaseItem, filename, destPath string) Result[string] {
	if !PlainFilename(filename) {
		return result.Err[string](result.InvalidArgument, storedNameMessage(filename))
	}
	content, err := git.GetFileContent(repoDir, readArtifactRef(repoDir, version, tagOf(item)), filename)
	if err != nil {
		if item != nil && item.ArtifactURL != "" {
			return exportExternalArtifact(item.ArtifactURL, filename, destPath)
		}
		return result.Err[string]("NOT_FOUND", fmt.Sprintf("artifact %s not found in %s: %s", filename, version, err))
	}
	data := []byte(content)
	if oid, size, ok := git.ParseLFSPointer(data); ok {
		if lfsData, lfsErr := git.ReadLFSObject(repoDir, oid); lfsErr == nil {
			data = lfsData
		} else if address != "" {
			lfsData, fetchErr := git.FetchLFSObject(address, oid, size)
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

// storedNameMessage returns the error text of a stored name of an artifact that is no plain filename.
func storedNameMessage(name string) string {
	return fmt.Sprintf("artifact name %q is not a plain filename: edit the release with a plain filename", name)
}

// externalArtifactNames returns the artifact file names of a release record with an artifact-url, nil for no record or no artifact-url.
func externalArtifactNames(item *ReleaseItem) []string {
	if item == nil || item.ArtifactURL == "" {
		return nil
	}
	return text.SplitCSV(item.Artifacts)
}

// releaseVersion returns the version that keys the stores of the release that a text names in a repository (GetReleaseItemByTagOrVersion), with its record: the version of the release by resolve.VersionOf, else the text by the same rule; the record is nil when no live release has the text as its tag or version.
func releaseVersion(repoURL protocol.RepoID, text string) (string, *ReleaseItem) {
	item, err := GetReleaseItemByTagOrVersion(repoURL, text)
	if err != nil {
		return resolve.VersionOf("", text), nil
	}
	if version := resolve.VersionOf(item.Tag, item.Version); version != "" {
		return version, item
	}
	return resolve.VersionOf("", text), item
}

// artifactRefName returns the artifact ref of a version (GITRELEASE.md §3.1).
func artifactRefName(version string) string {
	return "refs/gitmsg/release/" + version + "/artifacts"
}

// readArtifactRef returns the first artifact ref of a release that exists, else the ref of the version: the ref of the version, then the ref of resolve.VersionLabel of the version, then the ref of the tag, the forms that older code wrote.
func readArtifactRef(repoDir, version, tag string) string {
	for _, name := range []string{version, resolve.VersionLabel(version), tag} {
		if name != "" && refExists(repoDir, artifactRefName(name)) {
			return artifactRefName(name)
		}
	}
	return artifactRefName(version)
}

// tagOf returns the tag of a release record, "" for no record.
func tagOf(item *ReleaseItem) string {
	if item == nil {
		return ""
	}
	return item.Tag
}

// refExists reports whether a ref exists in a repository.
func refExists(repoDir, ref string) bool {
	_, err := git.ReadRef(repoDir, ref)
	return err == nil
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
	out, err := git.ExecGit(ws.Dir, []string{"show", ref + ":SHA256SUMS"})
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
