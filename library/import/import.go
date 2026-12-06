// import.go - Import pipeline: plan, execute, report
package importpkg

import (
	"cmp"
	"database/sql"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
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

// ProgressEvent is sent to OnProgress to report import pipeline status.
type ProgressEvent struct {
	Extension string        // "pm", "release", "review", "social"
	Phase     ProgressPhase // "count", "fetch", "commit", "done"
	Stats     Stats         // cumulative stats so far
	ItemCount int           // items fetched so far in current phase
	ItemTotal int           // estimated total (-1 if unknown)
	Detail    string        // e.g. "Found: 1,247 issues, 892 PRs, 47 releases"
}

// Options configures an import run.
type Options struct {
	Workspace  gitmsg.Workspace
	RepoURL    protocol.RepoID
	Address    protocol.Address // the address of the source repository, which git fetches a merge commit from
	CacheDir   string
	Extensions []string // "pm", "release", "review", "social"
	MapFile    string
	LabelMode  string // "auto", "raw", "skip"
	DryRun     bool
	Update     bool
	Verbose    bool
	FetchOpts  FetchOptions
	Counts     *ItemCounts         // pre-fetched counts (skip counting if set)
	Mapping    *MappingFile        // pre-loaded mapping; used only when the on-disk file is empty (e.g. carries RebuildMapping results)
	OnProgress func(ProgressEvent) // optional progress callback
}

// flushMapping writes the mapping to disk if not a dry run.
func flushMapping(opts Options, mapping *MappingFile) {
	if !opts.DryRun {
		if err := WriteMapping(opts.Workspace, opts.CacheDir, opts.RepoURL, opts.MapFile, mapping); err != nil {
			log.Warn("failed to flush mapping file", "error", err)
		}
	}
}

// Run executes the full import pipeline for the requested extensions, and returns the workspace value after the forks that it registers.
func Run(adapter SourceAdapter, opts Options) (Stats, gitmsg.Workspace, error) {
	ws := opts.Workspace
	progress := func(ext string, phase ProgressPhase, stats Stats, itemCount, itemTotal int, detail string) {
		if opts.OnProgress != nil {
			opts.OnProgress(ProgressEvent{
				Extension: ext, Phase: phase, Stats: stats,
				ItemCount: itemCount, ItemTotal: itemTotal, Detail: detail,
			})
		}
	}
	// Use pre-fetched counts or count now
	var counts ItemCounts
	if opts.Counts != nil {
		counts = *opts.Counts
	} else {
		var countErr error
		counts, countErr = adapter.CountItems(opts.FetchOpts)
		if countErr != nil {
			log.Warn("failed to count items", "error", countErr)
		}
		detail := FormatItemCounts(counts)
		if detail != "" {
			detail = "Found: " + detail
		}
		progress("", PhaseCount, Stats{}, 0, 0, detail)
	}
	// Serialize concurrent imports of the same repo, then (re-)read the mapping
	// under the lock: a mapping pre-loaded before the lock (e.g. while a confirm
	// dialog was open) may miss entries a concurrent import just wrote.
	if !opts.DryRun {
		unlock, err := LockMapping(opts.CacheDir, opts.RepoURL, opts.MapFile)
		if err != nil {
			return Stats{}, ws, err
		}
		defer unlock()
	}
	mapping, err := ReadMapping(opts.CacheDir, opts.RepoURL, opts.MapFile)
	if err != nil {
		return Stats{}, ws, err
	}
	if len(mapping.Items) == 0 {
		if opts.Mapping != nil && len(opts.Mapping.Items) > 0 {
			mapping = opts.Mapping
		} else {
			RebuildMapping(opts.Workspace, mapping)
		}
	}
	mapping.Source = adapter.Platform()
	mapping.RepoURL = opts.RepoURL
	// Store platform-specific metadata (e.g. GitLab project ID for upload URL resolution)
	if provider, ok := adapter.(PlatformMetaProvider); ok {
		if meta := provider.PlatformMeta(); len(meta) > 0 {
			for k, v := range meta {
				if err := cache.SetRepositoryMeta(opts.RepoURL, k, v); err != nil {
					log.Debug("failed to set repository meta", "key", k, "error", err)
				}
			}
		}
	}
	if !opts.Update {
		opts.FetchOpts.SkipExternalIDs = MappedExternalIDs(mapping, adapter.Platform())
	}
	stats := Stats{}
	exts := opts.Extensions
	if len(exts) == 0 || (len(exts) == 1 && exts[0] == "all") {
		exts = []string{"pm", "release", "review", "social"}
	}
	extSet := map[string]bool{}
	for _, e := range exts {
		extSet[e] = true
	}
	if extSet["pm"] {
		fetchOpts := opts.FetchOpts
		fetchOpts.OnFetchProgress = func(fetched int) {
			progress("pm", PhaseFetch, stats, fetched, counts.Issues, "")
		}
		progress("pm", PhaseFetch, stats, 0, counts.Issues, "")
		plan, err := adapter.FetchPM(fetchOpts)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "pm", Message: err.Error()})
		} else if plan != nil {
			stats.FilteredIssues += plan.Filtered
			progress("pm", PhaseCommit, stats, 0, 0, "")
			created := unmappedKeys(mapping, "milestone", milestoneIDs(plan.Milestones))
			maps.Copy(created, unmappedKeys(mapping, "issue", issueIDs(plan.Issues)))
			s := executePM(opts, plan, mapping)
			stats.Milestones += s.Milestones
			stats.Issues += s.Issues
			stats.Comments += s.Comments
			stats.Skipped += s.Skipped
			stats.Errors = append(stats.Errors, s.Errors...)
			u := editPM(opts, plan, mapping, created)
			stats.UpdatedIssues += u.UpdatedIssues
			stats.UpdatedMilestones += u.UpdatedMilestones
			stats.Errors = append(stats.Errors, u.Errors...)
		}
		flushMapping(opts, mapping)
		progress("pm", PhaseDone, stats, 0, 0, "")
	}
	if extSet["release"] {
		fetchOpts := opts.FetchOpts
		fetchOpts.OnFetchProgress = func(fetched int) {
			progress("release", PhaseFetch, stats, fetched, counts.Releases, "")
		}
		progress("release", PhaseFetch, stats, 0, counts.Releases, "")
		plan, err := adapter.FetchReleases(fetchOpts)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "release", Message: err.Error()})
		} else if plan != nil {
			stats.FilteredReleases += plan.Filtered
			progress("release", PhaseCommit, stats, 0, 0, "")
			s := executeRelease(opts, plan, mapping)
			stats.Releases += s.Releases
			stats.Skipped += s.Skipped
			stats.Errors = append(stats.Errors, s.Errors...)
			if opts.Update {
				u := updateRelease(opts, plan, mapping)
				stats.UpdatedReleases += u.UpdatedReleases
				stats.Errors = append(stats.Errors, u.Errors...)
			}
		}
		flushMapping(opts, mapping)
		progress("release", PhaseDone, stats, 0, 0, "")
	}
	if extSet["review"] {
		fetchOpts := opts.FetchOpts
		fetchOpts.OnFetchProgress = func(fetched int) {
			progress("review", PhaseFetch, stats, fetched, counts.PRs, "")
		}
		progress("review", PhaseFetch, stats, 0, counts.PRs, "")
		plan, err := adapter.FetchReview(fetchOpts)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "review", Message: err.Error()})
		} else if plan != nil {
			stats.FilteredPRs += plan.Filtered
			progress("review", PhaseCommit, stats, 0, 0, "")
			created := unmappedKeys(mapping, "pr", prIDs(plan.PRs))
			var s Stats
			s, ws = executeReview(opts, plan, mapping)
			stats.Forks += s.Forks
			stats.PRs += s.PRs
			stats.Comments += s.Comments
			stats.Skipped += s.Skipped
			stats.Errors = append(stats.Errors, s.Errors...)
			opts.Workspace = ws
			u := editReview(opts, plan, mapping, created)
			stats.UpdatedPRs += u.UpdatedPRs
			stats.Errors = append(stats.Errors, u.Errors...)
		}
		flushMapping(opts, mapping)
		progress("review", PhaseDone, stats, 0, 0, "")
	}
	if extSet["social"] {
		fetchOpts := opts.FetchOpts
		fetchOpts.OnFetchProgress = func(fetched int) {
			progress("social", PhaseFetch, stats, fetched, counts.Discussions, "")
		}
		progress("social", PhaseFetch, stats, 0, counts.Discussions, "")
		plan, err := adapter.FetchSocial(fetchOpts)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "social", Message: err.Error()})
		} else if plan != nil {
			stats.FilteredDiscussions += plan.Filtered
			progress("social", PhaseCommit, stats, 0, 0, "")
			s := executeSocial(opts, plan, mapping)
			stats.Posts += s.Posts
			stats.Comments += s.Comments
			stats.Skipped += s.Skipped
			stats.Errors = append(stats.Errors, s.Errors...)
			if opts.Update {
				u := updateSocial(opts, plan, mapping)
				stats.UpdatedPosts += u.UpdatedPosts
				stats.Errors = append(stats.Errors, u.Errors...)
			}
		}
		flushMapping(opts, mapping)
		progress("social", PhaseDone, stats, 0, 0, "")
	}
	if !opts.DryRun {
		if err := WriteMapping(opts.Workspace, opts.CacheDir, opts.RepoURL, opts.MapFile, mapping); err != nil {
			return stats, ws, fmt.Errorf("write mapping: %w", err)
		}
	}
	return stats, gitmsg.ReadWorkspace(ws.Dir), nil
}

