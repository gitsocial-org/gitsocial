// app.go - Main TUI application model, initialization, and event loop
package tui

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/notifications/click"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	importpkg "github.com/gitsocial-org/gitsocial/library/import"
	ghimport "github.com/gitsocial-org/gitsocial/library/import/github"
	glimport "github.com/gitsocial-org/gitsocial/library/import/gitlab"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuimemo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuinav"
	"github.com/gitsocial-org/gitsocial/library/tui/tuipm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuirelease"
	"github.com/gitsocial-org/gitsocial/library/tui/tuireview"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
	"github.com/gitsocial-org/gitsocial/library/tui/tuiviews"
)

// FocusedPanel identifies which panel has input focus
type FocusedPanel int

const (
	FocusContent FocusedPanel = iota
	FocusNav
)

// Model is the main TUI model
type Model struct {
	workdir  string
	cacheDir string
	layout   Layout
	ready    bool

	// Router for navigation state
	router *tuicore.Router

	// Panels
	nav   *tuicore.NavPanel
	host  *Host
	focus FocusedPanel

	// Keybinding registry
	registry *tuicore.Registry

	// Fetch/push state
	isFetching  bool
	isPushing   bool
	isImporting bool

	// Workspace fetch mode choice dialog
	fetchChoice tuicore.ChoiceDialog

	// Import confirmation choice dialog
	importChoice tuicore.ChoiceDialog

	// Push confirmation choice dialog
	pushChoice tuicore.ChoiceDialog

	// bgImportCh streams ImportProgressMsg + ImportCompletedMsg from the
	// background import goroutine. Created when an import starts, closed when
	// it ends.
	bgImportCh chan tea.Msg

	// bgPushCh streams pushProgressMsg + PushCompletedMsg from the background
	// push goroutine, so the status line updates per branch. Created when a
	// push starts, closed when it ends.
	bgPushCh chan tea.Msg

	// pushRemote is the remote the running push is on, for the status line.
	pushRemote string

	// Nav panel hidden (fullscreen diff mode)
	navHidden bool

	// Headless mode skips terminal-dependent commands (SetWindowTitle)
	headless bool

	// View cache — avoids JoinHorizontal + zone.Scan when nothing changed
	vc *viewCache

	// bgSyncCh streams progress + completion messages from the background
	// workspace history sync started by initWorkspace. Drained by drainBgSyncCmd.
	bgSyncCh chan tea.Msg

	// lastLocalSync throttles the on-navigation local workspace sync so rapid
	// view switching doesn't spawn a sync goroutine per keystroke.
	lastLocalSync time.Time
}

// localSyncThrottle is the minimum gap between on-navigation local syncs.
const localSyncThrottle = 2 * time.Second

// localSyncDoneMsg reports the result of an on-navigation local workspace sync.
type localSyncDoneMsg struct{ changed bool }

// maybeLocalSync returns a throttled command that runs a local (no-network)
// workspace sync to pick up commits made outside the TUI, or nil when throttled
// or busy. Tip-gated, so it's a cheap no-op when nothing has moved.
func (m *Model) maybeLocalSync() tea.Cmd {
	if m.isFetching || m.isImporting {
		return nil
	}
	now := time.Now()
	if !m.headless && !m.lastLocalSync.IsZero() && now.Sub(m.lastLocalSync) < localSyncThrottle {
		return nil
	}
	m.lastLocalSync = now
	workdir := m.workdir
	return func() tea.Msg {
		changed, err := client.SyncWorkspaceLocal(gitmsg.ReadWorkspace(workdir))
		if err != nil {
			log.Debug("local workspace sync failed", "error", err)
		}
		return localSyncDoneMsg{changed: changed}
	}
}

// viewCache stores the last composed output to skip JoinHorizontal + zone.Scan
// when neither panel changed. Pointer field so it's shared across Model value copies.
type viewCache struct {
	navView  string
	hostView string
	output   string
}

// AppContext implementation for message bus

// Workdir returns the working directory.
func (m *Model) Workdir() string { return m.workdir }

// CacheDir returns the cache directory.
func (m *Model) CacheDir() string { return m.cacheDir }

// SetHeadless enables headless mode, skipping terminal-dependent commands.
func (m *Model) SetHeadless(v bool) { m.headless = v }

// IsFetching returns true if currently fetching.
func (m *Model) IsFetching() bool { return m.isFetching }

// SetFetching sets the fetching state.
func (m *Model) SetFetching(v bool) {
	m.isFetching = v
	m.host.SetFetching(v)
}

// IsPushing returns true if currently pushing.
func (m *Model) IsPushing() bool { return m.isPushing }

// SetPushing sets the pushing state.
func (m *Model) SetPushing(v bool) {
	m.isPushing = v
	m.host.SetPushing(v)
}

// Router returns the router for navigation.
func (m *Model) Router() *tuicore.Router { return m.router }

// Host returns the host context for message handlers.
func (m *Model) Host() tuicore.HostContext { return m.host }

// CurrentView returns the view at the router's current path. Test accessor.
func (m *Model) CurrentView() tuicore.View { return m.host.CurrentView() }

// Nav returns the nav context for message handlers.
func (m *Model) Nav() tuicore.NavContext { return m.nav }

// LoadLists returns a command to reload lists.
func (m *Model) LoadLists() tea.Cmd { return m.loadInitialLists() }

// LoadUnreadCount returns a command to reload unread count.
func (m *Model) LoadUnreadCount() tea.Cmd { return m.loadInitialUnreadCount() }

// LoadUnpushedCount returns a command to reload unpushed count.
func (m *Model) LoadUnpushedCount() tea.Cmd { return m.loadInitialUnpushedCount() }

// RefreshTimeline returns a command to refresh the timeline.
func (m *Model) RefreshTimeline() tea.Cmd { return m.refreshTimeline() }

// RefreshCacheSize returns a command to recalculate and update the cache size.
func (m *Model) RefreshCacheSize() tea.Cmd { return m.loadInitialCacheSize() }

// FetchRepo returns a command to fetch a repository.
func (m *Model) FetchRepo(member string) tea.Cmd { return m.fetchAddedRepo(member) }

// NewModel creates a new TUI model with initial state and views.
func NewModel(workdir, cacheDir string) Model {
	// Initialize navigation registry
	navRegistry := tuinav.NewNavRegistry()
	tuinav.RegisterCoreNavItems(navRegistry)
	social.RegisterNavItems(navRegistry)
	pm.RegisterNavItems(gitmsg.ReadWorkspace(workdir), navRegistry)
	release.RegisterNavItems(navRegistry)
	review.RegisterNavItems(navRegistry)
	memo.RegisterNavItems(navRegistry)

	// Initialize router with timeline as default
	r := tuicore.NewRouter(tuicore.LocTimeline)

	// Initialize keybinding registry
	registry := tuicore.NewRegistry()

	// Initialize shared state
	state := &tuicore.State{
		Workdir:     workdir,
		CacheDir:    cacheDir,
		Registry:    registry,
		NavRegistry: navRegistry,
		Router:      r,
		Focused:     true,
	}

	// Initialize Host with shared state
	host := NewHost(state)

	// Load user settings for initial extension visibility
	settingsPath, _ := settings.DefaultPath()
	userSettings, _ := settings.Load(settingsPath)
	if !userSettings.Extensions.Social {
		navRegistry.SetHidden("social", true)
	}
	if !userSettings.Extensions.PM {
		navRegistry.SetHidden("pm", true)
	}
	if !userSettings.Extensions.Release {
		navRegistry.SetHidden("release", true)
	}
	if !userSettings.Extensions.Review {
		navRegistry.SetHidden("review", true)
	}
	if !userSettings.Extensions.Memo {
		navRegistry.SetHidden("memo", true)
	}

	// Apply display settings
	state.ShowEmailOnCards = userSettings.Display.ShowEmail
	identity.SetDNSVerificationEnabled(userSettings.Identity.DNSVerification)

	// Register core views
	settingsView := tuiviews.NewSettingsView()
	settingsView.SetDisplayChangeCallback(func(showEmail bool) {
		state.ShowEmailOnCards = showEmail
	})
	settingsView.SetExtensionChangeCallback(func(ext string, enabled bool) {
		navRegistry.SetHidden(ext, !enabled)
	})
	host.AddView("/settings", settingsView)

	configView := tuiviews.NewConfigView()
	host.AddView("/config", configView)

	forksView := tuiviews.NewForksView(workdir)
	host.AddView("/config/forks", forksView)

	siteView := tuiviews.NewSiteView(workdir)
	host.AddView("/config/site", siteView)

	identityView := tuiviews.NewIdentityView(workdir)
	host.AddView("/config/identity", identityView)

	cacheView := tuiviews.NewCacheView()
	host.AddView("/cache", cacheView)

	analyticsView := tuiviews.NewAnalyticsView()
	host.AddView("/analytics", analyticsView)

	helpView := tuiviews.NewHelpView()
	host.AddView("/help", helpView)

	errorLogView := tuiviews.NewErrorLogView()
	host.AddView("/errorlog", errorLogView)

	commitDiffView := tuiviews.NewCommitDiffView(workdir)
	host.AddView("/diff", commitDiffView)

	// Register social views
	tuisocial.Register(host)

	// Register PM views
	tuipm.Register(host)

	// Register Release views
	tuirelease.Register(host)

	// Register Review views
	tuireview.Register(host)

	// Register Memo views
	tuimemo.Register(host)

	// core/edit notifications point at the edit commit; route the user to
	// the canonical's extension detail view instead so clicking "edited
	// your issue" lands on the issue itself, not the edit's empty thread.
	tuicore.RegisterNavTarget(
		tuicore.ItemType{Extension: "core", Type: "edit"},
		editNavTarget,
	)

	// Register global keys (must be last for footer ordering)
	tuicore.RegisterGlobalKeys(registry)

	nav := tuicore.NewNavPanel(workdir, navRegistry, r)

	return Model{
		workdir:  workdir,
		cacheDir: cacheDir,
		router:   r,
		nav:      nav,
		host:     host,
		focus:    FocusContent,
		registry: registry,
		vc:       &viewCache{},
		bgSyncCh: make(chan tea.Msg, 32),
	}
}

// Init initializes the TUI model with startup commands.
func (m Model) Init() tea.Cmd {
	if m.headless {
		return tea.Batch(
			m.loadInitialCacheSize(),
			m.loadInitialLists(),
		)
	}
	return tea.Batch(
		m.host.ActivateView(),
		func() tea.Msg { return startSyncMsg{} },
		m.loadInitialCacheSize(),
		m.loadInitialUnreadCount(),
		m.loadInitialLists(),
		scheduleAutoFetch(autoFetchIdlePoll),
	)
}

