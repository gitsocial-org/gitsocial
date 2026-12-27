// no_answer_test.go - Tests for the fact of a remote that does not answer
package cache

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// readNoAnswers returns the facts of the cache.
func readNoAnswers(t *testing.T) map[protocol.RepoID]NoAnswer {
	t.Helper()
	facts, err := GetNoAnswers()
	if err != nil {
		t.Fatalf("GetNoAnswers() error = %v", err)
	}
	return facts
}

// TestRecordNoAnswer_keepsTheFirstTime: the first record writes both times, a later record keeps the first time, adds one to the count and replaces the last time and the error.
func TestRecordNoAnswer_keepsTheFirstTime(t *testing.T) {
	setupTestDB(t)
	repo := protocol.RepoID("https://example.com/user/repo")
	first := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := RecordNoAnswer(repo, "one", first); err != nil {
		t.Fatalf("RecordNoAnswer() error = %v", err)
	}
	if got, want := readNoAnswers(t)[repo], (NoAnswer{Since: first, Last: first, Count: 1, Error: "one"}); got != want {
		t.Errorf("fact after one record = %+v, want %+v", got, want)
	}
	last := first.Add(2 * time.Hour)
	if err := RecordNoAnswer(repo, "two", last); err != nil {
		t.Fatalf("RecordNoAnswer() error = %v", err)
	}
	if got, want := readNoAnswers(t)[repo], (NoAnswer{Since: first, Last: last, Count: 2, Error: "two"}); got != want {
		t.Errorf("fact after two records = %+v, want %+v", got, want)
	}
}

// TestClearNoAnswer_keepsTheOtherRows: a clear deletes the fact of one repository, and keeps its other keys and the fact of another repository.
func TestClearNoAnswer_keepsTheOtherRows(t *testing.T) {
	setupTestDB(t)
	repo, other := protocol.RepoID("https://example.com/user/repo"), protocol.RepoID("https://example.com/user/other")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, url := range []protocol.RepoID{repo, other} {
		if err := RecordNoAnswer(url, "gone", now); err != nil {
			t.Fatalf("RecordNoAnswer() error = %v", err)
		}
	}
	if err := SetRepositoryMeta(repo, "platform_project_id", "1"); err != nil {
		t.Fatal(err)
	}
	if err := ClearNoAnswer(repo); err != nil {
		t.Fatalf("ClearNoAnswer() error = %v", err)
	}
	if facts := readNoAnswers(t); len(facts) != 1 || facts[other].Count != 1 {
		t.Errorf("facts after the clear = %+v, want the one of %s", facts, other)
	}
	if value, err := GetRepositoryMeta(repo, "platform_project_id"); err != nil || value != "1" {
		t.Errorf("other key after the clear = %q, %v, want 1", value, err)
	}
}

// TestGetNoAnswers_valueThatCannotBeRead: a value that is no JSON or has no first time is no fact, and the next record replaces it with a new fact.
func TestGetNoAnswers_valueThatCannotBeRead(t *testing.T) {
	setupTestDB(t)
	repo := protocol.RepoID("https://example.com/user/repo")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, value := range []string{"{", "{}", "null", `{"count":3}`, `{"since":"yesterday","count":3}`} {
		if err := SetRepositoryMeta(repo, noAnswerKey, value); err != nil {
			t.Fatal(err)
		}
		if facts := readNoAnswers(t); len(facts) != 0 {
			t.Errorf("facts of the value %s = %+v, want none", value, facts)
		}
		if err := RecordNoAnswer(repo, "gone", now); err != nil {
			t.Fatalf("RecordNoAnswer() error = %v", err)
		}
		if got, want := readNoAnswers(t)[repo], (NoAnswer{Since: now, Last: now, Count: 1, Error: "gone"}); got != want {
			t.Errorf("fact after a record over the value %s = %+v, want %+v", value, got, want)
		}
	}
}

// TestNoAnswer_notOpen: each function of the fact gives ErrNotOpen with no database.
func TestNoAnswer_notOpen(t *testing.T) {
	Reset()
	_, readErr := GetNoAnswers()
	for name, err := range map[string]error{"GetNoAnswers": readErr, "RecordNoAnswer": RecordNoAnswer("https://example.com/user/repo", "gone", time.Now()), "ClearNoAnswer": ClearNoAnswer("https://example.com/user/repo")} {
		if err != ErrNotOpen {
			t.Errorf("%s error = %v, want ErrNotOpen", name, err)
		}
	}
}
