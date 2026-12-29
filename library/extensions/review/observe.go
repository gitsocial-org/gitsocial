// observe.go - Branch observation: the live remote tip of every open pull request's branches
package review

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// branchObservation is a snapshot of one (repo_url, branch) pair.
type branchObservation struct {
	RepoURL    protocol.RepoID
	Branch     string
	Tip        string
	Exists     bool
	ObservedAt time.Time
}

// refreshOpenPRBranches records the live remote tip of every branch an open pull request names.
func refreshOpenPRBranches(ws gitmsg.Workspace) error {
	if ws.RepoURL == "" {
		return nil
	}
	branch := ReviewBranch
	res := getPullRequestsWithForks(ws, branch, []string{"open"}, "", 0)
	if !res.Success {
		return errors.New(res.Error.Message)
	}
	seen := make(map[[2]string]struct{})
	rows := make([]branchObservation, 0, len(res.Data)*2)
	collect := func(ref string, prRepo protocol.RepoID) {
		repoURL, branch := resolve.BranchTarget(ref, prRepo)
		key := [2]string{string(repoURL), branch}
		if _, ok := seen[key]; ok || branch == "" {
			return
		}
		seen[key] = struct{}{}
		rows = append(rows, observeBranch(ws, repoURL, branch))
	}
	for _, pr := range res.Data {
		collect(pr.Head, pr.Repository)
		collect(pr.Base, pr.Repository)
	}
	return upsertBranchObservations(rows)
}

// ObserveLivePR resolves both sides of one pull request against the remote, now.
func ObserveLivePR(ws gitmsg.Workspace, pr PullRequest) *PRObservation {
	headRepo, headBranch := resolve.BranchTarget(pr.Head, pr.Repository)
	baseRepo, baseBranch := resolve.BranchTarget(pr.Base, pr.Repository)
	if headBranch == "" && baseBranch == "" {
		return nil
	}
	obs := &PRObservation{HeadExists: true, BaseExists: true}
	if headBranch != "" {
		obs.HeadTip, obs.HeadExists = resolveTipShortObs(ws, headRepo, headBranch)
	}
	if baseBranch != "" {
		obs.BaseTip, obs.BaseExists = resolveTipShortObs(ws, baseRepo, baseBranch)
	}
	return obs
}

// PRObservation is what one pull request's head and base look like on their remotes.
type PRObservation struct {
	HeadTip    string
	HeadExists bool
	BaseTip    string
	BaseExists bool
}

// PRObservationFromCache reads the stored observations for a pull request, nil when it has none.
func PRObservationFromCache(pr PullRequest) *PRObservation {
	headRepo, headBranch := resolve.BranchTarget(pr.Head, pr.Repository)
	baseRepo, baseBranch := resolve.BranchTarget(pr.Base, pr.Repository)
	headObs, _ := getBranchObservation(headRepo, headBranch)
	baseObs, _ := getBranchObservation(baseRepo, baseBranch)
	if headObs == nil && baseObs == nil {
		return nil
	}
	out := &PRObservation{HeadExists: true, BaseExists: true}
	if headObs != nil {
		out.HeadTip = headObs.Tip
		out.HeadExists = headObs.Exists
	}
	if baseObs != nil {
		out.BaseTip = baseObs.Tip
		out.BaseExists = baseObs.Exists
	}
	return out
}

// observeBranch resolves the live tip of (repoURL, branch) for upsert, observed at the time of the command.
func observeBranch(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string) branchObservation {
	tip, err := resolveBranchTip(ws, repoURL, branch)
	obs := branchObservation{
		RepoURL:    repoURL,
		Branch:     branch,
		Exists:     err == nil && tip != "",
		ObservedAt: ws.Now,
	}
	if obs.Exists {
		if len(tip) > 12 {
			tip = tip[:12]
		}
		obs.Tip = tip
	}
	return obs
}

// resolveTipShortObs returns a 12-character remote tip, with no local fallback so a deletion surfaces, and whether the branch exists.
func resolveTipShortObs(ws gitmsg.Workspace, repoURL protocol.RepoID, branch string) (string, bool) {
	tip, err := resolveBranchTip(ws, repoURL, branch)
	if err != nil || tip == "" {
		return "", false
	}
	if len(tip) > 12 {
		tip = tip[:12]
	}
	return tip, true
}

