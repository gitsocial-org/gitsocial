// view_pr_history_diff.go - History diff view for pull request descriptions
package tuireview

import (
	"fmt"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// newPRHistoryDiffView creates a HistoryDiffView wired to PR description history.
func newPRHistoryDiffView(workdir string) *tuicore.HistoryDiffView {
	return tuicore.NewHistoryDiffView(workdir, tuicore.HistoryDiffConfig{
		Context:    tuicore.ReviewPRHistoryDiff,
		TitleIcon:  protocol.TypeGlyph("pull-request", ""),
		Title:      "PR Diff",
		Load:       loadPRHistoryVersions,
		EnablePush: true,
	})
}

// loadPRHistoryVersions reads "prID" from route params, loads message history,
// and projects each version to a DiffVersion. Uses the same gitmsg.GetHistory
// path as every other history-diff loader (issue, release, memo) so the diff
// renders the full metadata block (base, head, tips, state, reviewers, ...)
// from ver.Fields rather than a hand-picked subset.
func loadPRHistoryVersions(workdir string, params map[string]string) ([]tuicore.DiffVersion, error) {
	prID := params["prID"]
	if prID == "" {
		return nil, fmt.Errorf("no pull request in the route")
	}
	parsed := protocol.ParseRef(prID)
	if parsed.Value == "" {
		return nil, fmt.Errorf("invalid ref: %s", prID)
	}
	branch := parsed.Branch
	if branch == "" {
		branch = review.ReviewBranch
	}
	ref := protocol.CreateRef(protocol.RefTypeCommit, parsed.Value, parsed.Repository, branch)
	versions, err := gitmsg.GetHistory(ref, gitmsg.ReadWorkspace(workdir).RepoURL)
	if err != nil {
		return nil, err
	}
	return tuicore.MessageDiffVersions(versions), nil
}
