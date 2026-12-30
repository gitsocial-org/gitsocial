// milestone.go - Milestone creation and management
package pm

import (
	"cmp"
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
)

type CreateMilestoneOptions struct {
	State  State
	Due    *time.Time
	Labels []string
	// AllowDuplicate skips the title-uniqueness check. Set when the
	// caller has accepted that an existing milestone with the same
	// title is OK (e.g., re-creating after a retraction).
	AllowDuplicate bool
	Origin         *protocol.Origin
}

// CreateMilestone creates a new milestone on the PM branch. Refuses with
// `DUPLICATE` when a non-retracted milestone with the same title exists,
// unless opts.AllowDuplicate is set.
func CreateMilestone(ws gitmsg.Workspace, title, body string, opts CreateMilestoneOptions) Result[Milestone] {
	if strings.TrimSpace(title) == "" {
		return result.Err[Milestone](result.InvalidArgument, "milestone title cannot be empty")
	}
	branch := PMBranch
	repoURL := ws.RepoURL

	if !opts.AllowDuplicate {
		existing := getMilestones(repoURL, branch, nil, "", 0)
		if existing.Success {
			for _, m := range existing.Data {
				if m.Subject == title {
					return result.Err[Milestone]("DUPLICATE",
						fmt.Sprintf("milestone %q already exists: pass --allow-duplicate", title))
				}
			}
		}
	}

	content, err := MilestoneMessage(title, body, opts)
	if err != nil {
		return result.Err[Milestone](result.InvalidArgument, err.Error())
	}
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Milestone]("COMMIT_FAILED", err.Error())
	}

	if err := cacheMilestoneFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Milestone]("CACHE_FAILED", err.Error())
	}

	item, err := GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Milestone]("GET_FAILED", err.Error())
	}

	return result.Ok(markMilestones(ws, []Milestone{PMItemToMilestone(*item)})[0])
}

// GetMilestone retrieves a single milestone by reference.
func GetMilestone(ws gitmsg.Workspace, milestoneRef string) Result[Milestone] {
	item, err := pmItemByRef(ws, milestoneRef, string(ItemTypeMilestone), false)
	if err != nil {
		return result.Err[Milestone]("NOT_FOUND", notFoundMessage("milestone", milestoneRef, err))
	}
	milestone := PMItemToMilestone(*item)
	milestone.IssueCount, milestone.ClosedCount = progressOf(memberProgress("milestone"), rowKeyOf(*item).CommitKey)
	return result.Ok(markMilestones(ws, []Milestone{milestone})[0])
}

type UpdateMilestoneOptions struct {
	State      *State
	Due        *time.Time // a zero time clears the due date
	Subject    *string
	Body       *string
	Labels     *[]string
	Origin     *protocol.Origin
	AuthorTime time.Time // the author time of the edit, such as the forge time of an import; zero is the time of the commit
	Imported   bool      // a write of the forge import, which has no signature and no unpushed mark
	// Attribution, when set, is appended as a provenance GitMsg-Ref (e.g. an acceptance
	// recording "accepted from <fork> by <author>"). Not set by normal edits.
	Attribution *protocol.Ref
}

// UpdateMilestone edits an existing milestone using core versioning; a write of the import gets no unpushed mark, because its caller reads no value.
func UpdateMilestone(ws gitmsg.Workspace, milestoneRef string, opts UpdateMilestoneOptions) Result[Milestone] {
	res := updateMilestone(ws, milestoneRef, opts)
	if res.Success && !opts.Imported {
		res.Data = markMilestones(ws, []Milestone{res.Data})[0]
	}
	return res
}

// updateMilestone is UpdateMilestone with no unpushed mark.
func updateMilestone(ws gitmsg.Workspace, milestoneRef string, opts UpdateMilestoneOptions) Result[Milestone] {
	if opts.Subject != nil && strings.TrimSpace(*opts.Subject) == "" {
		return result.Err[Milestone](result.InvalidArgument, "milestone title cannot be empty")
	}
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, milestoneRef, string(ItemTypeMilestone), true)
	if err != nil {
		return result.Err[Milestone]("NOT_FOUND", notFoundMessage("milestone", milestoneRef, err))
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[Milestone]("NOT_FOUND", err.Error())
	}

	branch := PMBranch

	milestone := PMItemToMilestone(*existing)
	state := milestone.State
	due := milestone.Due
	title := milestone.Subject
	body := milestone.Body
	labels := milestone.Labels

	if opts.State != nil {
		state = *opts.State
	}
	if opts.Due != nil {
		due = nonZero(opts.Due)
	}
	if opts.Subject != nil {
		title = *opts.Subject
	}
	if opts.Body != nil {
		body = *opts.Body
	}
	if opts.Labels != nil {
		labels = *opts.Labels
	}

	canonicalRef := protocol.LocalizeRef(
		protocol.CreateRef(protocol.RefTypeCommit, existing.Hash, existing.RepoURL, existing.Branch),
		repoURL,
	)
	var refs []protocol.Ref
	accepts := ""
	if opts.Attribution != nil {
		refs = []protocol.Ref{*opts.Attribution}
		accepts = opts.Attribution.Ref
	}
	content, err := buildMilestoneContent(title, body, state, due, labels, canonicalRef, accepts, opts.Origin, refs)
	if err != nil {
		return result.Err[Milestone](result.InvalidArgument, err.Error())
	}
	if opts.AuthorTime.IsZero() {
		cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	}
	signing := gitmsg.SigningOf(ws, opts.Imported)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, AuthorTime: opts.AuthorTime, Signing: signing})
	if err != nil {
		return result.Err[Milestone]("COMMIT_FAILED", err.Error())
	}

	if err := cacheMilestoneFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Milestone]("CACHE_FAILED", err.Error())
	}

	item, err := GetPMItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Milestone]("GET_FAILED", err.Error())
	}

	return result.Ok(PMItemToMilestone(*item))
}

