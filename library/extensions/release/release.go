// release.go - Release public API
package release

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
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
	// AllowDuplicate skips the tag-uniqueness check. Set when the
	// caller has accepted that an existing release with the same tag
	// is OK (e.g., re-creating after a retraction).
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
	// Attribution, when set, is appended as a provenance GitMsg-Ref (e.g. an acceptance
	// recording "accepted from <fork> by <author>"). Not set by normal edits.
	Attribution *protocol.Ref
}

// CreateRelease creates a new release on the release branch. Refuses
// with `DUPLICATE` when a non-retracted release with the same tag
// exists, unless opts.AllowDuplicate is set. Tag uniqueness matters for
// CI/CD lookups by tag.
func CreateRelease(ws gitmsg.Workspace, subject, body string, opts CreateReleaseOptions) Result[Release] {
	workdir := ws.Dir
	if !opts.AllowDuplicate && opts.Tag != "" {
		if existing, err := GetReleaseItemByTagOrVersion(gitmsg.ResolveRepoURL(workdir), opts.Tag); err == nil && existing != nil {
			return result.Err[Release]("DUPLICATE",
				fmt.Sprintf("release with tag %q already exists: pass --allow-duplicate", opts.Tag))
		}
	}
	branch := gitmsg.GetExtBranch(workdir, "release")
	content := buildReleaseContent(subject, body, opts, "", nil)
	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return result.Err[Release]("COMMIT_FAILED", err.Error())
	}

	repoURL := gitmsg.ResolveRepoURL(workdir)
	if err := cacheReleaseFromCommit(ws, repoURL, hash, branch); err != nil {
		return result.Err[Release]("CACHE_FAILED", err.Error())
	}

	item, err := GetReleaseItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Release]("GET_FAILED", err.Error())
	}
	return result.Ok(ReleaseItemToRelease(*item))
}

// EditRelease edits an existing release using core versioning.
func EditRelease(ws gitmsg.Workspace, releaseRef string, opts EditReleaseOptions) Result[Release] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := GetReleaseItemByRef(releaseRef, repoURL)
	if err != nil {
		return result.Err[Release]("NOT_FOUND", notFoundMessage(releaseRef, err))
	}

	branch := gitmsg.GetExtBranch(workdir, "release")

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
	}
	createOpts.Origin = existing.Origin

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
	if opts.Version != nil {
		createOpts.Version = *opts.Version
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
	content := buildReleaseContent(subject, body, createOpts, canonicalRef, refs)

	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return result.Err[Release]("COMMIT_FAILED", err.Error())
	}

	if err := cacheReleaseFromCommit(ws, repoURL, hash, branch); err != nil {
		return result.Err[Release]("CACHE_FAILED", err.Error())
	}

	item, err := GetReleaseItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Release]("GET_FAILED", err.Error())
	}
	return result.Ok(ReleaseItemToRelease(*item))
}

// RetractRelease marks a release as retracted.
func RetractRelease(ws gitmsg.Workspace, releaseRef string) Result[bool] {
	workdir := ws.Dir
	repoURL := gitmsg.ResolveRepoURL(workdir)
	existing, err := GetReleaseItemByRef(releaseRef, repoURL)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", notFoundMessage(releaseRef, err))
	}

	branch := gitmsg.GetExtBranch(workdir, "release")

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)

	header := protocol.Header{
		Ext: "release",
		V:   "0.1.0",
		Fields: map[string]string{
			"edits":     canonicalRef,
			"retracted": "true",
		},
	}
	content := protocol.FormatMessage("", header, nil)

	hash, err := git.CreateCommitOnBranch(workdir, branch, content)
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheReleaseFromCommit(ws, repoURL, hash, branch); err != nil {
		return result.Err[bool]("CACHE_FAILED", err.Error())
	}
	return result.Ok(true)
}

