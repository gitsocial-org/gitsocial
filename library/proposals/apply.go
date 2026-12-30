// apply.go - The accept of a cross-repository proposal: the same-repository edit of the owner that applies the changes of the proposal through the writer of the extension
package proposals

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// Result aliases the shared Result type for user-facing codes.
type Result[T any] = result.Result[T]

// Outcome describes the mirror edit produced by accepting a proposal.
type Outcome struct {
	Ext           string          // canonical extension (pm, release, review)
	CanonicalRef  string          // the owner's canonical the mirror edits
	MirrorRepoURL protocol.RepoID // the same-repo mirror edit's coordinates
	MirrorHash    string
	MirrorBranch  string
}

// applyProposal writes the same-repository edit of the owner that accepts a proposal of a canonical of this workspace, or writes nothing and returns an error; proposalRef names the proposing edit.
func applyProposal(ws gitmsg.Workspace, proposalRef string) Result[Outcome] {
	edit, ok := proposalKey(proposalRef)
	if !ok {
		return invalidRef()
	}
	ver, err := cache.GetCanonical(edit)
	if err != nil {
		return result.Err[Outcome]("LOOKUP_FAILED", err.Error())
	}
	if ver == nil {
		return result.Err[Outcome]("NOT_A_PROPOSAL", "ref is not an edit of any canonical")
	}
	if ver.Edit.RepoURL == ver.Canonical.RepoURL {
		return result.Err[Outcome]("NOT_A_PROPOSAL", "edit is already same-repo, nothing to accept")
	}
	if ver.Canonical.RepoURL != ws.RepoURL {
		return result.Err[Outcome]("NOT_OWNER", "you do not own this item's canonical")
	}
	canonical := protocol.CommitKey{RepoURL: ver.Canonical.RepoURL, Hash: ver.Canonical.Hash}
	if lv, lerr := cache.GetLatestVersion(canonical); lerr == nil && lv.IsRetracted {
		return result.Err[Outcome]("CANONICAL_RETRACTED", "the item has been retracted")
	}
	proposalCommit, err := cache.GetCommit(edit)
	if err != nil {
		return result.Err[Outcome]("LOOKUP_FAILED", "proposal: "+err.Error())
	}
	pMsg := protocol.ParseMessage(proposalCommit.Message)
	if pMsg == nil {
		return result.Err[Outcome]("PARSE_FAILED", "proposal message is not a GitMsg")
	}
	first, baseline, current, err := ownerVersions(canonical, proposalCommit.Timestamp)
	if err != nil {
		return result.Err[Outcome]("LOOKUP_FAILED", "versions: "+err.Error())
	}
	ext := first.Header.Ext
	typ := resolve.ItemType(ext, first.Header.Fields["type"])
	if ext != "pm" && ext != "release" && ext != "review" {
		return result.Err[Outcome]("UNSUPPORTED_EXT", fmt.Sprintf("accept not supported for %q", ext))
	}
	base := versionFields(baseline)
	changed, apply, conflicts := mergeFields(inheritedReferences(versionFields(pMsg), base, canonical.RepoURL), base, versionFields(current), edit.RepoURL, canonical.RepoURL)
	canonicalRef := protocol.CreateRef(protocol.RefTypeCommit, ver.Canonical.Hash, ver.Canonical.RepoURL, ver.Canonical.Branch)
	// The attribution keeps the identity, the fields and the content of the proposal after the fork is deleted (GITMSG.md 1.5).
	snapshotFields := map[string]string{}
	for k, v := range pMsg.Header.Fields {
		if k == "edits" || k == "accepts" || v == "" {
			continue
		}
		snapshotFields[k] = v
	}
	attribution := &protocol.Ref{
		Ext:      pMsg.Header.Ext,
		Ref:      protocol.CreateRef(protocol.RefTypeCommit, edit.Hash, edit.RepoURL, proposalCommit.Branch),
		V:        "0.1.0",
		Author:   proposalCommit.AuthorName,
		Email:    proposalCommit.AuthorEmail,
		Time:     protocol.RefTime(proposalCommit.Timestamp),
		Fields:   snapshotFields,
		Metadata: protocol.QuoteContent(pMsg.Content),
	}
	write, unknown, dateErr := writer(ws, ext, typ, canonicalRef, apply, edit.RepoURL, attribution)
	switch {
	case write == nil:
		return result.Err[Outcome]("UNSUPPORTED_TYPE", fmt.Sprintf("accept not supported for %s type %q", ext, typ))
	case len(changed) == 0:
		return noDelta()
	case len(unknown) > 0:
		slices.Sort(unknown)
		return result.Err[Outcome]("UNSUPPORTED_FIELD", fmt.Sprintf("the accept cannot apply %s: decline the proposal", fieldNames(unknown)))
	case len(conflicts) > 0:
		return result.Err[Outcome]("CONFLICT", fmt.Sprintf("the owner changed %s after the proposal: edit the item or decline the proposal", fieldNames(conflicts)))
	case dateErr != nil:
		return result.ErrFrom[Outcome](dateErr)
	}
	res := write()
	if res.Success {
		if lv, lverr := cache.GetLatestVersion(canonical); lverr == nil && lv.HasEdits {
			if mirror, ok, err := cache.LiveRow(lv.CommitKey); err == nil && ok {
				res.Data.MirrorRepoURL, res.Data.MirrorHash, res.Data.MirrorBranch = mirror.RepoURL, mirror.Hash, mirror.Branch
			}
		}
	}
	return res
}

