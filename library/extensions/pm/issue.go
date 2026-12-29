// issue.go - Issue creation and management
package pm

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

type CreateIssueOptions struct {
	State     State
	Assignees []string
	Due       *time.Time
	Milestone string
	Sprint    string
	Parent    string
	Root      string
	Blocks    []string
	BlockedBy []string
	Related   []string
	Labels    []Label
	Origin    *protocol.Origin
	// Accepts names the cross-repo proposal this same-repo mirror edit accepts;
	// emitted as the accepts= header field (GITMSG.md §1.5).
	Accepts string
	// Adopts names the fork original this copy adopts (GITMSG.md §1.5).
	Adopts string
}

// CreateIssue creates a new issue on the PM branch.
func CreateIssue(ws gitmsg.Workspace, subject, body string, opts CreateIssueOptions) Result[Issue] {
	if strings.TrimSpace(subject) == "" {
		return result.Err[Issue](result.InvalidArgument, "issue subject cannot be empty")
	}
	branch := PMBranch

	repoURL := ws.RepoURL
	if err := resolveIssueRefs(ws, &opts); err != nil {
		return result.Err[Issue]("NOT_FOUND", err.Error())
	}

	if opts.Parent != "" && opts.Root == "" {
		if err := resolveHierarchy(ws, &opts, ""); err != nil {
			return result.Err[Issue](CodeInvalidParent, err.Error())
		}
	}

	content, err := IssueMessage(subject, body, opts)
	if err != nil {
		return result.Err[Issue](result.InvalidArgument, err.Error())
	}
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Issue]("COMMIT_FAILED", err.Error())
	}
	if err := cacheIssueFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Issue]("CACHE_FAILED", err.Error())
	}

	item, err := GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Issue]("GET_FAILED", err.Error())
	}

	return result.Ok(markIssues(ws, []Issue{PMItemToIssue(*item)})[0])
}

// resolveIssueRefs rewrites the ref fields of a new issue to the workspace-relative refs its header stores, through resolveGivenRefs; a parent with no root is left to resolveHierarchy.
func resolveIssueRefs(ws gitmsg.Workspace, opts *CreateIssueOptions) error {
	given := UpdateIssueOptions{Milestone: &opts.Milestone, Sprint: &opts.Sprint, Parent: &opts.Parent, Blocks: &opts.Blocks, BlockedBy: &opts.BlockedBy, Related: &opts.Related}
	if opts.Root != "" {
		given.Root = &opts.Root
	}
	resolved, err := resolveGivenRefs(ws, given, CreateIssueOptions{})
	if err != nil {
		return err
	}
	opts.Milestone, opts.Sprint, opts.Parent = *resolved.Milestone, *resolved.Sprint, *resolved.Parent
	opts.Blocks, opts.BlockedBy, opts.Related = *resolved.Blocks, *resolved.BlockedBy, *resolved.Related
	if resolved.Root != nil {
		opts.Root = *resolved.Root
	}
	return nil
}

// resolveGivenRefs rewrites each reference field that an edit gives to the workspace-relative ref its header stores, with the type of the item that each field names; a reference to the commit of a value that the item stores in that field keeps the stored text, and a parent with no root is left to resolveHierarchy.
func resolveGivenRefs(ws gitmsg.Workspace, opts UpdateIssueOptions, stored CreateIssueOptions) (UpdateIssueOptions, error) {
	fields := []struct {
		value    **string
		name     string
		itemType ItemType
		stored   string
	}{{&opts.Milestone, "milestone", ItemTypeMilestone, stored.Milestone}, {&opts.Sprint, "sprint", ItemTypeSprint, stored.Sprint}, {&opts.Root, "root", ItemTypeIssue, stored.Root}, {&opts.Parent, "parent", ItemTypeIssue, stored.Parent}}
	if opts.Root == nil {
		fields = fields[:3]
	}
	for _, field := range fields {
		if *field.value != nil {
			resolved, err := ResolveHeaderRef(ws, **field.value, field.name, field.itemType, []string{field.stored})
			if err != nil {
				return opts, err
			}
			*field.value = &resolved
		}
	}
	for _, field := range []struct {
		value  **[]string
		name   string
		stored []string
	}{{&opts.Blocks, "blocks", stored.Blocks}, {&opts.BlockedBy, "blocked-by", stored.BlockedBy}, {&opts.Related, "related", stored.Related}} {
		if *field.value != nil {
			resolved, err := ResolveHeaderRefs(ws, **field.value, field.name, ItemTypeIssue, field.stored)
			if err != nil {
				return opts, err
			}
			*field.value = &resolved
		}
	}
	return opts, nil
}

