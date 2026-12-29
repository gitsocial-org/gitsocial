// release.go - Release public API
package release

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// ReleaseBranch is the branch release content lives on; it is not configurable (GITRELEASE.md).
const ReleaseBranch = "gitmsg/release"

// releaseFieldOrder declares the spec-defined field ordering for release headers (GITRELEASE.md 1.2).
var releaseFieldOrder = []string{"artifact-url", "artifacts", "checksums", "labels", "prerelease", "sbom", "signed-by", "tag", "version"}

type CreateReleaseOptions struct {
	Tag         string
	Version     string
	Prerelease  bool
	Artifacts   []string
	ArtifactURL string
	Checksums   string
	SignedBy    string
	SBOM        string
	Labels      []string
	// AllowDuplicate skips the check for a live release with the same tag or version.
	AllowDuplicate bool
	Origin         *protocol.Origin
	// Accepts names the cross-repo proposal this mirror accepts (accepts= header).
	Accepts string
}

type EditReleaseOptions struct {
	Subject     *string
	Body        *string
	Tag         *string
	Version     *string
	Prerelease  *bool
	Artifacts   *[]string
	ArtifactURL *string
	Checksums   *string
	SignedBy    *string
	SBOM        *string
	Labels      *[]string
	Origin      *protocol.Origin // the origin of the edit on its source platform; nil writes none
	AuthorTime  time.Time        // the author time of the edit, such as the forge time of an import; zero is the time of the commit
	Imported    bool             // a write of the forge import, which has no signature and no unpushed mark
	// Attribution, when set, is appended as a provenance GitMsg-Ref (e.g. an acceptance
	// recording "accepted from <fork> by <author>"). Not set by normal edits.
	Attribution *protocol.Ref
}

// CreateRelease creates a new release on the release branch. It stores the version by resolve.VersionOf, refuses a version that is not of the spec form with INVALID_ARGUMENT, and refuses with DUPLICATE when a live release of the repository has the same tag or version, unless opts.AllowDuplicate is set.
func CreateRelease(ws gitmsg.Workspace, subject, body string, opts CreateReleaseOptions) Result[Release] {
	if strings.TrimSpace(subject) == "" {
		return result.Err[Release](result.InvalidArgument, "release subject cannot be empty")
	}
	content, err := ReleaseMessage(subject, body, opts)
	if err != nil {
		return result.Err[Release](result.InvalidArgument, err.Error())
	}
	if !opts.AllowDuplicate {
		if derr := duplicateRelease(ws.RepoURL, "", opts.Tag, resolve.VersionOf(opts.Tag, opts.Version)); derr != nil {
			derr.Message += ": pass --allow-duplicate"
			return result.ErrFrom[Release](derr)
		}
	}
	branch := ReleaseBranch
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Release]("COMMIT_FAILED", err.Error())
	}

	repoURL := ws.RepoURL
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Release]("CACHE_FAILED", err.Error())
	}

	item, err := GetReleaseItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Release]("GET_FAILED", err.Error())
	}
	return result.Ok(markReleases(ws, []Release{ReleaseItemToRelease(*item)})[0])
}

// EditRelease edits the release that a text names (findRelease in the workspace repository) using core versioning; a write of the import gets no unpushed mark, because its caller reads no value.
func EditRelease(ws gitmsg.Workspace, releaseRef string, opts EditReleaseOptions) Result[Release] {
	res := editRelease(ws, releaseRef, opts)
	if res.Success && !opts.Imported {
		res.Data = markReleases(ws, []Release{res.Data})[0]
	}
	return res
}