// loadInitialLists loads repository lists at startup.
func (m Model) loadInitialLists() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		result := social.GetLists(gitmsg.ReadWorkspace(workdir))
		if !result.Success {
			return nil
		}
		return tuisocial.ListsLoadedMsg{Lists: result.Data}
	}
}

// loadInitialUnreadCount loads the unread notification count at startup.
func (m Model) loadInitialUnreadCount() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		count, _ := notifications.GetUnreadCount(gitmsg.ReadWorkspace(workdir))
		return tuicore.UnreadCountMsg{Count: count}
	}
}

// loadInitialUnpushedCount counts the commits a push sends: the extension branches and the code branches a push publishes.
func (m Model) loadInitialUnpushedCount() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		return tuicore.UnpushedCountMsg{Count: countUnpushed(workdir)}
	}
}

// countUnpushed sums the unpushed commits of the extension branches and of the code branches a push publishes.
func countUnpushed(workdir string) int {
	total := 0
	for _, branch := range gitmsg.GetExtBranches(workdir) {
		if counts, err := gitmsg.GetUnpushedCounts(workdir, branch, ""); err == nil && counts != nil {
			total += counts.Posts
		}
	}
	codeBranches, _ := review.CodeBranchesToPush(gitmsg.ReadWorkspace(workdir), git.PushRemote(workdir))
	for _, n := range codeBranches {
		total += n
	}
	return total
}

// loadUnpushedLFSCount runs `git lfs push --dry-run` against origin (network)
// and emits an UnpushedLFSCountMsg. Triggered after a successful LFS push to
// refresh the nav badge — not at startup, because the dry-run hits the network.
func (m Model) loadUnpushedLFSCount() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		count := git.GetUnpushedLFSCount(workdir)
		return tuicore.UnpushedLFSCountMsg{Count: count}
	}
}

// loadInitialStatus loads the fetch status asynchronously at startup.
func (m Model) loadInitialStatus() tea.Cmd {
	workdir := m.workdir
	cacheDir := m.cacheDir
	return func() tea.Msg {
		if status := social.Status(gitmsg.ReadWorkspace(workdir), cacheDir); status.Success {
			return fetchStatusMsg{lastFetch: status.Data.LastFetch}
		}
		return nil
	}
}

// loadInitialCacheSize loads the cache size at startup.
func (m Model) loadInitialCacheSize() tea.Cmd {
	return func() tea.Msg {
		if stats, err := cache.GetStats(m.cacheDir); err == nil {
			return tuicore.CacheSizeMsg{Size: cache.FormatBytes(stats.TotalBytes)}
		}
		return nil
	}
}

// bgSyncProgressMsg is emitted from the background history sync goroutine
// after each chunk of older commits is processed.
type bgSyncProgressMsg struct {
	Processed int
	Total     int
}

// bgSyncCompletedMsg signals the background history sync has finished; Err is
// set when the sync failed and older history may be missing from the cache.
type bgSyncCompletedMsg struct {
	Err error
}

// initWorkspace syncs the workspace to cache at startup. The quick pass
// (most-recent quickPassLimit commits + extension refs) runs synchronously so
// the UI has data to render. The remaining history is processed in a
// background goroutine, followed by identity backfill (signer-key extraction
// + binding verification — slow on a fresh cache because of forge HTTPS).
// All bg work streams progress + completion via m.bgSyncCh.
func (m Model) initWorkspace() tea.Cmd {
	workdir := m.workdir
	ch := m.bgSyncCh
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		quickErr := client.SyncWorkspaceQuick(ws)
		go func() {
			defer close(ch)
			err := client.SyncWorkspaceContinue(ws, func(p fetch.SyncProgress) {
				select {
				case ch <- bgSyncProgressMsg{Processed: p.Processed, Total: p.Total}:
				default:
					// Channel full — drop progress update; final completion still arrives.
				}
			})
			client.BackfillWorkspaceIdentity(ws)
			ch <- bgSyncCompletedMsg{Err: err}
		}()
		return tuicore.WorkspaceInitializedMsg{Err: quickErr}
	}
}

// reportSyncError records a failed sync in the error log and returns a command
// that surfaces it in the message area.
func (m Model) reportSyncError(prefix string, err error) tea.Cmd {
	errMsg := prefix + ": " + err.Error()
	m.host.State().AddLogEntry(tuicore.LogSeverityError, errMsg, "sync")
	m.nav.SetErrorLogCount(m.host.State().ErrorLogCount())
	return m.host.SetMessageWithTimeout(errMsg, tuicore.MessageTypeError, 10*time.Second)
}

// drainBgSyncCmd reads one message from the background sync channel and
// returns it. Re-dispatched by Update after each bg message until the
// channel is closed.
func drainBgSyncCmd(ch chan tea.Msg) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// Update handles messages and returns updated model with commands.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.ready = true
		m.applyLayout(msg.Width, msg.Height)
		return m, nil

	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m.handleKey(msg)

	case tea.KeyReleaseMsg:
		return m, nil

	case tea.MouseReleaseMsg:
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}

	if handled, cmd := m.handleAppMsg(msg); handled {
		return m, cmd
	}

	// Dispatch to message bus for extension handlers
	if handled, cmd := tuicore.DispatchMessage(msg, &m); handled {
		return m, cmd
	}

	// An unhandled message is an async result, so it goes to the host whatever
	// has focus, and a right-panel view updates during nav-cursor preview.
	return m, m.host.Update(msg)
}

// handleAppMsg routes an app-level message to the group that owns it.
func (m *Model) handleAppMsg(msg tea.Msg) (bool, tea.Cmd) {
	if handled, cmd := m.handleNavMsg(msg); handled {
		return true, cmd
	}
	if handled, cmd := m.handleSyncMsg(msg); handled {
		return true, cmd
	}
	if handled, cmd := m.handleFetchMsg(msg); handled {
		return true, cmd
	}
	if handled, cmd := m.handlePushMsg(msg); handled {
		return true, cmd
	}
	if handled, cmd := m.handleImportMsg(msg); handled {
		return true, cmd
	}
	if m.handleBadgeMsg(msg) {
		return true, nil
	}
	return m.handleExportMsg(msg)
}

// handleExportMsg handles a release artifact export: the request, then its result.
func (m *Model) handleExportMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case tuicore.ExportArtifactMsg:
		return true, m.exportArtifact(msg)

	case exportArtifactDoneMsg:
		if msg.err != nil {
			return true, m.host.SetMessageWithTimeout(msg.err.Error(), tuicore.MessageTypeError, 5*time.Second)
		}
		openBrowser(filepath.Dir(msg.path))
		return true, m.host.SetMessageWithTimeout("Saved to "+msg.path, tuicore.MessageTypeSuccess, 5*time.Second)
	}
	return false, nil
}

// handleBadgeMsg handles the nav badges, the status message and the error log.
// Every case writes state and starts nothing, so the group returns no command.
func (m *Model) handleBadgeMsg(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tuicore.UnreadCountMsg:
		m.nav.SetUnreadCount(msg.Count)

	case tuicore.UnpushedCountMsg:
		m.nav.SetUnpushedCount(msg.Count)

	case tuicore.UnpushedLFSCountMsg:
		m.nav.SetUnpushedLFSCount(msg.Count)

	case tuicore.CacheSizeMsg:
		m.nav.SetCacheSize(msg.Size)

	case ClearMessageMsg:
		if msg.ID == m.host.State().MessageID {
			m.host.SetMessage("", tuicore.MessageTypeNone)
		}

	case tuicore.LogErrorMsg:
		if msg.Message != "" {
			m.host.State().AddLogEntry(msg.Severity, msg.Message, msg.Context)
		}
		m.nav.SetErrorLogCount(m.host.State().ErrorLogCount())

	default:
		return false
	}
	return true
}

// handleImportMsg handles the forge import: its count phase, its start, its progress and its result.
func (m *Model) handleImportMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case importCountedMsg:
		return true, m.handleImportCounted(msg)

	case pushAllRemotesMsg:
		return true, m.showPushAllRemotesConfirm()

	case startImportMsg:
		if m.isImporting || m.isFetching {
			return true, nil
		}
		return true, m.startImport(msg.Adapter, msg.RepoURL, msg.Counts, msg.Mapping)

	case importTickMsg:
		// The spinner glyph derives from time.Now(), so the tick only triggers a render.
		if !m.isImporting {
			return true, nil
		}
		return true, drainBgImportCmd(m.bgImportCh)

	case importProgressMsg:
		phase, detail := formatImportProgress(msg.Event)
		m.host.SetImportProgress(phase, detail)
		return true, drainBgImportCmd(m.bgImportCh)

	case importCompletedMsg:
		return true, m.handleImportCompleted(msg)
	}
	return false, nil
}

// handleImportCounted drops the counting state, then reports or confirms what the count found.
func (m *Model) handleImportCounted(msg importCountedMsg) tea.Cmd {
	m.isImporting = false
	m.host.SetImporting(false)
	m.bgImportCh = nil
	if msg.Err != nil {
		return m.host.SetMessageWithTimeout("Import: "+msg.Err.Error(), tuicore.MessageTypeError, 10*time.Second)
	}
	if pendingImportCounts(msg.Counts, msg.Mapped) == 0 {
		return m.host.SetMessageWithTimeout("Already up to date — nothing new to import", tuicore.MessageTypeSuccess, 5*time.Second)
	}
	prompt := buildImportConfirmPrompt(string(msg.RepoURL), msg.Counts, msg.Mapped)
	ad, url, counts, mapping := msg.Adapter, msg.RepoURL, msg.Counts, msg.Mapping
	host := m.host
	m.importChoice.Show(prompt, []tuicore.Choice{
		{Key: "y", Label: "es"},
		{Key: "n", Label: "o"},
	}, func(key string) tea.Cmd {
		host.State().ChoicePrompt = ""
		if key != "y" {
			return nil
		}
		return func() tea.Msg {
			return startImportMsg{Adapter: ad, RepoURL: url, Counts: &counts, Mapping: mapping}
		}
	})
	m.host.State().ChoicePrompt = m.importChoice.Render()
	return nil
}