// GetIssue returns the issue that a reference from a user names, read by pmItemByRef.
func GetIssue(ws gitmsg.Workspace, issueRef string) Result[Issue] {
	item, err := pmItemByRef(ws, issueRef, string(ItemTypeIssue), false)
	if err != nil {
		return result.Err[Issue]("NOT_FOUND", notFoundMessage("issue", issueRef, err))
	}
	return result.Ok(markIssues(ws, []Issue{PMItemToIssue(*item)})[0])
}

type UpdateIssueOptions struct {
	State      *State
	Assignees  *[]string
	Due        *time.Time // a zero time clears the due date
	Milestone  *string
	Sprint     *string
	Parent     *string
	Root       *string
	Blocks     *[]string
	BlockedBy  *[]string
	Related    *[]string
	Labels     *[]Label
	Subject    *string
	Body       *string
	Origin     *protocol.Origin
	AuthorTime time.Time // the author time of the edit, such as the forge time of an import; zero is the time of the commit
	Imported   bool      // a write of the forge import, which has no signature and no unpushed mark
	// Attribution, when set, is appended as a provenance GitMsg-Ref (e.g. an acceptance
	// recording "accepted from <fork> by <author>"). Not set by normal edits.
	Attribution *protocol.Ref
}

// UpdateIssue edits an existing issue using core versioning; a write of the import gets no unpushed mark, because its caller reads no value.
func UpdateIssue(ws gitmsg.Workspace, issueRef string, opts UpdateIssueOptions) Result[Issue] {
	res := updateIssue(ws, issueRef, opts)
	if res.Success && !opts.Imported {
		res.Data = markIssues(ws, []Issue{res.Data})[0]
	}
	return res
}

