// types.go - PM extension data types
package pm

import (
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

type Result[T any] = result.Result[T]

type ItemType string

const (
	ItemTypeIssue     ItemType = "issue"
	ItemTypeMilestone ItemType = "milestone"
	ItemTypeSprint    ItemType = "sprint"
)

// Spec-defined field ordering per GITPM.md
var issueFieldOrder = []string{"state", "assignees", "due", "milestone", "sprint", "parent", "root", "blocks", "blocked-by", "related", "labels"}
var milestoneFieldOrder = []string{"state", "due", "labels"}
var sprintFieldOrder = []string{"state", "start", "end", "labels"}

type State string

const (
	StateOpen      State = "open"
	StateClosed    State = "closed"
	StateCancelled State = "canceled"
)

type SprintState string

const (
	SprintStatePlanned   SprintState = "planned"
	SprintStateActive    SprintState = "active"
	SprintStateCompleted SprintState = "completed"
	SprintStateCancelled SprintState = "canceled"
)

type Label struct {
	Scope string
	Value string
}

type Issue struct {
	ID               string
	Repository       protocol.RepoID
	Branch           string
	Author           resolve.Author
	Timestamp        time.Time
	Subject          string
	Body             string
	State            State
	Assignees        []string
	Due              *time.Time
	Milestone        *protocol.ResolvedRef
	Sprint           *protocol.ResolvedRef
	Parent           *protocol.ResolvedRef
	Root             *protocol.ResolvedRef
	Blocks           []protocol.ResolvedRef
	BlockedBy        []protocol.ResolvedRef
	Related          []protocol.ResolvedRef
	Labels           []Label
	IsEdited         bool
	HasProposedEdits bool
	IsRetracted      bool
	IsUnpushed       bool
	Comments         int
	Origin           *protocol.Origin
	Adopts           string          // the fork original this copy adopts, GITMSG.md 1.5
	OriginalAuthor   *resolve.Author // the adopted original's author, from the copy's GitMsg-Ref
	OriginalTime     time.Time       // the adopted original's time
}

type Milestone struct {
	ID               string
	Repository       protocol.RepoID
	Branch           string
	Author           resolve.Author
	Timestamp        time.Time
	Title            string
	Body             string
	State            State
	Due              *time.Time
	Labels           []string
	IsEdited         bool
	HasProposedEdits bool
	IsRetracted      bool
	IsUnpushed       bool
	IssueCount       int
	ClosedCount      int
	Origin           *protocol.Origin
}

type Sprint struct {
	ID               string
	Repository       protocol.RepoID
	Branch           string
	Author           resolve.Author
	Timestamp        time.Time
	Title            string
	Body             string
	State            SprintState
	Start            time.Time
	End              time.Time
	Labels           []string
	IsEdited         bool
	HasProposedEdits bool
	IsRetracted      bool
	IsUnpushed       bool
	IssueCount       int
	ClosedCount      int
	Origin           *protocol.Origin
}

type BoardColumn struct {
	Name   string
	Label  string
	WIP    *int
	Issues []Issue
}

type LinkType string

const (
	LinkTypeBlocks    LinkType = "blocks"
	LinkTypeBlockedBy LinkType = "blocked-by"
	LinkTypeRelated   LinkType = "related"
)

type Link struct {
	From cache.RowKey
	To   protocol.ResolvedRef
	Type LinkType
}