// handleImportCompleted logs what the import reported and refreshes the views it wrote to.
func (m *Model) handleImportCompleted(msg importCompletedMsg) tea.Cmd {
	m.isImporting = false
	m.host.SetImporting(false)
	m.bgImportCh = nil
	if msg.Err != nil {
		errMsg := fmt.Sprintf("Import failed: %s", msg.Err)
		m.host.State().AddLogEntry(tuicore.LogSeverityError, errMsg, "import")
		m.nav.SetErrorLogCount(m.host.State().ErrorLogCount())
		return m.host.SetMessageWithTimeout(errMsg, tuicore.MessageTypeError, 10*time.Second)
	}
	for _, e := range msg.Stats.Errors {
		label := e.Type
		if e.ExternalID != "" {
			label += " " + e.ExternalID
		}
		m.host.State().AddLogEntry(tuicore.LogSeverityWarn, label+": "+e.Message, "import")
	}
	m.nav.SetErrorLogCount(m.host.State().ErrorLogCount())
	// The import wrote new commits, so counts and views reload.
	m.host.State().IdentityGeneration++
	summary := formatImportSummary(msg.Stats)
	msgType := tuicore.MessageTypeSuccess
	if len(msg.Stats.Errors) > 0 {
		summary += fmt.Sprintf(" (%d errors)", len(msg.Stats.Errors))
		msgType = tuicore.MessageTypeWarning
	}
	if msg.SyncErr != nil {
		m.host.State().AddLogEntry(tuicore.LogSeverityError, "Post-import workspace sync failed: "+msg.SyncErr.Error(), "import")
		m.nav.SetErrorLogCount(m.host.State().ErrorLogCount())
		summary += " — sync failed, run fetch to refresh views"
		msgType = tuicore.MessageTypeWarning
	}
	return tea.Batch(
		m.host.RefreshView(),
		m.loadInitialUnreadCount(),
		m.loadInitialUnpushedCount(),
		m.host.SetMessageWithTimeout(summary, msgType, 10*time.Second),
	)
}

// handlePushMsg handles the push messages: the data push, and the LFS push beside it.
func (m *Model) handlePushMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case pushProgressMsg:
		// One coarse step per branch. Object granularity below it lives in the git
		// helper's stderr, which the TUI cannot read without streaming ExecGit.
		m.host.SetPushingInfo(m.pushStep(msg))
		return true, drainBgImportCmd(m.bgPushCh)

	case pushRemotePickMsg:
		return true, m.handlePushRemotePick(msg)

	case tuisocial.PushCompletedMsg:
		m.isPushing = false
		m.bgPushCh = nil
		_, cmd := tuicore.DispatchMessage(msg, m)
		return true, cmd

	case tuicore.LFSPushCompletedMsg:
		return true, m.handleLFSPushCompleted(msg)

	case lfsCheckCompletedMsg:
		m.nav.SetUnpushedLFSCount(msg.count)
		toast := "No unpushed LFS objects"
		if msg.count > 0 {
			toast = fmt.Sprintf("%d LFS objects unpushed", msg.count)
		}
		return true, m.host.SetMessageWithTimeout(toast, tuicore.MessageTypeSuccess, 5*time.Second)
	}
	return false, nil
}

// handleLFSPushCompleted reports what the LFS push sent and refreshes the nav badge.
func (m *Model) handleLFSPushCompleted(msg tuicore.LFSPushCompletedMsg) tea.Cmd {
	m.isPushing = false
	m.host.SetPushing(false)
	if msg.Err != nil {
		m.host.SetMessage(fmt.Sprintf("LFS push failed: %s", msg.Err), tuicore.MessageTypeError)
		return nil
	}
	toast := "No LFS objects to push"
	if msg.Count > 0 {
		toast = fmt.Sprintf("Pushed %d LFS objects", msg.Count)
	}
	return tea.Batch(
		m.host.SetMessageWithTimeout(toast, tuicore.MessageTypeSuccess, 5*time.Second),
		m.loadUnpushedLFSCount(),
	)
}

// handleFetchMsg handles the fetch messages: the trigger, the mode choice, the start and the heartbeat.
func (m *Model) handleFetchMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case fetchStatusMsg:
		m.host.SetFetchStatus(msg.lastFetch, 0)
		return true, nil

	case tuicore.TriggerFetchMsg:
		if m.isFetching {
			return true, nil
		}
		return true, m.checkWorkspaceMode()

	case tuicore.WorkspaceFetchModeMsg:
		m.showFetchModeChoice(len(msg.Branches))
		return true, nil

	case startFetchMsg:
		if m.isFetching {
			return true, nil
		}
		return true, m.startFetch(msg)

	case autoFetchTickMsg:
		return true, m.handleAutoFetchTick()
	}
	return false, nil
}

// showFetchModeChoice asks whether to fetch the default branch or all upstream branches.
func (m *Model) showFetchModeChoice(branchCount int) {
	allLabel := "ll upstream"
	if branchCount > 0 {
		allLabel = fmt.Sprintf("ll upstream (%d branches)", branchCount)
	}
	m.fetchChoice.Show("Workspace fetch mode?", []tuicore.Choice{
		{Key: "d", Label: "efault + gitmsg"},
		{Key: "a", Label: allLabel},
	}, func(key string) tea.Cmd {
		m.host.State().ChoicePrompt = ""
		mode := "default"
		if key == "a" {
			mode = "*"
		}
		return m.saveWorkspaceModeAndFetch(mode)
	})
	m.host.State().ChoicePrompt = m.fetchChoice.Render()
}

// startFetch marks the fetch running, counts what it covers for the footer, and starts it.
func (m *Model) startFetch(msg startFetchMsg) tea.Cmd {
	m.SetFetching(true)
	repos, lists := 0, 0
	ws := gitmsg.ReadWorkspace(m.workdir)
	if ws.Address != "" {
		repos = 1
	}
	if result := social.GetLists(ws); result.Success {
		lists = len(result.Data)
		for _, l := range result.Data {
			repos += len(l.Repositories)
		}
	}
	m.host.SetFetchingInfo(repos, lists)
	return m.startFetchWithMode(msg.allBranches, msg.auto)
}

// handleSyncMsg handles the workspace sync: startup, background history and the local re-sync.
func (m *Model) handleSyncMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case startSyncMsg:
		m.host.SetSyncing(true)
		return true, m.initWorkspace()

	case tuicore.WorkspaceInitializedMsg:
		return true, m.handleWorkspaceInitialized(msg.Err)

	case bgSyncProgressMsg:
		// A chunk of older commits landed; re-query card lists against the larger cache.
		m.host.State().IdentityGeneration++
		return true, tea.Batch(m.host.RefreshView(), drainBgSyncCmd(m.bgSyncCh))

	case bgSyncCompletedMsg:
		// History sync and identity backfill are done, so badges populate on this refresh.
		m.host.State().IdentityGeneration++
		m.host.State().BackgroundSyncing = false
		if msg.Err != nil {
			return true, tea.Batch(m.host.RefreshView(), m.reportSyncError("History sync failed", msg.Err))
		}
		return true, m.host.RefreshView()

	case localSyncDoneMsg:
		// Bump IdentityGeneration as a fetch does, so a cached view reloads instead
		// of restoring a stale cursor.
		if msg.changed {
			m.host.State().IdentityGeneration++
			return true, m.host.RefreshView()
		}
		return true, nil
	}
	return false, nil
}

// handleWorkspaceInitialized renders the quick pass and keeps draining the background sync.
func (m *Model) handleWorkspaceInitialized(err error) tea.Cmd {
	m.host.SetSyncing(false)
	// The quick pass is done; the footer flags the background half instead of going silent.
	m.host.State().BackgroundSyncing = true
	cmds := []tea.Cmd{
		m.host.RefreshView(),
		m.loadInitialStatus(),
		m.loadInitialUnpushedCount(),
		drainBgSyncCmd(m.bgSyncCh),
	}
	if err != nil {
		cmds = append(cmds, m.reportSyncError("Workspace sync failed", err))
	}
	return tea.Batch(cmds...)
}

// handleNavMsg handles navigation, focus and nav-panel visibility.
func (m *Model) handleNavMsg(msg tea.Msg) (bool, tea.Cmd) {
	switch msg := msg.(type) {
	case tuicore.NavigateMsg:
		return true, m.handleNavigate(msg)

	case tuicore.SourceNavigateMsg:
		return true, m.handleSourceNavigate(msg)

	case tuicore.FocusMsg:
		m.setFocus(FocusedPanel(msg.Panel))
		return true, nil

	case tuicore.NavVisibilityMsg:
		m.navHidden = msg.Hidden
		m.applyLayout(m.layout.Width, m.layout.Height)
		return true, nil
	}
	return false, nil
}

// applyLayout recomputes both panel sizes, keeping the nav panel hidden while it is.
func (m *Model) applyLayout(width, height int) {
	m.layout = NewLayout(width, height)
	if m.navHidden {
		m.layout.NavWidth = 0
		m.layout.ContentWidth = m.layout.Width
	}
	m.nav.SetSize(m.layout.NavWidth, m.layout.Height)
	m.host.SetSize(m.layout.ContentWidth, m.layout.Height)
}

// handleSourceNavigate moves a detail view to the previous or next item of its source list.
func (m *Model) handleSourceNavigate(msg tuicore.SourceNavigateMsg) tea.Cmd {
	// Type-aware navigation first, for mixed-type sources like search.
	if item, newIndex, found := m.host.GetSourceDisplayItem(msg.Offset); found {
		m.host.UpdateSourceIndex(newIndex, m.host.State().DetailSource.Total)
		m.host.State().Router.Replace(tuicore.GetNavTarget(item))
		return m.host.ActivateView()
	}
	// Fall back to same-type navigation.
	if id, newIndex, found := m.host.GetSourceItem(msg.Offset); found {
		m.host.UpdateSourceIndex(newIndex, m.host.State().DetailSource.Total)
		m.host.State().Router.Replace(msg.MakeLocation(id))
		return m.host.ActivateView()
	}
	return nil
}

