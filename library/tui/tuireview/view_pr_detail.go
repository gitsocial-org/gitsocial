// view_pr_detail.go - Single pull request detail view with threaded discussion
package tuireview

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// prDetailView displays a single pull request with reviews and discussion.
type prDetailView struct {
	workdir        string
	ws             gitmsg.Workspace // the value of the last load, for the fork registry
	cacheDir       string
	width          int
	height         int
	loaded         bool
	diffLoaded     bool
	pr             *review.PullRequest
	adoptable      bool // a registered fork's pull request to this repository, read once per load
	reviews        []review.Feedback
	comments       []social.Post
	diffStats      git.DiffStats
	commits        []git.Commit
	forgeSigned    map[string]string // the forge host of each commit that a forge signed, by its hash in commits, read by the diff load
	diffCtx        review.DiffContext
	showEmail      bool
	focusID        string
	reviewComments map[int][]social.Post
	stack          []review.StackEntry
	behindCount    int
	versionReviews []review.VersionAwareReview
	observation    *review.PRObservation
	headUnpushed   bool              // the head tip is not on the remote, read by the load
	fileContents   map[string]string // the file of each feedback at its side, by feedbackFileKey, read by the diff load
	trailerRefs    []cache.TrailerRef
	confirm        tuicore.ConfirmDialog
	choice         tuicore.ChoiceDialog
	sectionList    *tuicore.SectionList
	// reviewFlatMap maps sectionList flat index (within reviews section) to feedback/comment indices.
	// Each entry is [feedbackIdx, commentIdx] where commentIdx=-1 means the feedback itself.
	reviewFlatMap [][2]int
	showRaw       bool
	sourceIndex   int
	sourceTotal   int
}

// newPRDetailView creates a new PR detail view.
func newPRDetailView(workdir string) *prDetailView {
	return &prDetailView{
		workdir:     workdir,
		sectionList: tuicore.NewSectionList(),
	}
}

// SetSize sets the view dimensions.
func (v *prDetailView) SetSize(w, h int) {
	v.width = w
	v.height = h - 3
	v.sectionList.SetSize(w, h-3)
}

// Activate loads the pull request.
func (v *prDetailView) Activate(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	prID := state.Router.Location().Param("prID")
	v.focusID = state.Router.Location().Param("focusID")
	v.loaded = false
	v.confirm.Reset()
	v.choice.Reset()
	v.diffLoaded = false
	v.diffStats = git.DiffStats{}
	v.commits, v.forgeSigned = nil, nil
	v.diffCtx = review.DiffContext{}
	v.behindCount = 0
	v.versionReviews = nil
	v.showRaw = false
	v.sectionList.Reset()
	if state.DetailSource != nil {
		v.sourceIndex = state.DetailSource.Index
		v.sourceTotal = state.DetailSource.Total
		if state.DetailSource.SearchQuery != "" {
			v.sectionList.SetHighlightQuery(tuicore.ExtractSearchTerms(state.DetailSource.SearchQuery))
		}
	} else {
		v.sourceIndex = 0
		v.sourceTotal = 0
		v.sectionList.SetHighlightQuery("")
	}
	v.cacheDir = state.CacheDir
	return v.loadPR(prID)
}

// Refresh loads the pull request again and keeps the selected row and the scroll.
func (v *prDetailView) Refresh(state *tuicore.State) tea.Cmd {
	v.showEmail = state.ShowEmailOnCards
	return v.loadPR(state.Router.Location().Param("prID"))
}

// loadPR reads the pull request with its feedback, comments, stack and branch observation.
func (v *prDetailView) loadPR(prID string) tea.Cmd {
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		branch := review.ReviewBranch
		// Start GetUnpushedCommits in parallel with GetPR (only needs branch).
		// Result arrives on a channel so the wait below can time out: the
		// marker is cosmetic and must not stall the detail load behind a
		// slow git invocation (lock contention, slow FS).
		unpushedCh := make(chan map[string]struct{}, 1)
		go func() {
			unpushed, err := git.GetUnpushedCommits(workdir, branch)
			if err != nil {
				log.Debug("failed to get unpushed commits", "error", err)
			}
			unpushedCh <- unpushed
		}()
		res := review.GetPRDetail(ws, prID)
		if !res.Success {
			return prDetailLoadedMsg{}
		}
		pr := res.Data
		hash := protocol.RefHash(pr.ID)
		// Feedback + comments
		var (
			reviews        []review.Feedback
			reviewComments map[int][]social.Post
			prComments     []social.Post
		)
		reviewsRes := review.GetFeedbackForPR(ws, protocol.CommitKey{RepoURL: pr.Repository, Hash: hash})
		if reviewsRes.Success {
			reviews = reviewsRes.Data
		}
		reviewComments = map[int][]social.Post{}
		var mu sync.Mutex
		var wgComments sync.WaitGroup
		for i, r := range reviews {
			if r.Comments > 0 {
				wgComments.Add(1)
				go func(idx int, key protocol.CommitKey, id string) {
					defer wgComments.Done()
					res := review.GetCommentsByKey(key, id)
					if res.Success {
						mu.Lock()
						reviewComments[idx] = res.Data
						mu.Unlock()
					}
				}(i, protocol.CommitKey{RepoURL: r.Repository, Hash: protocol.RefHash(r.ID)}, r.ID)
			}
		}
		wgComments.Add(1)
		go func() {
			defer wgComments.Done()
			commentsRes := review.GetCommentsByKey(protocol.CommitKey{RepoURL: pr.Repository, Hash: hash}, pr.ID)
			if commentsRes.Success {
				mu.Lock()
				prComments = commentsRes.Data
				mu.Unlock()
			}
		}()
		wgComments.Wait()
		var unpushed map[string]struct{}
		select {
		case unpushed = <-unpushedCh:
		case <-time.After(5 * time.Second):
			log.Debug("unpushed-commits lookup timed out; rendering without unpushed marker")
		}
		if _, ok := unpushed[hash]; ok {
			pr.IsUnpushed = true
		}
		var stack []review.StackEntry
		if stackRes := review.GetStack(ws, prID); stackRes.Success {
			stack = stackRes.Data
		}
		// Branch observation: cache-only here so this hot path stays cheap
		// (one SQL lookup per side; no `git` invocations). The cache is
		// populated by the post-fetch hook in RefreshOpenPRBranches; if no
		// row exists yet, we render no marker and the user picks up the
		// state on their next `gitsocial fetch`.
		observation := review.PRObservationFromCache(pr)
		headUnpushed := observation != nil && observation.HeadExists && observation.HeadTip != "" && observation.HeadTip != pr.HeadTip && review.IsHeadUnpushed(ws, pr)
		trailerRefs, _ := cache.GetTrailerRefsTo(protocol.CommitKey{RepoURL: pr.Repository, Hash: hash}) // no rows on a read error, as before the links
		return prDetailLoadedMsg{ws: ws, pr: &pr, reviews: reviews, reviewComments: reviewComments, comments: prComments, stack: stack, observation: observation, headUnpushed: headUnpushed, trailerRefs: trailerRefs}
	}
}

