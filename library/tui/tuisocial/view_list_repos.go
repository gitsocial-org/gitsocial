// view_list_repos.go - Repository list view for managing repos in a list
package tuisocial

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// listReposView displays repositories in a list.
type listReposView struct {
	list              social.List
	repos             []string
	cursor            int
	lastClickIdx      int
	externalListOwner protocol.RepoID
	workdir           string
	allLists          []social.List
	followerSet       map[protocol.RepoID]bool
	addForm           *huh.Form
	addInput          string
	addMode           bool
	loaded            bool
	confirm           tuicore.ConfirmDialog
	zonePrefix        string
}

// Bindings returns keybindings for the list repos view.
func (v *listReposView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "a", Label: "add repository", Contexts: []tuicore.Context{tuicore.ListRepos}, Handler: noop},
		{Key: "x", Label: "remove repository", Contexts: []tuicore.Context{tuicore.ListRepos}, Handler: noop},
		{Key: "j", Label: "down", Contexts: []tuicore.Context{tuicore.ListRepos}, Handler: noop},
		{Key: "k", Label: "up", Contexts: []tuicore.Context{tuicore.ListRepos}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.ListRepos}, Handler: push},
	}
}

// newListReposView creates a new list repos view.
func newListReposView(workdir string) *listReposView {
	return &listReposView{
		workdir:      workdir,
		lastClickIdx: -1,
		zonePrefix:   zone.NewPrefix(),
	}
}

// SetSize sets the view dimensions.
func (v *listReposView) SetSize(width, height int) {
	// List repos uses text rendering, not CardList
}

// Activate starts the load of the list of the location.
func (v *listReposView) Activate(state *tuicore.State) tea.Cmd {
	v.addMode = false
	v.addForm = nil
	v.addInput = ""
	v.confirm.Reset()
	v.cursor = 0
	v.externalListOwner = state.Router.Location().RepoParam("owner")
	v.list, v.repos, v.loaded = social.List{}, nil, false
	return v.load(state)
}

// Refresh reads the list again and keeps the cursor and an open form.
func (v *listReposView) Refresh(state *tuicore.State) tea.Cmd {
	return v.load(state)
}

// listReposLoadedMsg carries the list of the location with its repositories, the lists and the followers.
type listReposLoadedMsg struct {
	list      social.List
	lists     []social.List
	followers map[protocol.RepoID]bool
}

// load returns the command that reads the repositories of the list of the location, the lists and the followers.
func (v *listReposView) load(state *tuicore.State) tea.Cmd {
	loc := state.Router.Location()
	listID := loc.Param("listID")
	owner := loc.RepoParam("owner")
	workdir := state.Workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		var msg listReposLoadedMsg
		if owner != "" {
			// External list - get repos from cache
			lists, _ := cache.GetExternalRepoLists(owner)
			for _, list := range lists {
				if list.ListID == listID {
					msg.list = social.List{ID: listID, Name: list.Name, Repositories: make([]string, 0, len(list.Repositories))}
					for _, repo := range list.Repositories {
						msg.list.Repositories = append(msg.list.Repositories, string(repo.RepoURL))
					}
					break
				}
			}
		}
		// Load all lists for follow status detection, and the workspace list
		if listsResult := social.GetLists(ws); listsResult.Success {
			msg.lists = listsResult.Data
			for _, list := range listsResult.Data {
				if owner == "" && list.ID == listID {
					msg.list = list
					break
				}
			}
		}
		// Load follower set for mutual follow detection
		var err error
		msg.followers, err = social.GetFollowerSet(ws)
		if err != nil {
			log.Debug("failed to get follower set", "error", err)
		}
		// Sort repos alphabetically by name, in a copy apart from the picker lists
		repos := slices.Clone(msg.list.Repositories)
		msg.list.Repositories = repos
		sort.Slice(repos, func(i, j int) bool {
			return strings.ToLower(protocol.GetDisplayName(repos[i])) < strings.ToLower(protocol.GetDisplayName(repos[j]))
		})
		return msg
	}
}