// countPM counts what executePM would write, for a dry run.
func countPM(opts Options, plan *PMPlan, mapping *MappingFile) Stats {
	stats := Stats{}
	platform := mapping.Source
	for _, m := range plan.Milestones {
		if mapping.IsMapped(MappingKey(platform, "milestone", m.ExternalID)) {
			stats.Skipped++
		} else {
			stats.Milestones++
		}
	}
	for _, issue := range plan.Issues {
		if mapping.IsMapped(MappingKey(platform, "issue", issue.ExternalID)) {
			stats.Skipped++
		} else {
			stats.Issues++
		}
	}
	cs := executeItemComments(opts, plan.Comments, mapping, "issue", "issue-comment", "pm", "issue", issueContentByID(plan.Issues))
	stats.Comments += cs.Comments
	stats.Skipped += cs.Skipped
	return stats
}

// commitFirstVersions writes the first versions of items on branch with one git fast-import, each at the author time that runTime gives for its forge time, and caches each commit with that time and the extension row that its message gives.
func commitFirstVersions(ws gitmsg.Workspace, branch string, messages []string, forgeTimes []time.Time) ([]string, error) {
	authorName, authorEmail, err := git.GetAuthorIdentity(ws.Dir)
	if err != nil {
		return nil, fmt.Errorf("get author: %w", err)
	}
	times := make([]time.Time, len(forgeTimes))
	for i, t := range forgeTimes {
		times[i] = runTime(ws, t)
	}
	hashes, err := git.FastImportCommits(ws.Dir, branch, messages, times)
	if err != nil {
		return nil, fmt.Errorf("fast-import: %w", err)
	}
	commits := make([]cache.Commit, len(hashes))
	for i, hash := range hashes {
		commits[i] = cache.Commit{
			Hash: hash, RepoURL: ws.RepoURL, Branch: branch,
			AuthorName: authorName, AuthorEmail: authorEmail,
			Message: messages[i], Timestamp: times[i],
		}
	}
	if err := cache.InsertCommits(commits); err != nil {
		return nil, fmt.Errorf("cache: %w", err)
	}
	var pmItems []pm.PMItem
	for i, hash := range hashes {
		msg := protocol.ParseMessage(messages[i])
		if msg == nil {
			continue
		}
		row := cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash}, Branch: branch}
		switch msg.Header.Ext {
		case "pm":
			pmItems = append(pmItems, pm.MessageToPMItem(msg, row))
		case "review":
			err = review.InsertReviewItem(review.MessageToReviewItem(msg, row))
		case "release":
			err = releasepkg.InsertReleaseItem(releasepkg.MessageToReleaseItem(msg, row))
		}
		if err != nil {
			return nil, fmt.Errorf("cache: %w", err)
		}
	}
	if err := pm.InsertPMItems(pmItems); err != nil {
		return nil, fmt.Errorf("cache: %w", err)
	}
	return hashes, nil
}

// unmappedKeys returns the mapping keys of the given kind and external IDs that the mapping does not hold yet.
func unmappedKeys(mapping *MappingFile, kind string, ids []string) map[string]bool {
	keys := map[string]bool{}
	for _, id := range ids {
		if key := MappingKey(mapping.Source, kind, id); !mapping.IsMapped(key) {
			keys[key] = true
		}
	}
	return keys
}

