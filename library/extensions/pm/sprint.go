// sprint.go - Sprint creation and management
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
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

type CreateSprintOptions struct {
	State  SprintState
	Start  time.Time
	End    time.Time
	Labels []string
	Origin *protocol.Origin
}

// CreateSprint creates a new sprint on the PM branch.
func CreateSprint(ws gitmsg.Workspace, title, body string, opts CreateSprintOptions) Result[Sprint] {
	if strings.TrimSpace(title) == "" {
		return result.Err[Sprint](result.InvalidArgument, "sprint title cannot be empty")
	}
	branch := PMBranch

	state := opts.State
	if state == "" {
		state = SprintStatePlanned
	}
	content, err := buildSprintContent(title, body, state, opts.Start, opts.End, opts.Labels, "", "", opts.Origin, nil)
	if err != nil {
		return result.Err[Sprint](result.InvalidArgument, err.Error())
	}
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Sprint]("COMMIT_FAILED", err.Error())
	}

	repoURL := ws.RepoURL
	if err := cacheSprintFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Sprint]("CACHE_FAILED", err.Error())
	}

	item, err := GetPMItem(protocol.CommitKey{RepoURL: repoURL, Hash: hash})
	if err != nil {
		return result.Err[Sprint]("GET_FAILED", err.Error())
	}

	return result.Ok(markSprints(ws, []Sprint{PMItemToSprint(*item)})[0])
}

// GetSprint retrieves a single sprint by reference.
func GetSprint(ws gitmsg.Workspace, sprintRef string) Result[Sprint] {
	item, err := pmItemByRef(ws, sprintRef, string(ItemTypeSprint), false)
	if err != nil {
		return result.Err[Sprint]("NOT_FOUND", notFoundMessage("sprint", sprintRef, err))
	}
	sprint := PMItemToSprint(*item)
	sprint.IssueCount, sprint.ClosedCount = progressOf(memberProgress("sprint"), rowKeyOf(*item).CommitKey)
	return result.Ok(markSprints(ws, []Sprint{sprint})[0])
}

type UpdateSprintOptions struct {
	State   *SprintState
	Start   *time.Time
	End     *time.Time
	Subject *string
	Body    *string
	Labels  *[]string
	Origin  *protocol.Origin
	// Attribution, when set, is appended as a provenance GitMsg-Ref (e.g. an acceptance
	// recording "accepted from <fork> by <author>"). Not set by normal edits.
	Attribution *protocol.Ref
}

// UpdateSprint edits an existing sprint using core versioning.
func UpdateSprint(ws gitmsg.Workspace, sprintRef string, opts UpdateSprintOptions) Result[Sprint] {
	if opts.Subject != nil && strings.TrimSpace(*opts.Subject) == "" {
		return result.Err[Sprint](result.InvalidArgument, "sprint title cannot be empty")
	}
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, sprintRef, string(ItemTypeSprint), true)
	if err != nil {
		return result.Err[Sprint]("NOT_FOUND", notFoundMessage("sprint", sprintRef, err))
	}
	if err := cache.CheckOnBranch(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash}); err != nil {
		return result.Err[Sprint]("NOT_FOUND", err.Error())
	}

	branch := PMBranch

	sprint := PMItemToSprint(*existing)
	state := sprint.State
	start := sprint.Start
	end := sprint.End
	title := sprint.Subject
	body := sprint.Body
	labels := sprint.Labels

	if opts.State != nil {
		state = *opts.State
	}
	if opts.Start != nil {
		start = *opts.Start
	}
	if opts.End != nil {
		end = *opts.End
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
	content, err := buildSprintContent(title, body, state, start, end, labels, canonicalRef, accepts, opts.Origin, refs)
	if err != nil {
		return result.Err[Sprint](result.InvalidArgument, err.Error())
	}
	cache.WaitForSecondAfterLatestVersion(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	signing := gitmsg.SigningOf(ws, false)
	hash, err := git.CreateCommitOnBranch(ws.Dir, git.BranchCommit{Branch: branch, Message: content, Signing: signing})
	if err != nil {
		return result.Err[Sprint]("COMMIT_FAILED", err.Error())
	}

	if err := cacheSprintFromCommit(ws, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repoURL, Hash: hash}, Branch: branch}, signing); err != nil {
		return result.Err[Sprint]("CACHE_FAILED", err.Error())
	}

	item, err := GetPMItem(protocol.CommitKey{RepoURL: existing.RepoURL, Hash: existing.Hash})
	if err != nil {
		return result.Err[Sprint]("GET_FAILED", err.Error())
	}

	return result.Ok(markSprints(ws, []Sprint{PMItemToSprint(*item)})[0])
}