// Update handles messages and returns commands.
func (v *listReposView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case listReposLoadedMsg:
		v.list, v.repos, v.allLists, v.followerSet, v.loaded = msg.list, msg.list.Repositories, msg.lists, msg.followers, true
		v.cursor = min(v.cursor, max(len(v.repos)-1, 0))
		return nil
	case tea.MouseMsg:
		if v.addMode || v.confirm.IsActive() {
			return nil
		}
		return v.handleMouse(msg)
	case tea.KeyPressMsg:
		return v.handleKey(msg, state)
	case repoAddedMsg:
		if msg.Err == nil && msg.ListID == v.list.ID {
			v.repos = append(v.repos, msg.RepoURL)
			// Re-sort alphabetically
			sort.Slice(v.repos, func(i, j int) bool {
				return strings.ToLower(protocol.GetDisplayName(v.repos[i])) < strings.ToLower(protocol.GetDisplayName(v.repos[j]))
			})
			// Focus cursor on the newly added repo
			for i, repo := range v.repos {
				if repo == msg.RepoURL {
					v.cursor = i
					break
				}
			}
			// Update allLists so follow status shows correctly
			for i := range v.allLists {
				if v.allLists[i].ID == v.list.ID {
					v.allLists[i].Repositories = append(v.allLists[i].Repositories, msg.RepoURL)
					break
				}
			}
		}
	case repoRemovedMsg:
		if msg.Err == nil && msg.ListID == v.list.ID {
			for i, repo := range v.repos {
				if repo == msg.RepoURL {
					v.repos = append(v.repos[:i], v.repos[i+1:]...)
					if v.cursor >= len(v.repos) && v.cursor > 0 {
						v.cursor--
					}
					break
				}
			}
			// Update allLists so follow status shows correctly
			for i := range v.allLists {
				if v.allLists[i].ID == v.list.ID {
					for j, repo := range v.allLists[i].Repositories {
						if repo == msg.RepoURL {
							v.allLists[i].Repositories = append(v.allLists[i].Repositories[:j], v.allLists[i].Repositories[j+1:]...)
							break
						}
					}
					break
				}
			}
		}
	}
	if v.addMode && v.addForm != nil {
		form, cmd := v.addForm.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			v.addForm = f
		}
		if v.addForm.State == huh.StateCompleted {
			return v.submitAdd()
		}
		return cmd
	}
	return nil
}

// handleMouse processes mouse input.
func (v *listReposView) handleMouse(msg tea.MouseMsg) tea.Cmd {
	switch msg.(type) {
	case tea.MouseClickMsg:
		idx := tuicore.ZoneClicked(msg, len(v.repos), v.zonePrefix)
		if idx >= 0 {
			if idx == v.lastClickIdx && idx == v.cursor {
				v.lastClickIdx = -1
				return v.activateSelected()
			}
			v.cursor = idx
			v.lastClickIdx = idx
		}
	case tea.MouseWheelMsg:
		m := msg.Mouse()
		if m.Button == tea.MouseWheelUp {
			if v.cursor > 0 {
				v.cursor--
			}
		} else {
			if v.cursor < len(v.repos)-1 {
				v.cursor++
			}
		}
	}
	return nil
}

// activateSelected navigates to the selected repository.
func (v *listReposView) activateSelected() tea.Cmd {
	if len(v.repos) == 0 || v.cursor >= len(v.repos) {
		return nil
	}
	id := protocol.ParseRepositoryID(v.repos[v.cursor])
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocRepository(id.Repository, id.Branch),
			Action:   tuicore.NavPush,
		}
	}
}

// handleKey processes keyboard input.
func (v *listReposView) handleKey(msg tea.KeyPressMsg, _ *tuicore.State) tea.Cmd {
	key := msg.String()
	if handled, cmd := v.confirm.HandleKey(key); handled {
		return cmd
	}
	if v.addMode {
		if key == "esc" {
			v.addMode = false
			v.addForm = nil
			return nil
		}
		if v.addForm == nil {
			return nil
		}
		form, cmd := v.addForm.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			v.addForm = f
		}
		if v.addForm.State == huh.StateCompleted {
			return v.submitAdd()
		}
		return cmd
	}
	switch key {
	case "j", "down":
		if v.cursor < len(v.repos)-1 {
			v.cursor++
		}
	case "k", "up":
		if v.cursor > 0 {
			v.cursor--
		}
	case "enter":
		if len(v.repos) > 0 && v.cursor < len(v.repos) {
			id := protocol.ParseRepositoryID(v.repos[v.cursor])
			return func() tea.Msg {
				return tuicore.NavigateMsg{
					Location: tuicore.LocRepository(id.Repository, id.Branch),
					Action:   tuicore.NavPush,
				}
			}
		}
	case "a":
		if v.externalListOwner == "" {
			return v.startAddForm()
		}
	case "x":
		if v.externalListOwner == "" && len(v.repos) > 0 && v.cursor < len(v.repos) {
			repoURL := v.repos[v.cursor]
			repoName := protocol.GetDisplayName(repoURL)
			v.confirm.Show("Remove '"+repoName+"' from list?", true, func() tea.Cmd { return v.removeRepo(repoURL) })
		}
	}
	return nil
}

// removeRepo removes a repository from the list.
func (v *listReposView) removeRepo(repoURL string) tea.Cmd {
	workdir := v.workdir
	listID := v.list.ID
	return func() tea.Msg {
		result := social.RemoveRepositoryFromList(gitmsg.ReadWorkspace(workdir), listID, repoURL)
		if !result.Success {
			return repoRemovedMsg{ListID: listID, RepoURL: repoURL, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return repoRemovedMsg{ListID: listID, RepoURL: repoURL}
	}
}

// startAddForm builds and focuses the inline add-repo form.
func (v *listReposView) startAddForm() tea.Cmd {
	v.addMode = true
	v.addInput = ""
	urlField := huh.NewInput().
		Key("url").
		Title(tuicore.PadLabel(tuicore.RequiredLabel("Repository"))).
		Placeholder("url [branch | *]").
		CharLimit(512).
		Value(&v.addInput).
		Validate(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("repository URL is required")
			}
			return nil
		})
	v.addForm = huh.NewForm(huh.NewGroup(urlField, tuicore.NewSubmitField())).
		WithTheme(tuicore.FormTheme()).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(tuicore.FormKeyMap())
	return v.addForm.Init()
}