// Update handles messages.
func (v *prDetailView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case prDetailLoadedMsg:
		v.loaded = true
		v.pr = msg.pr
		if msg.pr != nil {
			v.ws = msg.ws
		}
		v.adoptable = v.pr != nil && v.pr.Repository != v.ws.RepoURL && v.canMerge()
		v.reviews = msg.reviews
		for idx, comments := range msg.reviewComments {
			for i := range comments {
				if comments[i].Repository == v.ws.RepoURL {
					comments[i].Display.IsWorkspacePost = true
				}
			}
			msg.reviewComments[idx] = comments
		}
		v.reviewComments = msg.reviewComments
		for i := range msg.comments {
			if msg.comments[i].Repository == v.ws.RepoURL {
				msg.comments[i].Display.IsWorkspacePost = true
			}
		}
		v.comments = msg.comments
		v.stack = msg.stack
		v.observation, v.headUnpushed = msg.observation, msg.headUnpushed
		v.trailerRefs = msg.trailerRefs
		v.buildSections()
		if v.focusID != "" {
			v.focusToID()
			v.focusID = ""
		}
		if v.isLocalPR() {
			return v.loadDiff(msg.pr, msg.reviews)
		}
		return nil
	case prDetailDiffMsg:
		if v.pr == nil || v.pr.ID != msg.prID {
			return nil
		}
		v.diffLoaded = true
		v.diffStats = msg.diffStats
		v.commits, v.forgeSigned = msg.commits, msg.forgeSigned
		v.diffCtx, v.fileContents = msg.diffCtx, msg.fileContents
		v.behindCount = msg.behindCount
		v.versionReviews = msg.versionReviews
		v.buildSections()
		if msg.forkFetched {
			return refreshCacheSize(v.cacheDir)
		}
		return nil
	case suggestionAppliedMsg:
		return nil
	case tea.KeyPressMsg, tea.MouseMsg:
		if key, ok := msg.(tea.KeyPressMsg); ok {
			if handled, cmd := v.confirm.HandleKey(key.String()); handled {
				return cmd
			}
			if handled, cmd := v.choice.HandleKey(key.String()); handled {
				return cmd
			}
		}
		consumed, cmd := v.sectionList.Update(msg)
		if consumed {
			return cmd
		}
		if key, ok := msg.(tea.KeyPressMsg); ok {
			switch key.String() {
			case "left":
				return v.navigateSource(state, -1)
			case "right":
				return v.navigateSource(state, 1)
			case "]":
				return v.navigateStack(1)
			case "[":
				return v.navigateStack(-1)
			case "M":
				if v.pr != nil && v.pr.State == review.PRStateOpen && !v.pr.IsDraft && v.canMerge() {
					v.choice.Show("Merge strategy?", []tuicore.Choice{
						{Key: "f", Label: "ast-forward"},
						{Key: "s", Label: "quash"},
						{Key: "r", Label: "ebase"},
						{Key: "m", Label: "erge"},
					}, func(key string) tea.Cmd {
						strategies := map[string]review.MergeStrategy{
							"f": review.MergeStrategyFF,
							"s": review.MergeStrategySquash,
							"r": review.MergeStrategyRebase,
							"m": review.MergeStrategyMerge,
						}
						return v.doMerge(strategies[key])
					})
					return nil
				}
			case "C":
				if v.pr != nil && v.pr.State == review.PRStateOpen && v.canClose() {
					prompt := "Close this pull request?"
					if v.pr.Repository != v.ws.RepoURL {
						prompt = "Close this fork pull request? (recorded on your repo)"
					}
					v.confirm.Show(prompt, false, func() tea.Cmd { return v.doClose() })
					return nil
				}
			case "A":
				if v.pr != nil && v.adoptable {
					v.confirm.Show("Adopt this pull request from "+protocol.GetDisplayName(string(v.pr.Repository))+"?", false, v.doAdopt)
					return nil
				}
			case "h":
				if v.pr != nil && (v.pr.IsEdited || v.pr.HasProposedEdits) {
					prID := v.pr.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReviewPRHistory(prID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "e":
				if v.pr != nil {
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReviewEditPR(v.pr.ID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "r":
				if v.pr != nil && v.pr.State == review.PRStateOpen {
					return v.navigateToFeedback("")
				}
			case "c":
				if v.pr != nil {
					prID := v.pr.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocSocialPostForm("comment", prID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "d":
				if v.pr != nil {
					prID := v.pr.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReviewDiff(prID),
							Action:   tuicore.NavPush,
						}
					}
				}
			case "a":
				// Less-frequent PR actions (draft, sync, update tips, stack ops,
				// retract) live behind one menu to keep the footer uncluttered.
				choices := v.buildActionChoices()
				if len(choices) == 0 {
					return nil
				}
				v.choice.Show("Action?", choices, v.runAction)
				return func() tea.Msg { return nil }
			case "s":
				return v.applySuggestion()
			}
		}
	}
	if v.sectionList.IsInputActive() {
		return v.sectionList.UpdateSearchInput(msg)
	}
	return nil
}

// navigateSource navigates to adjacent items in the source list.
func (v *prDetailView) navigateSource(state *tuicore.State, offset int) tea.Cmd {
	if state.DetailSource == nil {
		return nil
	}
	return func() tea.Msg {
		return tuicore.SourceNavigateMsg{Offset: offset, MakeLocation: tuicore.LocReviewPRDetail}
	}
}

// navigateStack navigates to an adjacent PR in the current stack.
func (v *prDetailView) navigateStack(offset int) tea.Cmd {
	if v.pr == nil || len(v.stack) < 2 {
		return nil
	}
	currentIdx := -1
	for i, entry := range v.stack {
		if entry.PullRequest.ID == v.pr.ID {
			currentIdx = i
			break
		}
	}
	if currentIdx < 0 {
		return nil
	}
	targetIdx := currentIdx + offset
	if targetIdx < 0 || targetIdx >= len(v.stack) {
		return nil
	}
	targetID := v.stack[targetIdx].PullRequest.ID
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReviewPRDetail(targetID),
			Action:   tuicore.NavReplace,
		}
	}
}

// SectionList returns the section list the view renders, for the anchor order test.
func (v *prDetailView) SectionList() *tuicore.SectionList {
	return v.sectionList
}

// IsInputActive returns true when confirmation or search input is active.
func (v *prDetailView) IsInputActive() bool {
	return v.confirm.IsActive() || v.choice.IsActive() || v.sectionList.IsInputActive()
}

// applySuggestion applies the suggestion at the current selection.
func (v *prDetailView) applySuggestion() tea.Cmd {
	fi, ci := v.resolveCurrentReview()
	if fi < 0 || ci != -1 {
		return nil
	}
	r := v.reviews[fi]
	if !r.Suggestion {
		return nil
	}
	workdir := v.workdir
	return func() tea.Msg {
		res := review.ApplySuggestion(gitmsg.ReadWorkspace(workdir), r)
		if !res.Success {
			return suggestionAppliedMsg{Err: fmt.Errorf("%s", res.Error.Text())}
		}
		return suggestionAppliedMsg{File: res.Data}
	}
}

// resolveCurrentReview returns the feedback index and comment index for the current selection.
// Returns (-1, -1) if not in reviews section.
func (v *prDetailView) resolveCurrentReview() (feedbackIdx, commentIdx int) {
	sec, idx := v.sectionList.SectionAndIndex()
	// Find the reviews section index
	reviewSec := -1
	secIdx := 0
	if v.pr != nil {
		secIdx++ // PR detail
	}
	if len(v.stack) > 0 {
		if secIdx == sec {
			return -1, -1
		}
		secIdx++
	}
	if len(v.commits) > 0 {
		if secIdx == sec {
			return -1, -1
		}
		secIdx++
	}
	if len(v.reviews) > 0 {
		reviewSec = secIdx
	}
	if sec != reviewSec || reviewSec < 0 {
		return -1, -1
	}
	if idx < 0 || idx >= len(v.reviewFlatMap) {
		return -1, -1
	}
	entry := v.reviewFlatMap[idx]
	return entry[0], entry[1]
}

// focusToID selects the comment, review or review comment named by focusID.
func (v *prDetailView) focusToID() {
	// Try comments first
	for i, c := range v.comments {
		if c.ID == v.focusID {
			// Comments offset: 1 (PR) + stack + commits + reviewItems + i
			offset := 1 + len(v.stack) + len(v.commits) + len(v.reviewFlatMap) + i
			v.sectionList.SetSelected(offset)
			return
		}
	}
	// Try reviews
	for i, r := range v.reviews {
		if r.ID == v.focusID {
			offset := 1 + len(v.stack) + len(v.commits)
			for j, entry := range v.reviewFlatMap {
				if entry[0] == i && entry[1] == -1 {
					v.sectionList.SetSelected(offset + j)
					return
				}
			}
		}
	}
	// Try review comments
	for i, comments := range v.reviewComments {
		for j, c := range comments {
			if c.ID == v.focusID {
				offset := 1 + len(v.stack) + len(v.commits)
				for k, entry := range v.reviewFlatMap {
					if entry[0] == i && entry[1] == j {
						v.sectionList.SetSelected(offset + k)
						return
					}
				}
			}
		}
	}
}

// loadDiff kicks off phase 2: resolve diff context, stats, commits and the file of each feedback in the background.
func (v *prDetailView) loadDiff(pr *review.PullRequest, reviews []review.Feedback) tea.Cmd {
	if pr == nil {
		return nil
	}
	workdir, cacheDir, prID := v.workdir, v.cacheDir, pr.ID
	prCopy := *pr
	headRepo, _ := resolve.BranchTarget(pr.Head, pr.Repository)
	headRepo = cmp.Or(headRepo, v.ws.RepoURL)
	return func() tea.Msg {
		diffCtx := review.ResolvePRDiff(gitmsg.ReadWorkspace(workdir), cacheDir, &prCopy, "")
		var diffStats git.DiffStats
		var commits []git.Commit
		var behindCount int
		var versionReviews []review.VersionAwareReview
		var wg sync.WaitGroup
		if diffCtx.Base != "" && diffCtx.Head != "" {
			wg.Add(3)
			go func() {
				defer wg.Done()
				var err error
				diffStats, err = git.GetDiffStats(diffCtx.DiffDir, diffCtx.Base, diffCtx.Head)
				if err != nil {
					log.Debug("failed to get diff stats", "error", err)
				}
			}()
			go func() {
				defer wg.Done()
				var err error
				commits, err = git.GetCommitRange(diffCtx.DiffDir, diffCtx.Base, diffCtx.Head)
				if err != nil {
					log.Debug("failed to get commit range", "error", err)
				}
			}()
			go func() {
				defer wg.Done()
				if prCopy.State != review.PRStateOpen || diffCtx.LiveBase == "" {
					return
				}
				var err error
				behindCount, err = git.GetBehindCount(diffCtx.DiffDir, diffCtx.LiveBase, diffCtx.Head)
				if err != nil {
					log.Debug("failed to get behind count", "error", err)
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := review.GetVersionAwareReviews(gitmsg.ReadWorkspace(workdir), prID)
			if res.Success {
				versionReviews = res.Data
			}
		}()
		wg.Wait()
		forgeSigned := commitsForgeSigned(headRepo, commits)
		fileContents := map[string]string{}
		for _, r := range reviews {
			ref, _ := feedbackSide(r, diffCtx)
			key := feedbackFileKey(ref, r.File)
			if _, ok := fileContents[key]; ok || r.IsRetracted || r.File == "" || ref == "" {
				continue
			}
			if content, err := git.GetFileContent(diffCtx.DiffDir, ref, r.File); err == nil {
				fileContents[key] = content
			}
		}
		return prDetailDiffMsg{prID: prID, diffStats: diffStats, commits: commits, forgeSigned: forgeSigned, diffCtx: diffCtx, fileContents: fileContents, forkFetched: diffCtx.DiffDir != workdir, behindCount: behindCount, versionReviews: versionReviews}
	}
}

// commitsForgeSigned returns the forge host of each commit of the head repository that a forge signed, by its hash of the commit range, with one read.
func commitsForgeSigned(headRepo protocol.RepoID, commits []git.Commit) map[string]string {
	if headRepo == "" {
		return nil
	}
	hashes := make([]string, 0, len(commits))
	byCacheHash := map[string]string{}
	for _, c := range commits {
		if short, err := protocol.NormalizeHash(c.Hash); err == nil {
			hashes, byCacheHash[short] = append(hashes, short), c.Hash
		}
	}
	if len(hashes) == 0 {
		return nil
	}
	hosts, err := identity.ForgeSignedCommits(headRepo, hashes)
	if err != nil {
		log.Warn("read the commits that a forge signed", "repo", headRepo, "error", err)
	}
	out := make(map[string]string, len(hosts))
	for short, host := range hosts {
		out[byCacheHash[short]] = host
	}
	return out
}

// buildSections lays the view out as the PR card, then the stack, commits, reviews and comments.
func (v *prDetailView) buildSections() {
	var sections []tuicore.Section
	v.reviewFlatMap = nil
	// Hero section (no label) — the PR card
	pr := v.pr
	if pr == nil {
		v.sectionList.SetSections(nil)
		return
	}
	sections = append(sections, tuicore.Section{
		Items: []tuicore.SectionItem{{
			Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
				lines := renderPRCard(pr, width, selected, searchQuery, anchors, prCardOptions{
					showRaw:        v.showRaw,
					showEmail:      v.showEmail,
					userEmail:      v.ws.Email,
					workspaceURL:   v.ws.RepoURL,
					behindCount:    v.behindCount,
					trailerRefs:    v.trailerRefs,
					tipStaleMarker: v.tipStaleMarker,
					filesRow: func() string {
						styles := tuicore.RowStylesWithWidths(14, 0)
						switch {
						case !v.diffLoaded && !v.isLocalPR():
							return tuicore.Dim.Render("Press [d] to view diff")
						case !v.diffLoaded:
							return tuicore.Dim.Render("Loading...")
						case v.diffCtx.Error != "":
							return tuicore.Dim.Render(v.diffCtx.Error)
						case v.diffStats.Files > 0:
							return styles.Value.Render(fmt.Sprintf("%d changed  %s  [d]", v.diffStats.Files, tuicore.RenderDiffStatsBadge(v.diffStats.Added, v.diffStats.Removed)))
						case v.diffCtx.Base != "" && v.diffCtx.Head != "":
							return tuicore.Dim.Render("0 files changed")
						}
						return ""
					},
				})
				if pr.HasProposedEdits {
					banner := "✎  Proposed edits from another repo (press h to review)"
					if pr.Repository != v.ws.RepoURL {
						banner = "✎  Proposed edits not yet accepted by the owner (press h to view)"
					}
					lines = append([]string{
						tuicore.Warning.Render(banner),
						"",
					}, lines...)
				}
				return lines
			},
			SearchText: func() string { return pr.Subject + " " + pr.Body },
			// Links lists the anchors of renderPRCard in the order they are marked.
			Links: func() []tuicore.CardLink {
				links := tuicore.MentionLinks(pr.Subject)
				if pr.Origin != nil && pr.Origin.URL != "" {
					links = append(links, tuicore.CardLink{Label: "Source", Location: tuicore.Location{Path: pr.Origin.URL}})
				}
				if pr.Adopts != "" {
					links = append(links, tuicore.CardLink{Label: "Adopted from", Location: tuicore.LocReviewPRDetail(pr.Adopts)})
				}
				links = append(links, authorLinks(pr)...)
				if loc := branchRefLocation(pr.Base, pr.Repository); loc != nil {
					links = append(links, tuicore.CardLink{Label: review.BranchLabel(pr.Base, pr.Repository), Location: *loc})
				}
				if pr.Base != "" && pr.BaseTip != "" {
					links = append(links, tuicore.CardLink{Label: "#" + pr.BaseTip, Location: tipLocation(pr.Base, pr.BaseTip, pr.Repository)})
				}
				if loc := branchRefLocation(pr.Head, pr.Repository); loc != nil {
					links = append(links, tuicore.CardLink{Label: review.BranchLabel(pr.Head, pr.Repository), Location: *loc})
				}
				if pr.Head != "" && pr.HeadTip != "" {
					links = append(links, tuicore.CardLink{Label: "#" + pr.HeadTip, Location: tipLocation(pr.Head, pr.HeadTip, pr.Repository)})
				}
				for _, ref := range pr.DependsOn {
					links = append(links, tuicore.CardLink{Label: protocol.FormatShortRef(ref, v.ws.RepoURL), Location: dependencyLocation(ref, pr.Repository)})
				}
				for _, r := range pr.Reviewers {
					links = append(links, tuicore.CardLink{Label: r, Location: tuicore.LocFacet("reviewer", r)})
				}
				for _, l := range pr.Labels {
					links = append(links, tuicore.CardLink{Label: l, Location: tuicore.LocFacet("label", l)})
				}
				for _, ref := range pr.Closes {
					fullRef := protocol.NormalizeRefWithContext(ref, pr.Repository, "")
					links = append(links, tuicore.CardLink{
						Label:    protocol.FormatShortRef(ref, v.ws.RepoURL),
						Location: tuicore.LocPMIssueDetail(fullRef),
					})
				}
				links = append(links, tuicore.TrailerRefLinks(v.trailerRefs)...)
				links = append(links, tuicore.ExtractContentLinks(pr.Body, pr.Repository, "")...)
				return links
			},
		}},
	})
	// Stack section
	if len(v.stack) > 0 {
		label := fmt.Sprintf(" Stack (%d)", len(v.stack))
		items := make([]tuicore.SectionItem, 0, len(v.stack))
		for _, entry := range v.stack {
			items = append(items, tuicore.SectionItem{
				Key: entry.PullRequest.ID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					return v.renderStackRow(entry, width, selected, searchQuery, anchors)
				},
				SearchText: func() string { return entry.PullRequest.Subject },
				Links: func() []tuicore.CardLink {
					return branchPairLinks(entry.PullRequest.Base, entry.PullRequest.Head, entry.PullRequest.Repository)
				},
				OnActivate: func() tea.Cmd {
					targetID := entry.PullRequest.ID
					if pr != nil && targetID == pr.ID {
						return nil
					}
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReviewPRDetail(targetID),
							Action:   tuicore.NavReplace,
						}
					}
				},
			})
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	// Commits section
	if len(v.commits) > 0 {
		label := fmt.Sprintf(" Commits (%d)", len(v.commits))
		items := make([]tuicore.SectionItem, 0, len(v.commits))
		for _, c := range v.commits {
			items = append(items, tuicore.SectionItem{
				Key: c.Hash,
				Render: func(width int, selected bool, searchQuery string, _ *tuicore.AnchorCollector) []string {
					return v.renderCommitRow(c, width, selected, searchQuery)
				},
				SearchText: func() string {
					return strings.SplitN(strings.TrimSpace(c.Message), "\n", 2)[0]
				},
				OnActivate: func() tea.Cmd {
					prID := pr.ID
					hash := c.Hash
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocReviewDiffCommit(prID, hash),
							Action:   tuicore.NavPush,
						}
					}
				},
			})
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	// Reviews section (flattened: feedback + their comments interleaved)
	if len(v.reviews) > 0 {
		label := fmt.Sprintf(" Reviews (%d)", len(v.reviews))
		var items []tuicore.SectionItem
		versionReviewMap := map[string]*review.VersionAwareReview{}
		for i := range v.versionReviews {
			vr := &v.versionReviews[i]
			versionReviewMap[resolve.PersonKey(vr.ReviewerEmail)] = vr
		}
		for i, r := range v.reviews {
			ri := i
			isLastReview := i == len(v.reviews)-1
			var vr *review.VersionAwareReview
			if r.Author.Email != "" {
				vr = versionReviewMap[resolve.PersonKey(r.Author.Email)]
			}
			v.reviewFlatMap = append(v.reviewFlatMap, [2]int{i, -1})
			items = append(items, tuicore.SectionItem{
				Key: r.ID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					lines := v.renderReviewRow(r, width, selected, searchQuery, anchors, vr)
					if comments, ok := v.reviewComments[ri]; !ok || len(comments) == 0 {
						if !isLastReview {
							lines = append(lines, "", tuicore.RenderItemSeparator(width, 0), "")
						}
					}
					return lines
				},
				SearchText: func() string { return r.Content },
				Links: func() []tuicore.CardLink {
					isWorkspace := r.Repository == v.ws.RepoURL
					card := feedbackToCard(r, v.ws.Email, isWorkspace, v.showEmail, feedbackCodeLocation(r, v.pr))
					return card.AllLinks()
				},
				OnActivate: func() tea.Cmd {
					id := r.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocDetail(id),
							Action:   tuicore.NavPush,
						}
					}
				},
			})
			if comments, ok := v.reviewComments[i]; ok {
				for j, comment := range comments {
					isLastComment := j == len(comments)-1
					v.reviewFlatMap = append(v.reviewFlatMap, [2]int{i, j})
					items = append(items, tuicore.SectionItem{
						Key: comment.ID,
						Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
							lines := tuisocial.RenderCommentCard(comment, width, selected, searchQuery, v.ws.Email, v.showEmail, anchors)
							if isLastComment && !isLastReview {
								lines = append(lines, "", tuicore.RenderItemSeparator(width, 0), "")
							} else if !isLastComment {
								lines = append(lines, "", tuicore.RenderItemSeparator(width, comment.Depth), "")
							}
							return lines
						},
						SearchText: func() string { return comment.Content },
						Links: func() []tuicore.CardLink {
							card := tuisocial.PostToCardWithOptions(comment, nil, tuisocial.PostToCardOptions{SkipNested: true, UserEmail: v.ws.Email, ShowEmail: v.showEmail})
							return card.AllLinks()
						},
						OnActivate: func() tea.Cmd {
							id := comment.ID
							return func() tea.Msg {
								return tuicore.NavigateMsg{
									Location: tuicore.LocDetail(id),
									Action:   tuicore.NavPush,
								}
							}
						},
					})
				}
			}
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	// Comments section
	if len(v.comments) > 0 {
		label := fmt.Sprintf(" Comments (%d)", len(v.comments))
		items := make([]tuicore.SectionItem, 0, len(v.comments))
		for i, comment := range v.comments {
			isLast := i == len(v.comments)-1
			nextDepth := 0
			if !isLast {
				nextDepth = v.comments[i+1].Depth
			}
			items = append(items, tuicore.SectionItem{
				Key: comment.ID,
				Render: func(width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
					lines := tuisocial.RenderCommentCard(comment, width, selected, searchQuery, v.ws.Email, v.showEmail, anchors)
					if !isLast {
						lines = append(lines, "", tuicore.RenderItemSeparator(width, nextDepth), "")
					}
					return lines
				},
				SearchText: func() string { return comment.Content },
				Links: func() []tuicore.CardLink {
					card := tuisocial.PostToCardWithOptions(comment, nil, tuisocial.PostToCardOptions{SkipNested: true, UserEmail: v.ws.Email, ShowEmail: v.showEmail})
					return card.AllLinks()
				},
				OnActivate: func() tea.Cmd {
					id := comment.ID
					return func() tea.Msg {
						return tuicore.NavigateMsg{
							Location: tuicore.LocDetail(id),
							Action:   tuicore.NavPush,
						}
					}
				},
			})
		}
		sections = append(sections, tuicore.Section{Label: label, Items: items})
	}
	v.sectionList.ReplaceSections(sections)
}

