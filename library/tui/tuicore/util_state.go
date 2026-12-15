// util_state.go - Shared TUI state including dimensions, focus, fetch status, and view wrapper
package tuicore

import (
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/tui/tuinav"
)

// logSeverity defines the severity of a log entry.
type logSeverity int

const (
	LogSeverityWarn logSeverity = iota
	LogSeverityError
)

// logEntry is a single entry in the TUI error/warning log.
type logEntry struct {
	Time     time.Time
	Severity logSeverity
	Message  string
	Context  string // e.g. "fetch", "push", "settings", "editor"
}

// MessageType defines the type of status message for styling
type MessageType int

const (
	MessageTypeNone    MessageType = iota
	MessageTypeSuccess             // Green
	MessageTypeWarning             // Orange
	MessageTypeError               // Red
)

// SourceContext stores info about the source list when navigating to detail view.
type SourceContext struct {
	Path        string // Source view path (e.g., "/social/timeline")
	Index       int    // Current position in source list
	Total       int    // Total items in source
	SearchQuery string // Search query for highlighting in detail view
}

// State holds shared state accessible to all views.
// Views can read this state but should not mutate it directly.
type State struct {
	// Core paths
	Workdir  string
	CacheDir string

	// ClickSocket is the socket that a click on a desktop message of this TUI writes to
	ClickSocket string

	// Display dimensions
	Width  int
	Height int

	// Focus state
	Focused bool

	// Loading/progress state
	Syncing    bool
	Fetching   bool
	Pushing    bool
	Retracting bool
	Importing  bool

	// Fetch info (for progress display)
	FetchRepos int
	FetchLists int

	// Push info (for progress display)
	PushRemote string

	// Import info (for progress display). Spinner glyph derives from
	// time.Now() in renderImportingFooter, so no frame counter is stored here.
	ImportRepoURL string
	ImportPhase   string // e.g. "Counting", "PM", "Releases", "PRs", "Posts"
	ImportDetail  string // e.g. "45/250" or "23 so far"

	// Status info
	LastFetchTime time.Time
	NewItemCount  int

	// AutoFetchIdleStreak counts consecutive auto-fetches that found nothing new.
	// Drives the exponential back-off interval; reset to 0 when an auto-fetch
	// brings new items.
	AutoFetchIdleStreak int

	// LastFetchErrors holds the error text of each repository of the last fetch, so an automatic fetch logs only a new one.
	LastFetchErrors map[protocol.RepoID]string

	// Messages
	Message     string
	MessageType MessageType
	MessageID   int
	Err         error

	// Choice prompt (app-level choice dialog rendered in footer)
	ChoicePrompt string

	// UI preferences
	ShowEmailOnCards bool

	// The wrap and the split layout of the diff views for the run; fullscreen does not stay
	DiffWrap  bool
	DiffSplit bool

	// Error log (session-level warnings and errors for the error log panel)
	ErrorLog []logEntry

	// Border styling (set by views, cleared on navigation)
	BorderVariant string // "", "error", "warning"

	// Registries
	Registry    *Registry
	NavRegistry *tuinav.NavRegistry

	// Router for navigation
	Router *Router

	// Detail view source context (for left/right navigation)
	DetailSource *SourceContext
}

// Push opens a location with the list that it came from, or nil; the history keeps the source of the present location.
func (s *State) Push(loc Location, source *SourceContext) {
	s.Router.push(loc, source)
	s.DetailSource = source
}

// Replace opens a location in the place of the present one, with the list that it came from, or nil.
func (s *State) Replace(loc Location, source *SourceContext) {
	s.Router.replaceWith(loc, source)
	s.DetailSource = source
}

// Back returns to the previous location, else to the timeline, and restores its saved source; with none, the source stays for the list of the detail to select its item.
func (s *State) Back() {
	source, ok := s.Router.back()
	if !ok {
		s.Router.replaceWith(LocTimeline, nil)
		return
	}
	if source != nil {
		s.DetailSource = source
	}
}

