// types.go - Social extension data types
package social

import (
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// The codes of a list member that the readers of an add and a remove decide on.
const (
	CodeRepositoryExists   = "REPOSITORY_EXISTS"
	CodeRepositoryNotFound = "REPOSITORY_NOT_FOUND"
)

// Result names the result type every social API returns.
type Result[T any] = result.Result[T]

// success wraps data in a successful result.
func success[T any](data T) Result[T] { return result.Ok(data) }

// failure builds a failed result from an error code and message.
func failure[T any](code, message string) Result[T] { return result.Err[T](code, message) }

// failureWithDetails builds a failed result carrying the underlying error.
func failureWithDetails[T any](code, message string, details interface{}) Result[T] {
	return result.ErrWithDetails[T](code, message, details)
}

type Interactions struct {
	Comments int
	Reposts  int
	Quotes   int
}

type Display struct {
	RepositoryName     string
	CommitHash         string
	TotalReposts       int
	IsUnpushed         bool
	IsWorkspacePost    bool
	FollowsYou         bool
	IsNotificationRead bool
	IsVerified         bool
	// IsEditorVerified marks a latest edit by another person that identity.VerifiedItem covers.
	IsEditorVerified bool
	ForgeSignedHost  string `json:"-"` // the forge that signed a code commit with its own key, read by the load
	Badge            string
	UserEmail        string // Current user's email for own-post detection in rendering
	ShowEmail        bool   // Whether to show email in card header
	Workdir          string // a key of the --json output of a post, no longer written
}

type Post struct {
	ID              string
	Repository      protocol.RepoID
	Branch          string
	Author          resolve.Author
	Timestamp       time.Time
	Content         string
	Type            PostType
	CleanContent    string
	OriginalPostID  string
	ParentCommentID string
	EditOf          string
	EditorName      string
	EditorEmail     string
	// Latest edit commit's ref, whose marks identity.VerifiedItemBatch reads.
	EditRepoURL      protocol.RepoID
	EditHash         string
	EditBranch       string
	IsRetracted      bool
	IsProposal       bool   // in a history, an edit of another repository than that of the item
	HistoryNumber    int    `json:",omitempty"` // in a history, the number of resolve.HistoryLabels
	HistoryLabel     string `json:",omitempty"` // in a history, the label of resolve.HistoryLabels
	IsEdited         bool
	HasProposedEdits bool
	Depth            int
	Interactions     Interactions
	Remote           string
	IsVirtual        bool
	IsStale          bool
	IsWorkspacePost  bool
	Display          Display
	// OriginalExtension and OriginalType come from the GitMsg-Ref, for cross-extension navigation.
	OriginalExtension string
	OriginalType      string
	// HeaderExt, HeaderType and HeaderState are the item's own header fields, which route its detail view.
	HeaderExt   string
	HeaderType  string
	HeaderState string
	// Action is the timeline action of the commit ("" for a content entry), ActionSubject the subject of the item it acts on, and Closes the issues a merge closes.
	Action        string
	ActionSubject string
	Closes        []string
	// Labels carries scoped tags parsed from the GitMsg `labels` header field.
	Labels []string
	Origin *protocol.Origin
}

type List struct {
	ID                string
	Name              string
	Version           string
	Repositories      []string
	IsUnpushed        bool
	IsFollowedLocally bool
}

type RepositoryType string

const repoTypeOther RepositoryType = "other"

type Repository struct {
	ID            string
	URL           protocol.RepoID
	Name          string
	Path          string
	Branch        string
	DefaultBranch string
	Type          RepositoryType
	LastFetchTime *time.Time
	FetchedRanges []FetchedRange
	RemoteName    string
	Lists         []string
}

type FetchedRange struct {
	Start string
	End   string
}

type LogEntryType string

const (
	logTypePost       LogEntryType = "post"
	logTypeComment    LogEntryType = "comment"
	logTypeRepost     LogEntryType = "repost"
	logTypeQuote      LogEntryType = "quote"
	logTypeListCreate LogEntryType = "list-create"
	logTypeListDelete LogEntryType = "list-delete"
	logTypeConfig     LogEntryType = "config"
	logTypeMetadata   LogEntryType = "metadata"
)

// LogEntryTypes gives the type of each entry of a log, in the order of the help.
func LogEntryTypes() []string {
	return []string{string(logTypePost), string(logTypeComment), string(logTypeRepost), string(logTypeQuote), string(logTypeListCreate), string(logTypeListDelete), string(logTypeConfig), string(logTypeMetadata)}
}

type LogEntry struct {
	Hash       string
	Timestamp  time.Time
	Author     resolve.Author
	Type       LogEntryType
	Details    string
	Repository string
	PostID     string
}

type RelatedRepository struct {
	Repository
	Relationships RelationshipInfo
}

type RelationshipInfo struct {
	SharedLists   []string
	SharedAuthors []string
}

type NotificationType string

const (
	notificationTypeComment NotificationType = "comment"
	notificationTypeRepost  NotificationType = "repost"
	notificationTypeQuote   NotificationType = "quote"
	NotificationTypeFollow  NotificationType = "follow"
	// NotificationTypeActivity is a timeline row of a repository at the notification level all.
	NotificationTypeActivity NotificationType = "activity"
)

type Notification struct {
	ID         string
	Type       NotificationType
	Item       *Post
	TargetID   string
	Actor      resolve.Author
	ActorRepo  protocol.RepoID
	Branch     string
	ListID     string
	CommitHash string
	Timestamp  time.Time
	IsRead     bool
	// OriginalSubject is the first line of the original of a comment, repost or quote, "" when the original is not in the cache.
	OriginalSubject string
}

type notificationFilter struct {
	UnreadOnly bool
	Types      []NotificationType
	Limit      int
}