// handleKey processes keyboard input and returns updated model.
func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// Dismiss status message on any key press
	if m.host.State().Message != "" {
		m.host.SetMessage("", tuicore.MessageTypeNone)
	}

	// Handle fetch choice dialog
	if m.fetchChoice.IsActive() {
		if handled, cmd := m.fetchChoice.HandleKey(key); handled {
			if !m.fetchChoice.IsActive() {
				m.host.State().ChoicePrompt = ""
			}
			return m, cmd
		}
		return m, nil
	}

	// Handle import choice dialog
	if m.importChoice.IsActive() {
		if handled, cmd := m.importChoice.HandleKey(key); handled {
			if !m.importChoice.IsActive() {
				m.host.State().ChoicePrompt = ""
			}
			return m, cmd
		}
		return m, nil
	}

	// Handle push choice dialog
	if m.pushChoice.IsActive() {
		if handled, cmd := m.pushChoice.HandleKey(key); handled {
			if !m.pushChoice.IsActive() {
				m.host.State().ChoicePrompt = ""
			}
			return m, cmd
		}
		return m, nil
	}

	// Content panel handles its own input when active
	if m.host.IsInputActive() {
		cmd := m.host.Update(msg)
		return m, cmd
	}

	// Let focused panel try to handle key first (local bindings override global)
	var cmd tea.Cmd
	switch m.focus {
	case FocusNav:
		_, cmd = m.nav.Update(msg)
	case FocusContent:
		cmd = m.host.Update(msg)
	}
	if cmd != nil {
		return m, cmd
	}
	// A content view that opened a modal (confirm/choice) in response to this
	// key has consumed it, even though its handler returns no command. Without
	// this the key falls through to a global shortcut bound to the same letter
	// (e.g. M:merge vs the Memo nav shortcut), navigating away from the dialog.
	if m.focus == FocusContent && m.host.IsInputActive() {
		return m, nil
	}

	// Fall back to registry handlers. Resolve returns all matching bindings
	// (e.g. a view's label-only entry plus a global handler); try each until
	// one reports it handled the key so label-only noops don't shadow globals.
	ctx := m.host.CurrentContext()
	bindings := m.registry.Resolve(ctx, key)
	if len(bindings) > 0 {
		handlerCtx := m.buildHandlerContext()
		for _, binding := range bindings {
			if binding.Handler == nil {
				continue
			}
			if handled, cmd := binding.Handler(handlerCtx); handled {
				return m, cmd
			}
		}
	}

	return m, nil
}

// handleMouse routes mouse events to the appropriate panel based on X coordinate.
func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.MouseMotionMsg); ok {
		return m, nil
	}
	mouse := msg.Mouse()
	if m.layout.ShowNav() && mouse.X < m.layout.NavWidth {
		if _, ok := msg.(tea.MouseClickMsg); ok && m.focus != FocusNav {
			m.setFocus(FocusNav)
		}
		_, cmd := m.nav.UpdateMouse(msg)
		return m, cmd
	}
	if m.host.IsInputActive() {
		return m, nil
	}
	if _, ok := msg.(tea.MouseClickMsg); ok && m.focus != FocusContent {
		m.setFocus(FocusContent)
	}
	return m, m.host.Update(msg)
}

// buildHandlerContext creates a context for keybinding handlers.
func (m *Model) buildHandlerContext() *tuicore.HandlerContext {
	// Get selected display item for type-aware actions
	selectedItem, _ := m.host.GetSelectedDisplayItem()
	selectedID := ""
	if selectedItem != nil {
		selectedID = selectedItem.ItemID()
	}
	return &tuicore.HandlerContext{
		Workdir:      m.workdir,
		CacheDir:     m.cacheDir,
		SelectedID:   selectedID,
		SelectedItem: selectedItem,

		// Callbacks requiring app.go state
		ToggleFocus: func() {
			m.toggleFocus()
		},
		Navigate: func(ctx tuicore.Context) tea.Cmd {
			m.showNav()
			m.setFocus(FocusContent)
			switch ctx {
			case tuicore.Timeline:
				m.router.Replace(tuicore.LocTimeline)
			case tuicore.Search:
				m.router.Push(tuicore.LocSearch)
			case tuicore.Notifications:
				m.router.Push(tuicore.LocNotifications)
			case tuicore.PMBoard:
				m.router.Push(tuicore.LocPMBoard)
			case tuicore.ReleaseList:
				m.router.Push(tuicore.LocReleaseList)
			case tuicore.ReviewPRs:
				m.router.Push(tuicore.LocReviewPRs)
			case tuicore.MemoList:
				m.router.Push(tuicore.LocMemoProject)
			case tuicore.Analytics:
				m.router.Push(tuicore.LocAnalytics)
			case tuicore.Help:
				m.router.Push(tuicore.LocHelp)
			case tuicore.ErrorLog:
				m.router.Push(tuicore.LocErrorLog)
			}
			return m.host.ActivateView()
		},
		StartFetch: func() tea.Cmd {
			if m.isFetching {
				return nil
			}
			return m.checkWorkspaceMode()
		},
		StartPush: func() tea.Cmd {
			if m.isPushing || m.isFetching || m.pushChoice.IsActive() {
				return nil
			}
			// The picker only shows when the resolution is ambiguous.
			remotes, resolution := client.ResolveRemotes(gitmsg.ReadWorkspace(m.workdir), nil)
			if resolution == git.PushAmbiguous {
				return m.showPushRemotePicker(git.S3Remotes(m.workdir), remotes[0], false)
			}
			return m.showPushConfirm(remotes, string(resolution), false)
		},
		StartLFSPush: func() tea.Cmd {
			if m.isPushing || m.isFetching {
				return nil
			}
			m.isPushing = true
			m.host.SetPushing(true)
			// LFS objects go to origin unconditionally (git.PushLFS runs
			// `git lfs push origin --all`, independent of the gitsocial push
			// remote), so the status URL is origin's, not the publish remote's.
			m.host.SetPushingInfo(lfsPushingInfo(gitmsg.ReadWorkspace(m.workdir)))
			return m.startLFSPush()
		},
		CheckLFS: func() tea.Cmd {
			return m.checkLFSCount()
		},
		StartImport: func() tea.Cmd {
			if m.isImporting || m.isFetching {
				return nil
			}
			return m.beginImport()
		},

		// Direct panel access
		Panel: m.host,
	}
}

// handleNavigate processes navigation messages and updates location.
func (m *Model) handleNavigate(msg tuicore.NavigateMsg) tea.Cmd {
	m.showNav()
	// A textual ref resolves here, where the cache can say what it is.
	if msg.Location.Path == "/ref" {
		msg.Location = resolveRefLocation(msg.Location.Param("ref"), gitmsg.ReadWorkspace(m.workdir))
	}
	// External URLs: open in browser instead of routing internally
	if strings.HasPrefix(msg.Location.Path, "http") {
		openBrowser(msg.Location.Path)
		return nil
	}
	// Artifact export: download to ~/Downloads and open
	if msg.Location.Path == "/export-artifact" {
		return m.exportArtifact(tuicore.ExportArtifactMsg{
			RepoURL:  msg.Location.RepoParam("repoURL"),
			Version:  msg.Location.Param("version"),
			Filename: msg.Location.Param("filename"),
		})
	}
	// Relative file paths: resolve against workdir and open externally
	if !strings.HasPrefix(msg.Location.Path, "/") && strings.Contains(msg.Location.Path, ".") {
		clean := filepath.Clean(msg.Location.Path)
		if !filepath.IsAbs(clean) && !strings.HasPrefix(clean, "..") {
			resolved := filepath.Join(m.workdir, clean)
			if _, err := os.Stat(resolved); err == nil {
				openBrowser(resolved)
				return nil
			}
		}
	}
	// File-like paths that couldn't be resolved: ignore instead of routing
	if ext := filepath.Ext(msg.Location.Path); ext != "" {
		return nil
	}
	switch msg.Action {
	case tuicore.NavPush:
		m.router.Push(msg.Location)
	case tuicore.NavReplace:
		m.router.Replace(msg.Location)
	case tuicore.NavBack:
		if !m.router.Back() {
			// No history, go to timeline
			m.router.Replace(tuicore.LocTimeline)
		}
	}
	// Store source context when navigating to detail
	if msg.SourcePath != "" {
		m.host.State().DetailSource = &tuicore.SourceContext{
			Path:        msg.SourcePath,
			Index:       msg.SourceIndex,
			Total:       msg.SourceTotal,
			SearchQuery: msg.SearchQuery,
		}
	} else if msg.Action != tuicore.NavBack {
		m.host.State().DetailSource = nil
	}
	// Focus content after navigation, unless caller asked to keep focus (nav preview)
	if !msg.KeepFocus {
		m.setFocus(FocusContent)
	}
	return tea.Batch(m.host.ActivateView(), m.maybeLocalSync())
}

// showNav shows the nav panel again when the fullscreen diff hid it.
func (m *Model) showNav() {
	if m.navHidden {
		m.navHidden = false
		m.applyLayout(m.layout.Width, m.layout.Height)
	}
}

// setFocus sets the focused panel and updates panel states.
func (m *Model) setFocus(panel FocusedPanel) {
	m.focus = panel
	m.nav.SetFocused(panel == FocusNav)
	m.host.SetFocused(panel == FocusContent)
}

// toggleFocus switches focus between nav and content panels.
func (m *Model) toggleFocus() {
	if m.focus == FocusNav {
		m.setFocus(FocusContent)
	} else {
		m.setFocus(FocusNav)
	}
}

// Registry returns the keybinding registry.
func (m Model) Registry() *tuicore.Registry {
	return m.registry
}

// startFetchWithMode begins fetching with the specified all-branches mode.
func (m Model) startFetchWithMode(allBranches, auto bool) tea.Cmd {
	return func() tea.Msg {
		if err := cache.Open(m.cacheDir); err != nil {
			log.Warn("failed to open cache before fetch", "error", err)
			return tuisocial.FetchCompletedMsg{Err: fmt.Errorf("cache open: %w", err), Auto: auto}
		}
		// Snapshot per-branch commit counts so the summary can break down what
		// this fetch brought in across all sources (followed repos, forks, and
		// the workspace re-sync) rather than just the social total.
		before, _ := cache.CountCommitsByBranch()
		ws, result, forkStats := client.Fetch(gitmsg.ReadWorkspace(m.workdir), m.cacheDir, client.FetchOptions{FetchAllBranches: allBranches})
		if !result.Success {
			return tuisocial.FetchCompletedMsg{Err: fmt.Errorf("%s", result.Error.Text()), Auto: auto}
		}
		after, _ := cache.CountCommitsByBranch()
		breakdown := fetchBreakdown(before, after)
		stats := result.Data
		stats.Items = breakdownTotal(breakdown)
		stats.Errors = append(stats.Errors, forkStats.Errors...)
		// A manual fetch has the footer toast, so it claims its events and shows no desktop message.
		unread := client.Deliver(ws, m.cacheDir, m.host.State().ClickSocket, auto)
		return tuisocial.FetchCompletedMsg{Stats: stats, Breakdown: breakdown, Auto: auto, Unread: unread}
	}
}