// updateIssue is UpdateIssue with no unpushed mark.
func updateIssue(ws gitmsg.Workspace, issueRef string, opts UpdateIssueOptions) Result[Issue] {
	if opts.Subject != nil && strings.TrimSpace(*opts.Subject) == "" {
		return result.Err[Issue](result.InvalidArgument, "issue subject cannot be empty")
	}
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, issueRef, string(ItemTypeIssue), true)
	if err != nil {
		return result.Err[Issue]("NOT_FOUND", notFoundMessage("issue", issueRef, err))
	}
	// A change to a fork original the workspace has adopted edits the copy instead (GITMSG.md 1.5).
	if existing.RepoURL != repoURL {
		if copied := findAdoptedCopy(ws, rowKeyOf(*existing).CommitKey); copied != nil {
			existing = copied
		}
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[Issue]("NOT_FOUND", err.Error())
	}

	branch := PMBranch

	issue := PMItemToIssue(*existing)
	createOpts := CreateIssueOptions{
		State:     issue.State,
		Assignees: issue.Assignees,
		Due:       issue.Due,
		Labels:    issue.Labels,
	}
	// A carried reference keeps its stored text; a stored value that is no commit reference is not carried.
	carried := func(ref *protocol.ResolvedRef) string {
		if ref == nil || !protocol.ValidateHash(ref.Hash) {
			return ""
		}
		return social.LocalItemRef(ws, *ref)
	}
	createOpts.Milestone, createOpts.Sprint = carried(issue.Milestone), carried(issue.Sprint)
	createOpts.Parent, createOpts.Root = carried(issue.Parent), carried(issue.Root)
	// Seed link refs from the issue's own forward header declarations only.
	// issue.BlockedBy / issue.Related carry reverse-edge contributions for
	// display/query union semantics (GITPM.md §links: blocks/blocked-by are
	// directional inverses); serializing those into the edit's header would
	// fabricate links the author never declared. GetLinks returns only this
	// issue's forward-declared links. Failing here must abort the edit:
	// proceeding would drop the issue's declared links from the new header.
	links, err := GetLinks(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Issue]("LINKS_FAILED", fmt.Sprintf("load issue links: %v", err))
	}
	for _, l := range links {
		ref := carried(&l.To)
		if ref == "" {
			continue
		}
		switch l.Type {
		case LinkTypeBlocks:
			createOpts.Blocks = append(createOpts.Blocks, ref)
		case LinkTypeBlockedBy:
			createOpts.BlockedBy = append(createOpts.BlockedBy, ref)
		case LinkTypeRelated:
			createOpts.Related = append(createOpts.Related, ref)
		}
	}
	stored := createOpts
	if opts, err = resolveGivenRefs(ws, opts, stored); err != nil {
		return result.Err[Issue]("NOT_FOUND", err.Error())
	}

	subject := issue.Subject
	body := issue.Body
	// The first change to a registered fork's issue adopts it; any other repository's issue gets a proposal.
	adopt := existing.RepoURL != repoURL && gitmsg.IsWorkspaceOrFork(ws, existing.RepoURL)
	// An edit writes only the origin that its caller gives, and a copy keeps the origin of its original (GITMSG.md 1.5).
	createOpts.Origin = opts.Origin
	if adopt {
		createOpts.Origin = existing.Origin
	}
	forkRef := protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch)
	var adoptedRef protocol.Ref
	if adopt {
		adoptedRef = adoptedRefSection(existing, subject, body, forkRef)
	}

	if opts.State != nil {
		createOpts.State = *opts.State
	}
	if opts.Assignees != nil {
		createOpts.Assignees = *opts.Assignees
	}
	if opts.Due != nil {
		createOpts.Due = nonZero(opts.Due)
	}
	if opts.Milestone != nil {
		createOpts.Milestone = *opts.Milestone
	}
	if opts.Sprint != nil {
		createOpts.Sprint = *opts.Sprint
	}
	selfRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	if opts.Parent != nil {
		createOpts.Parent = *opts.Parent
		if opts.Root == nil {
			if err := resolveHierarchy(ws, &createOpts, selfRef); err != nil {
				return result.Err[Issue](CodeInvalidParent, err.Error())
			}
		}
	}
	// A new parent or root of the workspace that keeps its given text gets the self and cycle check of resolveHierarchy.
	for _, given := range []struct {
		value  *string
		stored string
	}{{opts.Parent, stored.Parent}, {opts.Root, stored.Root}} {
		if opts.Root == nil || given.value == nil || *given.value == given.stored || protocol.ParseRef(*given.value).Repository != "" {
			continue
		}
		if _, _, err := DeriveHierarchy(ws, *given.value, selfRef); err != nil {
			return result.Err[Issue](CodeInvalidParent, err.Error())
		}
	}
	if opts.Root != nil {
		createOpts.Root = *opts.Root
	}
	if opts.Blocks != nil {
		createOpts.Blocks = *opts.Blocks
	}
	if opts.BlockedBy != nil {
		createOpts.BlockedBy = *opts.BlockedBy
	}
	if opts.Related != nil {
		createOpts.Related = *opts.Related
	}
	if opts.Labels != nil {
		createOpts.Labels = *opts.Labels
	}
	if opts.Subject != nil {
		subject = *opts.Subject
	}
	if opts.Body != nil {
		body = *opts.Body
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
	var content string
	if adopt {
		createOpts.Adopts = forkRef
		content, err = buildIssueContentWithEdits(subject, body, createOpts, "", append([]protocol.Ref{adoptedRef}, refs...))
	} else {
		content, err = buildIssueContentWithEdits(subject, body, createOpts, canonicalRef, refs)
	}
	if err != nil {
		return result.Err[Issue](result.InvalidArgument, err.Error())
	}

	if opts.AuthorTime.IsZero() && !adopt {
		cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	}
	signing := gitmsg.SigningOf(ws, opts.Imported)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, AuthorTime: opts.AuthorTime, Signing: signing})
	if err != nil {
		return result.Err[Issue]("COMMIT_FAILED", err.Error())
	}

	if err := cacheIssueFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Issue]("CACHE_FAILED", err.Error())
	}
	if adopt {
		copied, err := GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
		if err != nil {
			return result.Err[Issue]("GET_FAILED", err.Error())
		}
		return result.Ok(PMItemToIssue(*copied))
	}

	// Return the canonical issue with updated content
	item, err := GetPMItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Issue]("GET_FAILED", err.Error())
	}

	return result.Ok(PMItemToIssue(*item))
}

// CloseIssue changes an issue's state to closed. Refuses if the
// canonical issue has been retracted (a teammate may have retracted it
// concurrently between when the close was requested and when it ran).
func CloseIssue(ws gitmsg.Workspace, issueRef string) Result[Issue] {
	repoURL := ws.RepoURL
	ref := protocol.ResolveRefWithDefaults(issueRef, repoURL, PMBranch)
	if ref.Hash != "" {
		if retracted, _ := IsItemRetracted(protocol.CommitKey{RepoURL: ref.RepoURL, Hash: ref.Hash}); retracted {
			return result.Err[Issue]("RETRACTED",
				"cannot close a retracted issue")
		}
	}
	closed := StateClosed
	return UpdateIssue(ws, issueRef, UpdateIssueOptions{State: &closed})
}

// ReopenIssue changes an issue's state to open.
func ReopenIssue(ws gitmsg.Workspace, issueRef string) Result[Issue] {
	open := StateOpen
	return UpdateIssue(ws, issueRef, UpdateIssueOptions{State: &open})
}

