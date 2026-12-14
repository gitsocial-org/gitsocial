// db_test.go - Tests for SQLite initialization, locking, and helpers
package cache

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func setupTestDB(t *testing.T) {
	t.Helper()
	Reset()
	dir := t.TempDir()
	if err := Open(dir); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { Reset() })
}

// TestErrNotFound_isNoRows checks that the "not found" of a reader is the value sql.ErrNoRows, so == and errors.Is of a wrap in each direction match, with the text of database/sql.
func TestErrNotFound_isNoRows(t *testing.T) {
	if ErrNotFound != sql.ErrNoRows || !errors.Is(fmt.Errorf("read: %w", sql.ErrNoRows), ErrNotFound) || !errors.Is(fmt.Errorf("read: %w", ErrNotFound), sql.ErrNoRows) {
		t.Error("ErrNotFound and sql.ErrNoRows are not one error for errors.Is")
	}
	if ErrNotFound.Error() != "sql: no rows in result set" {
		t.Errorf("ErrNotFound text = %q, want the text of sql.ErrNoRows", ErrNotFound.Error())
	}
}

func TestOpen(t *testing.T) {
	Reset()
	dir := t.TempDir()
	if err := Open(dir); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer Reset()

	if DB() == nil {
		t.Error("DB() should not be nil after Open")
	}
}

func TestOpen_idempotent(t *testing.T) {
	Reset()
	dir := t.TempDir()
	if err := Open(dir); err != nil {
		t.Fatalf("first Open() error = %v", err)
	}
	defer Reset()

	if err := Open(dir); err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
}

// TestOpen_failedInitStaysFailedUntilReset asserts Open never reports success without a database, and that Reset clears the failure.
func TestOpen_failedInitStaysFailedUntilReset(t *testing.T) {
	Reset()
	defer Reset()

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0600); err != nil {
		t.Fatalf("write the blocking file: %v", err)
	}
	if err := Open(filepath.Join(blocker, "cache")); err == nil {
		t.Fatal("Open() under a plain file = nil, want an error")
	}

	good := t.TempDir()
	if err := Open(good); err == nil {
		t.Error("Open() after a failed init = nil, want the recorded failure")
	}
	if DB() != nil {
		t.Error("DB() is not nil although no Open has succeeded")
	}

	Reset()
	if err := Open(good); err != nil {
		t.Fatalf("Open() after Reset error = %v", err)
	}
	if DB() == nil {
		t.Error("DB() is nil after the reopen succeeded")
	}
}

func TestReset(t *testing.T) {
	Reset()
	dir := t.TempDir()
	Open(dir)
	Reset()

	if DB() != nil {
		t.Error("DB() should be nil after Reset")
	}
}

func TestExecLocked_notOpen(t *testing.T) {
	Reset()
	err := ExecLocked(func(db *sql.DB) error { return nil })
	if err != ErrNotOpen {
		t.Errorf("ExecLocked() error = %v, want ErrNotOpen", err)
	}
}

func TestQueryLocked_notOpen(t *testing.T) {
	Reset()
	_, err := QueryLocked(func(db *sql.DB) (int, error) { return 0, nil })
	if err != ErrNotOpen {
		t.Errorf("QueryLocked() error = %v, want ErrNotOpen", err)
	}
}

func TestExecLocked(t *testing.T) {
	setupTestDB(t)

	err := ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec("SELECT 1")
		return err
	})
	if err != nil {
		t.Errorf("ExecLocked() error = %v", err)
	}
}

func TestQueryLocked(t *testing.T) {
	setupTestDB(t)

	result, err := QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow("SELECT 1").Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("QueryLocked() error = %v", err)
	}
	if result != 1 {
		t.Errorf("QueryLocked() = %d, want 1", result)
	}
}

func TestToNullString(t *testing.T) {
	tests := []struct {
		input string
		valid bool
	}{
		{"hello", true},
		{"", false},
	}
	for _, tt := range tests {
		ns := ToNullString(tt.input)
		if ns.Valid != tt.valid {
			t.Errorf("ToNullString(%q).Valid = %v, want %v", tt.input, ns.Valid, tt.valid)
		}
		if tt.valid && ns.String != tt.input {
			t.Errorf("ToNullString(%q).String = %q", tt.input, ns.String)
		}
	}
}