// fetchBreakdown computes the per-extension count of newly cached commits from
// before/after per-branch snapshots. Keys are extension names (social, pm,
// review, release, memo) or "code" for non-gitmsg branches.
func fetchBreakdown(before, after map[string]int) map[string]int {
	out := map[string]int{}
	for branch, n := range after {
		if delta := n - before[branch]; delta > 0 {
			out[branchExtension(branch)] += delta
		}
	}
	return out
}

// branchExtension maps a git refname to its extension key: "gitmsg/<ext>" → ext,
// anything else → "code".
func branchExtension(branch string) string {
	ext, ok := strings.CutPrefix(branch, "gitmsg/")
	if !ok {
		return "code"
	}
	if i := strings.IndexByte(ext, '/'); i >= 0 {
		ext = ext[:i]
	}
	return ext
}

// breakdownTotal sums a fetch breakdown map.
func breakdownTotal(breakdown map[string]int) int {
	total := 0
	for _, n := range breakdown {
		total += n
	}
	return total
}

// showPushRemotePicker offers the s3 remotes, then chains into the confirm for the pick.
func (m *Model) showPushRemotePicker(s3 []string, defaultRemote string, persist bool) tea.Cmd {
	host := m.host
	m.pushChoice.Show(buildRemotePickerPrompt(defaultRemote, persist), buildRemotePickerChoices(s3, persist), func(key string) tea.Cmd {
		host.State().ChoicePrompt = ""
		// A message round trip, as for pushAllRemotesMsg: this callback holds a stale copy of the model.
		return func() tea.Msg {
			return pushRemotePickMsg{key: key, s3: s3, defaultRemote: defaultRemote, persist: persist}
		}
	})
	m.host.State().ChoicePrompt = m.pushChoice.Render()
	return nil
}

// pushRemotePickMsg carries a key of the remote picker to the live model.
type pushRemotePickMsg struct {
	key           string
	s3            []string
	defaultRemote string
	persist       bool
}

// handlePushRemotePick opens the confirm for the picked remote, or the picker again to set a default.
func (m *Model) handlePushRemotePick(msg pushRemotePickMsg) tea.Cmd {
	switch msg.key {
	case "enter":
		return m.showPushConfirm([]string{msg.defaultRemote}, "picked", false)
	case "D":
		return m.showPushRemotePicker(msg.s3, msg.defaultRemote, true)
	}
	n, err := strconv.Atoi(msg.key)
	if err != nil || n < 1 || n > len(msg.s3) {
		return nil
	}
	picked := msg.s3[n-1]
	if msg.persist {
		if err := git.AppendConfiguredPushRemote(m.workdir, picked); err != nil {
			return m.host.SetMessageWithTimeout("Push: "+err.Error(), tuicore.MessageTypeError, 5*time.Second)
		}
	}
	return m.showPushConfirm([]string{picked}, "picked", false)
}

// showPushConfirm previews the first remote and confirms against every target;
// source names how the list was resolved, and all marks the all-remotes form,
// whose confirm absorbs a second `a`.
func (m *Model) showPushConfirm(remotes []string, source string, all bool) tea.Cmd {
	if len(remotes) == 0 {
		return nil
	}
	preview, err := client.Preview(gitmsg.ReadWorkspace(m.workdir), remotes[0], client.Options{})
	if err != nil {
		return m.host.SetMessageWithTimeout("Push: "+err.Error(), tuicore.MessageTypeError, 5*time.Second)
	}
	targets := make([]string, 0, len(remotes))
	for _, remote := range remotes {
		targets = append(targets, pushTargetLabel(remote, git.RemoteURL(m.workdir, remote)))
	}
	choices := []tuicore.Choice{
		{Key: "y", Label: "es"},
		{Key: "n", Label: "o"},
	}
	if !all {
		choices = append(choices, tuicore.Choice{Key: "a", Label: "ll remotes"})
	}
	m.pushChoice.Show(buildPushConfirmPrompt(preview, targets, source), choices, func(key string) tea.Cmd {
		m.host.State().ChoicePrompt = ""
		switch key {
		case "a":
			// Offered only on the non-all confirm, and a message round-trip,
			// not a nested Show: Update's value receiver copies the model, so
			// this callback closed over the copy that created it, and a direct
			// Show would arm the stale copy's dialog.
			return func() tea.Msg { return pushAllRemotesMsg{} }
		case "y":
			m.isPushing = true
			m.host.SetPushing(true)
			m.host.SetPushingInfo(strings.Join(remotes, ", "))
			return m.startPush(remotes)
		}
		return nil
	})
	m.host.State().ChoicePrompt = m.pushChoice.Render()
	return nil
}

// pushAllRemotesMsg asks the live model to re-target the push confirm to every configured remote.
type pushAllRemotesMsg struct{}

// showPushAllRemotesConfirm re-targets the confirm to every configured remote,
// through the seam the CLI's --all-remotes uses; nothing pushes before the
// re-rendered confirm's own yes.
func (m *Model) showPushAllRemotesConfirm() tea.Cmd {
	remotes, err := client.AllRemotes(gitmsg.ReadWorkspace(m.workdir))
	if err != nil {
		return m.host.SetMessageWithTimeout("Push: "+err.Error(), tuicore.MessageTypeError, 5*time.Second)
	}
	if len(remotes) == 0 {
		return m.host.SetMessageWithTimeout("Push: no remotes configured", tuicore.MessageTypeError, 5*time.Second)
	}
	return m.showPushConfirm(remotes, "all remotes", true)
}

// startPush pushes to every remote through client.PushAll, the sequence the CLI runs.
func (m *Model) startPush(remotes []string) tea.Cmd {
	m.bgPushCh = make(chan tea.Msg, 64)
	ch := m.bgPushCh
	workdir := m.workdir
	go func() {
		send := func(msg pushProgressMsg) {
			select {
			case ch <- msg:
			default: // channel full — drop the coarse update; completion still delivered
			}
		}
		onRemote := func(remote string) { send(pushProgressMsg{remote: remote}) }
		onBranch := func(remote, branch string, done, total int) {
			send(pushProgressMsg{remote: remote, branch: branch, done: done, total: total})
		}
		siteProgress := func(phase string, done, total int) {
			send(pushProgressMsg{branch: "site: " + phase, done: done, total: total})
		}
		results, err := client.PushAll(gitmsg.ReadWorkspace(workdir), remotes, client.Options{CacheDir: m.cacheDir}, onRemote, onBranch, siteProgress)
		ch <- tuisocial.PushCompletedMsg{Results: results, Err: err}
		close(ch)
	}()
	return drainBgImportCmd(ch)
}

// pushStep records the remote a push step belongs to and renders it for the status line.
func (m *Model) pushStep(msg pushProgressMsg) string {
	if msg.remote != "" {
		m.pushRemote = msg.remote
	}
	if msg.branch == "" {
		return m.pushRemote
	}
	step := fmt.Sprintf("%s (%d/%d)", msg.branch, msg.done, msg.total)
	if m.pushRemote == "" {
		return step
	}
	return m.pushRemote + " " + step
}

// lfsPushingInfo returns the status text of an LFS push: the origin address with no user information.
func lfsPushingInfo(ws gitmsg.Workspace) string {
	return protocol.WithoutUserInformation(string(ws.Address))
}

// pushProgressMsg carries one coarse push step: a remote starting, a branch, or a site phase.
type pushProgressMsg struct {
	remote      string
	branch      string
	done, total int
}

// startLFSPush begins pushing LFS objects to the remote repository.
func (m Model) startLFSPush() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		count, err := git.PushLFS(workdir)
		return tuicore.LFSPushCompletedMsg{Count: count, Err: err}
	}
}

// checkLFSCount counts unpushed LFS objects against origin. Hits the network
// (git lfs push --dry-run), so it's user-triggered, not run at startup.
func (m Model) checkLFSCount() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		return lfsCheckCompletedMsg{count: git.GetUnpushedLFSCount(workdir)}
	}
}

// lfsCheckCompletedMsg carries the result of a manual LFS unpushed-count check.
type lfsCheckCompletedMsg struct{ count int }

// checkWorkspaceMode checks if workspace mode is configured and either starts fetch or shows choice.
func (m Model) checkWorkspaceMode() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		originURL := protocol.IdentityOf(gitmsg.ReadWorkspace(workdir).Address)
		if originURL == "" {
			return m.triggerFetchDirectly(false)
		}
		mode := settings.GetWorkspaceMode(originURL)
		if mode != "" {
			return m.triggerFetchDirectly(mode == "*")
		}
		branches, _ := git.ListRemoteBranches(workdir, "origin")
		return tuicore.WorkspaceFetchModeMsg{Branches: branches}
	}
}

// triggerFetchDirectly is a helper that returns a startFetchMsg to begin fetching.
func (m Model) triggerFetchDirectly(allBranches bool) tea.Msg {
	return startFetchMsg{allBranches: allBranches}
}

// exportArtifactDoneMsg is sent when artifact export completes.
type exportArtifactDoneMsg struct {
	path string
	err  error
}

// exportArtifact exports a release artifact to the downloads directory.
func (m Model) exportArtifact(msg tuicore.ExportArtifactMsg) tea.Cmd {
	workdir := m.workdir
	cacheDir := m.cacheDir
	return func() tea.Msg {
		repoDir := workdir
		ws := gitmsg.ReadWorkspace(workdir)
		repoURL := cmp.Or(msg.RepoURL, ws.RepoURL)
		address := ws.Address
		if repoURL != ws.RepoURL {
			repoDir = storage.GetStorageDir(cacheDir, repoURL)
			address = protocol.Address(git.RemoteURL(repoDir, "upstream"))
		}
		destDir := git.DownloadsDir()
		destPath := filepath.Join(destDir, msg.Filename)
		res := release.ExportArtifact(repoDir, repoURL, address, msg.Version, msg.Filename, destPath)
		if !res.Success {
			return exportArtifactDoneMsg{err: fmt.Errorf("%s", res.Error.Text())}
		}
		return exportArtifactDoneMsg{path: res.Data}
	}
}

// fetchStatusMsg delivers the async-loaded fetch status.
type fetchStatusMsg struct {
	lastFetch time.Time
}

// startSyncMsg triggers workspace sync after the first render.
type startSyncMsg struct{}