// milestoneIDs returns the external IDs of milestones.
func milestoneIDs(milestones []ImportMilestone) []string {
	ids := make([]string, len(milestones))
	for i, m := range milestones {
		ids[i] = m.ExternalID
	}
	return ids
}

// issueIDs returns the external IDs of issues.
func issueIDs(issues []ImportIssue) []string {
	ids := make([]string, len(issues))
	for i, issue := range issues {
		ids[i] = issue.ExternalID
	}
	return ids
}

// prIDs returns the external IDs of pull requests.
func prIDs(prs []ImportPR) []string {
	ids := make([]string, len(prs))
	for i, pr := range prs {
		ids[i] = pr.ExternalID
	}
	return ids
}

// executePM writes the first version of each new milestone and issue, and the comments, of the PM plan.
func executePM(opts Options, plan *PMPlan, mapping *MappingFile) Stats {
	if opts.DryRun {
		return countPM(opts, plan, mapping)
	}
	stats := Stats{}
	platform := mapping.Source
	branch := pm.PMBranch
	var milestones []ImportMilestone
	var msMessages []string
	var msTimes []time.Time
	for _, m := range plan.Milestones {
		if mapping.IsMapped(MappingKey(platform, "milestone", m.ExternalID)) {
			stats.Skipped++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  pm  milestone: %s\n", m.Title)
		}
		origin := buildOrigin(m.AuthorName, m.AuthorEmail, m.CreatedAt, platform, opts.RepoURL, platformPath(platform, "milestone", fmt.Sprintf("%d", m.Number)))
		msg, err := buildMilestoneMessage(m.Title, m.Body, m.DueDate, origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: m.ExternalID, Type: "milestone", Message: err.Error()})
			continue
		}
		milestones = append(milestones, m)
		msMessages = append(msMessages, msg)
		msTimes = append(msTimes, m.CreatedAt)
	}
	if len(msMessages) > 0 {
		hashes, err := commitFirstVersions(opts.Workspace, branch, msMessages, msTimes)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "milestone", Message: err.Error()})
			return stats
		}
		for i, m := range milestones {
			mapping.Record(MappingKey(platform, "milestone", m.ExternalID), MappedItem{Hash: hashes[i], Branch: pm.PMBranch, Type: "milestone"})
			stats.Milestones++
		}
	}
	var issues []ImportIssue
	var issueMessages []string
	var issueTimes []time.Time
	for _, issue := range plan.Issues {
		if mapping.IsMapped(MappingKey(platform, "issue", issue.ExternalID)) {
			stats.Skipped++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  pm  issue #%d: %s\n", issue.Number, issue.Title)
		}
		origin := buildOrigin(issue.AuthorName, issue.AuthorEmail, issue.CreatedAt, platform, opts.RepoURL, platformPath(platform, "issue", issue.ExternalID))
		labels := strings.Join(MapLabels(issue.Labels, opts.LabelMode), ",")
		msg, err := buildIssueMessage(issue.Title, issue.Body, issue.Assignees, milestoneRef(issue.MilestoneID, platform, mapping), labels, origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: issue.ExternalID, Type: "issue", Message: err.Error()})
			continue
		}
		issues = append(issues, issue)
		issueMessages = append(issueMessages, msg)
		issueTimes = append(issueTimes, issue.CreatedAt)
	}
	if len(issueMessages) > 0 {
		hashes, err := commitFirstVersions(opts.Workspace, branch, issueMessages, issueTimes)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "issue", Message: err.Error()})
			return stats
		}
		for i, issue := range issues {
			mapping.Record(MappingKey(platform, "issue", issue.ExternalID), MappedItem{Hash: hashes[i], Branch: pm.PMBranch, Type: "issue"})
			stats.Issues++
		}
		flushMapping(opts, mapping)
	}
	// Comment phase: conversation comments ride their parent issues
	cs := executeItemComments(opts, plan.Comments, mapping, "issue", "issue-comment", "pm", "issue", issueContentByID(plan.Issues))
	stats.Comments += cs.Comments
	stats.Skipped += cs.Skipped
	stats.Errors = append(stats.Errors, cs.Errors...)
	return stats
}

// SplitAssets returns the forge asset names of a release as its artifacts, checksums and sbom fields: the last checksum name and the last SBOM name, and each other name in artifacts.
func SplitAssets(names []string) ([]string, string, string) {
	checksumsAt, sbomAt := -1, -1
	for i, name := range names {
		switch {
		case isSBOMAsset(name):
			sbomAt = i
		case isChecksumAsset(name):
			checksumsAt = i
		}
	}
	var artifacts []string
	var checksums, sbom string
	for i, name := range names {
		switch i {
		case checksumsAt:
			checksums = name
		case sbomAt:
			sbom = name
		default:
			artifacts = append(artifacts, name)
		}
	}
	return artifacts, checksums, sbom
}

// isSBOMAsset returns true if the filename looks like an SBOM file.
func isSBOMAsset(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".spdx.json") ||
		strings.HasSuffix(lower, ".spdx") ||
		strings.HasSuffix(lower, ".cdx.json") ||
		strings.HasSuffix(lower, ".cdx.xml") ||
		strings.Contains(lower, "sbom")
}

// isChecksumAsset returns true if the filename looks like a checksums file.
func isChecksumAsset(name string) bool {
	lower := strings.ToLower(name)
	return lower == "sha256sums" || lower == "sha256sums.txt" ||
		lower == "sha512sums" || lower == "sha512sums.txt" ||
		lower == "checksums.txt" || strings.HasSuffix(lower, ".sha256")
}

// plainAssets returns a forge release with each asset name that is no plain filename (releasepkg.PlainFilename) left out, with one warn line for each.
func plainAssets(r ImportRelease) ImportRelease {
	plain := func(name string) bool {
		if name == "" || releasepkg.PlainFilename(name) {
			return true
		}
		log.Warn("forge asset name is not a plain filename, leaving it out", "release", r.Tag, "name", name)
		return false
	}
	var artifacts []string
	for _, name := range r.Artifacts {
		if plain(name) {
			artifacts = append(artifacts, name)
		}
	}
	r.Artifacts = artifacts
	if !plain(r.Checksums) {
		r.Checksums = ""
	}
	if !plain(r.SBOM) {
		r.SBOM = ""
	}
	return r
}

