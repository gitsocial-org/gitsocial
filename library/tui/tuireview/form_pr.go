// form_pr.go - Pull request creation and edit form using Huh
package tuireview

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// prFormData holds the form field values.
type prFormData struct {
	Subject   string
	Body      string
	Base      []string
	Head      []string
	Reviewers []string
	Closes    []string
	DependsOn []string
	Labels    []string
	Draft     bool
}

// prForm wraps a Huh form for pull request creation and editing.
type prForm struct {
	tuicore.FormBase
	workdir       string
	prID          string
	bodyField     *huh.Text
	bodyOtherRows int // count of non-body field rows, for body sizing
	baseField     *tuicore.TagField
	headField     *tuicore.TagField
	data          prFormData
	editBase      string // the base the edit form starts with
	editHead      string // the head the edit form starts with
	contributors  []resolve.Author
	branches      []string
	issues        []pm.Issue
	openPRs       []review.PullRequest
	width         int
	height        int
}

// prFormDataMsg carries async-loaded data for PR form construction.
type prFormDataMsg struct {
	Contributors []resolve.Author
	Branches     []string
	Issues       []pm.Issue
	OpenPRs      []review.PullRequest
	DefaultBase  string
	CurrentHead  string
}

// prForkBranchesMsg carries asynchronously loaded fork branches.
type prForkBranchesMsg struct {
	ForkBranches map[protocol.RepoID][]string // fork URL → branch names
}

// loadPRFormData loads contributors, branches, and issues asynchronously.
func loadPRFormData(workdir string) tea.Cmd {
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		repoURL := ws.RepoURL
		var contributors []resolve.Author
		if c, err := cache.GetContributors(repoURL); err == nil {
			contributors = c
		}
		var branches []string
		if b, err := git.ListLocalBranches(workdir); err == nil {
			branches = b
		}
		var issues []pm.Issue
		if res := pm.GetIssues(ws, repoURL, pm.PMBranch, []string{"open"}, "", 100); res.Success {
			issues = res.Data
		}
		var openPRs []review.PullRequest
		branch := review.ReviewBranch
		if res := review.GetPullRequests(ws, repoURL, branch, []string{"open"}, "", 100); res.Success {
			openPRs = res.Data
		}
		var defaultBase, currentHead string
		if b, err := git.DefaultBranch(workdir); err == nil {
			defaultBase = b
		}
		if b, err := git.GetCurrentBranch(workdir); err == nil {
			currentHead = b
		}
		return prFormDataMsg{
			Contributors: contributors,
			Branches:     branches,
			Issues:       issues,
			OpenPRs:      openPRs,
			DefaultBase:  defaultBase,
			CurrentHead:  currentHead,
		}
	}
}

// loadForkBranches loads fork branches asynchronously. Tries ls-remote first
// (fresh, authoritative when online); on network failure falls back to the
// review_branch_observations cache so the dropdown still has the branches
// referenced by open PRs.
func loadForkBranches(workdir string) tea.Cmd {
	return func() tea.Msg {
		forkBranches := make(map[protocol.RepoID][]string)
		for identity, address := range gitmsg.ReadWorkspace(workdir).ForkAddresses {
			if fb, err := git.ListRemoteBranchesAt(workdir, address); err == nil && len(fb) > 0 {
				forkBranches[identity] = fb
				continue
			}
			if fb := review.LocalKnownBranches(identity); len(fb) > 0 {
				forkBranches[identity] = fb
			}
		}
		return prForkBranchesMsg{ForkBranches: forkBranches}
	}
}

// newPRForm creates a new pull request creation form with pre-loaded data.
func newPRForm(workdir string, data prFormDataMsg) *prForm {
	f := &prForm{
		workdir:      workdir,
		contributors: data.Contributors,
		branches:     data.Branches,
		issues:       data.Issues,
		openPRs:      data.OpenPRs,
	}
	f.data.Reviewers = []string{}

	if data.DefaultBase != "" {
		f.data.Base = []string{data.DefaultBase}
	}
	if data.CurrentHead != "" {
		f.data.Head = []string{data.CurrentHead}
	}

	f.buildForm()
	return f
}