// fieldNames returns the names of fields for a message: "the field a" or "the fields a, b".
func fieldNames(names []string) string {
	if len(names) == 1 {
		return "the field " + names[0]
	}
	return "the fields " + strings.Join(names, ", ")
}

// proposalKey returns the commit key of the edit that a proposal reference names through resolve.RefKey; ok is false for a reference with no repository and no branch text, which names no proposal.
func proposalKey(proposalRef string) (protocol.CommitKey, bool) {
	key, ok := resolve.RefKey(proposalRef, "")
	if !ok || (key.RepoURL == "" && key.Branch == "") {
		return protocol.CommitKey{}, false
	}
	return protocol.CommitKey{RepoURL: key.RepoURL, Hash: key.Hash}, true
}

// writer returns the write of the owner with the changes of a proposal of repository from through the writer of the item type, the changes that the type has no case for and the error of a date that does not parse; write is nil for a type that the accept does not apply.
func writer(ws gitmsg.Workspace, ext, typ, canonicalRef string, apply map[string]string, from protocol.RepoID, attribution *protocol.Ref) (write func() Result[Outcome], unknown []string, dateErr *result.Error) {
	switch ext + "/" + typ {
	case "pm/issue":
		opts, unknown, dateErr := issueOptions(apply, from)
		opts.Attribution = attribution
		return func() Result[Outcome] { return outcome(pm.UpdateIssue(ws, canonicalRef, opts), "pm", canonicalRef) }, unknown, dateErr
	case "pm/milestone":
		opts, unknown, dateErr := milestoneOptions(apply)
		opts.Attribution = attribution
		return func() Result[Outcome] { return outcome(pm.UpdateMilestone(ws, canonicalRef, opts), "pm", canonicalRef) }, unknown, dateErr
	case "pm/sprint":
		opts, unknown, dateErr := sprintOptions(apply)
		opts.Attribution = attribution
		return func() Result[Outcome] { return outcome(pm.UpdateSprint(ws, canonicalRef, opts), "pm", canonicalRef) }, unknown, dateErr
	case "release/release":
		opts, unknown := releaseOptions(apply)
		opts.Attribution = attribution
		return func() Result[Outcome] {
			return outcome(release.EditRelease(ws, canonicalRef, opts), "release", canonicalRef)
		}, unknown, nil
	case "review/pull-request":
		opts, unknown := prOptions(apply, from)
		opts.Attribution = attribution
		return func() Result[Outcome] {
			return outcome(review.UpdatePR(ws, canonicalRef, opts), "review", canonicalRef)
		}, unknown, nil
	}
	return nil, nil, nil
}

// issueOptions returns the options of the issue writer for the changes of a proposal of repository from, the changes that it has no case for and the error of a date.
func issueOptions(apply map[string]string, from protocol.RepoID) (opts pm.UpdateIssueOptions, unknown []string, dateErr *result.Error) {
	for name, v := range apply {
		ref, refs := fullRef(v, from), fullRefs(v, from)
		switch name {
		case "subject":
			opts.Subject = &v
		case "body":
			opts.Body = &v
		case "state":
			s := pm.State(resolve.ItemState(v))
			opts.State = &s
		case "assignees":
			a := text.SplitCSV(v)
			opts.Assignees = &a
		case "due":
			d, err := dateField(name, v, true)
			dateErr = cmp.Or(dateErr, err)
			opts.Due = &d
		case "milestone":
			opts.Milestone = &ref
		case "sprint":
			opts.Sprint = &ref
		case "parent":
			opts.Parent = &ref
		case "root":
			opts.Root = &ref
		case "blocks":
			opts.Blocks = &refs
		case "blocked-by":
			opts.BlockedBy = &refs
		case "related":
			opts.Related = &refs
		case "labels":
			l := pm.ParseLabels(v)
			opts.Labels = &l
		default:
			unknown = append(unknown, name)
		}
	}
	return opts, unknown, dateErr
}