// milestoneRef returns the reference to the imported milestone of an external milestone ID, or "" when it is not mapped.
func milestoneRef(id, platform string, mapping *MappingFile) string {
	if id == "" {
		return ""
	}
	if hash := mapping.GetHash(MappingKey(platform, "milestone", id)); len(hash) >= 12 {
		return "#commit:" + hash[:12]
	}
	return ""
}

// executeRelease writes the first version of each new release of the release plan.
func executeRelease(opts Options, plan *ReleasePlan, mapping *MappingFile) Stats {
	stats := Stats{}
	platform := mapping.Source
	if opts.DryRun {
		for _, r := range plan.Releases {
			if mapping.IsMapped(MappingKey(platform, "release", r.ExternalID)) {
				stats.Skipped++
			} else {
				stats.Releases++
			}
		}
		return stats
	}
	branch := releasepkg.ReleaseBranch
	var releases []ImportRelease
	var messages []string
	var times []time.Time
	for _, r := range plan.Releases {
		if mapping.IsMapped(MappingKey(platform, "release", r.ExternalID)) {
			stats.Skipped++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  release  %s (%s)\n", r.Name, r.Tag)
		}
		if !releasepkg.IsSpecVersion(r.Version) {
			r.Version = ""
		}
		r = plainAssets(r)
		origin := buildOrigin(r.AuthorName, r.AuthorEmail, r.CreatedAt, platform, opts.RepoURL, platformPath(platform, "release", r.Tag))
		msg, err := buildReleaseMessage(r, origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: r.ExternalID, Type: "release", Message: err.Error()})
			continue
		}
		releases = append(releases, r)
		messages = append(messages, msg)
		times = append(times, r.CreatedAt)
	}
	if len(messages) == 0 {
		return stats
	}
	hashes, err := commitFirstVersions(opts.Workspace, branch, messages, times)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: "release", Message: err.Error()})
		return stats
	}
	for i, r := range releases {
		mapping.Record(MappingKey(platform, "release", r.ExternalID), MappedItem{Hash: hashes[i], Branch: releasepkg.ReleaseBranch, Type: "release"})
		stats.Releases++
	}
	return stats
}

// executeReview writes the forks, the first version of each new pull request and the comments of the review plan, and returns the workspace value after the forks.
func executeReview(opts Options, plan *ReviewPlan, mapping *MappingFile) (Stats, gitmsg.Workspace) {
	stats := Stats{}
	ws := opts.Workspace
	if len(plan.Forks) > 0 {
		if opts.DryRun {
			stats.Forks = len(plan.Forks)
		} else {
			if opts.Verbose {
				for _, forkURL := range plan.Forks {
					fmt.Printf("  review  fork: %s\n", forkURL)
				}
			}
			var added int
			var err error
			ws, added, err = gitmsg.AddWorkspaceForks(opts.Workspace, plan.Forks)
			if err != nil {
				stats.Errors = append(stats.Errors, ImportError{Type: "fork", Message: err.Error()})
			} else {
				stats.Forks = added
			}
		}
	}
	platform := mapping.Source
	if opts.DryRun {
		for _, pr := range plan.PRs {
			if mapping.IsMapped(MappingKey(platform, "pr", pr.ExternalID)) {
				stats.Skipped++
			} else {
				stats.PRs++
			}
		}
		cs := executeItemComments(opts, plan.Comments, mapping, "pr", "pr-comment", "review", "pull-request", prContentByID(plan.PRs))
		stats.Comments += cs.Comments
		stats.Skipped += cs.Skipped
		return stats, ws
	}
	branch := review.ReviewBranch
	var prs []ImportPR
	var prMessages []string
	var prTimes []time.Time
	for _, pr := range plan.PRs {
		if mapping.IsMapped(MappingKey(platform, "pr", pr.ExternalID)) {
			stats.Skipped++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  review  PR #%d: %s\n", pr.Number, pr.Title)
		}
		// The forge's ids are the pull request's own tips; a local branch has moved since.
		baseTip, headTip := shortSHA(pr.BaseSHA), shortSHA(pr.HeadSHA)
		if baseTip == "" {
			baseTip = localBranchTip(opts.Workspace, pr.BaseBranch)
		}
		if headTip == "" && pr.HeadRepo == "" {
			headTip = localBranchTip(opts.Workspace, pr.HeadBranch)
		}
		origin := buildOrigin(pr.AuthorName, pr.AuthorEmail, pr.CreatedAt, platform, opts.RepoURL, platformPath(platform, "pr", pr.ExternalID))
		msg, err := buildPRMessage(pr.Title, pr.Body, pr.IsDraft, prBase(pr), baseTip, prHead(pr), headTip, pr.Reviewers, MapLabels(pr.Labels, opts.LabelMode), origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: pr.ExternalID, Type: "pr", Message: err.Error()})
			continue
		}
		prs = append(prs, pr)
		prTimes = append(prTimes, pr.CreatedAt)
		prMessages = append(prMessages, msg)
	}
	if len(prMessages) > 0 {
		hashes, err := commitFirstVersions(opts.Workspace, branch, prMessages, prTimes)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "pr", Message: err.Error()})
			return stats, ws
		}
		for i, pr := range prs {
			mapping.Record(MappingKey(platform, "pr", pr.ExternalID), MappedItem{Hash: hashes[i], Branch: review.ReviewBranch, Type: "pull-request"})
			stats.PRs++
		}
		flushMapping(opts, mapping)
	}
	// Comment phase: conversation comments ride their parent PRs
	cs := executeItemComments(opts, plan.Comments, mapping, "pr", "pr-comment", "review", "pull-request", prContentByID(plan.PRs))
	stats.Comments += cs.Comments
	stats.Skipped += cs.Skipped
	stats.Errors = append(stats.Errors, cs.Errors...)
	return stats, ws
}

// prBase returns the base reference of an imported pull request.
func prBase(pr ImportPR) string {
	return "#branch:" + pr.BaseBranch
}

// prHead returns the head reference of an imported pull request, with the URL of its fork when it has one.
func prHead(pr ImportPR) string {
	return pr.HeadRepo + "#branch:" + pr.HeadBranch
}