// newPREditForm creates an edit form pre-populated with pull request data.
func newPREditForm(workdir string, pr review.PullRequest, data prFormDataMsg) *prForm {
	reviewers := make([]string, len(pr.Reviewers))
	copy(reviewers, pr.Reviewers)

	var base []string
	if b := branchFormValue(pr.Base); b != "" {
		base = []string{b}
	}
	var head []string
	if h := branchFormValue(pr.Head); h != "" {
		head = []string{h}
	}

	closes := make([]string, len(pr.Closes))
	copy(closes, pr.Closes)

	dependsOn := make([]string, len(pr.DependsOn))
	copy(dependsOn, pr.DependsOn)

	labels := make([]string, len(pr.Labels))
	copy(labels, pr.Labels)

	f := &prForm{
		workdir:      workdir,
		prID:         pr.ID,
		editBase:     firstSliceVal(base),
		editHead:     firstSliceVal(head),
		contributors: data.Contributors,
		branches:     data.Branches,
		issues:       data.Issues,
		openPRs:      data.OpenPRs,
		data: prFormData{
			Subject:   pr.Subject,
			Body:      pr.Body,
			Base:      base,
			Head:      head,
			Reviewers: reviewers,
			Closes:    closes,
			DependsOn: dependsOn,
			Labels:    labels,
			Draft:     pr.IsDraft,
		},
	}
	f.buildForm()
	return f
}

// buildForm constructs the Huh form.
func (f *prForm) buildForm() {
	pad := tuicore.PadLabel
	var fields []huh.Field

	fields = append(fields,
		huh.NewInput().
			Key("subject").
			Title(pad(tuicore.RequiredLabel("Subject"))).
			Placeholder("Pull request title...").
			Value(&f.data.Subject).
			Inline(true).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return fmt.Errorf("subject is required")
				}
				return nil
			}),
	)

	// Branch fields (single-tag, fork branches appended asynchronously)
	branchOpts := buildBranchOptions(f.branches, nil)
	f.baseField = tuicore.NewTagField().
		Key("base").
		Title(pad("Base Branch")).
		Placeholder("Select branch...").
		Options(branchOpts...).
		MaxTags(1).
		LabelFunc(formatBranchLabel).
		Value(&f.data.Base)
	f.headField = tuicore.NewTagField().
		Key("head").
		Title(pad("Head Branch")).
		Placeholder("Select branch...").
		Options(branchOpts...).
		MaxTags(1).
		LabelFunc(formatBranchLabel).
		Value(&f.data.Head)
	fields = append(fields, f.baseField, f.headField)

	reviewerOpts := tuicore.ContributorOptions(f.contributors)
	fields = append(fields, tuicore.NewTagField().
		Key("reviewers").
		Title(pad("Reviewers")).
		Placeholder("Add reviewer...").
		Options(reviewerOpts...).
		Value(&f.data.Reviewers))

	issueOpts := buildIssueOptions(f.issues)
	fields = append(fields, tuicore.NewTagField().
		Key("closes").
		Title(pad("Closes")).
		Placeholder("Add issue ref...").
		Options(issueOpts...).
		Value(&f.data.Closes))

	dependsOnOpts := buildPROptions(f.openPRs, f.prID)
	fields = append(fields, tuicore.NewTagField().
		Key("depends-on").
		Title(pad("Depends on")).
		Placeholder("Add parent PR for stacking...").
		Options(dependsOnOpts...).
		Value(&f.data.DependsOn))

	fields = append(fields,
		huh.NewConfirm().
			Key("draft").
			Title(pad("Draft")).
			Inline(true).
			Value(&f.data.Draft))

	f.bodyField = huh.NewText().
		Key("body").
		Title("Description").
		Placeholder("Optional description...").
		Value(&f.data.Body).
		CharLimit(tuicore.BodyCharLimit).
		Lines(20)
	fields = append(fields,
		f.bodyField,
		tuicore.NewLabelsField(&f.data.Labels, ""),
		tuicore.NewSubmitField(),
	)

	f.bodyOtherRows = len(fields)
	f.SetForm(huh.NewForm(huh.NewGroup(fields...)).
		WithTheme(tuicore.FormTheme()).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(tuicore.FormKeyMap()))
}

// addForkBranches appends fork branch options to the base/head fields.
func (f *prForm) addForkBranches(forkBranches map[protocol.RepoID][]string) {
	opts := buildBranchOptions(nil, forkBranches)
	f.baseField.AppendOptions(opts...)
	f.headField.AppendOptions(opts...)
}

// SetSize sets the form dimensions.
func (f *prForm) SetSize(w, h int) {
	f.width = w
	f.height = h
	if form := f.FormPtr(); form != nil {
		form.WithWidth(w).WithHeight(h + 1)
		if f.bodyField != nil {
			f.bodyField.WithHeight(tuicore.BodyHeight(h, f.bodyOtherRows))
		}
	}
}

// Update delegates the standard form lifecycle to FormBase.
func (f *prForm) Update(msg tea.Msg) tea.Cmd { return f.UpdateForm(msg) }