// milestoneOptions returns the options of the milestone writer for the changes of a proposal, the changes that it has no case for and the error of a date.
func milestoneOptions(apply map[string]string) (opts pm.UpdateMilestoneOptions, unknown []string, dateErr *result.Error) {
	for name, v := range apply {
		switch name {
		case "subject":
			opts.Subject = &v
		case "body":
			opts.Body = &v
		case "state":
			s := pm.State(resolve.ItemState(v))
			opts.State = &s
		case "due":
			d, err := dateField(name, v, true)
			dateErr = cmp.Or(dateErr, err)
			opts.Due = &d
		case "labels":
			l := text.SplitCSV(v)
			opts.Labels = &l
		default:
			unknown = append(unknown, name)
		}
	}
	return opts, unknown, dateErr
}

// sprintOptions returns the options of the sprint writer for the changes of a proposal, the changes that it has no case for and the error of a date; a sprint must have its start and end.
func sprintOptions(apply map[string]string) (opts pm.UpdateSprintOptions, unknown []string, dateErr *result.Error) {
	for name, v := range apply {
		switch name {
		case "subject":
			opts.Subject = &v
		case "body":
			opts.Body = &v
		case "state":
			s := pm.SprintState(resolve.ItemState(v))
			opts.State = &s
		case "start", "end":
			d, err := dateField(name, v, false)
			dateErr = cmp.Or(dateErr, err)
			if name == "start" {
				opts.Start = &d
			} else {
				opts.End = &d
			}
		case "labels":
			l := text.SplitCSV(v)
			opts.Labels = &l
		default:
			unknown = append(unknown, name)
		}
	}
	return opts, unknown, dateErr
}

// releaseOptions returns the options of the release writer for the changes of a proposal and the changes that it has no case for.
func releaseOptions(apply map[string]string) (opts release.EditReleaseOptions, unknown []string) {
	for name, v := range apply {
		switch name {
		case "subject":
			opts.Subject = &v
		case "body":
			opts.Body = &v
		case "tag":
			opts.Tag = &v
		case "version":
			opts.Version = &v
		case "prerelease":
			b := v == "true"
			opts.Prerelease = &b
		case "artifacts":
			l := text.SplitCSV(v)
			opts.Artifacts = &l
		case "artifact-url":
			opts.ArtifactURL = &v
		case "checksums":
			opts.Checksums = &v
		case "signed-by":
			opts.SignedBy = &v
		case "sbom":
			opts.SBOM = &v
		case "labels":
			l := text.SplitCSV(v)
			opts.Labels = &l
		default:
			unknown = append(unknown, name)
		}
	}
	return opts, unknown
}

// prOptions returns the options of the pull request writer for the changes of a proposal of repository from and the changes that it has no case for.
func prOptions(apply map[string]string, from protocol.RepoID) (opts review.UpdatePROptions, unknown []string) {
	for name, v := range apply {
		branch, refs, list := fullBranch(v, from), fullRefs(v, from), text.SplitCSV(v)
		switch name {
		case "subject":
			opts.Subject = &v
		case "body":
			opts.Body = &v
		case "base":
			opts.Base = &branch
		case "head":
			opts.Head = &branch
		case "base-tip":
			opts.BaseTip = &v
		case "head-tip":
			opts.HeadTip = &v
		case "depends-on":
			opts.DependsOn = &refs
		case "closes":
			opts.Closes = &refs
		case "reviewers":
			opts.Reviewers = &list
		case "labels":
			opts.Labels = &list
		default:
			unknown = append(unknown, name)
		}
	}
	return opts, unknown
}

// dateField returns the date of a date field of a proposal, the zero time for an empty field when clearable is set, and an error that names the field for each other value.
func dateField(name, value string, clearable bool) (time.Time, *result.Error) {
	if value == "" && clearable {
		return time.Time{}, nil
	}
	d, err := time.Parse(time.DateOnly, strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, &result.Error{Code: "UNSUPPORTED_FIELD", Message: fmt.Sprintf("the accept cannot apply the field %s: %q is not a date", name, value)}
	}
	return d, nil
}

// outcome converts an extension's typed Result into an Outcome.
func outcome[T any](res result.Result[T], ext, canonicalRef string) Result[Outcome] {
	if !res.Success {
		return result.ErrFrom[Outcome](res.Error)
	}
	return result.Ok(Outcome{Ext: ext, CanonicalRef: canonicalRef})
}

// invalidRef returns the error of a proposal reference that names no proposal.
func invalidRef() Result[Outcome] {
	return result.Err[Outcome]("INVALID_REF", "proposal ref must be <url>#commit:<hash> with 12 or more lowercase hex characters in the hash")
}

// noDelta returns the error a proposal with no acceptable change takes.
func noDelta() Result[Outcome] {
	return result.Err[Outcome]("NO_DELTA", "proposal makes no acceptable change")
}
