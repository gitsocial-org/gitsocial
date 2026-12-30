// types.go - Review extension data types
package review

import (
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

type Result[T any] = result.Result[T]

type ItemType string

const (
	ItemTypePullRequest ItemType = "pull-request"
	itemTypeFeedback    ItemType = "feedback"
)

// Spec-defined field ordering per GITREVIEW.md 1.2; accepts and adopts are placed by the core header writer.
var prFieldOrder = []string{"state", "draft", "base", "base-tip", "head", "head-tip", "depends-on", "closes", "merge-base", "merge-head", "reviewers", "labels"}
var feedbackFieldOrder = []string{"pull-request", "commit", "file", "new-line", "new-line-end", "old-line", "old-line-end", "review-state", "suggestion"}

type PRState string

const (
	PRStateOpen   PRState = "open"
	PRStateMerged PRState = "merged"
	PRStateClosed PRState = "closed"
)

type ReviewState string

const (
	ReviewStateApproved         ReviewState = "approved"
	ReviewStateChangesRequested ReviewState = "changes-requested"
)

type MergeStrategy string

const (
	MergeStrategyFF     MergeStrategy = "ff"
	MergeStrategySquash MergeStrategy = "squash"
	MergeStrategyRebase MergeStrategy = "rebase"
	MergeStrategyMerge  MergeStrategy = "merge"
)

type PullRequest struct {
	ID               string
	Repository       protocol.RepoID
	Branch           string
	Author           resolve.Author
	Timestamp        time.Time
	Subject          string
	Body             string
	State            PRState
	IsDraft          bool
	Base             string
	BaseTip          string
	Head             string
	HeadTip          string
	DependsOn        []string
	Closes           []string
	Reviewers        []string
	Labels           []string
	IsEdited         bool
	HasProposedEdits bool
	IsRetracted      bool
	IsUnpushed       bool
	Comments         int
	ReviewSummary    ReviewSummary
	MergeBase        string
	MergeHead        string
	MergedBy         *resolve.Author
	MergedAt         time.Time
	ClosedBy         *resolve.Author
	ClosedAt         time.Time
	Origin           *protocol.Origin
	Adopts           string          // the fork pull request this copy adopts, GITMSG.md 1.5
	Adopter          *resolve.Author // the git author of a copy that shows the author of its original, set when resolve.Adopted finds its section
	Editor           *resolve.Author `json:"-"` // the editor of the latest edit when another person; no key of the JSON output
}

type Feedback struct {
	ID          string
	Repository  protocol.RepoID
	Branch      string
	Author      resolve.Author
	Timestamp   time.Time
	Content     string
	Subject     string
	Body        string
	PullRequest protocol.ResolvedRef
	Commit      string
	File        string
	OldLine     int
	NewLine     int
	OldLineEnd  int
	NewLineEnd  int
	ReviewState ReviewState
	Suggestion  bool
	Labels      []string
	Origin      *protocol.Origin
	IsEdited    bool
	IsRetracted bool
	Comments    int
}

type ReviewSummary struct {
	Approved         int
	ChangesRequested int
	Pending          int
	IsBlocked        bool
	IsApproved       bool
}
