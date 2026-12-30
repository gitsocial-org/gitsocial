// edits.go - The import edits, each written through the writer of its extension
package importpkg

import (
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	releasepkg "github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

// itemRef returns the reference to an imported item that a writer reads.
func itemRef(hash string) string {
	return protocol.CreateRef(protocol.RefTypeCommit, shortSHA(hash), "", "")
}

// runTime returns the author time of an imported event: its forge time, or the time of the run when the forge gives none or a later one.
func runTime(ws gitmsg.Workspace, forge time.Time) time.Time {
	now := ws.Now.UTC().Truncate(time.Second)
	if forge.IsZero() || forge.After(now) {
		return now
	}
	return forge.UTC().Truncate(time.Second)
}

// editTime returns the author time of an edit of an imported item: the runTime of its forge event, made one second later than the latest version of the item when it is not after it, so the edit is the latest version.
func editTime(ws gitmsg.Workspace, hash string, forge time.Time) time.Time {
	at := runTime(ws, forge)
	key := protocol.CommitKey{RepoURL: ws.RepoURL, Hash: shortSHA(hash)}
	latest := time.Time{}
	if c, err := cache.GetCommit(key); err == nil {
		latest = c.Timestamp
	}
	versions, err := cache.GetVersionHistory(key)
	if err != nil {
		log.Warn("read the versions of an imported item", "hash", key.Hash, "error", err)
	}
	for _, v := range versions {
		if v.Timestamp.After(latest) {
			latest = v.Timestamp
		}
	}
	if !at.After(latest) {
		at = latest.UTC().Truncate(time.Second).Add(time.Second)
	}
	return at
}

// editPM writes at most one edit of each milestone and issue of the plan through the pm writers: the state of a new closed item, the links and the parent, and with --update each field that the forge changed.
func editPM(opts Options, plan *PMPlan, mapping *MappingFile, created map[string]bool) Stats {
	stats := Stats{}
	if opts.DryRun && !opts.Update {
		return stats
	}
	platform := mapping.Source
	for _, m := range plan.Milestones {
		key := MappingKey(platform, "milestone", m.ExternalID)
		hash := mapping.GetHash(key)
		if hash == "" {
			continue
		}
		var upd pm.UpdateMilestoneOptions
		origin := buildStateChangeOrigin("", "", time.Time{}, platform, opts.RepoURL, platformPath(platform, "milestone", fmt.Sprintf("%d", m.Number)))
		forge := false
		switch {
		case created[key]:
			if m.State != "closed" {
				continue
			}
			closed := pm.StateClosed
			upd = pm.UpdateMilestoneOptions{State: &closed, Origin: origin}
		case opts.Update && !skipByUpdatedAt(mapping, key, m.UpdatedAt):
			item, err := pm.GetPMItem(protocol.CommitKey{RepoURL: opts.Workspace.RepoURL, Hash: hash})
			if err != nil {
				continue
			}
			upd, forge = milestoneChanges(m, item)
			if !forge {
				mapping.SetUpdatedAt(key, m.UpdatedAt)
				continue
			}
			upd.Origin = origin
		default:
			continue
		}
		if opts.DryRun {
			stats.UpdatedMilestones++
			continue
		}
		if forge && opts.Verbose {
			fmt.Printf("  pm  update milestone: %s\n", m.Title)
		}
		upd.AuthorTime, upd.Imported = editTime(opts.Workspace, hash, time.Time{}), true
		if res := pm.UpdateMilestone(opts.Workspace, itemRef(hash), upd); !res.Success {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: m.ExternalID, Type: "milestone-edit", Message: res.Error.Message})
			continue
		}
		if forge {
			mapping.SetUpdatedAt(key, m.UpdatedAt)
			stats.UpdatedMilestones++
		}
	}
	var parents int
	for _, issue := range issueOrderTopDown(plan.Issues) {
		key := MappingKey(platform, "issue", issue.ExternalID)
		hash := mapping.GetHash(key)
		if hash == "" || (!created[key] && issue.ParentID == "" && (!opts.Update || skipByUpdatedAt(mapping, key, issue.UpdatedAt))) {
			continue
		}
		item, err := pm.GetPMItem(protocol.CommitKey{RepoURL: opts.Workspace.RepoURL, Hash: hash})
		if err != nil {
			continue
		}
		upd, edit, forge := issueEdit(opts, issue, item, mapping, created[key])
		if !forge && !created[key] && opts.Update && !skipByUpdatedAt(mapping, key, issue.UpdatedAt) {
			mapping.SetUpdatedAt(key, issue.UpdatedAt)
		}
		if opts.DryRun {
			if forge {
				stats.UpdatedIssues++
			}
			continue
		}
		if !edit {
			continue
		}
		if forge && opts.Verbose {
			fmt.Printf("  pm  update issue #%d: %s\n", issue.Number, issue.Title)
		}
		upd.Imported = true
		res := pm.UpdateIssue(opts.Workspace, itemRef(hash), upd)
		// A parent that the writer refuses does not stop the other fields of the edit.
		if !res.Success && res.Error.Code == pm.CodeInvalidParent && upd.Parent != nil && hasFieldsBesidesParent(upd) {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: issue.ExternalID, Type: "issue-parent", Message: res.Error.Message})
			upd.Parent = nil
			res = pm.UpdateIssue(opts.Workspace, itemRef(hash), upd)
		}
		if !res.Success {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: issue.ExternalID, Type: "issue-edit", Message: res.Error.Message})
			continue
		}
		if upd.Parent != nil {
			parents++
		}
		if forge {
			mapping.SetUpdatedAt(key, issue.UpdatedAt)
			stats.UpdatedIssues++
		}
	}
	if opts.Verbose && parents > 0 {
		fmt.Printf("  pm  linked %d sub-issue(s) to their parent\n", parents)
	}
	return stats
}