func TestToNullInt64(t *testing.T) {
	tests := []struct {
		input int
		valid bool
	}{
		{42, true},
		{0, false},
	}
	for _, tt := range tests {
		ni := ToNullInt64(tt.input)
		if ni.Valid != tt.valid {
			t.Errorf("ToNullInt64(%d).Valid = %v, want %v", tt.input, ni.Valid, tt.valid)
		}
		if tt.valid && ni.Int64 != int64(tt.input) {
			t.Errorf("ToNullInt64(%d).Int64 = %d", tt.input, ni.Int64)
		}
	}
}

func TestRunAnalyze(t *testing.T) {
	setupTestDB(t)
	if err := RunAnalyze(); err != nil {
		t.Errorf("RunAnalyze() error = %v", err)
	}
}

// TestMergeIndex_onlyMerges: idx_core_commits_merged holds the rows with the action merged only, and a row enters and leaves it with its action.
func TestMergeIndex_onlyMerges(t *testing.T) {
	setupTestDB(t)
	exec := func(query string, args ...interface{}) {
		t.Helper()
		if err := ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(query, args...)
			return err
		}); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	for i, action := range []interface{}{"merged", "closed", nil, "merged", "approved"} {
		exec(`INSERT INTO core_commits (repo_url, hash, branch, message, timestamp, action) VALUES ('https://example.com/repo', ?, 'main', 'm', ?, ?)`,
			fmt.Sprintf("abc12345678%d", i), fmt.Sprintf("2026-01-01T00:00:0%dZ", i), action)
	}
	const count = `SELECT COUNT(*) FROM core_commits WHERE repo_url = 'https://example.com/repo' AND action = 'merged'`
	const query = `SELECT actor_timestamp FROM core_commits WHERE repo_url = 'https://example.com/repo' AND action = 'merged' ORDER BY actor_timestamp`
	if plan := strings.Join(planOf(t, count), "\n"); !strings.Contains(plan, "COVERING INDEX idx_core_commits_merged") {
		t.Fatalf("count plan = %s, want the covering index idx_core_commits_merged", plan)
	}
	if plan := strings.Join(planOf(t, query), "\n"); !strings.Contains(plan, "INDEX idx_core_commits_merged") {
		t.Fatalf("list plan = %s, want the index idx_core_commits_merged", plan)
	}
	merges := func() []string {
		t.Helper()
		got, err := QueryLocked(func(db *sql.DB) ([]string, error) {
			var out []string
			var check string
			if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
				return nil, fmt.Errorf("integrity_check = %q, %v", check, err)
			}
			var n int
			if err := db.QueryRow(count).Scan(&n); err != nil {
				return nil, err
			}
			rows, err := db.Query(query)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			for rows.Next() {
				var ts string
				if err := rows.Scan(&ts); err != nil {
					return nil, err
				}
				out = append(out, ts)
			}
			if n != len(out) {
				return nil, fmt.Errorf("index count = %d, rows = %d", n, len(out))
			}
			return out, rows.Err()
		})
		if err != nil {
			t.Fatalf("read the index: %v", err)
		}
		return got
	}
	if got, want := merges(), []string{"2026-01-01T00:00:00Z", "2026-01-01T00:00:03Z"}; !slices.Equal(got, want) {
		t.Errorf("merges = %v, want %v", got, want)
	}
	exec(`UPDATE core_commits SET action = 'merged' WHERE hash = 'abc123456781'`)
	if got, want := merges(), []string{"2026-01-01T00:00:00Z", "2026-01-01T00:00:01Z", "2026-01-01T00:00:03Z"}; !slices.Equal(got, want) {
		t.Errorf("merges after a close became a merge = %v, want %v", got, want)
	}
	exec(`UPDATE core_commits SET action = NULL WHERE hash = 'abc123456780'`)
	if got, want := merges(), []string{"2026-01-01T00:00:01Z", "2026-01-01T00:00:03Z"}; !slices.Equal(got, want) {
		t.Errorf("merges after a merge lost its action = %v, want %v", got, want)
	}
}

func TestOpen_invalidExtensionSchema(t *testing.T) {
	Reset()
	schemaMu.Lock()
	extensionSchemas["bad_ext"] = "THIS IS NOT VALID SQL"
	schemaMu.Unlock()

	err := Open(t.TempDir())
	if err == nil {
		t.Error("Open() should fail with invalid extension schema")
	}

	Reset()
	schemaMu.Lock()
	delete(extensionSchemas, "bad_ext")
	schemaMu.Unlock()
}