// upsertBranchObservations writes the observation rows in one transaction.
func upsertBranchObservations(rows []branchObservation) error {
	if len(rows) == 0 {
		return nil
	}
	return cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		stmt, err := tx.Prepare(`
            INSERT INTO review_branch_observations
                (repo_url, branch, tip, branch_exists, observed_at)
            VALUES (?, ?, ?, ?, ?)
            ON CONFLICT(repo_url, branch) DO UPDATE SET
                tip = excluded.tip,
                branch_exists = excluded.branch_exists,
                observed_at = excluded.observed_at`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range rows {
			_, err := stmt.Exec(
				r.RepoURL, r.Branch,
				nullableTip(r.Tip),
				boolToInt(r.Exists),
				r.ObservedAt.Format(time.RFC3339),
			)
			if err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}

// getBranchObservation reads one observation, returning cache.ErrNotFound when none was recorded.
func getBranchObservation(repoURL protocol.RepoID, branch string) (*branchObservation, error) {
	if repoURL == "" || branch == "" {
		return nil, cache.ErrNotFound
	}
	return cache.QueryLocked(func(db *sql.DB) (*branchObservation, error) {
		row := db.QueryRow(`
            SELECT repo_url, branch, tip, branch_exists, observed_at
            FROM review_branch_observations
            WHERE repo_url = ? AND branch = ?`,
			repoURL, branch)
		var obs branchObservation
		var tip sql.NullString
		var exists int
		var observedAt string
		if err := row.Scan(&obs.RepoURL, &obs.Branch, &tip, &exists, &observedAt); err != nil {
			return nil, err
		}
		obs.Tip = tip.String
		obs.Exists = exists == 1
		obs.ObservedAt, _ = time.Parse(time.RFC3339, observedAt)
		return &obs, nil
	})
}

// nullableTip stores an empty tip as NULL, which is how a missing branch reads.
func nullableTip(s string) sql.NullString {
	return sql.NullString{String: s, Valid: strings.TrimSpace(s) != ""}
}

// LocalKnownBranches lists a repository's branches seen in observations or on an open pull request.
func LocalKnownBranches(repoURL protocol.RepoID) []string {
	if repoURL == "" {
		return nil
	}
	branches, _ := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		set := make(map[string]struct{})
		obsRows, err := db.Query(`
            SELECT branch FROM review_branch_observations
            WHERE repo_url = ? AND branch_exists = 1`, repoURL)
		if err == nil {
			for obsRows.Next() {
				var b string
				if obsRows.Scan(&b) == nil && b != "" {
					set[b] = struct{}{}
				}
			}
			obsRows.Close()
		}
		open, args := cache.StateIn("state", []string{string(PRStateOpen)})
		refRows, err := db.Query(`
            SELECT repo_url, base FROM review_items WHERE type = 'pull-request' AND `+open+`
            UNION
            SELECT repo_url, head FROM review_items WHERE type = 'pull-request' AND `+open, append(args, args...)...)
		if err == nil {
			for refRows.Next() {
				var prRepo protocol.RepoID
				var ref sql.NullString
				if refRows.Scan(&prRepo, &ref) != nil {
					continue
				}
				if repo, branch := resolve.BranchTarget(ref.String, prRepo); branch != "" && repo == repoURL {
					set[branch] = struct{}{}
				}
			}
			refRows.Close()
		}
		out := make([]string, 0, len(set))
		for b := range set {
			out = append(out, b)
		}
		sort.Strings(out)
		return out, nil
	})
	return branches
}

// IsHeadUnpushed reports whether the pull request's head tip is missing from its remote, by the rule of UnpushedHeads.
func IsHeadUnpushed(ws gitmsg.Workspace, pr PullRequest) bool {
	return UnpushedHeads(ws, []PullRequest{pr})[pr.ID]
}

// UnpushedHeads gives the ID of each open pull request whose observed head tip differs from its head tip and is not on its remote: each head of another repository, and a head of the workspace whose tip only its local branch has, read for all the heads in one batch of git.
func UnpushedHeads(ws gitmsg.Workspace, prs []PullRequest) map[string]bool {
	out := map[string]bool{}
	var local []PullRequest
	var branches []string
	for _, pr := range prs {
		if pr.State != PRStateOpen || pr.HeadTip == "" {
			continue
		}
		repoURL, branch := resolve.BranchTarget(pr.Head, pr.Repository)
		if branch == "" {
			continue
		}
		obs, err := getBranchObservation(repoURL, branch)
		if err != nil || obs == nil || !obs.Exists || obs.Tip == "" || obs.Tip == pr.HeadTip {
			continue
		}
		if repoURL != ws.RepoURL {
			out[pr.ID] = true
			continue
		}
		local, branches = append(local, pr), append(branches, branch)
	}
	if len(local) == 0 {
		return out
	}
	unpushed, read, err := git.UnpushedOfBranches(ws.Dir, branches)
	if err != nil {
		return out
	}
	for i, pr := range local {
		if _, ahead := unpushed[pr.HeadTip]; ahead && read[branches[i]] {
			out[pr.ID] = true
		}
	}
	return out
}

// UnpushedHeadsOf gives, by its reference, each pull request of the references whose head is unpushed by the rule of UnpushedHeads; a reference of no pull request has no entry, and the read sets no unpushed mark.
func UnpushedHeadsOf(ws gitmsg.Workspace, refs []string) map[string]bool {
	var prs []PullRequest
	var named []string
	for _, ref := range refs {
		if item, err := pullRequestItem(ws, ref, false); err == nil {
			prs, named = append(prs, ReviewItemToPullRequest(*item)), append(named, ref)
		}
	}
	unpushed := UnpushedHeads(ws, prs)
	out := map[string]bool{}
	for i, pr := range prs {
		if unpushed[pr.ID] {
			out[named[i]] = true
		}
	}
	return out
}

// UnpushedHeadBranches counts the unpushed commits on each workspace head an open pull request names.
func UnpushedHeadBranches(ws gitmsg.Workspace, remote string) (map[string]int, error) {
	wsURL := ws.RepoURL
	if wsURL == "" {
		return nil, nil
	}
	branch := ReviewBranch
	res := getPullRequests(wsURL, branch, []string{"open"}, "", 0)
	if !res.Success {
		return nil, errors.New(res.Error.Message)
	}
	out := make(map[string]int)
	seen := make(map[string]bool)
	for _, pr := range res.Data {
		parsed := protocol.ParseRef(pr.Head)
		if parsed.Type != protocol.RefTypeBranch || parsed.Value == "" {
			continue
		}
		if parsed.Repository != "" && parsed.Repository != wsURL {
			continue
		}
		if seen[parsed.Value] {
			continue
		}
		seen[parsed.Value] = true
		unpushed, err := git.UnpushedOnBranch(ws.Dir, parsed.Value, remote)
		if err != nil || len(unpushed) == 0 {
			continue
		}
		out[parsed.Value] = len(unpushed)
	}
	return out, nil
}