// editRelease is EditRelease with no unpushed mark.
func editRelease(ws gitmsg.Workspace, releaseRef string, opts EditReleaseOptions) Result[Release] {
	if opts.Subject != nil && strings.TrimSpace(*opts.Subject) == "" {
		return result.Err[Release](result.InvalidArgument, "release subject cannot be empty")
	}
	repoURL := ws.RepoURL
	existing, ferr := findRelease(ws, releaseRef, repoURL, true)
	if ferr != nil {
		return result.ErrFrom[Release](ferr)
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[Release]("NOT_FOUND", err.Error())
	}

	branch := ReleaseBranch

	rel := ReleaseItemToRelease(*existing)
	createOpts := CreateReleaseOptions{
		Tag:         rel.Tag,
		Version:     rel.Version,
		Prerelease:  rel.Prerelease,
		Artifacts:   rel.Artifacts,
		ArtifactURL: rel.ArtifactURL,
		Checksums:   rel.Checksums,
		SignedBy:    rel.SignedBy,
		SBOM:        rel.SBOM,
		Labels:      rel.Labels,
		Origin:      opts.Origin,
	}

	subject := rel.Subject
	body := rel.Body

	if opts.Subject != nil {
		subject = *opts.Subject
	}
	if opts.Body != nil {
		body = *opts.Body
	}
	if opts.Tag != nil {
		createOpts.Tag = *opts.Tag
	}
	// An unchanged version is kept as it is, so a form that sends each field can edit a release whose version is not of the spec form.
	if opts.Version != nil && *opts.Version != rel.Version {
		version, verr := writerVersion(*opts.Version)
		if verr != nil {
			return result.ErrFrom[Release](verr)
		}
		createOpts.Version = version
	}
	if derr := changedDuplicate(existing, createOpts.Tag, createOpts.Version); derr != nil {
		return result.ErrFrom[Release](derr)
	}
	// A name or an artifact-url that the edit does not change is kept as stored, so an older record stays editable.
	if aerr := assetFieldsError(changed(opts.Artifacts, rel.Artifacts), changed(opts.Checksums, rel.Checksums), changed(opts.SBOM, rel.SBOM), changed(opts.ArtifactURL, rel.ArtifactURL)); aerr != nil {
		return result.ErrFrom[Release](aerr)
	}
	if opts.Prerelease != nil {
		createOpts.Prerelease = *opts.Prerelease
	}
	if opts.Artifacts != nil {
		createOpts.Artifacts = *opts.Artifacts
	}
	if opts.ArtifactURL != nil {
		createOpts.ArtifactURL = *opts.ArtifactURL
	}
	if opts.Checksums != nil {
		createOpts.Checksums = *opts.Checksums
	}
	if opts.SignedBy != nil {
		createOpts.SignedBy = *opts.SignedBy
	}
	if opts.SBOM != nil {
		createOpts.SBOM = *opts.SBOM
	}
	if opts.Labels != nil {
		createOpts.Labels = *opts.Labels
	}

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	var refs []protocol.Ref
	if opts.Attribution != nil {
		refs = []protocol.Ref{*opts.Attribution}
		createOpts.Accepts = opts.Attribution.Ref
	}
	content, err := buildReleaseContent(subject, body, createOpts, canonicalRef, refs)
	if err != nil {
		return result.Err[Release](result.InvalidArgument, err.Error())
	}

	if opts.AuthorTime.IsZero() {
		cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	}
	signing := gitmsg.SigningOf(ws, opts.Imported)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, AuthorTime: opts.AuthorTime, Signing: signing})
	if err != nil {
		return result.Err[Release]("COMMIT_FAILED", err.Error())
	}

	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Release]("CACHE_FAILED", err.Error())
	}

	item, err := GetReleaseItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Release]("GET_FAILED", err.Error())
	}
	return result.Ok(ReleaseItemToRelease(*item))
}

// RetractRelease marks the release that a text names (findRelease in the workspace repository) as retracted, and refuses a release of another repository with INVALID_TARGET.
func RetractRelease(ws gitmsg.Workspace, releaseRef string) Result[bool] {
	repoURL := ws.RepoURL
	existing, ferr := findRelease(ws, releaseRef, repoURL, true)
	if ferr != nil {
		return result.ErrFrom[bool](ferr)
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("INVALID_TARGET", "cannot retract a release owned by another repository")
	}

	branch := ReleaseBranch

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)

	content, err := protocol.RetractionMessage("release", canonicalRef, nil, nil)
	if err != nil {
		return result.Err[bool](result.InvalidArgument, err.Error())
	}

	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReleaseFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[bool]("CACHE_FAILED", err.Error())
	}
	return result.Ok(true)
}

// GetSingleRelease returns the release that a text names (findRelease), its tag and its version read in each repository.
func GetSingleRelease(ws gitmsg.Workspace, releaseRef string) Result[Release] {
	item, ferr := findRelease(ws, releaseRef, "", false)
	if ferr != nil {
		return result.ErrFrom[Release](ferr)
	}
	return result.Ok(markReleases(ws, []Release{ReleaseItemToRelease(*item)})[0])
}

// findRelease returns the release that a user names by a text: by a reference, else by its tag or its version (GetReleaseItemByTagOrVersion) in a repository, each repository for ""; NOT_FOUND has the error of the reference, and a write stops on ambiguousRelease.
func findRelease(ws gitmsg.Workspace, text string, repoURL protocol.RepoID, write bool) (*ReleaseItem, *result.Error) {
	item, refErr := releaseItemByRef(ws, text, write)
	if refErr == nil {
		return item, nil
	}
	if write {
		if aerr := ambiguousRelease(repoURL, text); aerr != nil {
			return nil, aerr
		}
	}
	if item, err := GetReleaseItemByTagOrVersion(repoURL, text); err == nil {
		return item, nil
	}
	return nil, &result.Error{Code: "NOT_FOUND", Message: notFoundMessage(text, refErr)}
}

