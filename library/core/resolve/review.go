// review.go - The draft flag, the feedback of a pull request, the latest verdict of each reviewer and the review summary (GITREVIEW.md 1.2, 1.3 and 1.8)
package resolve

import (
	"cmp"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// Verdict is the reviewer email, review state, time and hash of a review.
type Verdict struct {
	Email, State string
	Time         int64
	Hash         string
}

// ReviewerState is one reviewer of a pull request: its reviewer key, the state of its latest review or commented when its feedback has no verdict, and the time of that review or of its latest feedback.
type ReviewerState struct {
	Email string `json:"email"`
	State string `json:"state"`
	Time  int64  `json:"time"`
}

// Summary is the review state of a pull request: the counts of the latest verdicts, the declared reviewers with no latest review, blocked, approved, and each reviewer that wrote a feedback.
type Summary struct {
	Approved         int             `json:"approved"`
	ChangesRequested int             `json:"changesRequested"`
	Pending          int             `json:"pending"`
	IsBlocked        bool            `json:"isBlocked"`
	IsApproved       bool            `json:"isApproved"`
	Reviewers        []ReviewerState `json:"reviewers"`
}

// IsVerdict reports whether a review-state is a verdict (GITREVIEW.md 1.8): approved or changes-requested, in this case; any other state is a comment.
func IsVerdict(state string) bool {
	return state == "approved" || state == "changes-requested"
}

// CanReview reports whether a feedback of feedbackRepo can give a verdict on a pull request of prRepo (GITREVIEW.md 1.8): the two are one repository, or both are in the trusted set; the strings are repository identities, compared as they are.
func CanReview(feedbackRepo, prRepo protocol.RepoID, trusted []protocol.RepoID) bool {
	return feedbackRepo == prRepo || slices.Contains(trusted, feedbackRepo) && slices.Contains(trusted, prRepo)
}

// LatestVerdicts keeps, for each reviewer key, the item of the latest review; the caller does not pass a retracted review.
func LatestVerdicts[T any](items []T, verdict func(T) Verdict) map[string]T {
	latest := map[string]T{}
	times := map[string]Verdict{}
	for _, item := range items {
		v := verdict(item)
		if !IsVerdict(v.State) {
			continue
		}
		key := PersonKey(v.Email)
		if prev, ok := times[key]; !ok || LaterVersion(v.Time, v.Hash, prev.Time, prev.Hash) {
			latest[key], times[key] = item, v
		}
	}
	return latest
}

// ReviewSummary returns the review state of a pull request from its live feedback, each as a Verdict, and its declared reviewers (GITREVIEW.md 1.8): blocked when a latest verdict requests changes, approved when it has a latest verdict, is not blocked and each declared reviewer has a latest review; a reviewer declared more than one time is one reviewer by its key; the reviewers run by time, then by key.
func ReviewSummary(feedback []Verdict, reviewers []string) Summary {
	latest := LatestVerdicts(feedback, func(v Verdict) Verdict { return v })
	s := Summary{Reviewers: []ReviewerState{}}
	for _, v := range latest {
		if v.State == "approved" {
			s.Approved++
		} else {
			s.ChangesRequested++
		}
	}
	declared := map[string]bool{}
	for _, email := range reviewers {
		if key := PersonKey(email); key != "" && !declared[key] {
			declared[key] = true
			if _, ok := latest[key]; !ok {
				s.Pending++
			}
		}
	}
	s.IsBlocked = s.ChangesRequested > 0
	s.IsApproved = s.Approved > 0 && !s.IsBlocked && s.Pending == 0
	acted := map[string]int64{}
	var keys []string
	for _, v := range feedback {
		key := PersonKey(v.Email)
		if t, ok := acted[key]; !ok || v.Time >= t {
			if !ok {
				keys = append(keys, key)
			}
			acted[key] = v.Time
		}
	}
	for _, key := range keys {
		r := ReviewerState{Email: key, State: "commented", Time: acted[key]}
		if v, ok := latest[key]; ok {
			r.State, r.Time = v.State, v.Time
		}
		s.Reviewers = append(s.Reviewers, r)
	}
	slices.SortStableFunc(s.Reviewers, func(a, b ReviewerState) int {
		return cmp.Or(cmp.Compare(a.Time, b.Time), strings.Compare(a.Email, b.Email))
	})
	return s
}

// IsDraft reports whether a pull request shows as a draft: its draft field is true and its state is open; a closed or merged pull request that kept the field is no draft.
func IsDraft(state, draft string) bool {
	return draft == "true" && ItemState(state) == "open"
}

// reviewType returns the type of a review item, the default of review when its header names none, and "" for an item of another extension.
func reviewType(entries []Entry, it Item) string {
	if entries[it.Versions[0]].Ext != "review" {
		return ""
	}
	return cmp.Or(it.Fields["type"], DefaultType("review"))
}

// BranchTarget returns the repository identity and the name of the branch that a base or head field of a message of messageRepo names (GITMSG.md 1.3, GITREVIEW.md 1.2): a relative #branch: reference and a bare name with no # name a branch of messageRepo, a full reference names the identity of its repository part; a repository part that normalizes to nothing, another reference type, and a name that is empty or holds a space or a # name none.
func BranchTarget(ref string, messageRepo protocol.RepoID) (repo protocol.RepoID, branch string) {
	part, rest, ok := strings.Cut(ref, "#")
	if ok {
		if branch, ok = strings.CutPrefix(rest, "branch:"); !ok {
			return "", ""
		}
	} else {
		part, branch = "", ref
	}
	if branch == "" || strings.ContainsAny(branch, "# \t\n\r\v\f") {
		return "", ""
	}
	if part == "" {
		return messageRepo, branch
	}
	if repo = protocol.NormalizeURL(part); repo == "" {
		return "", ""
	}
	return repo, branch
}

// BranchLabel returns the label of a base or head field of a message of messageRepo: the branch name for a branch of messageRepo, the identity of another repository with no scheme, a colon and the branch, and the field as it is when BranchTarget reads no branch.
func BranchLabel(ref string, messageRepo protocol.RepoID) string {
	repo, branch := BranchTarget(ref, messageRepo)
	if branch == "" {
		return ref
	}
	if repo == messageRepo {
		return branch
	}
	return protocol.IdentityWithoutScheme(repo) + ":" + branch
}

// PullRequestRef returns the commit reference that a pull-request field names: the field, with a reference #unknown:<hash>, which a writer gives for a bare hash, read as #commit:<hash>.
func PullRequestRef(ref string) string {
	if hash, ok := strings.CutPrefix(ref, "#unknown:"); ok {
		return "#commit:" + hash
	}
	return ref
}

// Feedback returns, for each item, the index of the pull request it is a feedback of, -1 for none (GITREVIEW.md 1.3): the pull-request field of a review feedback, read through PullRequestRef, names a pull request of the set by a reference that RefTarget reads in repoURL, or the fork original that a pull request of the set adopts, read in the repository of that original (GITMSG.md 1.5); the original field is not read.
func Feedback(entries []Entry, items []Item, repoURL protocol.RepoID) []int {
	byKey := map[string]int{}
	// adopters are the pull requests of the set that adopt a fork original, and origins the repository and the hash of each original.
	var adopters []int
	var origins []protocol.CommitKey
	for i, it := range items {
		if reviewType(entries, it) != "pull-request" {
			continue
		}
		if key := entryKey(entries[it.Versions[0]]); byKey[key] == 0 {
			byKey[key] = i + 1
		}
		if adopts := it.Fields["adopts"]; adopts != "" {
			repo := repoURL
			if part, _, _ := strings.Cut(adopts, "#"); part != "" {
				repo = protocol.NormalizeURL(part)
			}
			if hash := RefTarget(adopts, repo); hash != "" {
				adopters, origins = append(adopters, i), append(origins, protocol.CommitKey{RepoURL: repo, Hash: hash})
			}
		}
	}
	out := make([]int, len(items))
	for i, it := range items {
		out[i] = -1
		if reviewType(entries, it) != "feedback" {
			continue
		}
		ref := PullRequestRef(it.Fields["pull-request"])
		if pr := byKey[RefTarget(ref, repoURL)] - 1; pr >= 0 && pr != i {
			out[i] = pr
			continue
		}
		for k, a := range adopters {
			if a != i && RefTarget(ref, origins[k].RepoURL) == origins[k].Hash {
				out[i] = a
				break
			}
		}
	}
	return out
}
