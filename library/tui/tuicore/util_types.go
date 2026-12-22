// util_types.go - Message types, function signatures, and DisplayItem interface for views
package tuicore

import (
	colorlib "image/color"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"charm.land/lipgloss/v2"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// ItemType identifies the extension and type of a DisplayItem for navigation routing.
type ItemType struct {
	Extension string // "social", "pm", "review", etc.
	Type      string // "post", "comment", "issue", "milestone", etc.
}

// itemToCardFunc renders items of a specific ext/type to Cards.
// Extensions register these for their types; unknown types fall back to defaultItemToCard.
type itemToCardFunc func(data any, resolver ItemResolver) Card

// dimmedCheckFunc checks if an item should be rendered dimmed.
// Extensions register these for their types.
type dimmedCheckFunc func(data any) bool

// Navigation messages
type NavigateMsg struct {
	Location    Location
	Action      navAction
	SourcePath  string // Source view path for detail navigation
	SourceIndex int    // Current index in source list
	SourceTotal int    // Total items in source list
	SearchQuery string // Search query for highlighting in detail view
	KeepFocus   bool   // Don't switch focus to content (used for nav-panel auto-preview)
}

type navAction int

const (
	NavPush navAction = iota
	NavReplace
	NavBack
)

type FocusMsg struct {
	Panel int
}

// Fetch trigger
type TriggerFetchMsg struct{}

// WorkspaceFetchModeMsg carries pre-flight branch info for workspace mode choice.
type WorkspaceFetchModeMsg struct {
	Branches []string
}

// WorkspaceInitializedMsg signals the startup quick sync finished; Err is set
// when the sync failed and cache-backed views may render stale data.
type WorkspaceInitializedMsg struct {
	Err error
}

// DisplayItem is the interface for any item that can be displayed in a CardList.
// Extensions implement this to provide items for display.
type DisplayItem interface {
	ItemID() string
	ItemType() ItemType
	ToCard(resolver ItemResolver) Card
	Timestamp() time.Time
	IsDimmed() bool
}

// ItemResolver resolves item IDs to DisplayItems (for nested items like parent posts)
type ItemResolver func(itemID string) (DisplayItem, bool)

// Item is a universal DisplayItem that wraps any extension data.
// It uses registered CardRenderers to convert to Card format.
type Item struct {
	ID                   string    // Canonical ref: repo#commit:hash@branch
	Ext                  string    // Extension: "social", "pm", etc.
	Type                 string    // Type within extension: "post", "issue", etc.
	Time                 time.Time // Item timestamp
	Data                 any       // Extension-specific data (social.Post, pm.Issue, etc.)
	OriginalExt          string    // For cross-extension refs (e.g., social comment on pm issue)
	OriginalType         string
	OriginalID           string // ID of the referenced item for cross-extension navigation
	VerifiedEmail        string // the email that the author mark of identity.VerifiedItem covers, as the load found it; "" for no mark
	EditorVerifiedEmail  string // the email that the editor mark covers, for a card that shows the editor
	AdopterName          string // the adopter of a copy, for a card that shows the adopter
	AdopterVerifiedEmail string // the email that the adopter mark covers
}

// ItemID returns the item's unique identifier.
func (i Item) ItemID() string { return i.ID }

// ItemType returns the extension and type for navigation routing.
// For cross-extension items (e.g., comments on PM issues, or PM items in social cache),
// returns the original's type for correct navigation to detail views.
func (i Item) ItemType() ItemType {
	if i.OriginalExt != "" {
		return ItemType{Extension: i.OriginalExt, Type: i.OriginalType}
	}
	return ItemType{Extension: i.Ext, Type: i.Type}
}

// ToCard converts the item to a Card using the registered renderer.
func (i Item) ToCard(resolver ItemResolver) Card {
	renderer := GetItemToCardFunc(ItemType{Extension: i.Ext, Type: i.Type})
	card := renderer(i.Data, resolver)
	if i.VerifiedEmail != "" {
		card.Header.VerifiedEmail = i.VerifiedEmail
	}
	if i.EditorVerifiedEmail != "" {
		card.Header.EditorVerifiedEmail = i.EditorVerifiedEmail
	}
	if i.AdopterName != "" {
		card.Header.AdopterName, card.Header.AdopterVerifiedEmail = i.AdopterName, i.AdopterVerifiedEmail
	}
	return card
}

// Timestamp returns the item's creation time.
func (i Item) Timestamp() time.Time { return i.Time }

// IsDimmed returns whether the item should be rendered dimmed.
func (i Item) IsDimmed() bool {
	checker := GetDimmedCheckFunc(ItemType{Extension: i.Ext, Type: i.Type})
	return checker(i.Data)
}

// NewItem creates a universal Item from extension-specific data.
func NewItem(id, ext, itemType string, timestamp time.Time, data any) Item {
	return Item{
		ID:   id,
		Ext:  ext,
		Type: itemType,
		Time: timestamp,
		Data: data,
	}
}

// SearchResult holds search results for the search view.
type SearchResult struct {
	Workspace     gitmsg.Workspace // the value of the search, for the nested items of its cards
	Items         []DisplayItem
	Total         int
	TotalSearched int
	HasMore       bool
}

// SearchFunc searches for items matching a query.
type SearchFunc func(workdir, query string, limit, offset int) (SearchResult, error)

// NotificationMeta holds metadata for a notification (for mark-read operations).
type NotificationMeta struct {
	RepoURL   protocol.RepoID // with Hash, the key of the event
	Hash      string
	Branch    string
	Type      string          // "comment", "repost", "quote", "mention", "follow"
	ActorRepo protocol.RepoID // for follow notifications
	IsRead    bool
	Condition bool // has no read state
}

// NotificationsResult holds notifications for the notifications view.
type NotificationsResult struct {
	Workspace gitmsg.Workspace // the value of the load, for the nested items of its cards
	Items     []DisplayItem
	Meta      []NotificationMeta // parallel to Items
}

// GetNotificationsFunc loads notifications.
type GetNotificationsFunc func(workdir string, unreadOnly bool) (NotificationsResult, error)

// MarkReadFunc marks a notification as read at the time of the value.
type MarkReadFunc func(ws gitmsg.Workspace, repoURL protocol.RepoID, hash string) error

// MarkUnreadFunc marks a notification as unread.
type MarkUnreadFunc func(repoURL protocol.RepoID, hash string) error

// MarkAllReadFunc marks all notifications as read in bulk.
type MarkAllReadFunc func(workdir string) error

// MarkAllUnreadFunc marks all notifications as unread in bulk.
type MarkAllUnreadFunc func(workdir string) error

// ResolveItemFunc resolves an item ID to a DisplayItem with the workspace value of the last load.
type ResolveItemFunc func(ws gitmsg.Workspace, itemID string) (DisplayItem, bool)

// SourceNavigateMsg is sent when navigating to prev/next item in detail view.
type SourceNavigateMsg struct {
	Offset       int                      // -1 for previous, +1 for next
	MakeLocation func(id string) Location // Builds the detail location from an item ID
}

// UnreadCountMsg is sent with unread notification count
type UnreadCountMsg struct {
	Count int
}

// UnpushedCountMsg is sent with unpushed posts count
type UnpushedCountMsg struct {
	Count int
}

// LFSPushCompletedMsg is sent when the LFS push of L completes: the remotes, the objects of the artifact refs, the count not sent and the cause.
type LFSPushCompletedMsg struct {
	Remotes []string
	Objects int
	Unsent  int
	Err     string
}

// CacheSizeMsg is sent with cache size
type CacheSizeMsg struct {
	Size string
}

// NavVisibilityMsg requests showing/hiding the nav panel (e.g., fullscreen diff mode)
type NavVisibilityMsg struct {
	Hidden bool
}

// LogErrorMsg adds an entry to the session error log via the Update loop.
type LogErrorMsg struct {
	Severity logSeverity
	Message  string
	Context  string
}

// ExportArtifactMsg requests exporting a release artifact to the downloads directory.
type ExportArtifactMsg struct {
	RepoURL  protocol.RepoID
	Version  string
	Filename string
}

// ClickMsg is a click on a desktop message of this TUI: the commit ref of its item, "" for a summary or a follow, and the time it arrived.
type ClickMsg struct {
	Ref string
	At  time.Time
}

// HeaderPart is a segment of a card subtitle, optionally linked to a navigation target.
type HeaderPart struct {
	Text string
	Link *Location // nil = plain text, non-nil = clickable
}

// CardStat is a single stat entry, optionally linked to a navigation target.
type CardStat struct {
	Text string
	Link *Location
}

// CardLink is a resolved link from a card's title, subtitle, or stats.
type CardLink struct {
	Label    string
	Location Location
}

// Card is a generic, extension-agnostic display unit that can represent
// social posts, PM issues, PR reviews, or any other item type.
type Card struct {
	Header       CardHeader
	Content      CardContent
	Stats        []CardStat
	Nested       []NestedCard
	ContentLinks []CardLink // Links extracted from body text (populated during rendering)
}

// AllLinks lists the links of a card with its stats shown, in the order RenderCard marks them.
func (c Card) AllLinks() []CardLink {
	return c.Links(true)
}

// Links lists the links of a card in the order RenderCard marks them: title, subtitle, body, then the stats when they are shown.
func (c Card) Links(showStats bool) []CardLink {
	var links []CardLink
	if c.Header.TitleLink != nil {
		links = append(links, CardLink{Label: c.Header.Title, Location: *c.Header.TitleLink})
	}
	for _, p := range c.Header.Subtitle {
		if p.Link != nil {
			links = append(links, CardLink{Label: p.Text, Location: *p.Link})
		}
	}
	links = append(links, c.ContentLinks...)
	if !showStats {
		return links
	}
	for _, s := range c.Stats {
		if s.Link != nil {
			links = append(links, CardLink{Label: s.Text, Location: *s.Link})
		}
	}
	return links
}

// CardHeader contains the title line information
type CardHeader struct {
	Title                string       // "Author Name" or "Issue #123"
	TitleIsSubject       bool         // the title is a subject and names no person, so the email of the author mark follows the mark
	TitleLink            *Location    // Navigation target when title is clicked
	Subtitle             []HeaderPart // Structured subtitle parts joined with " · "
	Badge                string       // Optional: "reposted", "replied", "closed", etc.
	Icon                 string       // TypeGlyph of the item, or a notification mark: "@", "*", "!"
	IsMe                 bool         // True if authored by current user (cyan title)
	IsMutualFollow       bool         // True if mutual follow (gold title)
	IsOwnRepo            bool         // True if item is from the workspace repository (cyan title)
	IsAssigned           bool         // True if assigned to current user (purple title)
	IsEdited             bool         // True if post has been edited
	EditedBy             string       // Display name of last editor when distinct from the author
	HasProposedEdits     bool         // True if a cross-repo edit proposes changes awaiting the owner's review
	IsRetracted          bool         // True if post has been deleted
	IsStale              bool         // True if commit no longer exists in live branch
	VerifiedEmail        string       // the email that the binding of the commit covers; the ⚿ mark shows when it is set
	EditorVerifiedEmail  string       // the editor email that the binding of the latest edit by a distinct editor covers; the ⚿ mark next to EditedBy
	AdopterName          string       // the git author of a copy that shows the author of its original, after the editor
	AdopterVerifiedEmail string       // the email that the adopter mark covers; the ⚿ mark next to AdopterName
	ForgeSignedHost      string       // the forge that signed the code commit with its own key; the dim ⚿ mark when VerifiedEmail is empty
}

// BadgeStyle returns the style for the verified ⚿ badge, mirroring the
// author's relationship color so the title and badge read as one visual unit.
// Default (no relationship) maps to the IdentityFollowing palette, matching
// the title's default color.
func (h CardHeader) BadgeStyle(dimmed bool) lipgloss.Style {
	var c colorlib.Color
	switch {
	case h.IsMe:
		c = IdentityMe
		if dimmed {
			c = identityMeMuted
		}
	case h.IsAssigned:
		c = identityAssigned
		if dimmed {
			c = identityAssignedMuted
		}
	case h.IsOwnRepo:
		c = identityOwnRepo
		if dimmed {
			c = identityOwnRepoMuted
		}
	case h.IsMutualFollow:
		c = identityMutual
		if dimmed {
			c = identityMutualMuted
		}
	default:
		c = IdentityFollowing
		if dimmed {
			c = identityMuted
		}
	}
	return lipgloss.NewStyle().Foreground(c)
}

// TitleStyle returns the title style for the author's relationship, muted when dimmed.
func (h CardHeader) TitleStyle(dimmed bool) lipgloss.Style {
	if h.IsMe {
		if dimmed {
			return mutedMeTitle
		}
		return MeTitle
	}
	if h.IsAssigned {
		if dimmed {
			return mutedAssignedTitle
		}
		return assignedTitle
	}
	if h.IsOwnRepo {
		if dimmed {
			return mutedOwnRepoTitle
		}
		return ownRepoTitle
	}
	if h.IsMutualFollow {
		if dimmed {
			return mutedMutualTitle
		}
		return MutualTitle
	}
	if dimmed {
		return mutedTitle
	}
	return Title
}

// CardContent contains the body text and rendering options
type CardContent struct {
	Text string
}

// NestedCard represents an embedded card (parent, original, related, etc.)
type NestedCard struct {
	Card     Card
	Position string // "before" or "after" main content
	MaxLines int    // 0 = use default (5)
}

// CardOptions controls how a card is rendered
type CardOptions struct {
	MaxLines      int              // 0 = default (5), 1 = single line, -1 = unlimited
	ShowStats     bool             // Whether to show stats line
	Selected      bool             // Whether card is currently selected
	Width         int              // Width for padding/separator
	Separator     bool             // Whether to render separator line at bottom
	Dimmed        bool             // Whether to render with dim styling
	Bold          bool             // Bold content styling
	Retracted     bool             // Whether post is deleted/retracted (dim + background)
	Indent        string           // Prefix for indented threads
	WrapWidth     int              // Word wrap width (0 = no wrap)
	Markdown      bool             // Use glamour markdown rendering
	Raw           bool             // Disable all rendering (markdown and math)
	CommitMessage string           // When set, replaces body with full commit message (raw display)
	HighlightText string           // Text to highlight in content
	Anchors       *AnchorCollector // When set, zone-marks linked parts for mouse interaction
}