// hasFieldsBesidesParent reports whether an edit of an issue sets a field other than the parent.
func hasFieldsBesidesParent(upd pm.UpdateIssueOptions) bool {
	return upd.State != nil || upd.Subject != nil || upd.Body != nil || upd.Labels != nil || upd.Assignees != nil ||
		upd.Milestone != nil || upd.Blocks != nil || upd.BlockedBy != nil || upd.Related != nil
}

// milestoneChanges returns the options of an edit with each field of a milestone that the forge changed, and whether it has one; a due date that the forge removed is cleared.
func milestoneChanges(m ImportMilestone, item *pm.PMItem) (pm.UpdateMilestoneOptions, bool) {
	var upd pm.UpdateMilestoneOptions
	changed := false
	curTitle, curBody := protocol.SplitSubjectBody(item.Content)
	// Stored content has its outer whitespace stripped, so the forge text is compared trimmed; a blank forge title keeps the stored one.
	if title := strings.TrimSpace(m.Title); title != "" && curTitle != title {
		upd.Title, changed = &title, true
	}
	if body := strings.TrimSpace(m.Body); curBody != body {
		upd.Body, changed = &body, true
	}
	if item.State != m.State {
		state := pm.State(m.State)
		upd.State, changed = &state, true
	}
	switch {
	case m.DueDate != nil && item.Due != m.DueDate.Format("2006-01-02"):
		upd.Due, changed = m.DueDate, true
	case m.DueDate == nil && item.Due != "":
		upd.Due, changed = &time.Time{}, true
	}
	return upd, changed
}

