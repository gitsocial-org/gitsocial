// wait.go - The wait of a fetch for a remote that does not answer: the rule by time, the transfer failure and the three sets of a pass
package fetch

import (
	"errors"
	"os"
	"slices"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

const (
	waitAfterSpan = time.Hour
	waitAfterTry  = 24 * time.Hour
	longAbsence   = 30 * 24 * time.Hour
	waitWhenLong  = 7 * 24 * time.Hour
)

// transferError marks the error of a git fetch process that asked a remote, and keeps its text.
type transferError struct{ err error }

// Error returns the text of the marked error.
func (e transferError) Error() string { return e.err.Error() }

// Unwrap returns the marked error.
func (e transferError) Unwrap() error { return e.err }

// mustWait reports whether a fetch of the workspace does not ask the remote of a fact: while its failures span under one hour each fetch asks, then one time in a day, and after 30 days one time in 7 days.
func mustWait(ws gitmsg.Workspace, fact cache.NoAnswer) bool {
	sinceTry := ws.Now.Sub(fact.Last)
	switch {
	case fact.Last.Sub(fact.Since) < waitAfterSpan:
		return false
	case ws.Now.Sub(fact.Since) > longAbsence:
		return sinceTry < waitWhenLong
	default:
		return sinceTry < waitAfterTry
	}
}

// readNoAnswers returns the facts for one pass; a failed read gives none, so the pass asks each remote.
func readNoAnswers() map[protocol.RepoID]cache.NoAnswer {
	facts, err := cache.GetNoAnswers()
	if err != nil {
		log.Warn("read the remotes that do not answer", "error", err)
	}
	return facts
}

// clearNoAnswer deletes the fact of a remote that answered.
func clearNoAnswer(repoURL protocol.RepoID) {
	if err := cache.ClearNoAnswer(repoURL); err != nil {
		log.Warn("clear the fact of a remote that answers", "repo", repoURL, "error", err)
	}
}

// addAnswered returns the stats with the remote in Answered, and deletes the fact that the pass read for it.
func addAnswered(stats Stats, repoURL protocol.RepoID, facts map[protocol.RepoID]cache.NoAnswer) Stats {
	if slices.Contains(stats.Answered, repoURL) {
		return stats
	}
	if _, ok := facts[repoURL]; ok {
		clearNoAnswer(repoURL)
	}
	stats.Answered = append(stats.Answered, repoURL)
	return stats
}

// addError returns the stats with the error of a repository, also in Unanswered when its transfer failed.
func addError(stats Stats, repoURL protocol.RepoID, err error) Stats {
	entry := repositoryError(repoURL, err)
	stats.Errors = append(stats.Errors, entry)
	if errors.As(err, new(transferError)) {
		stats.Unanswered = withEntry(stats.Unanswered, repoURL, entry.Error)
	}
	return stats
}

// memberWaits reports whether the member pass does not ask a member with a fact, and then runs the identity pass on its store when one exists; a member that is a clone of the cache does not wait.
func memberWaits(ws gitmsg.Workspace, cacheDir string, repoURL protocol.RepoID, facts map[protocol.RepoID]cache.NoAnswer) bool {
	fact, ok := facts[repoURL]
	if !ok || !mustWait(ws, fact) || WorkspaceClone(ws, repoURL) != "" {
		return false
	}
	storageDir := storage.GetStorageDir(cacheDir, repoURL)
	if _, err := os.Stat(storageDir); err == nil {
		identity.CheckRepository(storageDir, repoURL)
	}
	return true
}

// splitWaiting splits the forks into those that the fork pass asks and the facts of those that wait; with noWait none waits.
func splitWaiting(ws gitmsg.Workspace, forks []protocol.RepoID, facts map[protocol.RepoID]cache.NoAnswer, noWait bool) ([]protocol.RepoID, map[protocol.RepoID]cache.NoAnswer) {
	asked := make([]protocol.RepoID, 0, len(forks))
	var waiting map[protocol.RepoID]cache.NoAnswer
	for _, forkURL := range forks {
		if fact, ok := facts[forkURL]; ok && !noWait && mustWait(ws, fact) {
			log.Debug("wait for a remote that does not answer", "fork", forkURL)
			waiting = withEntry(waiting, forkURL, fact)
			continue
		}
		asked = append(asked, forkURL)
	}
	return asked, waiting
}

// withFirstAnswers returns the stats of the pass after a repair with the answers of the pass before it: each fork that answered in one of the two is in Answered alone, and each that only failed in the transfer in Unanswered.
func withFirstAnswers(stats, first Stats) Stats {
	for repoURL, errorText := range first.Unanswered {
		if stats.Unanswered[repoURL] == "" {
			stats.Unanswered = withEntry(stats.Unanswered, repoURL, errorText)
		}
	}
	for _, repoURL := range first.Answered {
		stats = addAnswered(stats, repoURL, nil)
	}
	for _, repoURL := range stats.Answered {
		delete(stats.Unanswered, repoURL)
	}
	return stats
}

// withEntry sets an entry of a map with a repository as its key, and makes the map when it is nil.
func withEntry[V any](entries map[protocol.RepoID]V, repoURL protocol.RepoID, value V) map[protocol.RepoID]V {
	if entries == nil {
		entries = map[protocol.RepoID]V{}
	}
	entries[repoURL] = value
	return entries
}