// CloseMilestone changes a milestone's state to closed.
func CloseMilestone(ws gitmsg.Workspace, milestoneRef string) Result[Milestone] {
	closed := StateClosed
	return UpdateMilestone(ws, milestoneRef, UpdateMilestoneOptions{State: &closed})
}

// ReopenMilestone changes a milestone's state to open.
func ReopenMilestone(ws gitmsg.Workspace, milestoneRef string) Result[Milestone] {
	open := StateOpen
	return UpdateMilestone(ws, milestoneRef, UpdateMilestoneOptions{State: &open})
}

// CancelMilestone changes a milestone's state to canceled.
func CancelMilestone(ws gitmsg.Workspace, milestoneRef string) Result[Milestone] {
	canceled := StateCancelled
	return UpdateMilestone(ws, milestoneRef, UpdateMilestoneOptions{State: &canceled})
}

// RetractMilestone marks a milestone of the workspace repository as retracted, and refuses a milestone of another repository with INVALID_TARGET.
func RetractMilestone(ws gitmsg.Workspace, milestoneRef string) Result[bool] {
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, milestoneRef, string(ItemTypeMilestone), true)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", notFoundMessage("milestone", milestoneRef, err))
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("INVALID_TARGET", "cannot retract a milestone owned by another repository")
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

// GetMilestoneIssues retrieves issues linked to a milestone.
func GetMilestoneIssues(ws gitmsg.Workspace, milestoneID string, states []string) Result[[]Issue] {
	if protocol.ParseRef(milestoneID).Value == "" {
		return result.Err[[]Issue]("INVALID_REF", "invalid milestone reference")
	}
	issues, err := memberIssues(milestoneID, "milestone", states)
	if err != nil {
		return result.Err[[]Issue]("QUERY_FAILED", err.Error())
	}
	return result.Ok(markIssues(ws, issues))
}

// nonZero returns a time, nil for a zero time.
func nonZero(t *time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return t
}

// MilestoneMessage returns the message of a new milestone, open when opts gives no state; the forge import writes it too.
func MilestoneMessage(title, body string, opts CreateMilestoneOptions) (string, error) {
	return buildMilestoneContent(title, body, cmp.Or(opts.State, StateOpen), opts.Due, opts.Labels, "", "", opts.Origin, nil)
}

// buildMilestoneContent formats a milestone message from its fields.
func buildMilestoneContent(title, body string, state State, due *time.Time, labels []string, editsRef, accepts string, origin *protocol.Origin, refs []protocol.Ref) (string, error) {
	content := title
	if body != "" {
		content += "\n\n" + body
	}

	fields := map[string]string{
		"type":  string(ItemTypeMilestone),
		"state": string(state),
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if accepts != "" {
		fields["accepts"] = accepts
	}
	if due != nil {
		fields["due"] = due.Format("2006-01-02")
	}
	if len(labels) > 0 {
		fields["labels"] = strings.Join(labels, ",")
	}
	protocol.ApplyOrigin(fields, origin)

	header := protocol.Header{
		Ext:        "pm",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: milestoneFieldOrder,
	}
	return protocol.FormatMessage(content, header, refs)
}

// cacheMilestoneFromCommit caches one milestone commit as a core commit, its mentions and a PM item, and stores the signer key of a signed write.
func cacheMilestoneFromCommit(ws gitmsg.Workspace, row cache.RowKey, signing git.Signing) error {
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
	if msg == nil || msg.Header.Ext != "pm" {
		return nil
	}

	itemType := msg.Header.Fields["type"]
	if itemType != string(ItemTypeMilestone) {
		return nil
	}

	// Store pm_items with commit's own coordinates (view resolves to latest edit)
	item := MessageToPMItem(msg, row)

	if err := InsertPMItem(item); err != nil {
		return err
	}
	cache.SyncEditExtensionFields([]protocol.CommitKey{{RepoURL: repoURL, Hash: hash}})
	return nil
}