// submitAdd dispatches the add-repo command after the form completes.
func (v *listReposView) submitAdd() tea.Cmd {
	raw := strings.TrimSpace(v.addInput)
	v.addMode = false
	v.addForm = nil
	if raw == "" {
		return nil
	}
	repoURL, branch, allBranches := parseRepoInput(raw)
	return v.addRepo(repoURL, branch, allBranches)
}

// addRepo adds a repository to the list.
func (v *listReposView) addRepo(repoURL, branch string, allBranches bool) tea.Cmd {
	workdir := v.workdir
	listID := v.list.ID
	listName := v.list.Name
	return func() tea.Msg {
		result, stripped := social.AddRepositoryToList(gitmsg.ReadWorkspace(workdir), listID, repoURL, branch, allBranches)
		if !result.Success {
			return repoAddedMsg{ListID: listID, ListName: listName, RepoURL: repoURL, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return repoAddedMsg{ListID: listID, ListName: listName, RepoURL: result.Data, CredentialsRemoved: stripped}
	}
}

// Render renders the list repos view to a string.
func (v *listReposView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)

	var b strings.Builder
	if v.externalListOwner == "" {
		if v.addMode && v.addForm != nil {
			b.WriteString(v.addForm.View())
		} else {
			keyStyle := lipgloss.NewStyle().Foreground(tuicore.BorderFocused).Bold(true)
			b.WriteString(keyStyle.Render("a") + tuicore.Dim.Render(":add repository"))
		}
		b.WriteString("\n\n")
	}
	if !v.loaded {
		b.WriteString(tuicore.Dim.Render("Loading repositories..."))
	} else if len(v.repos) == 0 {
		b.WriteString(tuicore.Dim.Render("No repositories in this list"))
	} else {
		for i, repo := range v.repos {
			selected := i == v.cursor
			id := protocol.ParseRepositoryID(repo)
			status := getFollowStatus(string(id.Repository), v.allLists, v.followerSet)
			listNames := getListNamesForRepo(id.Repository, v.allLists, v.list.ID)
			prefix := "  "
			if selected {
				prefix = tuicore.Title.Render("▸ ")
			}
			var line strings.Builder
			line.WriteString(prefix)
			name := protocol.GetDisplayName(repo)
			if selected {
				if status == followStatusMutual {
					line.WriteString(tuicore.MutualTitle.Background(tuicore.Selected.GetBackground()).Render(name))
				} else {
					line.WriteString(tuicore.TitleSelected.Render(name))
				}
			} else {
				if status == followStatusMutual {
					line.WriteString(tuicore.MutualTitle.Render(name))
				} else {
					line.WriteString(name)
				}
			}
			indicator := renderFollowIndicator(status, listNames, selected)
			if indicator != "" {
				line.WriteString(" ")
				line.WriteString(indicator)
			}
			strippedRepo := strings.TrimPrefix(strings.TrimPrefix(repo, "https://"), "http://")
			if selected {
				line.WriteString(tuicore.DimSelected.Render(" · "))
				line.WriteString(tuicore.Hyperlink(repo, strippedRepo))
			} else {
				line.WriteString(tuicore.Dim.Render(" · "))
				line.WriteString(tuicore.Hyperlink(repo, strippedRepo))
			}
			b.WriteString(tuicore.MarkZone(tuicore.ZoneID(v.zonePrefix, i), line.String()))
			b.WriteString("\n")
		}
	}

	var footer string
	switch {
	case v.confirm.IsActive():
		footer = v.confirm.Render()
	case v.addMode && v.addForm != nil:
		footer = tuicore.FormFooter(false, v.addForm.Errors())
	default:
		var exclude map[string]bool
		if v.externalListOwner != "" {
			exclude = map[string]bool{"a": true, "x": true, "p": true}
		}
		footer = tuicore.RenderFooter(state.Registry, tuicore.ListRepos, exclude)
	}
	return wrapper.Render(b.String(), footer)
}

// IsInputActive returns true when input or confirmation is active.
func (v *listReposView) IsInputActive() bool {
	return v.addMode || v.confirm.IsActive()
}

// IsExternalList returns true if viewing an external list.
func (v *listReposView) IsExternalList() bool {
	return v.externalListOwner != ""
}

// Title returns the list name for the header, appending the owner when viewing
// another repo's list.
func (v *listReposView) Title() string {
	if v.externalListOwner != "" {
		return protocol.TypeGlyph("list", "") + "  " + v.list.Name + " · " + protocol.GetDisplayName(string(v.externalListOwner))
	}
	return protocol.TypeGlyph("list", "") + "  " + v.list.Name
}

// HeaderInfo returns position and total for the header.
func (v *listReposView) HeaderInfo() (position int, total string) {
	if len(v.repos) == 0 {
		return 0, ""
	}
	return v.cursor + 1, fmt.Sprintf("%d", len(v.repos))
}