// navigateToFeedback opens the feedback form for this pull request in the given review state.
func (v *prDetailView) navigateToFeedback(state string) tea.Cmd {
	prID := v.pr.ID
	return func() tea.Msg {
		return tuicore.NavigateMsg{
			Location: tuicore.LocReviewFeedback(prID, state),
			Action:   tuicore.NavPush,
		}
	}
}

// doMerge merges the pull request with the chosen strategy and publishes the merged base.
func (v *prDetailView) doMerge(strategy review.MergeStrategy) tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		result := review.MergePR(ws, prID, strategy)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		// Publish the merged base so origin's code agrees with the merged
		// state on gitmsg/review. Failure is a warning: the merge succeeded.
		if err := review.PushMergedBase(ws, result.Data); err != nil {
			return prUpdatedMsg{PR: result.Data, Warn: fmt.Sprintf("base push failed, push it manually: %s", err)}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// doSync brings the head branch up to date with its base by rebase or merge.
func (v *prDetailView) doSync(strategy string) tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.SyncPRBranch(gitmsg.ReadWorkspace(workdir), prID, strategy)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// doClose closes the pull request without merging it.
func (v *prDetailView) doClose() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.ClosePR(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// doAdopt adopts a registered fork's pull request; the update handler opens the workspace copy.
func (v *prDetailView) doAdopt() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.AdoptPR(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data, Adopted: true}
	}
}