// InnerWidth returns the content width inside the frame (borders + padding).
func (s *State) InnerWidth() int {
	return s.Width - 2 - ContentPaddingLeft - ContentPaddingRight
}

// FrameInnerWidth returns the width between the two panel borders (i.e.
// excluding the borders themselves but *including* the content padding columns
// that would otherwise be reserved as left/right margin). Used by the footer
// bar to extend all the way to the borders.
func (s *State) FrameInnerWidth() int {
	return s.Width - 2
}

// InnerHeight returns the content height inside the frame (borders + top padding).
func (s *State) InnerHeight() int {
	return s.Height - 2 - ContentPaddingTop
}

// SetMessage sets a status message with type. Bumps MessageID so any pending
// auto-clear timer (from Host.SetMessageWithTimeout) is canceled — without it,
// a fire-and-forget pre-toast can be wiped out by a stale ClearMessageMsg.
func (s *State) SetMessage(msg string, msgType MessageType) {
	s.MessageID++
	s.Message = msg
	s.MessageType = msgType
	s.Err = nil
}

// AddLogEntry appends a warning or error entry to the session error log.
func (s *State) AddLogEntry(severity logSeverity, message, context string) {
	s.ErrorLog = append(s.ErrorLog, logEntry{
		Time:     time.Now(),
		Severity: severity,
		Message:  message,
		Context:  context,
	})
}

// ErrorLogCount returns the number of entries in the error log.
func (s *State) ErrorLogCount() int {
	return len(s.ErrorLog)
}

// ClearErrorLog removes all entries from the error log.
func (s *State) ClearErrorLog() {
	s.ErrorLog = nil
}

// viewWrapper handles vertical padding and footer rendering consistently across views.
type viewWrapper struct {
	state *State
}

// NewViewWrapper creates a new view wrapper.
func NewViewWrapper(state *State) *viewWrapper {
	return &viewWrapper{state: state}
}

// Render pads the content and appends the footer, applying the bgFooter bar at the wrapper width; a status message or prompt overrides the footer.
func (w *viewWrapper) Render(content, footer string) string {
	switch {
	case w.state.ChoicePrompt != "":
		footer = w.state.ChoicePrompt
	case w.state.Syncing:
		footer = renderSyncingFooter()
	case w.state.Fetching:
		footer = renderFetchingFooter(w.state.FetchRepos, w.state.FetchLists)
	case w.state.Pushing:
		footer = renderPushingFooter(w.state.PushRemote)
	case w.state.Importing:
		footer = renderImportingFooter(w.state.ImportRepoURL, w.state.ImportPhase, w.state.ImportDetail)
	case w.state.Retracting:
		footer = renderRetractingFooter()
	case w.state.Message != "":
		footer = RenderMessageFooter(w.state.Message, w.state.MessageType)
	}
	if footer != "" {
		// Render the footer at the full frame inner width (between borders),
		// not the narrower content area. renderFrame detects these wide
		// lines and renders them without leftPad/rightPad so the bar touches
		// the borders with no margin.
		footer = footerStyle.Width(w.state.FrameInnerWidth()).Render(footer)
	}
	footerLines := strings.Count(footer, "\n") + 1
	// A footer bar that wraps takes more than one line, so the content yields the lines it needs.
	room := w.state.InnerHeight() - footerLines
	if room < 0 {
		room = 0
	}
	lines := strings.Split(content, "\n")
	if len(lines) > room {
		lines = lines[:room]
	}
	for len(lines) < room {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n") + "\n" + footer
}

// ContentHeight returns available height for main content (excluding footer).
func (w *viewWrapper) ContentHeight() int {
	return w.state.InnerHeight() - 3
}

// ContentWidth returns available width for content.
func (w *viewWrapper) ContentWidth() int {
	return w.state.InnerWidth()
}