// issueEdit returns the options of the one edit of an issue in a run: for a new issue its close, links and parent, for an imported one with --update each field that the forge changed, and for each a parent that the issue does not have yet; edit tells whether there is an edit and forge whether the forge changed a field.
func issueEdit(opts Options, issue ImportIssue, item *pm.PMItem, mapping *MappingFile, created bool) (upd pm.UpdateIssueOptions, edit, forge bool) {
	platform := mapping.Source
	path := platformPath(platform, "issue", issue.ExternalID)
	key := MappingKey(platform, "issue", issue.ExternalID)
	closes := issue.State == "closed" && item.State != "closed"
	switch {
	case created:
		if closes {
			closed := pm.StateClosed
			upd.State, edit = &closed, true
		}
		edit = setLinkChanges(&upd, issue, item, mapping) || edit
	case opts.Update && !skipByUpdatedAt(mapping, key, issue.UpdatedAt):
		forge = issueChanges(&upd, issue, item, opts.LabelMode, mapping)
		edit = forge
		if forge && !closes {
			upd.Origin = buildStateChangeOrigin("", "", time.Time{}, platform, opts.RepoURL, path)
		}
	}
	// A close has the time and the person of the forge close; each other edit has the time of the run.
	event := time.Time{}
	if upd.State != nil && closes {
		event = issue.ClosedAt
		upd.Origin = buildStateChangeOrigin(issue.ClosedByName, issue.ClosedByEmail, issue.ClosedAt, platform, opts.RepoURL, path)
	}
	if parentRef := resolveIssueRef(issue.ParentID, platform, mapping); issue.ParentID != "" && parentRef != "" {
		current := item.Parent.Hash
		if current == "" {
			current = item.Root.Hash
		}
		if current != protocol.ParseRef(parentRef).Value {
			upd.Parent, edit = &parentRef, true
		}
	}
	if edit {
		upd.AuthorTime = editTime(opts.Workspace, item.Hash, event)
	}
	return upd, edit, forge
}

// issueChanges sets each field of an imported issue that the forge changed on upd, and reports whether it set one.
func issueChanges(upd *pm.UpdateIssueOptions, issue ImportIssue, item *pm.PMItem, labelMode string, mapping *MappingFile) bool {
	changed := false
	curTitle, curBody := protocol.SplitSubjectBody(item.Content)
	if title := strings.TrimSpace(issue.Title); title != "" && curTitle != title {
		upd.Subject, changed = &title, true
	}
	if body := strings.TrimSpace(issue.Body); curBody != body {
		upd.Body, changed = &body, true
	}
	if item.State != issue.State {
		state := pm.State(issue.State)
		upd.State, changed = &state, true
	}
	labels := MapLabels(issue.Labels, labelMode)
	if sortedCSV(item.Labels) != sortedCSV(strings.Join(labels, ",")) {
		pmLabels := toPMLabels(labels)
		upd.Labels, changed = &pmLabels, true
	}
	if sortedCSV(item.Assignees) != sortedCSV(strings.Join(issue.Assignees, ",")) {
		assignees := issue.Assignees
		upd.Assignees, changed = &assignees, true
	}
	ms := milestoneRef(issue.MilestoneID, mapping.Source, mapping)
	if item.Milestone.Hash != protocol.ParseRef(ms).Value {
		upd.Milestone, changed = &ms, true
	}
	return setLinkChanges(upd, issue, item, mapping) || changed
}

// setLinkChanges sets each link list of an issue that the forge gives and that differs from the stored links on upd, and reports whether it set one; a list that the forge gives empty keeps the stored links.
func setLinkChanges(upd *pm.UpdateIssueOptions, issue ImportIssue, item *pm.PMItem, mapping *MappingFile) bool {
	stored := map[pm.LinkType][]string{}
	if links, err := pm.GetLinks(protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}); err == nil {
		for _, l := range links {
			stored[l.Type] = append(stored[l.Type], shortSHA(l.To.Hash))
		}
	} else {
		log.Warn("read the links of an imported issue", "issue", issue.ExternalID, "error", err)
	}
	changed := false
	for _, link := range []struct {
		ids    []string
		kind   pm.LinkType
		target **[]string
	}{
		{issue.BlocksIDs, pm.LinkTypeBlocks, &upd.Blocks},
		{issue.BlockedByIDs, pm.LinkTypeBlockedBy, &upd.BlockedBy},
		{issue.RelatedIDs, pm.LinkTypeRelated, &upd.Related},
	} {
		refs := resolveIssueLinks(link.ids, mapping.Source, mapping)
		if len(refs) == 0 {
			continue
		}
		hashes := make([]string, len(refs))
		for i, ref := range refs {
			hashes[i] = protocol.ParseRef(ref).Value
		}
		if sortedCSV(strings.Join(hashes, ",")) == sortedCSV(strings.Join(stored[link.kind], ",")) {
			continue
		}
		*link.target, changed = &refs, true
	}
	return changed
}

