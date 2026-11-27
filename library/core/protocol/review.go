// review.go - The latest verdict of each reviewer of a pull request (GITREVIEW.md 1.8)
package protocol

import "strings"

// Verdict is the reviewer email, review state, time and hash of a review.
type Verdict struct {
	Email, State string
	Time         int64
	Hash         string
}

// ReviewerKey is the key of a reviewer: the email in lower case with no outer spaces.
func ReviewerKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// LatestVerdicts keeps, for each reviewer key, the item of the latest review; the caller does not pass a retracted review.
func LatestVerdicts[T any](items []T, verdict func(T) Verdict) map[string]T {
	latest := map[string]T{}
	times := map[string]Verdict{}
	for _, item := range items {
		v := verdict(item)
		if v.State != "approved" && v.State != "changes-requested" {
			continue
		}
		key := ReviewerKey(v.Email)
		if prev, ok := times[key]; !ok || LaterVersion(v.Time, v.Hash, prev.Time, prev.Hash) {
			latest[key], times[key] = item, v
		}
	}
	return latest
}