// startFetchMsg is an internal message to trigger fetch with a resolved mode.
// auto marks a fetch started by the periodic auto-fetch timer (vs. a manual
// trigger) so completion handling can soften toasts and drive back-off.
type startFetchMsg struct {
	allBranches bool
	auto        bool
}

// saveWorkspaceModeAndFetch saves the mode and starts fetching.
func (m Model) saveWorkspaceModeAndFetch(mode string) tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		originURL := protocol.IdentityOf(gitmsg.ReadWorkspace(workdir).Address)
		if originURL != "" {
			if err := settings.WriteWorkspaceMode(originURL, mode); err != nil {
				log.Warn("failed to save workspace fetch mode", "error", err)
			}
		}
		return startFetchMsg{allBranches: mode == "*"}
	}
}

// --- Periodic auto-fetch (opt-in via fetch.auto.* settings) ---

// autoFetchTickMsg fires on the periodic auto-fetch heartbeat. Each tick re-arms
// the next one, so the cadence is decided at fire time from current settings
// rather than baked into a fixed ticker — the user can toggle it live.
type autoFetchTickMsg struct{}

const (
	// autoFetchIdlePoll is the re-arm delay when auto-fetch is disabled or
	// momentarily blocked: cheap to repeat, yet short enough that enabling the
	// feature takes effect promptly.
	autoFetchIdlePoll = 30 * time.Second
	// autoFetchCeiling caps the exponential back-off interval.
	autoFetchCeiling = 30 * time.Minute
	// autoFetchGrowth is the factor of the back-off per empty fetch: the next check comes within a quarter of the quiet time.
	autoFetchGrowth = 1.25
	// autoFetchFast is the interval below which the back-off is always on, so a short interval does not poll a quiet remote at full rate.
	autoFetchFast = 60 * time.Second
)

// scheduleAutoFetch arms a single auto-fetch tick after d. The tick handler
// re-arms it, making the timer a self-perpetuating heartbeat for the session.
func scheduleAutoFetch(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return autoFetchTickMsg{} })
}

// backoffInterval returns the effective delay for an idle streak: the base interval times autoFetchGrowth per consecutive empty fetch, capped at autoFetchCeiling.
func backoffInterval(baseSeconds, streak int) time.Duration {
	if baseSeconds <= 0 {
		return autoFetchCeiling
	}
	d := float64(baseSeconds) * math.Pow(autoFetchGrowth, float64(streak)) * float64(time.Second)
	if d > float64(autoFetchCeiling) {
		return autoFetchCeiling
	}
	return time.Duration(d)
}

// autoFetchCmd starts a background fetch from the auto-fetch timer. Unlike the
// manual path it never opens the workspace-mode dialog: an unset mode falls back
// to default (current-branch) fetching, never all-branches.
func (m Model) autoFetchCmd() tea.Cmd {
	workdir := m.workdir
	return func() tea.Msg {
		allBranches := false
		if originURL := protocol.IdentityOf(gitmsg.ReadWorkspace(workdir).Address); originURL != "" {
			allBranches = settings.GetWorkspaceMode(originURL) == "*"
		}
		return startFetchMsg{allBranches: allBranches, auto: true}
	}
}

// handleAutoFetchTick decides what the periodic heartbeat does this cycle and
// always re-arms the next tick. Settings are read each fire so toggling the
// feature or its interval takes effect without restarting the TUI.
func (m Model) handleAutoFetchTick() tea.Cmd {
	s, _ := settings.Load("")
	if !s.Fetch.AutoEnabled {
		return scheduleAutoFetch(autoFetchIdlePoll)
	}
	// Never start an auto-fetch on top of another operation, while the user is
	// mid-input, or while a dialog is open — re-check shortly instead.
	base := time.Duration(s.Fetch.AutoInterval) * time.Second
	if m.isFetching || m.isPushing || m.isImporting ||
		m.host.IsInputActive() || m.host.State().ChoicePrompt != "" {
		return scheduleAutoFetch(min(autoFetchIdlePoll, max(base, time.Second)))
	}
	eff := base
	if s.Fetch.AutoBackoff || base < autoFetchFast {
		eff = backoffInterval(s.Fetch.AutoInterval, m.host.State().AutoFetchIdleStreak)
	}
	if remaining := eff - time.Since(m.host.State().LastFetchTime); remaining > 0 {
		return scheduleAutoFetch(remaining)
	}
	// The next tick comes after the base interval, not after eff: the fetch that starts now can reset the streak.
	return tea.Batch(m.autoFetchCmd(), scheduleAutoFetch(max(base, time.Second)))
}

// refreshTimeline reloads timeline posts from the database. The total count
// is dispatched as a separate message so the page render isn't blocked on
// COUNT(*).
func (m Model) refreshTimeline() tea.Cmd {
	workdir := m.workdir
	pageCmd := func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := social.GetPosts(ws, "timeline", &social.GetPostsOptions{Limit: tuicore.PageSize + 1})
		if !result.Success {
			return tuisocial.TimelineLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		posts, hasMore := tuicore.TrimPage(result.Data, tuicore.PageSize)
		tuisocial.MarkUnpushedHeads(ws, posts)
		return tuisocial.TimelineLoadedMsg{Workspace: ws, Posts: posts, HasMore: hasMore}
	}
	countCmd := func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		return tuisocial.TimelineCountLoadedMsg{Total: social.CountTimeline(ws)}
	}
	return tea.Batch(pageCmd, countCmd)
}

// fetchAddedRepo fetches a repository that was just added to a list (full history).
func (m Model) fetchAddedRepo(member string) tea.Cmd {
	cacheDir := m.cacheDir
	return func() tea.Msg {
		if err := cache.Open(cacheDir); err != nil {
			log.Warn("failed to open cache before repo fetch", "error", err)
			return tuisocial.RepoFetchedAfterAddMsg{RepoURL: member, Err: fmt.Errorf("cache open: %w", err)}
		}
		// Parse repo URL to extract base URL and branch
		id := protocol.ParseRepositoryID(member)
		// Fetch complete history (regardless of what's already cached)
		result := client.FetchRepository(gitmsg.ReadWorkspace(m.workdir), cacheDir, social.MemberAddress(member), id.Branch)
		if !result.Success {
			return tuisocial.RepoFetchedAfterAddMsg{RepoURL: member, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return tuisocial.RepoFetchedAfterAddMsg{RepoURL: member, Posts: result.Data.Items}
	}
}

// View renders the TUI as a tea.View with alt screen and mouse mode.
func (m Model) View() tea.View {
	var output string
	if !m.ready {
		output = "Loading..."
	} else {
		hostView := m.host.View()
		navView := ""
		if m.layout.ShowNav() {
			navView = m.nav.View()
		}
		if navView == m.vc.navView && hostView == m.vc.hostView && m.vc.output != "" {
			output = m.vc.output
		} else {
			if navView != "" {
				output = lipgloss.JoinHorizontal(lipgloss.Top, navView, hostView)
			} else {
				output = hostView
			}
			output = zone.Scan(output)
			m.vc.navView = navView
			m.vc.hostView = hostView
			m.vc.output = output
		}
	}
	view := tea.NewView(output)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	if !m.headless {
		view.WindowTitle = "※ GitSocial · " + filepath.Base(m.workdir)
	}
	return view
}

// openBrowser opens a URL in the user's default browser.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Warn("failed to open browser", "url", url, "error", err)
	}
}

// Run starts the TUI application.
func Run(workdir, cacheDir string) error {
	initTUILogging(cacheDir)
	zone.NewGlobal()
	defer zone.Close()

	// Terminal.app renders East Asian Ambiguous-width Unicode characters as
	// double-width, mismatching go-runewidth calculations and causing line
	// wrapping that breaks the two-panel layout.
	tuicore.NeedsWidthMargin = os.Getenv("TERM_PROGRAM") == "Apple_Terminal"

	// Apply the color theme before the first render. Detect the terminal
	// background for "auto"; "light"/"dark" force it. Detection lives here (not
	// at tuicore package init) so it never issues a blocking terminal query in
	// headless test binaries that import tuicore.
	dark := lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	if s, err := settings.Load(""); err == nil {
		switch s.Display.Theme {
		case "light":
			dark = false
		case "dark":
			dark = true
		}
	}
	tuicore.SetDarkBackground(dark)

	model := NewModel(workdir, cacheDir)
	model.host.State().ClickSocket = click.SocketPath(cacheDir, os.Getpid(), time.Now())
	p := tea.NewProgram(model, tea.WithFPS(120))
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		stop, err := click.Listen(model.host.State().ClickSocket, clickHandler(activateTerminal(runtime.GOOS, processTTY()), p.Send))
		if err != nil {
			log.Warn("click socket", "error", err)
		} else {
			defer stop()
		}
	}
	_, err := p.Run()
	return err
}

// importTickInterval drives the spinner glyph next to the import footer
// header. 150ms is fast enough to look animated, slow enough to not waste
// renders.
const importTickInterval = 150 * time.Millisecond

// importTickMsg fires periodically while an import is running so the footer
// repaints its spinner glyph even when no progress events arrive (large
// fetches only emit OnFetchProgress once they finish). Pumped by a dedicated
// goroutine into the same channel as progress/completion messages — that way
// the tick rides on the existing drain loop and stops automatically when the
// channel closes.
type importTickMsg struct{}

// startImportMsg is dispatched from the import-confirm dialog's onChoice
// callback. It carries everything Update needs to launch the import on the
// CURRENT Model — the dialog's onChoice lambda captures a stale `m` from the
// Update iteration that opened the dialog, so any state mutation it does
// directly would land on a dead Model copy and never reach the runtime's
// active model. Counts + Mapping are pre-computed during the count phase so
// importpkg.Run can skip recounting and re-reading the mapping file.
type startImportMsg struct {
	Adapter importpkg.SourceAdapter
	RepoURL protocol.RepoID
	Counts  *importpkg.ItemCounts
	Mapping *importpkg.MappingFile
}

// importCountedMsg fires when the pre-import count goroutine finishes. Carries
// what would be imported so Update can build a concrete confirm prompt and
// pass the same counts/mapping into startImport without redoing the work.
type importCountedMsg struct {
	Adapter importpkg.SourceAdapter
	RepoURL protocol.RepoID
	Counts  importpkg.ItemCounts
	Mapped  importpkg.ItemCounts
	Mapping *importpkg.MappingFile
	Err     error
}

// importProgressMsg streams progress events from the background import goroutine.
type importProgressMsg struct {
	Event importpkg.ProgressEvent
}