// mergeRecord returns the merge-base and the merge-head of a merged pull request from its merge commit, which it fetches when the clone lacks it, else the stored short id and baseTip; each is "" when it cannot be read.
func mergeRecord(opts Options, pr ImportPR, baseTip string) (string, string) {
	if pr.MergeCommit == "" {
		return "", ""
	}
	// A merged PR's diff anchors on the merge commit (merge-base = merge^1, merge-head = merge), which a shallow or partial clone fetches.
	ensureCommitPresent(opts.Workspace, opts.Address, pr.MergeCommit)
	mBase, mHead := "", shortSHA(pr.MergeCommit)
	if b, err := git.ReadRef(opts.Workspace.Dir, pr.MergeCommit+"^1"); err == nil {
		mBase = b
	}
	if h, err := git.ReadRef(opts.Workspace.Dir, pr.MergeCommit); err == nil {
		mHead = h
	}
	if mBase == "" {
		mBase = baseTip
	}
	return mBase, mHead
}

// shortSHA shortens a commit id to the 12 characters the protocol stores.
func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// localBranchTip reads a branch tip from the clone, falling back to its origin tracking ref.
func localBranchTip(ws gitmsg.Workspace, branch string) string {
	for _, ref := range []string{branch, "origin/" + branch} {
		if tip, err := git.ReadRef(ws.Dir, ref); err == nil && len(tip) >= 12 {
			return tip[:12]
		}
	}
	return ""
}

// ensureCommitPresent fetches the commit sha and its missing ancestors from address into the directory of ws under a local ref; a failed fetch changes nothing.
func ensureCommitPresent(ws gitmsg.Workspace, address protocol.Address, sha string) {
	if ws.Dir == "" || address == "" || sha == "" {
		return
	}
	// rev-parse of a full hash succeeds for an absent object, so the object itself is tested.
	if git.CommitExists(ws.Dir, sha) {
		return
	}
	if err := git.FetchRefspecFrom(ws.Dir, address, sha); err != nil {
		return
	}
	_ = git.WriteRef(ws.Dir, "refs/gitsocial/import/merge/"+sha, sha)
}

// stackEdge represents a detected parent/child stack relationship between two PRs.
type stackEdge struct {
	ChildExternalID  string
	ParentExternalID string
}

// detectStackEdges finds same-repo PRs whose base branch matches another PR's head branch.
// Returns parent/child pairs (ChildExternalID depends on ParentExternalID).
// Only considers open PRs — stack operations don't apply to merged/closed.
// Platform-agnostic: operates purely on ImportPR fields populated by any adapter.
func detectStackEdges(prs []ImportPR) []stackEdge {
	if len(prs) == 0 {
		return nil
	}
	byHead := make(map[string]ImportPR)
	for _, pr := range prs {
		if pr.HeadRepo != "" {
			continue
		}
		if _, exists := byHead[pr.HeadBranch]; !exists {
			byHead[pr.HeadBranch] = pr
		}
	}
	var edges []stackEdge
	for _, pr := range prs {
		if pr.State != "open" || pr.HeadRepo != "" {
			continue
		}
		parent, ok := byHead[pr.BaseBranch]
		if !ok || parent.Number == pr.Number {
			continue
		}
		edges = append(edges, stackEdge{
			ChildExternalID:  pr.ExternalID,
			ParentExternalID: parent.ExternalID,
		})
	}
	return edges
}

// executeSocial writes the posts and comments the social plan holds.
func executeSocial(opts Options, plan *SocialPlan, mapping *MappingFile) Stats {
	stats := Stats{}
	platform := mapping.Source
	if opts.DryRun {
		for _, post := range plan.Posts {
			if mapping.IsMapped(MappingKey(platform, "post", post.ExternalID)) {
				stats.Skipped++
			} else {
				stats.Posts++
			}
		}
		for _, comment := range plan.Comments {
			if commentAlreadyMapped(mapping, platform, comment) {
				stats.Skipped++
			} else if mapping.GetHash(MappingKey(platform, "post", comment.PostID)) == "" {
				stats.Skipped++
			} else {
				stats.Comments++
			}
		}
		return stats
	}
	repoURL := opts.Workspace.RepoURL
	branch, err := social.WriteBranch(opts.Workspace)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: "post", Message: err.Error()})
		return stats
	}
	// Phase 1: prepare post messages
	type postEntry struct {
		item    ImportPost
		message string
	}
	var postEntries []postEntry
	var postMessages []string
	var postTimes []time.Time
	for _, post := range plan.Posts {
		if mapping.IsMapped(MappingKey(platform, "post", post.ExternalID)) {
			stats.Skipped++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  social  post: %s\n", text.Fit(post.Content, 60))
		}
		origin := buildOrigin(post.AuthorName, post.AuthorEmail, post.CreatedAt, platform, opts.RepoURL, platformPath(platform, "post", post.ExternalID))
		msg, err := buildPostMessage(post.Content, origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: post.ExternalID, Type: "post", Message: err.Error()})
			continue
		}
		postEntries = append(postEntries, postEntry{item: post, message: msg})
		postMessages = append(postMessages, msg)
		postTimes = append(postTimes, post.CreatedAt)
	}
	// Phase 2: batch create post commits
	if len(postMessages) > 0 {
		postHashes, err := commitFirstVersions(opts.Workspace, branch, postMessages, postTimes)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "post", Message: err.Error()})
			return stats
		}
		// Phase 3: cache + mapping
		for i, entry := range postEntries {
			hash := postHashes[i]
			if err := social.InsertSocialItem(social.SocialItem{
				RepoURL: repoURL, Hash: hash, Branch: branch,
				Type: "post",
			}); err != nil {
				stats.Errors = append(stats.Errors, ImportError{Type: "post", Message: "cache: " + err.Error()})
				continue
			}
			key := MappingKey(platform, "post", entry.item.ExternalID)
			mapping.Record(key, MappedItem{Hash: hash, Branch: branch, Type: "post"})
			stats.Posts++
		}
		flushMapping(opts, mapping)
	}
	// Phase 4: commit comments in waves, so a reply is written after the parent comment it names
	// Build a lookup from post ExternalID to (hash, content) for ref sections
	postLookup := map[string]refSource{}
	for i, entry := range postEntries {
		if i < len(postMessages) {
			postLookup[entry.item.ExternalID] = refSource{
				content: entry.item.Content, authorName: entry.item.AuthorName,
				authorEmail: entry.item.AuthorEmail, createdAt: entry.item.CreatedAt,
			}
		}
	}
	commentLookup := commentContentByID(plan.Comments)
	pending := plan.Comments
	for len(pending) > 0 {
		ready, waiting := splitByMappedParent(pending, platform, mapping)
		if len(ready) == 0 {
			ready, waiting = flattenOrphanReplies(waiting), nil
		}
		cs := commitDiscussionComments(opts, ready, mapping, postLookup, commentLookup)
		stats.Comments += cs.Comments
		stats.Skipped += cs.Skipped
		stats.Errors = append(stats.Errors, cs.Errors...)
		pending = waiting
	}
	return stats
}