// editReview writes at most one edit of each pull request of the plan through review.UpdatePR: the state of a new merged or closed pull request, a stack parent that the pull request does not name yet, and with --update each field that the forge changed.
func editReview(opts Options, plan *ReviewPlan, mapping *MappingFile, created map[string]bool) Stats {
	stats := Stats{}
	if opts.DryRun && !opts.Update {
		return stats
	}
	platform := mapping.Source
	branch := review.ReviewBranch
	stackParents := map[string]string{}
	for _, edge := range detectStackEdges(plan.PRs) {
		stackParents[edge.ChildExternalID] = edge.ParentExternalID
	}
	var stacked int
	for _, pr := range plan.PRs {
		key := MappingKey(platform, "pr", pr.ExternalID)
		hash := mapping.GetHash(key)
		if hash == "" {
			continue
		}
		item, err := review.GetReviewItem(protocol.CommitKey{RepoURL: opts.Workspace.RepoURL, Hash: hash})
		if err != nil {
			continue
		}
		var upd review.UpdatePROptions
		edit, forge, refused := false, false, false
		switch {
		case created[key]:
			edit, refused = setStateChange(&upd, opts, platform, pr, item, &stats)
		case opts.Update && !skipByUpdatedAt(mapping, key, pr.UpdatedAt):
			forge, refused = prChanges(&upd, opts, platform, pr, item, &stats)
			edit = forge
			// A refused state change is tried again at the next --update, so its forge time is not stored.
			if !forge && !refused {
				mapping.SetUpdatedAt(key, pr.UpdatedAt)
			}
		}
		if parentHash := mapping.GetHash(MappingKey(platform, "pr", stackParents[pr.ExternalID])); stackParents[pr.ExternalID] != "" && parentHash != "" {
			parentRef := protocol.CreateRef(protocol.RefTypeCommit, parentHash, "", branch)
			if current := review.ReviewItemToPullRequest(*item).DependsOn; len(current) != 1 || current[0] != parentRef {
				deps := []string{parentRef}
				upd.DependsOn, edit = &deps, true
			}
		}
		if opts.DryRun {
			if forge {
				stats.UpdatedPRs++
			}
			continue
		}
		if !edit {
			continue
		}
		if forge && opts.Verbose {
			fmt.Printf("  review  update PR #%d: %s\n", pr.Number, pr.Title)
		}
		upd.AuthorTime, upd.Imported = editTime(opts.Workspace, hash, prEventTime(pr, upd)), true
		if res := review.UpdatePR(opts.Workspace, itemRef(hash), upd); !res.Success {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: pr.ExternalID, Type: "pr-edit", Message: res.Error.Message})
			continue
		}
		if upd.DependsOn != nil {
			stacked++
		}
		if forge && !refused {
			mapping.SetUpdatedAt(key, pr.UpdatedAt)
			stats.UpdatedPRs++
		}
	}
	if opts.Verbose && stacked > 0 {
		fmt.Printf("  review  linked %d stacked PR(s) via depends-on\n", stacked)
	}
	return stats
}

// prOrigin returns the origin of an edit of an imported pull request: the merge or the close of the forge for a merged or closed one, else the platform and the URL alone.
func prOrigin(opts Options, platform string, pr ImportPR) *protocol.Origin {
	path := platformPath(platform, "pr", pr.ExternalID)
	switch pr.State {
	case "merged":
		return buildStateChangeOrigin(pr.MergedByName, pr.MergedByEmail, pr.MergedAt, platform, opts.RepoURL, path)
	case "closed":
		return buildStateChangeOrigin(pr.ClosedByName, pr.ClosedByEmail, pr.ClosedAt, platform, opts.RepoURL, path)
	}
	return buildStateChangeOrigin("", "", time.Time{}, platform, opts.RepoURL, path)
}