// importCompletedMsg signals the background import goroutine has finished.
// SyncErr reports a failed post-import workspace sync: the import itself
// succeeded but the cache may not show the new commits yet.
type importCompletedMsg struct {
	Stats   importpkg.Stats
	RepoURL protocol.RepoID
	Err     error
	SyncErr error
}

// importExtensionLabels maps extension names to footer-friendly phase labels.
var importExtensionLabels = map[string]string{
	"pm":      "PM",
	"release": "releases",
	"review":  "PRs",
	"social":  "discussions",
}

// beginImport resolves the origin remote, builds an adapter, and kicks off
// the count phase so the user sees how many items would be
// imported before confirming. Counting runs in a goroutine and reports via
// importCountedMsg; while it's running the same Importing footer + spinner
// the actual import uses is shown with phase="counting".
func (m *Model) beginImport() tea.Cmd {
	rawURL := string(gitmsg.ReadWorkspace(m.workdir).Address)
	if rawURL == "" {
		return m.host.SetMessageWithTimeout("Import needs an origin remote — none found", tuicore.MessageTypeError, 5*time.Second)
	}
	if !strings.Contains(rawURL, "://") && !strings.HasPrefix(rawURL, "git@") {
		rawURL = "https://" + rawURL
	}
	repoURL := protocol.NormalizeURL(rawURL)
	repoInfo := protocol.ParseRepo(string(repoURL))
	if repoInfo == nil {
		return m.host.SetMessageWithTimeout("Import: no owner/repo in "+protocol.WithoutUserInformation(rawURL), tuicore.MessageTypeError, 5*time.Second)
	}
	hostType, err := importpkg.ResolveHost(repoURL, "")
	if err != nil {
		return m.host.SetMessageWithTimeout("Import: "+err.Error(), tuicore.MessageTypeError, 5*time.Second)
	}
	adapter, err := createImportAdapter(hostType, string(repoURL), repoInfo.Owner, repoInfo.Repo)
	if err != nil {
		return m.host.SetMessageWithTimeout("Import: "+err.Error(), tuicore.MessageTypeError, 5*time.Second)
	}
	m.isImporting = true
	m.host.SetImporting(true)
	m.host.SetImportingInfo(string(repoURL))
	m.host.SetImportProgress("counting", "")
	m.bgImportCh = make(chan tea.Msg, 64)
	ch := m.bgImportCh
	cacheDir := m.cacheDir
	workdir := m.workdir
	tickStopped := startImportTicker(ch)
	go func() {
		fetchOpts := importpkg.FetchOptions{
			RepoURL: repoURL,
			Owner:   repoInfo.Owner,
			Repo:    repoInfo.Repo,
		}
		counts, countErr := adapter.CountItems(fetchOpts)
		var mapping *importpkg.MappingFile
		var mapped importpkg.ItemCounts
		if countErr == nil {
			var mapErr error
			mapping, mapErr = importpkg.ReadMapping(cacheDir, repoURL, "")
			if mapErr != nil {
				countErr = mapErr
			} else {
				if len(mapping.Items) == 0 {
					importpkg.RebuildMapping(gitmsg.ReadWorkspace(workdir), mapping)
				}
				mapped = importpkg.CountMapped(mapping, counts)
			}
		}
		stopImportTicker(tickStopped)
		ch <- importCountedMsg{
			Adapter: adapter,
			RepoURL: repoURL,
			Counts:  counts,
			Mapped:  mapped,
			Mapping: mapping,
			Err:     countErr,
		}
		close(ch)
	}()
	return drainBgImportCmd(ch)
}

// startImportTicker spawns the spinner-tick pump. Returns a (stop, stopped)
// pair: close stop[0] to signal the ticker to exit, then receive from
// stop[1] to wait for it to actually finish before closing the import
// channel (so the ticker never sends on a closed channel). Encapsulated as
// a helper because both the count phase and the import phase need it.
func startImportTicker(ch chan tea.Msg) [2]chan struct{} {
	tickDone := make(chan struct{})
	tickStopped := make(chan struct{})
	go func() {
		defer close(tickStopped)
		t := time.NewTicker(importTickInterval)
		defer t.Stop()
		for {
			select {
			case <-tickDone:
				return
			case <-t.C:
				select {
				case ch <- importTickMsg{}:
				default:
				}
			}
		}
	}()
	return [2]chan struct{}{tickDone, tickStopped}
}

// stopImportTicker signals the ticker goroutine to exit and waits for it.
func stopImportTicker(pair [2]chan struct{}) {
	close(pair[0])
	<-pair[1]
}

// createImportAdapter builds a SourceAdapter for the resolved host, as cli/gitsocial/import.go does.
func createImportAdapter(host protocol.HostingService, repoURL, owner, repo string) (importpkg.SourceAdapter, error) {
	switch host {
	case protocol.HostGitHub:
		if err := ghimport.CheckGH(); err != nil {
			return nil, err
		}
		return ghimport.New(owner, repo), nil
	case protocol.HostGitLab:
		return glimport.New(owner, repo, glimport.OptionsForRepo(repoURL, "", "")), nil
	case protocol.HostGitea:
		return nil, fmt.Errorf("gitea import is not implemented")
	case protocol.HostBitbucket:
		return nil, fmt.Errorf("bitbucket import is not supported")
	default:
		return nil, fmt.Errorf("unsupported platform: run gitsocial import --host <host>")
	}
}

// startImport spawns the background import goroutine. Progress + completion
// stream back through m.bgImportCh; Update re-issues drainBgImportCmd after
// each message until the channel closes. Counts + Mapping are reused from
// the prior count phase so importpkg.Run skips redoing them.
func (m *Model) startImport(adapter importpkg.SourceAdapter, repoURL protocol.RepoID, counts *importpkg.ItemCounts, mapping *importpkg.MappingFile) tea.Cmd {
	m.isImporting = true
	m.host.SetImporting(true)
	m.host.SetImportingInfo(string(repoURL))
	m.host.SetImportProgress("starting", "")
	m.bgImportCh = make(chan tea.Msg, 64)
	ch := m.bgImportCh
	workdir := m.workdir
	cacheDir := m.cacheDir
	repoInfo := protocol.ParseRepo(string(repoURL))
	if repoInfo == nil {
		// Should have been caught in beginImport, but guard anyway.
		go func() {
			ch <- importCompletedMsg{RepoURL: repoURL, Err: fmt.Errorf("no owner/repo in %s", repoURL)}
			close(ch)
		}()
		return drainBgImportCmd(ch)
	}
	ticker := startImportTicker(ch)
	go func() {
		fetchOpts := importpkg.FetchOptions{
			RepoURL:  repoURL,
			Owner:    repoInfo.Owner,
			Repo:     repoInfo.Repo,
			SkipBots: true,
			State:    "all",
		}
		ws := gitmsg.ReadWorkspace(workdir)
		opts := importpkg.Options{
			Workspace:  ws,
			RepoURL:    repoURL,
			Address:    ws.Address,
			CacheDir:   cacheDir,
			Extensions: []string{"pm", "release", "review", "social"},
			LabelMode:  "auto",
			FetchOpts:  fetchOpts,
			Counts:     counts,
			Mapping:    mapping,
			OnProgress: func(ev importpkg.ProgressEvent) {
				select {
				case ch <- importProgressMsg{Event: ev}:
				default:
					// Channel full — drop progress update. Completion message
					// will still be delivered via the blocking send below.
				}
			},
		}
		stats, ws, err := importpkg.Run(adapter, opts)
		// Re-sync workspace extension branches so newly imported commits show
		// up in the cache-backed views without waiting for a manual fetch.
		var syncErr error
		if err == nil {
			syncErr = client.SyncWorkspace(ws)
		}
		// Stop the spinner ticker and wait for it to exit before closing
		// the channel — prevents the ticker from sending on a closed chan.
		stopImportTicker(ticker)
		ch <- importCompletedMsg{Stats: stats, RepoURL: repoURL, Err: err, SyncErr: syncErr}
		close(ch)
	}()
	return drainBgImportCmd(ch)
}

// drainBgImportCmd reads one message from the background import channel and
// returns it. Re-dispatched by Update after each message until the channel
// is closed.
func drainBgImportCmd(ch chan tea.Msg) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// pendingImportCounts returns the number of items that would actually be
// written by an import — i.e. found minus already-imported, summed across
// types. Negative (unknown) counts contribute zero rather than confusing the
// total.
func pendingImportCounts(found, mapped importpkg.ItemCounts) int {
	diff := func(f, m int) int {
		if f < 0 {
			return 0
		}
		if m < 0 {
			m = 0
		}
		if d := f - m; d > 0 {
			return d
		}
		return 0
	}
	return diff(found.Issues, mapped.Issues) +
		diff(found.PRs, mapped.PRs) +
		diff(found.Releases, mapped.Releases) +
		diff(found.Discussions, mapped.Discussions)
}

// buildImportConfirmPrompt builds the single-line confirmation prompt shown
// in the footer, listing only the types that have pending items.
func buildImportConfirmPrompt(repoURL string, found, mapped importpkg.ItemCounts) string {
	pending := func(f, m int) int {
		if f < 0 {
			return 0
		}
		if m < 0 {
			m = 0
		}
		if d := f - m; d > 0 {
			return d
		}
		return 0
	}
	var parts []string
	if n := pending(found.Issues, mapped.Issues); n > 0 {
		parts = append(parts, fmt.Sprintf("%d issues", n))
	}
	if n := pending(found.PRs, mapped.PRs); n > 0 {
		parts = append(parts, fmt.Sprintf("%d PRs", n))
	}
	if n := pending(found.Releases, mapped.Releases); n > 0 {
		parts = append(parts, fmt.Sprintf("%d releases", n))
	}
	if n := pending(found.Discussions, mapped.Discussions); n > 0 {
		parts = append(parts, fmt.Sprintf("%d discussions", n))
	}
	if len(parts) == 0 {
		return "Import from " + repoURL + "?"
	}
	return "Import " + strings.Join(parts, ", ") + " from " + repoURL + "?"
}