// TestApplySchema_concurrentOpeners runs a drop-and-create schema from two connection pools at once, as two processes opening one cache do.
func TestApplySchema_concurrentOpeners(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	pools := make([]*sql.DB, 2)
	for i := range pools {
		d, err := sql.Open("sqlite", path+"?_txlock=immediate&_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)")
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		pools[i] = d
	}
	// The cache exists before the openers meet: two first connections that create the file get BUSY with no busy handler.
	if err := pools[0].Ping(); err != nil {
		t.Fatal(err)
	}
	const schema = "DROP VIEW IF EXISTS race_view;\nCREATE VIEW race_view AS SELECT 1 AS one;"
	errs := make(chan error, 2)
	for _, d := range pools {
		go func(d *sql.DB) {
			for i := 0; i < 50; i++ {
				if err := applySchema(d, schema); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}(d)
	}
	for range pools {
		if err := <-errs; err != nil {
			t.Fatalf("applySchema from two openers: %v", err)
		}
	}
}

func TestOpen_corruptDbFile(t *testing.T) {
	Reset()
	dir := t.TempDir()
	// Pre-create a corrupt database file
	dbPath := filepath.Join(dir, "cache.db")
	os.WriteFile(dbPath, []byte("this is not a sqlite database!!!"), 0644)

	err := Open(dir)
	if err == nil {
		t.Error("Open() should fail with corrupt database file")
	}
	Reset()
}

func TestOpen_mkdirError(t *testing.T) {
	Reset()
	// Use a path under a file (not a directory) to make MkdirAll fail
	dir := t.TempDir()
	filePath := filepath.Join(dir, "blockfile")
	os.WriteFile(filePath, []byte("x"), 0644)

	err := Open(filepath.Join(filePath, "subdir"))
	if err == nil {
		t.Error("Open() should fail when MkdirAll fails")
	}
	Reset()
}

func TestRegisterSchema(t *testing.T) {
	Reset()
	RegisterSchema("test_ext", `CREATE TABLE IF NOT EXISTS test_ext_items (id TEXT PRIMARY KEY)`)

	dir := t.TempDir()
	if err := Open(dir); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() {
		Reset()
		schemaMu.Lock()
		delete(extensionSchemas, "test_ext")
		schemaMu.Unlock()
	}()

	// Verify the extension table was created
	_, err := QueryLocked(func(db *sql.DB) (int, error) {
		var count int
		err := db.QueryRow("SELECT COUNT(*) FROM test_ext_items").Scan(&count)
		return count, err
	})
	if err != nil {
		t.Errorf("Extension table not created: %v", err)
	}
}

// insertConcurrentCommit writes one row keyed on the writer and iteration.
func insertConcurrentCommit(writer, iteration int) error {
	return ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(
			`INSERT INTO core_commits (repo_url, hash, branch, message, timestamp)
			 VALUES ('https://example.com/repo', ?, 'main', 'concurrent write', '2026-01-01T00:00:00Z')`,
			fmt.Sprintf("w%02di%02d", writer, iteration))
		return err
	})
}

// countConcurrentCommits reads the row count the writers are filling in.
func countConcurrentCommits() (int, error) {
	return QueryLocked(func(db *sql.DB) (int, error) {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE repo_url = 'https://example.com/repo'`).Scan(&count)
		return count, err
	})
}

// TestExecLocked_concurrentWritersAndReaders drives one cache from several goroutines at once.
func TestExecLocked_concurrentWritersAndReaders(t *testing.T) {
	setupTestDB(t)
	const writers, readers, perGoroutine = 4, 4, 25
	total := writers * perGoroutine

	errs := make(chan error, (writers+readers)*perGoroutine)
	var wg sync.WaitGroup
	for writer := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iteration := range perGoroutine {
				if err := insertConcurrentCommit(writer, iteration); err != nil {
					errs <- fmt.Errorf("write %d/%d: %w", writer, iteration, err)
				}
			}
		}()
	}
	for range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range perGoroutine {
				count, err := countConcurrentCommits()
				if err != nil {
					errs <- fmt.Errorf("read: %w", err)
					continue
				}
				if count < 0 || count > total {
					errs <- fmt.Errorf("read: count = %d, want it within 0 and %d", count, total)
				}
			}
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Error(err)
	}
	count, err := countConcurrentCommits()
	if err != nil {
		t.Fatalf("final count error = %v", err)
	}
	if count != total {
		t.Errorf("final count = %d, want %d", count, total)
	}
}