// mappedCommentHash returns the mapped hash of a comment by its external ID.
func mappedCommentHash(mapping *MappingFile, platform, externalID string) string {
	return mapping.GetHash(MappingKey(platform, "comment", externalID))
}

// commentAlreadyMapped reports whether a comment is already imported.
func commentAlreadyMapped(mapping *MappingFile, platform string, c ImportComment) bool {
	return mappedCommentHash(mapping, platform, c.ExternalID) != ""
}

// splitByMappedParent separates comments ready to commit from replies still waiting for their parent comment.
func splitByMappedParent(comments []ImportComment, platform string, mapping *MappingFile) (ready, waiting []ImportComment) {
	for _, c := range comments {
		if c.ParentID == "" || mappedCommentHash(mapping, platform, c.ParentID) != "" {
			ready = append(ready, c)
			continue
		}
		waiting = append(waiting, c)
	}
	return ready, waiting
}

// flattenOrphanReplies drops the parent of every reply whose parent comment was never imported.
func flattenOrphanReplies(comments []ImportComment) []ImportComment {
	out := make([]ImportComment, len(comments))
	for i, c := range comments {
		log.Warn("reply parent was not imported, attaching the reply to its post", "comment", c.ExternalID, "parent", c.ParentID)
		c.ParentID = ""
		out[i] = c
	}
	return out
}

// commitDiscussionComments writes one wave of discussion comments, a reply carrying reply-to for its parent comment.
func commitDiscussionComments(opts Options, comments []ImportComment, mapping *MappingFile, postLookup, commentLookup map[string]refSource) Stats {
	stats := Stats{}
	platform := mapping.Source
	repoURL := opts.Workspace.RepoURL
	branch := gitmsg.GetExtBranch(opts.Workspace.Dir, "social")
	authorName, authorEmail, err := git.GetAuthorIdentity(opts.Workspace.Dir)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: "comment", Message: "get author: " + err.Error()})
		return stats
	}
	now := opts.Workspace.Now
	type commentEntry struct {
		item       ImportComment
		message    string
		postHash   string
		parentHash string
	}
	var entries []commentEntry
	var messages []string
	var times []time.Time
	for _, comment := range comments {
		if commentAlreadyMapped(mapping, platform, comment) {
			stats.Skipped++
			continue
		}
		postHash := mapping.GetHash(MappingKey(platform, "post", comment.PostID))
		if postHash == "" {
			stats.Skipped++
			continue
		}
		parentHash := ""
		if comment.ParentID != "" {
			parentHash = mappedCommentHash(mapping, platform, comment.ParentID)
		}
		if opts.Verbose {
			fmt.Printf("  social  comment: %s\n", text.Fit(comment.Content, 60))
		}
		originalRef := protocol.CreateRef(protocol.RefTypeCommit, postHash, "", branch)
		// GITSOCIAL.md 1.3: a reply names its parent comment, then the thread's first post.
		replyToRef := ""
		var refs []protocol.Ref
		if parentHash != "" {
			replyToRef = protocol.CreateRef(protocol.RefTypeCommit, parentHash, "", branch)
			if src, ok := commentLookup[comment.ParentID]; ok {
				refs = append(refs, buildImportRef("social", "comment", replyToRef, src, authorName, authorEmail, now))
			}
		}
		if src, ok := postLookup[comment.PostID]; ok {
			refs = append(refs, buildImportRef("social", "post", originalRef, src, authorName, authorEmail, now))
		}
		commentPath := ""
		if comment.PostID != "" {
			commentPath = platformPath(platform, "post", comment.PostID) + "#discussioncomment-" + comment.ExternalID
		}
		origin := buildOrigin(comment.AuthorName, comment.AuthorEmail, comment.CreatedAt, platform, opts.RepoURL, commentPath)
		msg, err := buildCommentMessage(comment.Content, originalRef, replyToRef, refs, origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: comment.ExternalID, Type: "comment", Message: err.Error()})
			continue
		}
		entries = append(entries, commentEntry{item: comment, message: msg, postHash: postHash, parentHash: parentHash})
		messages = append(messages, msg)
		times = append(times, comment.CreatedAt)
	}
	if len(messages) == 0 {
		return stats
	}
	hashes, err := commitFirstVersions(opts.Workspace, branch, messages, times)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: "comment", Message: err.Error()})
		return stats
	}
	for i, entry := range entries {
		hash := hashes[i]
		var replyToRepoURL protocol.RepoID
		replyToBranch := ""
		if entry.parentHash != "" {
			replyToRepoURL, replyToBranch = repoURL, branch
		}
		if err := social.InsertSocialItem(social.SocialItem{
			RepoURL: repoURL, Hash: hash, Branch: branch,
			Type:            "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: repoURL != ""},
			OriginalHash:    entry.postHash,
			OriginalBranch:  branch,
			ReplyToRepoURL:  replyToRepoURL,
			ReplyToHash:     entry.parentHash,
			ReplyToBranch:   replyToBranch,
		}); err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: "comment", Message: "cache: " + err.Error()})
			continue
		}
		key := MappingKey(platform, "comment", entry.item.ExternalID)
		mapping.Record(key, MappedItem{Hash: hash, Branch: branch, Type: "comment"})
		stats.Comments++
	}
	return stats
}

// refSource is what a GitMsg-Ref snapshot of an imported parent needs: the
// content it quotes, plus the identity and time of whoever wrote that parent
// UPSTREAM. The importer's own identity signs the commit (GITMSG §1.9 keeps the
// real author in origin-* fields), but a reference section describes the item it
// points AT — recording the importer there attributes someone else's issue or
// pull request to whoever ran the import, in a trailer whose whole purpose
// (GITMSG §1.4) is reconstruction without fetching the referenced commit.
type refSource struct {
	content     string
	authorName  string
	authorEmail string
	createdAt   time.Time
}