// resolveRefLocation maps a commit or tag ref to its item's view through the cache, else to the raw commit diff; a branch ref opens the Repository view on that branch, a file ref the Code view at its path and lines, and a list ref that list. A ref of a repository the cache does not hold opens outside, at the ref when it is a URL, else at the repository.
func resolveRefLocation(ref string, ws gitmsg.Workspace) tuicore.Location {
	workspaceURL := ws.RepoURL
	parsed := protocol.ParseRef(ref)
	foreign := parsed.Repository != "" && parsed.Repository != workspaceURL
	if foreign && !repositoryCached(parsed.Repository) {
		return tuicore.Location{Path: externalRefURL(parsed, ref)}
	}
	if parsed.Type == protocol.RefTypeBranch && parsed.Value != "" {
		return tuicore.LocRepository(parsed.Repository, parsed.Value)
	}
	if parsed.Type == protocol.RefTypeList && parsed.Value != "" {
		if foreign {
			return tuicore.LocExternalList(parsed.Repository, parsed.Value)
		}
		return tuicore.LocList(parsed.Value)
	}
	if parsed.Type == protocol.RefTypeFile && parsed.FilePath != "" {
		// A ref after the branch, a commit or a tag, is what the view reads; the branch is only the context.
		at := parsed.Branch
		if parsed.FileRef != "" {
			at = parsed.FileRef
		}
		return tuicore.LocRepoCode(parsed.Repository, at, parsed.FilePath, parsed.LineStart, parsed.LineEnd)
	}
	if parsed.Type == protocol.RefTypeTag && parsed.Value != "" {
		if item, err := release.GetReleaseItemByTagOrVersion(parsed.Repository, parsed.Value); err == nil {
			return tuicore.LocReleaseDetail(protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch))
		}
		// The refs/tags/ prefix keeps a tag name from reading as a git option.
		return tuicore.LocCommitDiff("refs/tags/" + parsed.Value)
	}
	if parsed.Type != protocol.RefTypeCommit || parsed.Value == "" {
		return tuicore.LocTimeline
	}
	if key, _, err := gitmsg.UserRef(gitmsg.UserRefGroups(ws), ref, false, cache.AnyItemCandidates); err == nil {
		if hits, err := cache.DetectExtension(key); err == nil && len(hits) > 0 {
			h := hits[0]
			id := protocol.CreateRef(protocol.RefTypeCommit, h.Hash, h.RepoURL, h.Branch)
			switch h.Extension {
			case "review":
				return tuicore.LocReviewPRDetail(id)
			case "pm":
				switch h.Type {
				case "milestone":
					return tuicore.LocPMMilestoneDetail(id)
				case "sprint":
					return tuicore.LocPMSprintDetail(id)
				}
				return tuicore.LocPMIssueDetail(id)
			case "release":
				return tuicore.LocReleaseDetail(id)
			case "social":
				return tuicore.LocDetail(id)
			case "memo":
				return tuicore.LocMemoDetail(id)
			}
		}
	}
	// A cached commit opens as a post under its live row, whatever branch the ref names; an unfetched one lands on the raw commit view.
	if commit, err := cache.GetCommit(protocol.CommitKey{RepoURL: cmp.Or(parsed.Repository, workspaceURL), Hash: parsed.Value}); err == nil {
		return tuicore.LocDetail(protocol.CreateRef(protocol.RefTypeCommit, commit.Hash, commit.RepoURL, commit.Branch))
	}
	return tuicore.LocCommitDiff(parsed.Value)
}

// externalRefURL is the browser address of a ref whose repository the cache does not hold: the forge page of a commit or branch on a known host, else the ref itself when it is a url, which a site serves as its route, else the repository.
func externalRefURL(parsed protocol.ParsedRef, ref string) string {
	if protocol.DetectHost(string(parsed.Repository)) != protocol.HostUnknown {
		switch parsed.Type {
		case protocol.RefTypeCommit:
			return protocol.CommitURL(string(parsed.Repository), parsed.Value)
		case protocol.RefTypeBranch:
			return protocol.BranchURL(string(parsed.Repository), parsed.Value)
		}
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	return string(parsed.Repository)
}

// repositoryCached reports whether the cache holds a repository: a tracked row, or a branch of fetched commits.
func repositoryCached(repoURL protocol.RepoID) bool {
	if _, err := cache.GetRepository(repoURL); err == nil {
		return true
	}
	branches, err := cache.GetRepositoryBranches(repoURL)
	return err == nil && len(branches) > 0
}

// buildPushConfirmPrompt builds the one-line confirm: every target with how the
// list was resolved, then the first remote's counts.
func buildPushConfirmPrompt(p *gitmsg.PushPreview, targets []string, source string) string {
	target := strings.Join(targets, ", ")
	if source != "" {
		// The source leads, so a long target list cannot push it off screen.
		target = "[" + source + "] " + target
	}
	var parts []string
	for _, b := range p.Branches {
		name := strings.TrimPrefix(b.Branch, "gitmsg/")
		parts = append(parts, fmt.Sprintf("%d %s", b.Commits, name))
	}
	if p.Refs > 0 {
		parts = append(parts, fmt.Sprintf("%d refs", p.Refs))
	}
	for _, b := range p.Code {
		parts = append(parts, fmt.Sprintf("code: %s (%d)", b.Branch, b.Commits))
	}
	body := strings.Join(parts, ", ")
	// Tags are uncountable offline, so the prompt is offered even with no counts.
	if len(parts) == 0 {
		body = "no counted changes; tags checked at push"
	} else {
		body += "; tags checked at push"
	}
	return fmt.Sprintf("Push to %s: %s?", target, body)
}

// pushTargetLabel names one target: the remote, and its host when the URL has one.
func pushTargetLabel(remote, remoteURL string) string {
	if host := pushRemoteHost(remoteURL); host != "" {
		return fmt.Sprintf("%s (%s)", remote, host)
	}
	return remote
}

// pushRemoteHost returns the host of a remote URL for the confirm prompt (e.g.
// "…r2.cloudflarestorage.com" from an s3:// URL). Returns "" for URLs without a
// parseable host, in which case the prompt names the remote alone.
func pushRemoteHost(remoteURL string) string {
	if remoteURL == "" {
		return ""
	}
	u, err := url.Parse(remoteURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Host
}

// buildRemotePickerPrompt asks which remote to push to, or which to set as a default.
func buildRemotePickerPrompt(defaultRemote string, persist bool) string {
	if persist {
		return "Set which remote as a default, then push?"
	}
	return fmt.Sprintf("Push to which remote? (enter=%s, D=set default)", defaultRemote)
}

// buildRemotePickerChoices keys each remote by its number, then enter and D outside the persist round.
func buildRemotePickerChoices(remotes []string, persist bool) []tuicore.Choice {
	choices := make([]tuicore.Choice, 0, len(remotes)+2)
	for i, name := range remotes {
		choices = append(choices, tuicore.Choice{Key: strconv.Itoa(i + 1), Label: " " + name})
	}
	if persist {
		return choices
	}
	return append(choices,
		tuicore.Choice{Key: "enter", Label: " default"},
		tuicore.Choice{Key: "D", Label: " set default"},
	)
}

// formatImportProgress turns a ProgressEvent into footer phase + detail.
func formatImportProgress(ev importpkg.ProgressEvent) (phase, detail string) {
	switch ev.Phase {
	case importpkg.PhaseCount:
		return "counting", ev.Detail
	case importpkg.PhaseFetch:
		label := importExtensionLabels[ev.Extension]
		if label == "" {
			label = ev.Extension
		}
		phase = "fetching " + label
		if ev.ItemCount > 0 {
			if ev.ItemTotal > 0 {
				detail = fmt.Sprintf("%d/%d", ev.ItemCount, ev.ItemTotal)
			} else {
				detail = fmt.Sprintf("%d so far", ev.ItemCount)
			}
		}
	case importpkg.PhaseCommit:
		label := importExtensionLabels[ev.Extension]
		if label == "" {
			label = ev.Extension
		}
		phase = "writing " + label
	case importpkg.PhaseDone:
		label := importExtensionLabels[ev.Extension]
		if label == "" {
			label = ev.Extension
		}
		phase = label + " done"
	}
	return phase, detail
}

// formatImportSummary builds a single-line summary of what got imported.
func formatImportSummary(s importpkg.Stats) string {
	var parts []string
	if s.Issues > 0 {
		parts = append(parts, fmt.Sprintf("%d issues", s.Issues))
	}
	if s.Milestones > 0 {
		parts = append(parts, fmt.Sprintf("%d milestones", s.Milestones))
	}
	if s.PRs > 0 {
		parts = append(parts, fmt.Sprintf("%d PRs", s.PRs))
	}
	if s.Releases > 0 {
		parts = append(parts, fmt.Sprintf("%d releases", s.Releases))
	}
	if s.Posts > 0 {
		parts = append(parts, fmt.Sprintf("%d posts", s.Posts))
	}
	if s.Comments > 0 {
		parts = append(parts, fmt.Sprintf("%d comments", s.Comments))
	}
	if len(parts) == 0 {
		return "Nothing to import"
	}
	return "Imported " + strings.Join(parts, ", ")
}

// editNavTarget resolves an edit commit's nav target to its canonical's
// extension detail view. Falls back to the raw detail route when the
// canonical, its message, or its extension's registered target are missing.
func editNavTarget(editID string) tuicore.Location {
	parsed := protocol.ParseRef(editID)
	if parsed.Value == "" {
		return tuicore.LocDetail(editID)
	}
	canonRef := cache.ResolveRefToCanonical(editID)
	canon := protocol.ParseRef(canonRef)
	commit, err := cache.GetCommit(protocol.CommitKey{RepoURL: canon.Repository, Hash: canon.Value})
	if err != nil {
		return tuicore.LocDetail(canonRef)
	}
	msg := protocol.ParseMessage(commit.Message)
	if msg == nil || msg.Header.Ext == "" {
		return tuicore.LocDetail(canonRef)
	}
	target, ok := tuicore.LookupNavTarget(tuicore.ItemType{Extension: msg.Header.Ext, Type: msg.Header.Fields["type"]})
	if !ok {
		return tuicore.LocDetail(canonRef)
	}
	return target(canonRef)
}

// initTUILogging initializes logging for the TUI session.
func initTUILogging(cacheDir string) {
	settingsPath, _ := settings.DefaultPath()
	s, _ := settings.Load(settingsPath)

	level := log.LevelInfo
	if s != nil {
		if lvl, ok := settings.Get(s, "log.level"); ok {
			level = log.ParseLevel(lvl)
		}
	}

	logPath := filepath.Join(cacheDir, "gitsocial.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		log.Init(log.Config{Level: level, Mode: log.ModeSilent})
		return
	}

	log.Init(log.Config{
		Level:  level,
		Mode:   log.ModeJSON,
		Output: logFile,
	})
}