// prEventTime returns the forge time of the state change of an edit of a pull request: the merge or the close, else none.
func prEventTime(pr ImportPR, upd review.UpdatePROptions) time.Time {
	switch {
	case upd.State == nil:
		return time.Time{}
	case *upd.State == review.PRStateMerged:
		return pr.MergedAt
	case *upd.State == review.PRStateClosed:
		return pr.ClosedAt
	}
	return time.Time{}
}

// setStateChange sets the merged or closed state of a pull request and the origin of the change on upd, and reports whether it set one and whether the merge was refused; a merge with no merge record keeps the stored state with an error in stats (GITREVIEW.md 1.5), and a dry run reads no merge record.
func setStateChange(upd *review.UpdatePROptions, opts Options, platform string, pr ImportPR, item *review.ReviewItem, stats *Stats) (set, refused bool) {
	switch pr.State {
	case "merged":
		merged := review.PRStateMerged
		upd.State = &merged
		if opts.DryRun {
			break
		}
		baseTip := item.BaseTip
		if upd.BaseTip != nil {
			baseTip = *upd.BaseTip
		}
		mBase, mHead := mergeRecord(opts, pr, baseTip)
		if mBase == "" || mHead == "" {
			upd.State = nil
			stats.Errors = append(stats.Errors, ImportError{
				ExternalID: pr.ExternalID,
				Type:       "pr-state",
				Message:    fmt.Sprintf("PR %s: cannot record merged state (missing merge-base/merge-head); it stays %s", pr.ExternalID, resolve.ItemState(item.State)),
			})
			return false, true
		}
		upd.MergeBase, upd.MergeHead = &mBase, &mHead
	case "closed":
		closed := review.PRStateClosed
		upd.State = &closed
	default:
		return false, false
	}
	upd.Origin = prOrigin(opts, platform, pr)
	return true, false
}

// prChanges sets each field of an imported pull request that the forge changed on upd, with the origin of the edit, and reports whether it set one and whether a merge was refused.
func prChanges(upd *review.UpdatePROptions, opts Options, platform string, pr ImportPR, item *review.ReviewItem, stats *Stats) (changed, refused bool) {
	curTitle, curBody := protocol.SplitSubjectBody(item.Content)
	if title := strings.TrimSpace(pr.Title); title != "" && curTitle != title {
		upd.Subject, changed = &title, true
	}
	if body := strings.TrimSpace(pr.Body); curBody != body {
		upd.Body, changed = &body, true
	}
	// A tip the forge corrected is a change of its own; a tip that the forge does not give keeps the stored one.
	if baseTip := shortSHA(pr.BaseSHA); baseTip != "" && baseTip != item.BaseTip {
		upd.BaseTip, changed = &baseTip, true
	}
	if headTip := shortSHA(pr.HeadSHA); headTip != "" && headTip != item.HeadTip {
		upd.HeadTip, changed = &headTip, true
	}
	if labels := MapLabels(pr.Labels, opts.LabelMode); sortedCSV(item.Labels) != sortedCSV(strings.Join(labels, ",")) {
		upd.Labels, changed = &labels, true
	}
	if sortedCSV(item.Reviewers) != sortedCSV(strings.Join(pr.Reviewers, ",")) {
		reviewers := pr.Reviewers
		upd.Reviewers, changed = &reviewers, true
	}
	if (item.Draft == 1) != pr.IsDraft {
		draft := pr.IsDraft
		upd.Draft, changed = &draft, true
	}
	if item.State != pr.State {
		if pr.State == "open" {
			open := review.PRStateOpen
			upd.State, changed = &open, true
		} else {
			var set bool
			set, refused = setStateChange(upd, opts, platform, pr, item, stats)
			changed = set || changed
		}
	}
	if changed {
		upd.Origin = prOrigin(opts, platform, pr)
	}
	return changed, refused
}