// doMarkReady takes the pull request out of draft.
func (v *prDetailView) doMarkReady() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.MarkReady(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// doConvertToDraft puts the pull request back into draft.
func (v *prDetailView) doConvertToDraft() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.ConvertToDraft(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// doUpdateTips records the current base and head tips on the pull request.
func (v *prDetailView) doUpdateTips() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.UpdatePRTips(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prUpdatedMsg{Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prUpdatedMsg{PR: result.Data}
	}
}

// doRebaseStack rebases every open dependent above this PR onto its base.
func (v *prDetailView) doRebaseStack() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.RebaseStack(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prStackUpdatedMsg{PRID: prID, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prStackUpdatedMsg{PRID: prID, Action: "Rebased", Count: len(result.Data)}
	}
}

// doSyncStack refreshes the stored base-tip/head-tip for every open PR in the stack.
func (v *prDetailView) doSyncStack() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.SyncStackTips(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prStackUpdatedMsg{PRID: prID, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prStackUpdatedMsg{PRID: prID, Action: "Synced tips for", Count: len(result.Data)}
	}
}

// tipStaleMarker returns a `⚠ ...` suffix when the cached observation for the
// given side ("head" or "base") differs from the PR's stored tip, or when the
// branch is gone on origin. Empty when in sync or no observation is available.
func (v *prDetailView) tipStaleMarker(side, storedTip string) string {
	if v.observation == nil {
		return ""
	}
	if v.pr == nil || v.pr.State != review.PRStateOpen {
		return ""
	}
	var exists bool
	var observedTip string
	switch side {
	case "head":
		exists, observedTip = v.observation.HeadExists, v.observation.HeadTip
	case "base":
		exists, observedTip = v.observation.BaseExists, v.observation.BaseTip
	default:
		return ""
	}
	if !exists {
		return "  " + tuicore.Warning.Render("⚠ deleted on origin")
	}
	if observedTip == "" || observedTip == storedTip {
		return ""
	}
	if side == "head" && v.headUnpushed {
		repoURL, branch := resolve.BranchTarget(v.pr.Head, v.pr.Repository)
		if repoURL == v.ws.RepoURL {
			return "  " + tuicore.Warning.Render("⚠ tip not on remote — push "+branch)
		}
		return "  " + tuicore.Warning.Render("⚠ author hasn't pushed head")
	}
	hint := ""
	if slices.ContainsFunc(v.buildActionChoices(), func(c tuicore.Choice) bool { return c.Key == "u" }) {
		hint = " (press a, then u)"
	}
	return "  " + tuicore.Warning.Render("⚠ updated to #"+observedTip+hint)
}

// doRetract withdraws the pull request.
func (v *prDetailView) doRetract() tea.Cmd {
	prID := v.pr.ID
	workdir := v.workdir
	return func() tea.Msg {
		result := review.RetractPR(gitmsg.ReadWorkspace(workdir), prID)
		if !result.Success {
			return prRetractedMsg{ID: prID, Err: fmt.Errorf("%s", result.Error.Text())}
		}
		return prRetractedMsg{ID: prID}
	}
}

// buildActionChoices lists the less-frequent PR actions available for the
// current PR, used to populate the "a" actions menu and to gate its footer hint.
func (v *prDetailView) buildActionChoices() []tuicore.Choice {
	if v.pr == nil {
		return nil
	}
	open := v.pr.State == review.PRStateOpen
	// Author-side maintenance acts on the PR's head branch, which lives in the
	// PR's own repo — so these are gated on ownPR (the PR is mine), not on
	// targetsWorkspace (the base is mine). A base owner reviewing a fork PR only
	// merges/closes it; the fork author syncs and retracts from their workspace.
	ownPR := v.pr.Repository == v.ws.RepoURL
	var choices []tuicore.Choice
	if open && ownPR {
		// Readiness (draft/mark-ready) is the author's to set.
		if v.pr.IsDraft {
			choices = append(choices, tuicore.Choice{Key: "d", Label: "mark ready"})
		} else {
			choices = append(choices, tuicore.Choice{Key: "d", Label: "convert to draft"})
		}
		choices = append(choices, tuicore.Choice{Key: "s", Label: "sync branch"})
		choices = append(choices, tuicore.Choice{Key: "u", Label: "update tips"})
		if len(v.stack) > 1 {
			choices = append(choices, tuicore.Choice{Key: "t", Label: "stack ops"})
		}
	}
	if ownPR {
		// Retract withdraws your own proposal. A base owner declines a fork PR
		// with Close, not Retract.
		choices = append(choices, tuicore.Choice{Key: "x", Label: "retract"})
	}
	return choices
}

// runAction dispatches a selection from the actions menu, opening a strategy
// sub-menu or confirmation where the action needs one.
func (v *prDetailView) runAction(key string) tea.Cmd {
	switch key {
	case "d":
		if v.pr.IsDraft {
			return v.doMarkReady()
		}
		return v.doConvertToDraft()
	case "s":
		return v.showSyncChoice()
	case "u":
		return v.doUpdateTips()
	case "t":
		return v.showStackChoice()
	case "x":
		v.confirm.Show("Retract this pull request?", false, func() tea.Cmd { return v.doRetract() })
		return nil
	}
	return nil
}

// showSyncChoice opens the rebase/merge strategy picker for syncing the head.
func (v *prDetailView) showSyncChoice() tea.Cmd {
	prompt := "Sync branch?"
	if v.behindCount > 0 {
		baseName := review.BranchLabel(v.pr.Base, v.pr.Repository)
		prompt = fmt.Sprintf("%d commits behind %s. Sync?", v.behindCount, baseName)
	}
	v.choice.Show(prompt, []tuicore.Choice{
		{Key: "r", Label: "ebase"},
		{Key: "m", Label: "erge"},
	}, func(key string) tea.Cmd {
		strategies := map[string]string{"r": "rebase", "m": "merge"}
		return v.doSync(strategies[key])
	})
	return nil
}

// showStackChoice opens the stack-operation picker.
func (v *prDetailView) showStackChoice() tea.Cmd {
	v.choice.Show("Stack operation?", []tuicore.Choice{
		{Key: "r", Label: "ebase stack"},
		{Key: "s", Label: "ync tips"},
	}, func(key string) tea.Cmd {
		switch key {
		case "r":
			return v.doRebaseStack()
		case "s":
			return v.doSyncStack()
		}
		return nil
	})
	return nil
}

// Render renders the view.
func (v *prDetailView) Render(state *tuicore.State) string {
	if v.pr != nil && v.pr.IsRetracted {
		state.BorderVariant = "warning"
	}
	wrapper := tuicore.NewViewWrapper(state)
	var content string
	if !v.loaded {
		content = tuicore.Dim.Render("  Loading pull request...")
	} else if v.pr == nil {
		content = tuicore.Dim.Render("  Pull request not found")
	} else {
		content = v.sectionList.View()
	}
	var footer string
	if v.sectionList.IsSearchActive() {
		footer = v.sectionList.SearchFooter(wrapper.ContentWidth())
	} else if v.confirm.IsActive() {
		footer = v.confirm.Render()
	} else if v.choice.IsActive() {
		footer = v.choice.Render()
	} else {
		exclude := map[string]bool{}
		if v.pr != nil && v.pr.State != review.PRStateOpen {
			exclude["r"] = true
			exclude["M"] = true
			exclude["C"] = true
		}
		if v.pr != nil && !v.canMerge() {
			exclude["M"] = true
		}
		if v.pr != nil && !v.canClose() {
			exclude["C"] = true
		}
		if v.pr != nil && v.pr.IsDraft {
			exclude["M"] = true
		}
		if v.pr != nil && !v.pr.IsEdited && !v.pr.HasProposedEdits {
			exclude["h"] = true
		}
		if len(v.buildActionChoices()) == 0 {
			exclude["a"] = true
		}
		// M (merge) is bound to a letter reserved for a global sidebar shortcut,
		// so force-show it here when available — it is otherwise invisible despite
		// being the primary action for accepting a PR. A (adopt) is force-shown the same way.
		include := map[string]bool{"M": true}
		if v.adoptable {
			include["A"] = true
		}
		footer = tuicore.RenderFooterWithPosition(state.Registry, tuicore.ReviewPRDetail, v.sourceIndex+1, v.sourceTotal, exclude, include)
	}
	return wrapper.Render(content, footer)
}

// prCardOptions carries view state (show-raw/show-email, user/workspace context,
// live behind/tip-stale/files inputs) plus version-mode settings into the shared
// PR hero-card renderer. In version mode tipStaleMarker and filesRow are nil and
// behindCount is zero, so those live rows are suppressed.
type prCardOptions struct {
	showRaw        bool
	showEmail      bool
	userEmail      string
	workspaceURL   protocol.RepoID
	behindCount    int
	trailerRefs    []cache.TrailerRef // the commits that cite the pull request; none in version mode
	tipStaleMarker func(side, storedTip string) string
	filesRow       func() string
	version        bool      // render as a historical version (banner + version rules)
	versionAuthor  string    // version banner author display
	versionTime    time.Time // version banner timestamp
}

// renderPRCard renders the PR hero card shared by the detail view and the version
// picker. In version mode it shows an edit banner and suppresses current-canonical
// chrome (origin rows, tip-stale markers, Behind/Files rows, "Referenced by").
func renderPRCard(pr *review.PullRequest, width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector, opts prCardOptions) []string {
	var lines []string
	selectionBar := " "
	if selected {
		selectionBar = tuicore.Title.Render("▏")
	}
	if opts.version {
		lines = append(lines, tuicore.RenderVersionBanner(selectionBar, opts.versionAuthor, opts.versionTime, pr.IsRetracted)...)
	}
	title := tuicore.MarkMentions(pr.Subject, tuicore.Bold, searchQuery, anchors)
	lines = append(lines, selectionBar+title)
	lines = append(lines, selectionBar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	styles := tuicore.RowStylesWithWidths(14, 0)
	stateStr := string(pr.State)
	switch pr.State {
	case review.PRStateOpen:
		if pr.IsDraft {
			stateStr = tuicore.Dim.Render("draft")
		} else {
			stateStr = tuicore.Title.Render("open")
		}
	case review.PRStateMerged:
		stateStr = tuicore.Dim.Render("merged")
	case review.PRStateClosed:
		stateStr = tuicore.Dim.Render("closed")
	}
	lines = append(lines, selectionBar+styles.Label.Render("State")+stateStr)
	if !opts.version {
		lines = append(lines, tuicore.RenderOriginRows(pr.Origin, styles, selectionBar, anchors, opts.showEmail)...)
		if pr.Adopts != "" {
			adopted := protocol.ParseRef(pr.Adopts)
			lines = append(lines, selectionBar+styles.Label.Render("Adopted from")+anchors.MarkLink(string(adopted.Repository), protocol.CommitURL(string(adopted.Repository), adopted.Value), tuicore.LocReviewPRDetail(pr.Adopts)))
		}
	}
	lines = append(lines, selectionBar+styles.Label.Render("Author")+authorRow(pr.Author, pr.Timestamp, opts, styles, anchors))
	if pr.MergedBy != nil {
		lines = append(lines, selectionBar+styles.Label.Render("Merged by")+authorRow(*pr.MergedBy, pr.MergedAt, opts, styles, anchors))
	}
	if pr.ClosedBy != nil {
		lines = append(lines, selectionBar+styles.Label.Render("Closed by")+authorRow(*pr.ClosedBy, pr.ClosedAt, opts, styles, anchors))
	}
	if pr.Base != "" {
		display := review.BranchLabel(pr.Base, pr.Repository)
		baseRepo, baseBranch := resolve.BranchTarget(pr.Base, pr.Repository)
		branchURL := protocol.BranchURL(string(baseRepo), baseBranch)
		var baseText string
		if loc := branchRefLocation(pr.Base, pr.Repository); loc != nil {
			baseText = anchors.MarkLink(display, branchURL, *loc)
		} else if branchURL != "" {
			baseText = tuicore.Hyperlink(branchURL, display)
		} else {
			baseText = styles.Value.Render(display)
		}
		if pr.BaseTip != "" {
			baseText += tuicore.Dim.Render(" · ") + anchors.Mark(tuicore.Dim.Render("#"+pr.BaseTip), tipLocation(pr.Base, pr.BaseTip, pr.Repository))
		}
		if opts.tipStaleMarker != nil {
			if marker := opts.tipStaleMarker("base", pr.BaseTip); marker != "" {
				baseText += marker
			}
		}
		lines = append(lines, selectionBar+styles.Label.Render("Base")+baseText)
	}
	if pr.Head != "" {
		display := review.BranchLabel(pr.Head, pr.Repository)
		headRepo, headBranch := resolve.BranchTarget(pr.Head, pr.Repository)
		branchURL := protocol.BranchURL(string(headRepo), headBranch)
		var headText string
		if loc := branchRefLocation(pr.Head, pr.Repository); loc != nil {
			headText = anchors.MarkLink(display, branchURL, *loc)
		} else if branchURL != "" {
			headText = tuicore.Hyperlink(branchURL, display)
		} else {
			headText = styles.Value.Render(display)
		}
		if pr.HeadTip != "" {
			headText += tuicore.Dim.Render(" · ") + anchors.Mark(tuicore.Dim.Render("#"+pr.HeadTip), tipLocation(pr.Head, pr.HeadTip, pr.Repository))
		}
		if opts.tipStaleMarker != nil {
			if marker := opts.tipStaleMarker("head", pr.HeadTip); marker != "" {
				headText += marker
			}
		}
		lines = append(lines, selectionBar+styles.Label.Render("Head")+headText)
	}
	if opts.behindCount > 0 && pr.Base != "" {
		baseName := review.BranchLabel(pr.Base, pr.Repository)
		lines = append(lines, selectionBar+styles.Label.Render("Behind")+tuicore.Dim.Render(
			fmt.Sprintf("%d commits behind %s", opts.behindCount, baseName)))
	}
	for i, ref := range pr.DependsOn {
		rowLabel := "Depends on"
		if i > 0 {
			rowLabel = ""
		}
		short := protocol.FormatShortRef(ref, opts.workspaceURL)
		lines = append(lines, selectionBar+styles.Label.Render(rowLabel)+anchors.Mark(tuicore.LinkStyle(short), dependencyLocation(ref, pr.Repository)))
	}
	if len(pr.Reviewers) > 0 {
		reviewers := make([]string, len(pr.Reviewers))
		for i, r := range pr.Reviewers {
			reviewers[i] = tuicore.MarkFacet(anchors, r, "reviewer", r)
		}
		lines = append(lines, selectionBar+styles.Label.Render("Reviewers")+strings.Join(reviewers, styles.Value.Render(", ")))
	}
	for i, l := range pr.Labels {
		rowLabel := "Labels"
		if i > 0 {
			rowLabel = ""
		}
		lines = append(lines, selectionBar+styles.Label.Render(rowLabel)+tuicore.MarkFacet(anchors, l, "label", l))
	}
	if len(pr.Closes) > 0 {
		refs := make([]string, len(pr.Closes))
		for i, ref := range pr.Closes {
			short := protocol.FormatShortRef(ref, opts.workspaceURL)
			fullRef := protocol.NormalizeRefWithContext(ref, pr.Repository, "")
			parsed := protocol.ParseRef(fullRef)
			commitURL := protocol.CommitURL(string(parsed.Repository), parsed.Value)
			refs[i] = anchors.MarkLink(short, commitURL, tuicore.LocPMIssueDetail(fullRef))
		}
		lines = append(lines, selectionBar+styles.Label.Render("Closes")+strings.Join(refs, styles.Value.Render(", ")))
	}
	if opts.filesRow != nil {
		if val := opts.filesRow(); val != "" {
			lines = append(lines, selectionBar+styles.Label.Render("Files")+val)
		}
	}
	summary := pr.ReviewSummary
	if summary.Approved > 0 || summary.ChangesRequested > 0 || summary.Pending > 0 {
		lines = append(lines, selectionBar+styles.Label.Render("Reviews")+styles.Value.Render(
			fmt.Sprintf("%d approved, %d changes requested, %d pending", summary.Approved, summary.ChangesRequested, summary.Pending)))
		if summary.IsApproved {
			lines = append(lines, selectionBar+styles.Label.Render("Status")+tuicore.Title.Render("Ready to merge"))
		} else if summary.IsBlocked {
			lines = append(lines, selectionBar+styles.Label.Render("Status")+tuicore.Dim.Render("Changes requested"))
		}
	}
	lines = append(lines, tuicore.TrailerRefRows(opts.trailerRefs, styles, selectionBar, anchors)...)
	lines = append(lines, selectionBar+tuicore.Dim.Render(strings.Repeat("─", width-3)))
	if opts.showRaw {
		lines = append(lines, tuicore.RenderCommitMessage(pr.ID, selectionBar, width-3)...)
	} else if pr.Body != "" {
		for _, line := range strings.Split(tuicore.RenderMarkdownWithAnchors(pr.Body, width-3, anchors), "\n") {
			if searchQuery != "" {
				line = tuicore.HighlightInText(line, searchQuery)
			}
			lines = append(lines, selectionBar+line)
		}
	} else {
		lines = append(lines, selectionBar+tuicore.Dim.Render("No description"))
	}
	return lines
}

// authorRow renders a name and time in the author's style; the name opens the author search when an email is known.
func authorRow(a resolve.Author, at time.Time, opts prCardOptions, styles tuicore.RowStyles, anchors *tuicore.AnchorCollector) string {
	name := text.WithoutBadge(a.Name)
	if opts.showEmail && a.Email != "" {
		name += " <" + a.Email + ">"
	}
	style := tuicore.AuthorStyle(a.Email, opts.userEmail, styles.Value)
	if a.Email == "" {
		return style.Render(name + " · " + tuicore.FormatTime(at))
	}
	return anchors.Mark(style.Render(name), tuicore.LocFacet("author", a.Email)) + style.Render(" · "+tuicore.FormatTime(at))
}

// authorLinks lists the author rows of a pull request that carry an email, in the order the card marks them.
func authorLinks(pr *review.PullRequest) []tuicore.CardLink {
	var links []tuicore.CardLink
	for _, a := range []*resolve.Author{&pr.Author, pr.MergedBy, pr.ClosedBy} {
		if a != nil && a.Email != "" {
			links = append(links, tuicore.CardLink{Label: text.WithoutBadge(a.Name), Location: tuicore.LocFacet("author", a.Email)})
		}
	}
	return links
}

// tipLocation is the target of a recorded tip: the commit, in the repository of its branch ref, a relative ref naming prRepo.
func tipLocation(branchRef, tip string, prRepo protocol.RepoID) tuicore.Location {
	repoURL, _ := resolve.BranchTarget(branchRef, prRepo)
	return tuicore.LocRef(protocol.CreateRef(protocol.RefTypeCommit, tip, cmp.Or(repoURL, prRepo), ""))
}

// dependencyLocation is the target of a depends-on ref, which is relative to the repository of the pull request.
func dependencyLocation(ref string, repoURL protocol.RepoID) tuicore.Location {
	return tuicore.LocRef(protocol.NormalizeRefWithContext(ref, repoURL, ""))
}

// branchText renders a branch ref of a pull request of prRepo dim, as a link to its repository view when the ref resolves.
func branchText(ref string, prRepo protocol.RepoID, anchors *tuicore.AnchorCollector) string {
	text := tuicore.Dim.Render(review.BranchLabel(ref, prRepo))
	if loc := branchRefLocation(ref, prRepo); loc != nil {
		return anchors.Mark(text, *loc)
	}
	return text
}

// branchPairLinks lists the base and head of a pull request of prRepo as links, in the order a row marks them.
func branchPairLinks(base, head string, prRepo protocol.RepoID) []tuicore.CardLink {
	var links []tuicore.CardLink
	for _, ref := range []string{base, head} {
		if loc := branchRefLocation(ref, prRepo); loc != nil {
			links = append(links, tuicore.CardLink{Label: review.BranchLabel(ref, prRepo), Location: *loc})
		}
	}
	return links
}

// renderStackRow renders one stack entry as a row of state icon, position, subject and branches.
func (v *prDetailView) renderStackRow(entry review.StackEntry, _ int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector) []string {
	selectionBar := " "
	if selected {
		selectionBar = tuicore.Title.Render("▏")
	}
	pr := entry.PullRequest
	stateIcon := "  "
	switch pr.State {
	case review.PRStateMerged:
		stateIcon = "✓ "
	case review.PRStateClosed:
		stateIcon = "✗ "
	case review.PRStateOpen:
		if pr.IsDraft {
			stateIcon = "◌ "
		} else {
			stateIcon = "● "
		}
	}
	currentMarker := "  "
	if v.pr != nil && v.pr.ID == pr.ID {
		currentMarker = tuicore.Title.Render("▸ ")
	}
	position := fmt.Sprintf("#%d", entry.Position+1)
	subject := pr.Subject
	if searchQuery != "" {
		subject = tuicore.HighlightInText(subject, searchQuery)
	}
	branches := branchText(pr.Base, pr.Repository, anchors) + tuicore.Dim.Render(" ← ") + branchText(pr.Head, pr.Repository, anchors)
	line := fmt.Sprintf("%s%s%s  %s  %s  %s",
		currentMarker,
		stateIcon,
		tuicore.Dim.Render(position),
		subject,
		branches,
		tuicore.Dim.Render("["+string(pr.State)+"]"),
	)
	return []string{selectionBar + line}
}

// renderCommitRow renders one commit as a row of short hash, subject and author.
func (v *prDetailView) renderCommitRow(c git.Commit, _ int, selected bool, searchQuery string) []string {
	selectionBar := " "
	if selected {
		selectionBar = tuicore.Title.Render("▏")
	}
	subject := strings.SplitN(strings.TrimSpace(c.Message), "\n", 2)[0]
	if searchQuery != "" {
		subject = tuicore.HighlightInText(subject, searchQuery)
	}
	author := text.WithoutBadge(c.Author)
	if v.forgeSigned[c.Hash] != "" {
		author += " " + tuicore.SafeIcon(text.Badge)
	}
	line := fmt.Sprintf("%s  %s  %s",
		tuicore.Dim.Render(c.Hash[:7]),
		subject,
		tuicore.Dim.Render(author+" · "+tuicore.FormatTime(c.Timestamp)),
	)
	return []string{selectionBar + line}
}

// renderReviewRow renders one feedback card, its review-age note and, for inline feedback, its code context.
func (v *prDetailView) renderReviewRow(r review.Feedback, width int, selected bool, searchQuery string, anchors *tuicore.AnchorCollector, vr *review.VersionAwareReview) []string {
	isWorkspace := r.Repository == v.ws.RepoURL
	card := feedbackToCard(r, v.ws.Email, isWorkspace, v.showEmail, feedbackCodeLocation(r, v.pr))
	opts := tuicore.CardOptions{
		MaxLines:      -1,
		ShowStats:     true,
		Selected:      selected,
		Width:         width,
		Markdown:      true,
		WrapWidth:     width - 2,
		HighlightText: searchQuery,
		Anchors:       anchors,
	}
	lines := strings.Split(tuicore.RenderCard(card, opts), "\n")
	if vr != nil {
		selectionBar := " "
		if selected {
			selectionBar = tuicore.Title.Render("▏")
		}
		iconPad := strings.Repeat(" ", tuicore.AnsiWidth(card.Header.Icon)+2)
		if vr.Stale {
			lines = append(lines, selectionBar+iconPad+tuicore.Dim.Render(
				fmt.Sprintf("  reviewed %s [stale]", vr.ReviewedLabel)))
		} else if vr.HeadChanged && !vr.CodeChanged {
			lines = append(lines, selectionBar+iconPad+tuicore.Dim.Render(
				fmt.Sprintf("  reviewed %s, no code changes", vr.ReviewedLabel)))
		}
	}
	if !r.IsRetracted && r.File != "" {
		selectionBar := " "
		if selected {
			selectionBar = tuicore.Title.Render("▏")
		}
		iconPad := strings.Repeat(" ", tuicore.AnsiWidth(card.Header.Icon)+2)
		lines = append(lines, v.renderCodeContextLines(r, width, selectionBar, iconPad)...)
		if r.Suggestion {
			lines = append(lines, v.renderSuggestionPreview(r, width, selectionBar, iconPad)...)
		}
	}
	return lines
}

// renderSuggestionPreview renders the suggested replacement against the current file as a small diff.
func (v *prDetailView) renderSuggestionPreview(r review.Feedback, width int, selectionBar, iconPad string) []string {
	suggested, ok := resolve.Suggestion(r.Content)
	if !ok || suggested == "" {
		return nil
	}
	if v.pr == nil {
		return nil
	}
	ref, targetLine := feedbackSide(r, v.diffCtx)
	if targetLine <= 0 || ref == "" {
		return nil
	}
	content, ok := v.fileContents[feedbackFileKey(ref, r.File)]
	if !ok {
		return nil
	}
	fileLines := strings.Split(content, "\n")
	_, endLine := review.SuggestionRange(r)
	if targetLine > len(fileLines) {
		return nil
	}
	if endLine > len(fileLines) {
		endLine = len(fileLines)
	}
	originalLines := fileLines[targetLine-1 : endLine]
	suggestedLines := strings.Split(suggested, "\n")
	lang := tuicore.DetectLanguageFromPath(r.File)
	codeWidth := width - len(iconPad) - 5
	if codeWidth < 0 {
		codeWidth = 0
	}
	var lines []string
	lines = append(lines, selectionBar+iconPad+tuicore.Dim.Render("  Suggestion:"))
	for _, ol := range originalLines {
		code := strings.ReplaceAll(ol, "\t", "    ")
		if runes := []rune(code); len(runes) > codeWidth {
			code = string(runes[:codeWidth])
		}
		highlighted := tuicore.HighlightLine(code, lang, false)
		removedLine := fmt.Sprintf("  %s %s", lipgloss.NewStyle().Foreground(tuicore.DiffRemoved).Render("-"), highlighted)
		lines = append(lines, selectionBar+iconPad+removedLine)
	}
	for _, sl := range suggestedLines {
		code := strings.ReplaceAll(sl, "\t", "    ")
		if runes := []rune(code); len(runes) > codeWidth {
			code = string(runes[:codeWidth])
		}
		highlighted := tuicore.HighlightLine(code, lang, false)
		addedLine := fmt.Sprintf("  %s %s", lipgloss.NewStyle().Foreground(tuicore.DiffAdded).Render("+"), highlighted)
		lines = append(lines, selectionBar+iconPad+addedLine)
	}
	lines = append(lines, selectionBar+iconPad+tuicore.Dim.Render("  [s] apply suggestion"))
	return lines
}

// renderCodeContextLines renders the highlighted source lines around the one the feedback anchors to.
func (v *prDetailView) renderCodeContextLines(r review.Feedback, width int, selectionBar, iconPad string) []string {
	if v.pr == nil {
		return nil
	}
	ref, targetLine := feedbackSide(r, v.diffCtx)
	if targetLine <= 0 || ref == "" {
		return nil
	}
	content, ok := v.fileContents[feedbackFileKey(ref, r.File)]
	if !ok {
		return nil
	}
	fileLines := strings.Split(content, "\n")
	start := targetLine - 3
	if start < 0 {
		start = 0
	}
	end := targetLine + 2
	if end > len(fileLines) {
		end = len(fileLines)
	}
	lang := tuicore.DetectLanguageFromPath(r.File)
	codeWidth := width - len(iconPad) - 8
	if codeWidth < 0 {
		codeWidth = 0
	}
	var lines []string
	for i := start; i < end; i++ {
		lineNum := i + 1
		code := strings.ReplaceAll(fileLines[i], "\t", "    ")
		if runes := []rune(code); len(runes) > codeWidth {
			code = string(runes[:codeWidth])
		}
		highlighted := tuicore.HighlightLine(code, lang, false)
		prefix := "  "
		if lineNum == targetLine {
			prefix = "> "
		}
		lines = append(lines, selectionBar+iconPad+fmt.Sprintf("%s%s %s", prefix, tuicore.Dim.Render(fmt.Sprintf("%4d", lineNum)), highlighted))
	}
	return lines
}

// targetsWorkspace reports whether the pull request is for the workspace, as the list of the workspace reads it.
func (v *prDetailView) targetsWorkspace() bool {
	return v.pr != nil && review.TargetsRepository(v.pr.Base, v.pr.Repository, v.ws.RepoURL)
}

// canMerge reports whether the workspace merges the pull request, as pr merge does: it is for the workspace and of the workspace or a registered fork.
func (v *prDetailView) canMerge() bool {
	return v.targetsWorkspace() && v.isLocalPR()
}

// canClose reports whether the workspace closes the pull request, as pr close does: the own one, or one that it merges.
func (v *prDetailView) canClose() bool {
	return v.pr != nil && v.pr.Repository == v.ws.RepoURL || v.canMerge()
}

// isLocalPR returns true if the PR belongs to the workspace repo or one of its registered forks.
func (v *prDetailView) isLocalPR() bool {
	return v.pr != nil && (v.pr.Repository == "" || gitmsg.IsWorkspaceOrFork(v.ws, v.pr.Repository))
}

// ShowRawView toggles between rendered body and full commit message.
func (v *prDetailView) ShowRawView() tea.Cmd {
	v.showRaw = !v.showRaw
	return func() tea.Msg { return nil }
}

// Title returns the view title.
func (v *prDetailView) Title() string {
	if v.pr == nil {
		return protocol.TypeGlyph("pull-request", "") + "  Pull Request"
	}
	pr := v.pr
	id := protocol.FormatShortRef(pr.ID, v.ws.RepoURL)
	icon := protocol.TypeGlyph("pull-request", string(pr.State))
	if pr.IsUnpushed {
		icon += "  ⇡"
	}
	titleAuthor := text.WithoutBadge(pr.Author.Name)
	if v.showEmail && pr.Author.Email != "" {
		titleAuthor += " <" + pr.Author.Email + ">"
	}
	return fmt.Sprintf("%s  %s · %s · %s · %s", icon, tuicore.TruncateToWidth(pr.Subject, 40), titleAuthor, tuicore.FormatTime(pr.Timestamp), id)
}

// Bindings returns keybindings for this view.
func (v *prDetailView) Bindings() []tuicore.Binding {
	noop := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	push := func(ctx *tuicore.HandlerContext) (bool, tea.Cmd) {
		if ctx.StartPush == nil {
			return false, nil
		}
		return true, ctx.StartPush()
	}
	return []tuicore.Binding{
		{Key: "A", Label: "adopt", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "d", Label: "diff", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "r", Label: "review", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "c", Label: "comment", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "M", Label: "merge", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "C", Label: "close", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "e", Label: "edit", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "a", Label: "actions", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "h", Label: "history", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "v", Label: "raw", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: tuicore.RawViewHandler},
		{Key: "s", Label: "apply suggestion", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "/", Label: "search", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "left", Label: "prev", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "right", Label: "next", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "[/]", Label: "prev/next stack", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: noop},
		{Key: "p", Label: "push", Contexts: []tuicore.Context{tuicore.ReviewPRDetail}, Handler: push},
	}
}

type prDetailLoadedMsg struct {
	ws             gitmsg.Workspace
	pr             *review.PullRequest
	reviews        []review.Feedback
	reviewComments map[int][]social.Post
	comments       []social.Post
	stack          []review.StackEntry
	observation    *review.PRObservation
	headUnpushed   bool
	trailerRefs    []cache.TrailerRef
}

type prDetailDiffMsg struct {
	prID           string
	diffStats      git.DiffStats
	commits        []git.Commit
	forgeSigned    map[string]string
	diffCtx        review.DiffContext
	fileContents   map[string]string
	forkFetched    bool
	behindCount    int
	versionReviews []review.VersionAwareReview
}

// suggestionAppliedMsg is sent when a suggestion is applied to the working tree.
type suggestionAppliedMsg struct {
	File string
	Err  error
}

// feedbackSide returns the ref and the line that a feedback anchors to: the new line at the head, else the old line at the base.
func feedbackSide(r review.Feedback, diffCtx review.DiffContext) (string, int) {
	if r.NewLine > 0 {
		return diffCtx.Head, r.NewLine
	}
	return diffCtx.Base, r.OldLine
}

// feedbackFileKey is the key of the content of a file at a ref.
func feedbackFileKey(ref, file string) string {
	return ref + "\x00" + file
}