// GetSingleRelease retrieves a single release by reference (full ref, hash prefix, tag, or version).
func GetSingleRelease(releaseRef string) Result[Release] {
	parsed := protocol.ParseRef(releaseRef)
	// Try hash prefix match (fast path for raw hashes)
	hash := parsed.Value
	if hash == "" {
		hash = releaseRef
	}
	item, hashErr := GetReleaseItemByHashPrefix(hash)
	if hashErr == nil {
		return result.Ok(ReleaseItemToRelease(*item))
	}
	// Try full ref match (repo#commit:hash@branch)
	if strings.Contains(releaseRef, "#") || strings.Contains(releaseRef, "://") {
		if item, err := GetReleaseItemByFullRef(releaseRef); err == nil {
			return result.Ok(ReleaseItemToRelease(*item))
		}
	}
	// Fall back to tag or version match
	if item, err := GetReleaseItemByTagOrVersion("", releaseRef); err == nil {
		return result.Ok(ReleaseItemToRelease(*item))
	}
	if !errors.Is(hashErr, sql.ErrNoRows) {
		return result.Err[Release]("NOT_FOUND", hashErr.Error())
	}
	return result.Err[Release]("NOT_FOUND", "release not found: "+releaseRef)
}

// buildReleaseContent formats a release message from its subject, body and options.
func buildReleaseContent(subject, body string, opts CreateReleaseOptions, editsRef string, refs []protocol.Ref) string {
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

// cacheReleaseFromCommit caches one release commit as a core commit and a release item.
func cacheReleaseFromCommit(ws gitmsg.Workspace, repoURL, hash, branch string) error {
	workdir := ws.Dir
	commit, err := git.GetCommit(workdir, hash)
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

	msg := protocol.ParseMessage(commit.Message)
	if !isReleaseMessage(msg) {
		return nil
	}

	editsRef := msg.Header.Fields["edits"]
	isRetracted := msg.Header.Fields["retracted"] == "true"
	if editsRef != "" {
		parsed := protocol.ParseRef(editsRef)
		if parsed.Value != "" {
			canonicalRepoURL := repoURL
			canonicalHash := parsed.Value
			canonicalBranch := branch
			if parsed.Repository != "" {
				canonicalRepoURL = parsed.Repository
			}
			if parsed.Branch != "" {
				canonicalBranch = parsed.Branch
			}
			_ = cache.InsertVersion(repoURL, hash, branch, canonicalRepoURL, canonicalHash, canonicalBranch, isRetracted)
		}
	}

	item := MessageToReleaseItem(msg, repoURL, hash, branch)

	if err := InsertReleaseItem(item); err != nil {
		return err
	}
	// Propagate this edit's resolved extension fields onto its canonical. The
	// commit's core row is inserted before its release_items row exists, so the
	// applyEditToCanonical pass triggered by InsertCommits/InsertVersion can't
	// see the extension columns yet; re-run it now (matches pm's edit path).
	cache.SyncEditExtensionFields([]protocol.ResolvedRef{{RepoURL: repoURL, Hash: hash, Branch: branch}})
	return nil
}

// ReleaseConfig holds release extension configuration.
type ReleaseConfig struct {
	Version           string `json:"version"`
	RequireSignature  bool   `json:"require-signature,omitempty"`
	ChecksumAlgorithm string `json:"checksum-algorithm,omitempty"`
}

// SaveReleaseConfig saves the release extension configuration.
func SaveReleaseConfig(ws gitmsg.Workspace, config ReleaseConfig) error {
	workdir := ws.Dir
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
	return gitmsg.WriteExtConfig(workdir, "release", raw)
}

// GetReleaseConfig reads the release extension configuration.
func GetReleaseConfig(ws gitmsg.Workspace) ReleaseConfig {
	workdir := ws.Dir
	configMap, err := gitmsg.ReadExtConfig(workdir, "release")
	if err != nil || configMap == nil {
		return ReleaseConfig{}
	}
	var config ReleaseConfig
	if v, ok := configMap["version"].(string); ok {
		config.Version = v
	}
	// A config written before booleans were typed holds the string "true".
	config.RequireSignature = fmt.Sprint(configMap["require-signature"]) == "true"
	if v, ok := configMap["checksum-algorithm"].(string); ok {
		config.ChecksumAlgorithm = v
	}
	return config
}