// ambiguousRelease returns an error with AMBIGUOUS that names the reference of each release when a text names two or more live releases of a repository by its tag or its version (textMatches); a failed read is logged and blocks nothing.
func ambiguousRelease(repoURL protocol.RepoID, text string) *result.Error {
	items, err := GetReleaseItems(repoURL, "", "", 0)
	if err != nil {
		log.Warn("read the releases of a text", "error", err)
		return nil
	}
	var refs []string
	for _, item := range textMatches(items, text) {
		if ref := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, "", ""); !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	if len(refs) < 2 {
		return nil
	}
	return &result.Error{Code: "AMBIGUOUS", Message: fmt.Sprintf("%q names %d releases: use one of %s", text, len(refs), strings.Join(refs, ", "))}
}

// specVersion is the form of a version that a writer stores (GITRELEASE.md 1.2).
var specVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.]+)?$`)

// IsSpecVersion reports whether a version is of the form that a writer stores: major.minor.patch with an optional -suffix.
func IsSpecVersion(version string) bool {
	return specVersion.MatchString(version)
}

// writerVersion returns the version that a writer stores for a text, by resolve.VersionOf; an error with INVALID_ARGUMENT when it is not of the spec form.
func writerVersion(text string) (string, *result.Error) {
	version := resolve.VersionOf("", text)
	if version != "" && !IsSpecVersion(version) {
		return "", &result.Error{Code: result.InvalidArgument, Message: fmt.Sprintf("version %q is not major.minor.patch with an optional -suffix, such as 1.0.0 or 2.0.0-rc.1", text)}
	}
	return version, nil
}

// PlainFilename reports whether a name of an artifact is a plain filename: not empty, not . or .., with no outer space and no slash, backslash, %, ?, #, comma or control character.
func PlainFilename(name string) bool {
	if name == "" || name == "." || name == ".." || name != strings.TrimSpace(name) || strings.ContainsAny(name, `/\%?#,`) {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// assetFieldsError returns an error with INVALID_ARGUMENT for a name of the artifacts, checksums or sbom field that is no plain filename, or an artifact-url that resolve.AssetURL does not make a link of; a nil field is not checked, and an empty checksums, sbom or artifact-url is none.
func assetFieldsError(artifacts *[]string, checksums, sbom, artifactURL *string) *result.Error {
	var names []string
	if artifacts != nil {
		names = append(names, *artifacts...)
	}
	for _, name := range []*string{checksums, sbom} {
		if name != nil && *name != "" {
			names = append(names, *name)
		}
	}
	for _, name := range names {
		if !PlainFilename(name) {
			return &result.Error{Code: result.InvalidArgument, Message: fmt.Sprintf("artifact name %q is not a plain filename: use a name with no slash, %%, ?, #, comma, control character or outer space", name)}
		}
	}
	if artifactURL != nil && *artifactURL != "" && resolve.AssetURL(*artifactURL, "x") == "" {
		return &result.Error{Code: result.InvalidArgument, Message: fmt.Sprintf("artifact-url %q is not an http or https URL or a path from the root: a path starts with one slash", *artifactURL)}
	}
	return nil
}

// changed returns the value that an edit gives when it differs from the stored value, else nil.
func changed[T any](given *T, stored T) *T {
	if given == nil || reflect.DeepEqual(*given, stored) {
		return nil
	}
	return given
}

// duplicateRelease returns an error with DUPLICATE when a live release of a repository, other than the release with the hash self, has the tag or the version; an empty tag or version is not compared, and a failed read is logged and blocks nothing.
func duplicateRelease(repoURL protocol.RepoID, self, tag, version string) *result.Error {
	items, err := GetReleaseItems(repoURL, "", "", 0)
	if err != nil {
		log.Warn("read the releases for the duplicate check", "error", err)
		return nil
	}
	for _, item := range items {
		switch {
		case item.Hash == self:
		case tag != "" && item.Tag == tag:
			return &result.Error{Code: "DUPLICATE", Message: fmt.Sprintf("release with tag %q already exists", tag)}
		case version != "" && resolve.VersionOf(item.Tag, item.Version) == version:
			return &result.Error{Code: "DUPLICATE", Message: fmt.Sprintf("release with version %q already exists", version)}
		}
	}
	return nil
}