// Body returns the current body text (for the $EDITOR escape-hatch).
func (f *prForm) Body() string { return f.data.Body }

// SetBody writes the body and rebuilds the form so huh.Text refreshes.
func (f *prForm) SetBody(s string) {
	f.data.Body = s
	f.buildForm()
}

// Reset rebuilds the form, clearing huh-internal state while preserving data.
func (f *prForm) Reset() { f.buildForm() }

// createPRFromForm creates a pull request from form data.
func (f *prForm) createPRFromForm() tea.Cmd {
	data := f.data
	workdir := f.workdir
	return func() tea.Msg {
		opts := review.CreatePROptions{
			Base:      firstSliceVal(data.Base),
			Head:      firstSliceVal(data.Head),
			Reviewers: data.Reviewers,
			Closes:    data.Closes,
			DependsOn: data.DependsOn,
			Labels:    data.Labels,
			Draft:     data.Draft,
		}
		result := review.CreatePR(gitmsg.ReadWorkspace(workdir), strings.TrimSpace(data.Subject), strings.TrimSpace(data.Body), opts)
		if !result.Success {
			return prCreatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prCreatedMsg{PR: result.Data}
	}
}

// editPRFromForm updates an existing pull request from form data.
func (f *prForm) editPRFromForm() tea.Cmd {
	data := f.data
	workdir := f.workdir
	prID := f.prID
	editBase, editHead := f.editBase, f.editHead
	return func() tea.Msg {
		subject := strings.TrimSpace(data.Subject)
		body := strings.TrimSpace(data.Body)
		base := firstSliceVal(data.Base)
		head := firstSliceVal(data.Head)
		reviewers := data.Reviewers
		closes := data.Closes
		dependsOn := data.DependsOn
		labels := data.Labels

		draft := data.Draft
		opts := review.EditPROptions{
			Subject:   &subject,
			Body:      &body,
			Reviewers: &reviewers,
			Closes:    &closes,
			DependsOn: &dependsOn,
			Labels:    &labels,
			Draft:     &draft,
		}
		// An unchanged branch keeps its stored reference, so the edit that adopts a fork pull request keeps the URL of its head.
		if base != editBase {
			opts.Base = &base
		}
		if head != editHead {
			opts.Head = &head
		}
		result := review.EditPR(gitmsg.ReadWorkspace(workdir), prID, opts)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// prFormView wraps the form for integration with the TUI host.
type prFormView struct {
	tuicore.FormViewBase
	workdir string
	loaded  bool
}

// newPRFormView creates a new pull request form view.
func newPRFormView(workdir string) *prFormView {
	return &prFormView{workdir: workdir}
}

// Activate loads form data asynchronously.
func (v *prFormView) Activate(state *tuicore.State) tea.Cmd {
	v.workdir = state.Workdir
	v.loaded = false
	v.DetachForm()
	return tea.Batch(loadPRFormData(state.Workdir), loadForkBranches(state.Workdir))
}

// Update handles messages.
func (v *prFormView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case prFormDataMsg:
		form := newPRForm(v.workdir, msg)
		v.AttachForm(form)
		v.loaded = true
		return form.Init()
	case prForkBranchesMsg:
		if form, ok := v.CurrentForm().(*prForm); ok {
			form.addForkBranches(msg.ForkBranches)
		}
		return nil
	}

	if !v.loaded {
		return nil
	}

	if m, ok := msg.(prCreatedMsg); ok && m.Err != nil {
		v.ClearSubmitting()
	}
	return v.UpdateForm(msg, func() tea.Cmd {
		if form, ok := v.CurrentForm().(*prForm); ok {
			return form.createPRFromForm()
		}
		return nil
	})
}

// Render renders the form view.
func (v *prFormView) Render(state *tuicore.State) string {
	if !v.loaded {
		wrapper := tuicore.NewViewWrapper(state)
		return wrapper.Render("Loading...", "")
	}
	return v.RenderForm(state)
}

// Title returns the view title.
func (v *prFormView) Title() string {
	return protocol.TypeGlyph("pull-request", "") + "  New Pull Request"
}

// prEditFormView wraps the form for editing an existing pull request.
type prEditFormView struct {
	tuicore.FormViewBase
	workdir string
	prID    string
	pr      *review.PullRequest
	loaded  bool
}

// newPREditFormView creates a new pull request edit form view.
func newPREditFormView(workdir string) *prEditFormView {
	return &prEditFormView{workdir: workdir}
}

// Activate loads the pull request and initializes the form.
func (v *prEditFormView) Activate(state *tuicore.State) tea.Cmd {
	v.workdir = state.Workdir
	v.prID = state.Router.Location().Param("prID")
	v.loaded = false
	v.DetachForm()
	return tea.Batch(v.loadPR(), loadForkBranches(v.workdir))
}

// loadPR fetches the pull request the form edits.
func (v *prEditFormView) loadPR() tea.Cmd {
	prID, workdir := v.prID, v.workdir
	return func() tea.Msg {
		result := review.GetPR(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prEditFormLoadedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		pr := result.Data
		return prEditFormLoadedMsg{PR: &pr}
	}
}

// prEditFormLoadedMsg signals that the pull request for editing has been loaded.
type prEditFormLoadedMsg struct {
	PR  *review.PullRequest
	Err error
}

// Update handles messages.
func (v *prEditFormView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case prEditFormLoadedMsg:
		if msg.Err != nil {
			state.SetMessage(msg.Err.Error(), tuicore.MessageTypeError)
			return func() tea.Msg {
				return tuicore.NavigateMsg{Action: tuicore.NavBack}
			}
		}
		v.pr = msg.PR
		return loadPRFormData(v.workdir)
	case prFormDataMsg:
		if v.pr == nil {
			return nil
		}
		form := newPREditForm(v.workdir, *v.pr, msg)
		v.AttachForm(form)
		v.loaded = true
		return form.Init()
	case prForkBranchesMsg:
		if form, ok := v.CurrentForm().(*prForm); ok {
			form.addForkBranches(msg.ForkBranches)
		}
		return nil
	}

	if !v.loaded {
		return nil
	}

	if m, ok := msg.(prUpdatedMsg); ok && m.Err != nil {
		v.ClearSubmitting()
	}
	return v.UpdateForm(msg, func() tea.Cmd {
		if form, ok := v.CurrentForm().(*prForm); ok {
			return form.editPRFromForm()
		}
		return nil
	})
}

// Render renders the edit form view.
func (v *prEditFormView) Render(state *tuicore.State) string {
	if !v.loaded {
		wrapper := tuicore.NewViewWrapper(state)
		footer := tuicore.FormFooter(true, nil)
		return wrapper.Render("Loading pull request...", footer)
	}
	return v.RenderForm(state)
}

// Title returns the view title.
func (v *prEditFormView) Title() string {
	if v.pr != nil {
		return fmt.Sprintf("%s  Edit: %s", protocol.TypeGlyph("pull-request", ""), v.pr.Subject)
	}
	return protocol.TypeGlyph("pull-request", "") + "  Edit Pull Request"
}

// branchFormValue returns the value that the edit form starts with for a base or head: the name of a relative branch reference, else the reference as it is.
func branchFormValue(ref string) string {
	parsed := protocol.ParseRef(ref)
	if parsed.Type == protocol.RefTypeBranch && parsed.Repository == "" {
		return parsed.Value
	}
	return ref
}

// firstSliceVal returns the first element of a slice or empty string.
func firstSliceVal(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// buildIssueOptions converts open issues to TagField options.
func buildIssueOptions(issues []pm.Issue) []tuicore.TagOption {
	opts := make([]tuicore.TagOption, 0, len(issues))
	for _, issue := range issues {
		opts = append(opts, tuicore.TagOption{Label: issue.Subject, Value: issue.ID})
	}
	return opts
}

// buildPROptions converts open PRs to TagField options, excluding the PR being edited.
func buildPROptions(prs []review.PullRequest, excludeID string) []tuicore.TagOption {
	opts := make([]tuicore.TagOption, 0, len(prs))
	for _, pr := range prs {
		if pr.ID == excludeID {
			continue
		}
		opts = append(opts, tuicore.TagOption{Label: pr.Subject, Value: pr.ID})
	}
	return opts
}

// buildBranchOptions converts local and fork branch names to TagField options.
func buildBranchOptions(branches []string, forkBranches map[protocol.RepoID][]string) []tuicore.TagOption {
	opts := make([]tuicore.TagOption, 0, len(branches))
	for _, b := range branches {
		opts = append(opts, tuicore.TagOption{Label: b, Value: b})
	}
	for forkURL, fbs := range forkBranches {
		for _, b := range fbs {
			ref := protocol.CreateRef(protocol.RefTypeBranch, b, forkURL, "")
			opts = append(opts, tuicore.TagOption{Label: ref, Value: ref})
		}
	}
	return opts
}

// formatBranchLabel formats a branch ref value for display in tag chips.
func formatBranchLabel(ref string) string {
	parsed := protocol.ParseRef(ref)
	if parsed.Type == protocol.RefTypeBranch && parsed.Repository == "" {
		return parsed.Value
	}
	return ref
}
