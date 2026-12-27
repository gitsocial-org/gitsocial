// no_answer.go - The fact of a remote that does not answer, one row for each repository
package cache

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// noAnswerKey is the reserved key of the fact in core_repository_meta.
const noAnswerKey = "no_answer"

// NoAnswer is the fact of a remote that does not answer: the first and the last failure in a row, their count and the last error.
type NoAnswer struct {
	Since time.Time `json:"since"`
	Last  time.Time `json:"last"`
	Count int       `json:"count"`
	Error string    `json:"error"`
}

// GetNoAnswers returns the fact of each repository whose remote does not answer; a value that cannot be read or has no first time is no fact.
func GetNoAnswers() (map[protocol.RepoID]NoAnswer, error) {
	return QueryLocked(func(db *sql.DB) (map[protocol.RepoID]NoAnswer, error) {
		rows, err := db.Query(`SELECT repo_url, value FROM core_repository_meta WHERE key = ?`, noAnswerKey)
		if err != nil {
			return nil, fmt.Errorf("query no answer facts: %w", err)
		}
		defer rows.Close()
		facts := map[protocol.RepoID]NoAnswer{}
		for rows.Next() {
			var repoURL protocol.RepoID
			var value string
			if err := rows.Scan(&repoURL, &value); err != nil {
				return nil, fmt.Errorf("scan no answer fact: %w", err)
			}
			if fact, ok := parseNoAnswer(value); ok {
				facts[repoURL] = fact
			} else {
				log.Debug("a no answer value is no fact", "repo", repoURL, "value", value)
			}
		}
		return facts, rows.Err()
	})
}

// parseNoAnswer reads a stored value, and reports whether it is a fact: JSON with the time of the first failure.
func parseNoAnswer(value string) (NoAnswer, bool) {
	var fact NoAnswer
	err := json.Unmarshal([]byte(value), &fact)
	return fact, err == nil && !fact.Since.IsZero()
}

// RecordNoAnswer stores one more failure of a remote at the time now, and keeps the time of the first.
func RecordNoAnswer(repoURL protocol.RepoID, errorText string, now time.Time) error {
	return ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin no answer record: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		var stored string
		err = tx.QueryRow(`SELECT value FROM core_repository_meta WHERE repo_url = ? AND key = ?`, repoURL, noAnswerKey).Scan(&stored)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read no answer fact: %w", err)
		}
		fact, ok := parseNoAnswer(stored)
		if !ok {
			fact = NoAnswer{Since: now.UTC()}
		}
		value, err := json.Marshal(NoAnswer{Since: fact.Since, Last: now.UTC(), Count: fact.Count + 1, Error: errorText})
		if err != nil {
			return fmt.Errorf("encode no answer fact: %w", err)
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO core_repository_meta (repo_url, key, value) VALUES (?, ?, ?)`, repoURL, noAnswerKey, string(value)); err != nil {
			return fmt.Errorf("store no answer fact: %w", err)
		}
		return tx.Commit()
	})
}

// ClearNoAnswer deletes the fact of a remote.
func ClearNoAnswer(repoURL protocol.RepoID) error {
	return ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DELETE FROM core_repository_meta WHERE repo_url = ? AND key = ?`, repoURL, noAnswerKey)
		return err
	})
}