// changedDuplicate returns the error of duplicateRelease for the tag and the version (resolve.VersionOf) that an edit of a release writes, each compared only when the edit changes it.
func changedDuplicate(existing *ReleaseItem, tag, version string) *result.Error {
	after := resolve.VersionOf(tag, version)
	if after == resolve.VersionOf(existing.Tag, existing.Version) {
		after = ""
	}
	if tag == existing.Tag {
		tag = ""
	}
	return duplicateRelease(existing.RepoURL, existing.Hash, tag, after)
}

// ReleaseMessage returns the message of a new release with the version of writerVersion, or the error of writerVersion or assetFieldsError; the forge import writes it too.
func ReleaseMessage(subject, body string, opts CreateReleaseOptions) (string, error) {
	version, verr := writerVersion(opts.Version)
	if verr != nil {
		return "", errors.New(verr.Message)
	}
	opts.Version = version
	if aerr := assetFieldsError(&opts.Artifacts, &opts.Checksums, &opts.SBOM, &opts.ArtifactURL); aerr != nil {
		return "", errors.New(aerr.Message)
	}
	return buildReleaseContent(subject, body, opts, "", nil)
}

// buildReleaseContent formats a release message from its subject, body and options.
func buildReleaseContent(subject, body string, opts CreateReleaseOptions, editsRef string, refs []protocol.Ref) (string, error) {
	content := subject
	if body != "" {
		content += "\n\n" + body
	}

	fields := map[string]string{
		"type": "release",
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if opts.Accepts != "" {
		fields["accepts"] = opts.Accepts
	}
	if opts.ArtifactURL != "" {
		fields["artifact-url"] = opts.ArtifactURL
	}
	if len(opts.Artifacts) > 0 {
		fields["artifacts"] = strings.Join(opts.Artifacts, ",")
	}
	if opts.Checksums != "" {
		fields["checksums"] = opts.Checksums
	}
	if len(opts.Labels) > 0 {
		fields["labels"] = strings.Join(opts.Labels, ",")
	}
	if opts.Prerelease {
		fields["prerelease"] = "true"
	}
	if opts.SBOM != "" {
		fields["sbom"] = opts.SBOM
	}
	if opts.SignedBy != "" {
		fields["signed-by"] = opts.SignedBy
	}
	if opts.Tag != "" {
		fields["tag"] = opts.Tag
	}
	if opts.Version != "" {
		fields["version"] = opts.Version
	}
	protocol.ApplyOrigin(fields, opts.Origin)

	header := protocol.Header{
		Ext:        "release",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: releaseFieldOrder,
	}
	return protocol.FormatMessage(content, header, refs)
}

// cacheReleaseFromCommit caches one release commit as a core commit, its mentions and a release item, and stores the signer key of a signed write.
func cacheReleaseFromCommit(ws gitmsg.Workspace, row cache.RowKey, signing git.Signing) error {
	repoURL, hash, branch := row.RepoURL, row.Hash, row.Branch
	commit, err := git.GetCommit(ws.Dir, hash)
	if err != nil {
		return err
	}

	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        hash,
		RepoURL:     repoURL,
		Branch:      branch,
		AuthorName:  commit.Author,
		AuthorEmail: commit.Email,
		Message:     commit.Message,
		Timestamp:   commit.Timestamp,
	}}); err != nil {
		return fmt.Errorf("insert commit: %w", err)
	}
	identity.StoreKeyOfWrite(ws.Dir, row.CommitKey, signing)

	msg := protocol.ParseMessage(commit.Message)
	notifications.MentionProcessor()(*commit, msg, repoURL, branch)
	if !isReleaseMessage(msg) {
		return nil
	}

	item := MessageToReleaseItem(msg, row)

	if err := InsertReleaseItem(item); err != nil {
		return err
	}
	// Propagate this edit's resolved extension fields onto its canonical. The
	// commit's core row is inserted before its release_items row exists, so the
	// applyEditToCanonical pass triggered by InsertCommits/InsertVersion can't
	// see the extension columns yet; re-run it now (matches pm's edit path).
	cache.SyncEditExtensionFields([]protocol.CommitKey{{RepoURL: repoURL, Hash: hash}})
	return nil
}

// ReleaseConfig holds release extension configuration.
type ReleaseConfig struct {
	Version string `json:"version"`
}

// SaveReleaseConfig saves the release extension configuration.
func SaveReleaseConfig(ws gitmsg.Workspace, config ReleaseConfig) error {
	if config.Version == "" {
		config.Version = "0.1.0"
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	return gitmsg.WriteExtConfig(ws.Dir, "release", raw)
}