// refIdentity returns the author, email and time a ref snapshot should carry,
// falling back to the importer's identity and the import time only when the
// source carries none — a reference trailer MUST have all three (GITMSG §1.4).
func refIdentity(src refSource, fallbackName, fallbackEmail string, fallbackTime time.Time) (string, string, string) {
	name, email, when := src.authorName, src.authorEmail, src.createdAt
	if name == "" && email == "" {
		name, email = fallbackName, fallbackEmail
	}
	if when.IsZero() {
		when = fallbackTime
	}
	return name, email, when.UTC().Format(time.RFC3339)
}

// issueContentByID maps issue external IDs to their full content for ref quoting.
func issueContentByID(issues []ImportIssue) map[string]refSource {
	m := make(map[string]refSource, len(issues))
	for _, issue := range issues {
		m[issue.ExternalID] = refSource{
			content: joinTitleBody(issue.Title, issue.Body), authorName: issue.AuthorName,
			authorEmail: issue.AuthorEmail, createdAt: issue.CreatedAt,
		}
	}
	return m
}

// commentContentByID maps comment external IDs to their content for ref quoting.
func commentContentByID(comments []ImportComment) map[string]refSource {
	m := make(map[string]refSource, len(comments))
	for _, c := range comments {
		m[c.ExternalID] = refSource{
			content: c.Content, authorName: c.AuthorName,
			authorEmail: c.AuthorEmail, createdAt: c.CreatedAt,
		}
	}
	return m
}

// buildImportRef builds the GitMsg-Ref snapshot of an imported parent item.
func buildImportRef(ext, itemType, ref string, src refSource, fallbackName, fallbackEmail string, fallbackTime time.Time) protocol.Ref {
	refAuthor, refEmail, refTime := refIdentity(src, fallbackName, fallbackEmail, fallbackTime)
	return protocol.Ref{
		Ext: ext, Author: refAuthor, Email: refEmail,
		Time: refTime, Ref: ref, V: "0.1.0",
		Fields:   map[string]string{"type": itemType},
		Metadata: protocol.QuoteContent(src.content),
	}
}

// prContentByID maps PR external IDs to their full content for ref quoting.
func prContentByID(prs []ImportPR) map[string]refSource {
	m := make(map[string]refSource, len(prs))
	for _, pr := range prs {
		m[pr.ExternalID] = refSource{
			content: joinTitleBody(pr.Title, pr.Body), authorName: pr.AuthorName,
			authorEmail: pr.AuthorEmail, createdAt: pr.CreatedAt,
		}
	}
	return m
}

// platformCommentFragment returns the URL fragment anchoring a conversation comment.
func platformCommentFragment(platform, commentID string) string {
	if platform == "gitlab" {
		return "#note_" + commentID
	}
	return "#issuecomment-" + commentID
}

// sortByItemAndTime returns comments ordered by original timestamp within each parent item.
func sortByItemAndTime(comments []ImportComment) []ImportComment {
	sorted := make([]ImportComment, len(comments))
	copy(sorted, comments)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].PostID == sorted[j].PostID {
			return sorted[i].CreatedAt.Before(sorted[j].CreatedAt)
		}
		return sorted[i].PostID < sorted[j].PostID
	})
	return sorted
}

// executeItemComments commits conversation comments as social comments on the
// social branch, each referencing its parent extension item (issue or PR) by
// canonical hash. Mirrors executeSocial's comment phase; parentContent maps
// parent external IDs in the current plan to their content for ref quoting.
func executeItemComments(opts Options, comments []ImportComment, mapping *MappingFile, parentKeyType, commentKeyType, parentExt, parentType string, parentContent map[string]refSource) Stats {
	stats := Stats{}
	if len(comments) == 0 {
		return stats
	}
	platform := mapping.Source
	if opts.DryRun {
		for _, c := range comments {
			_, parentInPlan := parentContent[c.PostID]
			switch {
			case mapping.IsMapped(MappingKey(platform, commentKeyType, c.ExternalID)):
				stats.Skipped++
			case !parentInPlan && mapping.GetHash(MappingKey(platform, parentKeyType, c.PostID)) == "":
				stats.Skipped++
			default:
				stats.Comments++
			}
		}
		return stats
	}
	repoURL := opts.Workspace.RepoURL
	branch, err := social.WriteBranch(opts.Workspace)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: commentKeyType, Message: err.Error()})
		return stats
	}
	parentBranch := gitmsg.GetExtBranch(opts.Workspace.Dir, parentExt)
	authorName, authorEmail, err := git.GetAuthorIdentity(opts.Workspace.Dir)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: commentKeyType, Message: "get author: " + err.Error()})
		return stats
	}
	now := opts.Workspace.Now
	type commentEntry struct {
		item       ImportComment
		message    string
		parentHash string
	}
	var entries []commentEntry
	var messages []string
	var times []time.Time
	for _, c := range sortByItemAndTime(comments) {
		if mapping.IsMapped(MappingKey(platform, commentKeyType, c.ExternalID)) {
			stats.Skipped++
			continue
		}
		parentHash := mapping.GetHash(MappingKey(platform, parentKeyType, c.PostID))
		if parentHash == "" {
			stats.Skipped++
			continue
		}
		if opts.Verbose {
			fmt.Printf("  %s  comment: %s\n", parentExt, text.Fit(c.Content, 60))
		}
		originalRef := protocol.CreateRef(protocol.RefTypeCommit, parentHash, "", parentBranch)
		// Build GitMsg-Ref section for the parent item
		var refs []protocol.Ref
		if src, ok := parentContent[c.PostID]; ok {
			refs = append(refs, buildImportRef(parentExt, parentType, originalRef, src, authorName, authorEmail, now))
		}
		commentPath := platformPath(platform, parentKeyType, c.PostID) + platformCommentFragment(platform, c.ExternalID)
		origin := buildOrigin(c.AuthorName, c.AuthorEmail, c.CreatedAt, platform, opts.RepoURL, commentPath)
		msg, err := buildCommentMessage(c.Content, originalRef, "", refs, origin)
		if err != nil {
			stats.Errors = append(stats.Errors, ImportError{ExternalID: c.ExternalID, Type: commentKeyType, Message: err.Error()})
			continue
		}
		entries = append(entries, commentEntry{item: c, message: msg, parentHash: parentHash})
		messages = append(messages, msg)
		times = append(times, c.CreatedAt)
	}
	if len(messages) == 0 {
		return stats
	}
	hashes, err := commitFirstVersions(opts.Workspace, branch, messages, times)
	if err != nil {
		stats.Errors = append(stats.Errors, ImportError{Type: commentKeyType, Message: err.Error()})
		return stats
	}
	for i, entry := range entries {
		hash := hashes[i]
		if err := social.InsertSocialItem(social.SocialItem{
			RepoURL: repoURL, Hash: hash, Branch: branch,
			Type:            "comment",
			OriginalRepoURL: sql.Null[protocol.RepoID]{V: repoURL, Valid: true},
			OriginalHash:    entry.parentHash,
			OriginalBranch:  parentBranch,
		}); err != nil {
			stats.Errors = append(stats.Errors, ImportError{Type: commentKeyType, Message: "cache: " + err.Error()})
			continue
		}
		mapping.Record(MappingKey(platform, commentKeyType, entry.item.ExternalID), MappedItem{Hash: hash, Branch: branch, Type: commentKeyType})
		stats.Comments++
	}
	return stats
}