// updateRelease writes one edit of each imported release whose fields the forge changed, through release.EditRelease.
func updateRelease(opts Options, plan *ReleasePlan, mapping *MappingFile) Stats {
	stats := Stats{}
	platform := mapping.Source
	for _, r := range plan.Releases {
		key := MappingKey(platform, "release", r.ExternalID)
		hash := mapping.GetHash(key)
		if hash == "" || skipByUpdatedAt(mapping, key, r.UpdatedAt) {
			continue
		}
		item, err := releasepkg.GetReleaseItem(protocol.CommitKey{RepoURL: opts.Workspace.RepoURL, Hash: hash})
		if err != nil {
			continue
		}
		r = plainAssets(r)
		var upd releasepkg.EditReleaseOptions
		changed := false
		curName, curBody := protocol.SplitSubjectBody(item.Content)
		if name := strings.TrimSpace(r.Name); name != "" && curName != name {
			upd.Subject, changed = &name, true
		}
		if body := strings.TrimSpace(r.Body); curBody != body {
			upd.Body, changed = &body, true
		}
		if item.Prerelease != r.Prerelease {
			prerelease := r.Prerelease
			upd.Prerelease, changed = &prerelease, true
		}
		if sortedCSV(item.Artifacts) != sortedCSV(strings.Join(r.Artifacts, ",")) {
			artifacts := r.Artifacts
			upd.Artifacts, changed = &artifacts, true
		}
		if item.ArtifactURL != r.ArtifactURL {
			artifactURL := r.ArtifactURL
			upd.ArtifactURL, changed = &artifactURL, true
		}
		for _, field := range []struct {
			stored, forge string
			target        **string
		}{
			{item.Checksums, r.Checksums, &upd.Checksums},
			{item.SignedBy, r.SignedBy, &upd.SignedBy},
			{item.SBOM, r.SBOM, &upd.SBOM},
		} {
			if field.stored != field.forge {
				value := field.forge
				*field.target, changed = &value, true
			}
		}
		if !changed {
			mapping.SetUpdatedAt(key, r.UpdatedAt)
			continue
		}
		if opts.DryRun {
			stats.UpdatedReleases++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  release  update: %s\n", r.Name)
		}
		upd.Origin = buildStateChangeOrigin("", "", time.Time{}, platform, opts.RepoURL, platformPath(platform, "release", r.Tag))
		upd.AuthorTime, upd.Imported = editTime(opts.Workspace, hash, time.Time{}), true
		if res := releasepkg.EditRelease(opts.Workspace, itemRef(hash), upd); !res.Success {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: r.ExternalID, Type: "release-update", Message: res.Error.Message})
			continue
		}
		mapping.SetUpdatedAt(key, r.UpdatedAt)
		stats.UpdatedReleases++
	}
	return stats
}

// updateSocial writes one edit of each imported post whose content the forge changed, through social.EditPost.
func updateSocial(opts Options, plan *SocialPlan, mapping *MappingFile) Stats {
	stats := Stats{}
	platform := mapping.Source
	for _, post := range plan.Posts {
		key := MappingKey(platform, "post", post.ExternalID)
		hash := mapping.GetHash(key)
		if hash == "" || skipByUpdatedAt(mapping, key, post.UpdatedAt) {
			continue
		}
		item, err := social.GetSocialItem(opts.Workspace, protocol.CommitKey{RepoURL: opts.Workspace.RepoURL, Hash: hash})
		if err != nil {
			continue
		}
		if strings.TrimSpace(item.Content) == strings.TrimSpace(post.Content) {
			mapping.SetUpdatedAt(key, post.UpdatedAt)
			continue
		}
		if opts.DryRun {
			stats.UpdatedPosts++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  social  update post: %s\n", text.Fit(post.Content, 60))
		}
		origin := buildStateChangeOrigin("", "", time.Time{}, platform, opts.RepoURL, platformPath(platform, "post", post.ExternalID))
		if res := social.EditPost(opts.Workspace, itemRef(hash), post.Content, &social.EditPostOptions{Origin: origin, AuthorTime: editTime(opts.Workspace, hash, time.Time{}), Imported: true}); !res.Success {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: post.ExternalID, Type: "social-update", Message: res.Error.Message})
			continue
		}
		mapping.SetUpdatedAt(key, post.UpdatedAt)
		stats.UpdatedPosts++
	}
	return stats
}