// RetractIssue marks an issue of the workspace repository as retracted, and refuses an issue of another repository with INVALID_TARGET.
func RetractIssue(ws gitmsg.Workspace, issueRef string) Result[bool] {
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, issueRef, string(ItemTypeIssue), true)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", notFoundMessage("issue", issueRef, err))
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("INVALID_TARGET", "cannot retract an issue owned by another repository")
	}

	branch := PMBranch

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	content, err := protocol.RetractionMessage("pm", canonicalRef, nil, nil)
	if err != nil {
		return result.Err[bool](result.InvalidArgument, err.Error())
	}

	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[bool]("COMMIT_FAILED", err.Error())
	}
	if err := cacheIssueFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[bool]("CACHE_FAILED", err.Error())
	}

	return result.Ok(true)
}

// IssueMessage returns the message of a new issue from options whose references are in the header form; the forge import writes it too.
func IssueMessage(subject, body string, opts CreateIssueOptions) (string, error) {
	return buildIssueContentWithEdits(subject, body, opts, "", nil)
}

// buildIssueContentWithEdits formats an issue message that edits a canonical ref.
func buildIssueContentWithEdits(subject, body string, opts CreateIssueOptions, editsRef string, refs []protocol.Ref) (string, error) {
	content := subject
	if body != "" {
		content += "\n\n" + body
	}

	state := opts.State
	if state == "" {
		state = StateOpen
	}

	fields := map[string]string{
		"type":  string(ItemTypeIssue),
		"state": string(state),
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if opts.Accepts != "" {
		fields["accepts"] = opts.Accepts
	}
	if opts.Adopts != "" {
		fields["adopts"] = opts.Adopts
	}
	if len(opts.Assignees) > 0 {
		fields["assignees"] = strings.Join(opts.Assignees, ",")
	}
	if opts.Due != nil {
		fields["due"] = opts.Due.Format("2006-01-02")
	}
	if opts.Milestone != "" {
		fields["milestone"] = opts.Milestone
	}
	if opts.Sprint != "" {
		fields["sprint"] = opts.Sprint
	}
	if opts.Parent != "" {
		fields["parent"] = opts.Parent
	}
	if opts.Root != "" {
		fields["root"] = opts.Root
	}
	if len(opts.Blocks) > 0 {
		fields["blocks"] = strings.Join(opts.Blocks, ",")
	}
	if len(opts.BlockedBy) > 0 {
		fields["blocked-by"] = strings.Join(opts.BlockedBy, ",")
	}
	if len(opts.Related) > 0 {
		fields["related"] = strings.Join(opts.Related, ",")
	}
	if len(opts.Labels) > 0 {
		labelStrs := make([]string, len(opts.Labels))
		for i, l := range opts.Labels {
			if l.Scope != "" {
				labelStrs[i] = l.Scope + "/" + l.Value
			} else {
				labelStrs[i] = l.Value
			}
		}
		fields["labels"] = strings.Join(labelStrs, ",")
	}
	protocol.ApplyOrigin(fields, opts.Origin)

	header := protocol.Header{
		Ext:        "pm",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: issueFieldOrder,
	}
	return protocol.FormatMessage(content, header, refs)
}

// cacheIssueFromCommit caches one issue commit as a core commit, its mentions and a PM item, and stores the signer key of a signed write.
func cacheIssueFromCommit(ws gitmsg.Workspace, row cache.RowKey, signing git.Signing) error {
	repoURL, hash, branch := row.RepoURL, row.Hash, row.Branch
	commit, err := git.GetCommit(ws.Dir, hash)
	if err != nil {
		return err
	}

	// Insert into core_commits first (extracts edits field and populates version table)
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
	if msg == nil || msg.Header.Ext != "pm" {
		return nil // Not a PM item, skip caching
	}

	// Store pm_items with commit's own coordinates (view resolves to latest edit)
	item := MessageToPMItem(msg, row)

	if err := InsertPMItem(item); err != nil {
		return err
	}

	// Propagate mutable fields from edit to canonical (extension row now exists)
	cache.SyncEditExtensionFields([]protocol.CommitKey{{RepoURL: repoURL, Hash: hash}})

	// Parse and store links
	blocks := ParseRefList(msg.Header.Fields["blocks"], repoURL, branch)
	blockedBy := ParseRefList(msg.Header.Fields["blocked-by"], repoURL, branch)
	related := ParseRefList(msg.Header.Fields["related"], repoURL, branch)
	if len(blocks) > 0 || len(blockedBy) > 0 || len(related) > 0 {
		return InsertLinks(rowKeyOf(item), blocks, blockedBy, related)
	}
	return nil
}