// sortedCSV normalizes a comma-separated string by sorting its elements.
func sortedCSV(s string) string {
	if s == "" {
		return ""
	}
	parts := strings.Split(s, ",")
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// skipByUpdatedAt returns true if the item's platform UpdatedAt matches the stored mapping timestamp,
// meaning the item hasn't changed since we last synced.
func skipByUpdatedAt(mapping *MappingFile, key string, platformUpdatedAt time.Time) bool {
	if platformUpdatedAt.IsZero() {
		return false
	}
	stored := mapping.GetUpdatedAt(key)
	if stored == "" {
		return false
	}
	return stored == platformUpdatedAt.Format(time.RFC3339)
}

// parseRefComponents reads a commit reference that the import wrote, through resolve.RefKey in defaultRepoURL, with defaultBranch as the hint of a reference that has none.
func parseRefComponents(ref string, defaultRepoURL protocol.RepoID, defaultBranch string) protocol.ResolvedRef {
	key, ok := resolve.RefKey(ref, defaultRepoURL)
	if !ok {
		return protocol.ResolvedRef{}
	}
	key.Branch = cmp.Or(key.Branch, defaultBranch)
	return key
}

// platformPath returns the platform-specific URL path for an imported item.
func platformPath(platform, itemType, id string) string {
	if platform == "gitlab" {
		switch itemType {
		case "milestone":
			return "-/milestones/" + id
		case "issue":
			return "-/issues/" + id
		case "release":
			return "-/releases/" + id
		case "pr":
			return "-/merge_requests/" + id
		}
	}
	switch itemType {
	case "milestone":
		return "milestone/" + id
	case "issue":
		return "issues/" + id
	case "release":
		return "releases/tag/" + id
	case "pr":
		return "pull/" + id
	case "post":
		return "discussions/" + id
	case "comment":
		return "discussions/" + id
	}
	return id
}

// buildOrigin constructs provenance metadata for imported content.
func buildOrigin(authorName, authorEmail string, createdAt time.Time, platform string, repoURL protocol.RepoID, path string) *protocol.Origin {
	origin := &protocol.Origin{
		AuthorName:  authorName,
		AuthorEmail: authorEmail,
		Platform:    platform,
	}
	if !createdAt.IsZero() {
		origin.Time = createdAt.UTC().Format(time.RFC3339)
	}
	if path != "" {
		origin.URL = string(repoURL) + "/" + path
	}
	if origin.AuthorName == "" && origin.AuthorEmail == "" && origin.Time == "" && origin.URL == "" {
		return nil
	}
	return origin
}

// buildStateChangeOrigin constructs provenance metadata for state-change commits (merge, close).
func buildStateChangeOrigin(authorName, authorEmail string, timestamp time.Time, platform string, repoURL protocol.RepoID, path string) *protocol.Origin {
	origin := &protocol.Origin{
		AuthorName:  authorName,
		AuthorEmail: authorEmail,
		Platform:    platform,
	}
	if !timestamp.IsZero() {
		origin.Time = timestamp.UTC().Format(time.RFC3339)
	}
	if path != "" {
		origin.URL = string(repoURL) + "/" + path
	}
	if origin.AuthorName == "" && origin.AuthorEmail == "" && origin.Time == "" && origin.URL == "" {
		return nil
	}
	return origin
}

// resolveIssueRef converts one external issue ID to a commit ref via the mapping file, or "" when it is not mapped.
func resolveIssueRef(id, platform string, mapping *MappingFile) string {
	if hash := mapping.GetHash(MappingKey(platform, "issue", id)); len(hash) >= 12 {
		return "#commit:" + hash[:12]
	}
	return ""
}

// resolveIssueLinks converts external issue IDs to commit refs via the mapping file.
func resolveIssueLinks(ids []string, platform string, mapping *MappingFile) []string {
	var refs []string
	for _, id := range ids {
		if ref := resolveIssueRef(id, platform, mapping); ref != "" {
			refs = append(refs, ref)
		}
	}
	return refs
}

// issueOrderTopDown orders issues so that each parent in the set comes before its children; the issues of a parent cycle come last, with no parent.
func issueOrderTopDown(issues []ImportIssue) []ImportIssue {
	inSet := make(map[string]bool, len(issues))
	for _, issue := range issues {
		inSet[issue.ExternalID] = true
	}
	emitted := make(map[string]bool, len(issues))
	ordered := make([]ImportIssue, 0, len(issues))
	pending := issues
	for len(pending) > 0 {
		var waiting []ImportIssue
		for _, issue := range pending {
			if issue.ParentID == "" || !inSet[issue.ParentID] || emitted[issue.ParentID] {
				ordered = append(ordered, issue)
				emitted[issue.ExternalID] = true
				continue
			}
			waiting = append(waiting, issue)
		}
		if len(waiting) == len(pending) {
			for _, issue := range waiting {
				log.Debug("issue parent cycle, importing the issue without a parent", "issue", issue.ExternalID, "parent", issue.ParentID)
				issue.ParentID = ""
				ordered = append(ordered, issue)
			}
			break
		}
		pending = waiting
	}
	return ordered
}

// toPMLabels parses scope/value label strings into PM labels.
func toPMLabels(labels []string) []pm.Label {
	out := make([]pm.Label, 0, len(labels))
	for _, l := range labels {
		parts := strings.SplitN(l, "/", 2)
		if len(parts) == 2 {
			out = append(out, pm.Label{Scope: parts[0], Value: parts[1]})
		} else {
			out = append(out, pm.Label{Value: l})
		}
	}
	return out
}