// ActivateSprint sets a sprint to active state.
func ActivateSprint(ws gitmsg.Workspace, sprintRef string) Result[Sprint] {
	active := SprintStateActive
	return UpdateSprint(ws, sprintRef, UpdateSprintOptions{State: &active})
}

// CompleteSprint sets a sprint to completed state.
func CompleteSprint(ws gitmsg.Workspace, sprintRef string) Result[Sprint] {
	completed := SprintStateCompleted
	return UpdateSprint(ws, sprintRef, UpdateSprintOptions{State: &completed})
}

// CancelSprint sets a sprint to canceled state.
func CancelSprint(ws gitmsg.Workspace, sprintRef string) Result[Sprint] {
	canceled := SprintStateCancelled
	return UpdateSprint(ws, sprintRef, UpdateSprintOptions{State: &canceled})
}

// RetractSprint marks a sprint of the workspace repository as retracted, and refuses a sprint of another repository with INVALID_TARGET.
func RetractSprint(ws gitmsg.Workspace, sprintRef string) Result[bool] {
	repoURL := ws.RepoURL
	existing, err := pmItemByRef(ws, sprintRef, string(ItemTypeSprint), true)
	if err != nil {
		return result.Err[bool]("NOT_FOUND", notFoundMessage("sprint", sprintRef, err))
	}
	if existing.RepoURL != repoURL {
		return result.Err[bool]("INVALID_TARGET", "cannot retract a sprint owned by another repository")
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

// SprintListStates gives the state filter of a sprint list: each state that resolve.IsOpen reads as open, or no filter for all.
func SprintListStates(all bool) []string {
	if all {
		return nil
	}
	var states []string
	for _, state := range []string{string(SprintStatePlanned), string(SprintStateActive), string(SprintStateCompleted), string(SprintStateCancelled), string(StateOpen)} {
		if resolve.IsOpen(string(ItemTypeSprint), state) {
			states = append(states, state)
		}
	}
	return states
}

// GetSprintIssues retrieves issues linked to a sprint.
func GetSprintIssues(ws gitmsg.Workspace, sprintID string, states []string) Result[[]Issue] {
	if protocol.ParseRef(sprintID).Value == "" {
		return result.Err[[]Issue]("INVALID_REF", "invalid sprint reference")
	}
	issues, err := memberIssues(sprintID, "sprint", states)
	if err != nil {
		return result.Err[[]Issue]("QUERY_FAILED", err.Error())
	}
	return result.Ok(markIssues(ws, issues))
}

// buildSprintContent formats a sprint message from its fields.
func buildSprintContent(title, body string, state SprintState, start, end time.Time, labels []string, editsRef, accepts string, origin *protocol.Origin, refs []protocol.Ref) (string, error) {
	content := title
	if body != "" {
		content += "\n\n" + body
	}

	fields := map[string]string{
		"type":  string(ItemTypeSprint),
		"state": string(state),
		"start": start.Format("2006-01-02"),
		"end":   end.Format("2006-01-02"),
	}
	if editsRef != "" {
		fields["edits"] = editsRef
	}
	if accepts != "" {
		fields["accepts"] = accepts
	}
	if len(labels) > 0 {
		fields["labels"] = strings.Join(labels, ",")
	}
	protocol.ApplyOrigin(fields, origin)

	header := protocol.Header{
		Ext:        "pm",
		V:          "0.1.0",
		Fields:     fields,
		FieldOrder: sprintFieldOrder,
	}
	return protocol.FormatMessage(content, header, refs)
}

// cacheSprintFromCommit caches one sprint commit as a core commit, its mentions and a PM item, and stores the signer key of a signed write.
func cacheSprintFromCommit(ws gitmsg.Workspace, row cache.RowKey, signing git.Signing) error {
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
	if itemType != string(ItemTypeSprint) {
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
