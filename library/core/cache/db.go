// db.go - SQLite database initialization, schema and access.
//
// Concurrency model: the package-level *sql.DB is held in an atomic.Pointer
// so readers and writers can load it without acquiring a lock. SQLite's WAL
// journal already serializes writers and allows concurrent readers at the
// engine level, and database/sql's internal connection pool handles
// goroutine safety — an in-process mutex on every cache call would only
// re-serialize what the driver already serializes correctly. The only
// remaining lock guards Open / Close / Reset (singleton lifecycle).
package cache

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/gitsocial-org/gitsocial/library/core/log"
)

var ErrNotOpen = errors.New("cache: database not open")

// ErrNotFound is the error of a reader that finds no row; it is sql.ErrNoRows, the one name outside the cache.
var ErrNotFound = sql.ErrNoRows

var errLockBusy = errors.New("cache: lock held by another process")

// errCacheHeld refuses a reseed or a clear while another process holds the pool lock.
var errCacheHeld = errors.New("cache.db is open in another gitsocial process: close it, or run with --cache-dir")

var (
	dbPtr    atomic.Pointer[sql.DB]
	initErr  error
	opened   bool
	poolLock *os.File   // the shared lock of the open pool, released by Close and Reset
	mu       sync.Mutex // serializes Open/Close/Reset; never held during DB operations
)

// Extension schema registration
var (
	extensionSchemas = make(map[string]string)
	schemaMu         sync.Mutex
)

// RegisterSchema registers an extension schema to be executed after core schema.
// Extensions should call this in their init() function.
func RegisterSchema(name, schema string) {
	schemaMu.Lock()
	defer schemaMu.Unlock()
	extensionSchemas[name] = schema
}

// schemaVersion is bumped whenever the core schema changes in a way that
// requires reseeding the cache. Open() compares user_version to this and
// nukes-and-recreates the file when it lags. Bump on every breaking change.
const schemaVersion = 17

const coreSchema = `
-- Core: Raw commits (1:1 with git, per repo+branch). The is_retracted/has_edits/
-- is_edit_commit flags + resolved_message column carry version-resolution state
-- maintained by applyEditToCanonical. The effective_* generated columns expose
-- the COALESCE'd "what to display" view so callers don't repeat the COALESCE
-- inline and indices can be plain (not expression-based).
CREATE TABLE IF NOT EXISTS core_commits (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    branch TEXT NOT NULL CHECK (branch <> ''),
    author_name TEXT NOT NULL DEFAULT '',
    author_email TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL,
    timestamp TEXT NOT NULL,
    origin_time TEXT,
    edits TEXT,
    labels TEXT,
    fetched_at TEXT,
    is_virtual INTEGER NOT NULL DEFAULT 0,
    stale_since TEXT,
    origin_author_name TEXT,
    origin_author_email TEXT,
    signer_key TEXT,
    is_retracted INTEGER NOT NULL DEFAULT 0,
    has_edits INTEGER NOT NULL DEFAULT 0,
    is_edit_commit INTEGER NOT NULL DEFAULT 0,
    resolved_message TEXT,
    resolved_editor_name TEXT,
    resolved_editor_email TEXT,
    resolved_edit_repo_url TEXT,
    resolved_edit_hash TEXT,
    resolved_edit_branch TEXT,
    -- action is the timeline action of the commit (closed, merged, approved), NULL for none.
    action TEXT,
    -- display_* hold the shown author and time where they differ from the actor columns, so only an adopted copy has them.
    display_author_name TEXT,
    display_author_email TEXT,
    display_time TEXT,
    -- adopted is 1 for a message with an adopts field, the act of its git author.
    adopted INTEGER NOT NULL DEFAULT 0,
    -- effective_* are the author and the time that an item shows (resolve.DisplayAuthor, DisplayTime).
    effective_message TEXT GENERATED ALWAYS AS
        (COALESCE(resolved_message, message)) VIRTUAL,
    effective_author_name TEXT GENERATED ALWAYS AS
        (COALESCE(display_author_name, origin_author_name, author_name)) VIRTUAL,
    effective_author_email TEXT GENERATED ALWAYS AS
        (COALESCE(display_author_email, origin_author_email, author_email)) VIRTUAL,
    effective_timestamp TEXT GENERATED ALWAYS AS
        (COALESCE(display_time, origin_time, timestamp)) VIRTUAL,
    -- actor_* are who did the act of the row and when (resolve.Actor).
    actor_author_name TEXT GENERATED ALWAYS AS
        (CASE WHEN adopted THEN author_name ELSE COALESCE(origin_author_name, author_name) END) VIRTUAL,
    actor_author_email TEXT GENERATED ALWAYS AS
        (CASE WHEN adopted THEN author_email ELSE COALESCE(origin_author_email, author_email) END) VIRTUAL,
    actor_timestamp TEXT GENERATED ALWAYS AS
        (CASE WHEN adopted THEN timestamp ELSE COALESCE(origin_time, timestamp) END) VIRTUAL,
    PRIMARY KEY (repo_url, hash, branch)
);
CREATE INDEX IF NOT EXISTS idx_core_commits_timestamp ON core_commits(timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_core_commits_signer ON core_commits(signer_key, author_email) WHERE signer_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_core_commits_repo_timestamp ON core_commits(repo_url, timestamp);
CREATE INDEX IF NOT EXISTS idx_core_commits_repo_branch ON core_commits(repo_url, branch);
CREATE INDEX IF NOT EXISTS idx_core_commits_edits ON core_commits(edits) WHERE edits IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_core_commits_virtual ON core_commits(repo_url, hash, branch) WHERE is_virtual = 1;
DROP INDEX IF EXISTS idx_core_commits_stale;
CREATE INDEX IF NOT EXISTS idx_core_commits_author ON core_commits(repo_url, author_email, timestamp DESC) WHERE author_email != '';
-- Plain indices on the generated effective_* columns. Replaces three
-- expression indices (idx_core_commits_eff_*) keyed on COALESCE expressions —
-- planner picks these up reliably without expression-matching heuristics.
CREATE INDEX IF NOT EXISTS idx_core_commits_eff_timestamp
    ON core_commits(effective_timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_core_commits_repo_eff_timestamp
    ON core_commits(repo_url, effective_timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_core_commits_eff_author
    ON core_commits(repo_url, effective_author_email, effective_timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_core_commits_actor_timestamp
    ON core_commits(actor_timestamp DESC);
-- The merge filter of the timeline searches the merges of a repository by actor time.
CREATE INDEX IF NOT EXISTS idx_core_commits_merged
    ON core_commits(repo_url, actor_timestamp) WHERE action = 'merged';
-- DetectExtension and the search hash filter look a hash up without a
-- repo_url, so the primary key does not serve them. The index serves
-- hash = ? and a range on a prefix (HashPrefixMatch), not LIKE: the LIKE
-- optimization does not apply to a BINARY column.
CREATE INDEX IF NOT EXISTS idx_core_commits_hash ON core_commits(hash);

-- Core: Version tracking (edit relationships)
CREATE TABLE IF NOT EXISTS core_commits_version (
    edit_repo_url TEXT NOT NULL,
    edit_hash TEXT NOT NULL,
    edit_branch TEXT NOT NULL,
    canonical_repo_url TEXT NOT NULL,
    canonical_hash TEXT NOT NULL,
    canonical_branch TEXT NOT NULL,
    is_retracted INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (edit_repo_url, edit_hash, edit_branch),
    FOREIGN KEY (edit_repo_url, edit_hash, edit_branch) REFERENCES core_commits(repo_url, hash, branch),
    FOREIGN KEY (canonical_repo_url, canonical_hash, canonical_branch) REFERENCES core_commits(repo_url, hash, branch)
);
CREATE INDEX IF NOT EXISTS idx_core_commits_version_canonical ON core_commits_version(canonical_repo_url, canonical_hash, canonical_branch);

-- Core: protocol-level labels normalized into linking-table form so search
-- can do indexed lookups instead of LIKE-on-comma-string scans.
-- Maintained by RebuildCSVLinkingTable whenever core_commits.labels is
-- written; core_commits.labels remains the source-of-truth for display.
CREATE TABLE IF NOT EXISTS core_labels (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    branch TEXT NOT NULL,
    label TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash, branch, label),
    FOREIGN KEY (repo_url, hash, branch) REFERENCES core_commits(repo_url, hash, branch)
);
CREATE INDEX IF NOT EXISTS idx_core_labels_label ON core_labels(label);

-- Core: Full-text search index. Contentless mode (content='') drops the
-- ~46% of cache.db that the default storage mode wastes duplicating
-- core_commits.message into core_fts_content. contentless_delete=1 lets us
-- DELETE by rowid alone without re-supplying the original indexed strings.
-- Rows are keyed on core_commits.rowid; callers JOIN on rowid.
CREATE VIRTUAL TABLE IF NOT EXISTS core_fts USING fts5(
    content, author,
    content='', contentless_delete=1
);

-- Core: Repository tracking
CREATE TABLE IF NOT EXISTS core_repositories (
    url TEXT PRIMARY KEY,
    branch TEXT NOT NULL,
    storage_path TEXT NOT NULL,
    last_fetch TEXT
);

-- Core: Fetch range tracking
CREATE TABLE IF NOT EXISTS core_fetch_ranges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    repo_url TEXT NOT NULL,
    range_start TEXT NOT NULL,
    range_end TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'partial',
    fetched_at TEXT,
    commit_count INTEGER NOT NULL DEFAULT 0,
    error_message TEXT
);
CREATE INDEX IF NOT EXISTS idx_core_fetch_ranges_repo ON core_fetch_ranges(repo_url);

-- Core: Lists of a workspace, keyed by its common git directory (git_dir) and the list ID
CREATE TABLE IF NOT EXISTS core_lists (
    git_dir TEXT NOT NULL,
    id TEXT NOT NULL,
    name TEXT NOT NULL,
    source TEXT,
    version TEXT DEFAULT '0.1.0',
    created_at TEXT,
    updated_at TEXT,
    PRIMARY KEY (git_dir, id)
);

CREATE TABLE IF NOT EXISTS core_list_repositories (
    git_dir TEXT NOT NULL,
    list_id TEXT NOT NULL,
    repo_url TEXT NOT NULL,
    branch TEXT NOT NULL CHECK (branch <> ''),
    added_at TEXT,
    PRIMARY KEY (git_dir, list_id, repo_url)
);
CREATE INDEX IF NOT EXISTS idx_core_list_repos_url ON core_list_repositories(repo_url);

-- Core: Notification state of an event (shared across extensions). A row exists only for an event that was sent or read;
-- the state of a commit holds for its hash in each repository, and the state of a follow for its repository.
CREATE TABLE IF NOT EXISTS core_notification_state (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    sent_at TEXT NOT NULL,
    read_at TEXT,
    PRIMARY KEY (repo_url, hash)
);
CREATE INDEX IF NOT EXISTS idx_core_notification_state_hash ON core_notification_state(hash);

-- Core: acceptances (a cross-repo proposal was accepted). Derived index keyed on
-- the proposing edit, populated from the mirror edit's accepts= header on every
-- fetch path; read only as a NOT EXISTS marker (clears the proposed-edit ✎) and
-- for accept idempotency. Not pushed — the mirror edit carries the shared outcome.
CREATE TABLE IF NOT EXISTS core_edit_acceptances (
    edit_repo_url TEXT NOT NULL,
    edit_hash TEXT NOT NULL,
    edit_branch TEXT NOT NULL,
    PRIMARY KEY (edit_repo_url, edit_hash, edit_branch)
);

-- Core: declines (the owner declined a cross-repo proposal). Durable and published
-- at refs/gitmsg/core/declines/* so the proposer learns and the choice survives a
-- re-clone; keyed on the proposing edit. Accept takes precedence (GITMSG.md §1.5).
CREATE TABLE IF NOT EXISTS core_edit_declines (
    edit_repo_url TEXT NOT NULL,
    edit_hash TEXT NOT NULL,
    edit_branch TEXT NOT NULL,
    PRIMARY KEY (edit_repo_url, edit_hash, edit_branch)
);

-- Core: Mentions extracted from commit messages
CREATE TABLE IF NOT EXISTS core_mentions (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    branch TEXT NOT NULL,
    email TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash, branch, email)
);
CREATE INDEX IF NOT EXISTS idx_core_mentions_email ON core_mentions(email);

-- Core: Trailer references extracted from regular commits (GITMSG.md Section 1.7)
CREATE TABLE IF NOT EXISTS core_trailer_refs (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    branch TEXT NOT NULL,
    ref_repo_url TEXT NOT NULL,
    ref_hash TEXT NOT NULL,
    ref_branch TEXT NOT NULL,
    trailer_key TEXT NOT NULL,
    trailer_value TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash, branch, ref_repo_url, ref_hash, ref_branch, trailer_key),
    FOREIGN KEY (repo_url, hash, branch) REFERENCES core_commits(repo_url, hash, branch)
);
CREATE INDEX IF NOT EXISTS idx_core_trailer_refs_target ON core_trailer_refs(ref_repo_url, ref_hash, ref_branch);

-- Core: Repository metadata (platform-specific key/value pairs)
CREATE TABLE IF NOT EXISTS core_repository_meta (
    repo_url TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (repo_url, key)
);

-- Core: Sync tips for workspace sync short-circuiting across restarts
CREATE TABLE IF NOT EXISTS core_sync_tips (
    key TEXT PRIMARY KEY,
    tip TEXT NOT NULL
);
`

// Open initializes the SQLite database connection and creates schema tables.
// A failed init stays failed until Reset clears it; later calls return the same error.
func Open(cacheDir string) error {
	mu.Lock()
	defer mu.Unlock()

	if opened && dbPtr.Load() != nil {
		return nil
	}
	if opened && initErr != nil {
		return initErr
	}

	start := time.Now()
	var lock *os.File
	fail := func(err error) error {
		closeLock(lock)
		initErr = err
		opened = true
		return err
	}
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return fail(err)
	}

	dbPath := filepath.Join(cacheDir, "cache.db")
	// The open lock serializes the version probes, so a reseed meets only pools at the pool lock and no second probe is needed.
	openLock, _ := takeLock(filepath.Join(cacheDir, "open.lock"), true, true)
	defer closeLock(openLock)

	// Refuse to open a cache whose schema is newer than this binary
	// supports. Older binaries misreading newer caches (missing
	// columns surfacing as NULLs, missing tables erroring out at query
	// time) is a worse failure mode than a clear error here.
	if cacheVer, ok := readUserVersion(dbPath); ok && cacheVer > schemaVersion {
		err := fmt.Errorf("cache schema version %d is newer than the supported %d: upgrade gitsocial",
			cacheVer, schemaVersion)
		return fail(err)
	}

	// An older cache is deleted and refilled by the next fetch; only the notification state is not in git, so it is carried over.
	var markers [][4]string
	reseed := needsReseed(dbPath)
	// Each pool holds the shared lock for its life, so a reseed under the exclusive lock removes no file that another process has open.
	lock, err := takeLock(filepath.Join(cacheDir, "cache.lock"), reseed, !reseed)
	if err != nil {
		return fail(errCacheHeld)
	}
	if reseed {
		log.Info("cache schema is older than current; deleting and recreating", "path", dbPath)
		markers = readStateFromFile(dbPath)
		if err := removeCacheFiles(dbPath); err != nil {
			log.Warn("failed to remove stale cache", "path", dbPath, "error", err)
		}
	}

	// Pragmas applied to every pool connection. busy_timeout=30s gives
	// concurrent writers a generous window to wait for the WAL writer slot
	// before the driver returns SQLITE_BUSY. The _pragma=name(value) syntax
	// is modernc.org/sqlite's canonical form — applied per-connection at
	// connect time. _txlock=immediate makes every transaction acquire the
	// writer lock at BEGIN (instead of lazily on first write), which lets
	// busy_timeout work correctly under concurrent transactions: without
	// it, two DEFERRED txns can both BEGIN, both attempt to upgrade to
	// writer at first write, and one fails immediately with BUSY because
	// the upgrade path doesn't honor the busy timeout reliably.
	connStr := dbPath +
		"?_txlock=immediate" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=busy_timeout(30000)" +
		"&_pragma=cache_size(-4096)" +
		"&_pragma=journal_size_limit(67108864)" +
		"&_pragma=mmap_size(268435456)" +
		"&_pragma=temp_store(MEMORY)"

	d, err := sql.Open("sqlite", connStr)
	if err != nil {
		log.Error("cache open failed", "error", err)
		return fail(err)
	}

	d.SetMaxOpenConns(16)
	d.SetMaxIdleConns(16) // matches MaxOpenConns so reusable connections don't get torn down idle

	if err := applySchema(d, coreSchema); err != nil {
		log.Error("cache core schema init failed", "error", err)
		_ = d.Close()
		return fail(err)
	}
	schemaMu.Lock()
	names := make([]string, 0, len(extensionSchemas))
	for name := range extensionSchemas {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := applySchema(d, extensionSchemas[name]); err != nil {
			log.Error("cache extension schema init failed", "extension", name, "error", err)
			schemaMu.Unlock()
			_ = d.Close()
			return fail(err)
		}
	}
	schemaMu.Unlock()
	restoreState(d, markers)
	// The version is written last, so a cache that failed between the schemas is reseeded on the next open.
	if _, err := d.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		log.Warn("cache user_version set failed", "error", err)
	}

	if reseed && lock != nil {
		// The downgrade is a release and a new shared lock, the same on each OS; the open lock keeps a second reseed out meanwhile.
		err = unlockFile(lock)
		if err == nil {
			err = lockFile(lock, false, true)
		}
		if err != nil {
			log.Warn("cache pool runs without the lock", "error", err)
			_ = lock.Close()
			lock = nil
		}
	}
	poolLock = lock
	dbPtr.Store(d)
	opened = true
	initErr = nil
	log.Debug("cache opened", "path", dbPath, "duration_ms", time.Since(start).Milliseconds())
	return nil
}

// removeCacheFiles removes the cache file and its WAL, shared memory and journal files, so a new cache starts clean; the caller holds the exclusive pool lock.
func removeCacheFiles(dbPath string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		_ = os.Remove(dbPath + suffix) // a missing file is the goal
	}
	if err := os.Remove(dbPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// takeLock opens the lock file at path and takes its lock; a held lock gives errLockBusy, and a lock the filesystem refuses is logged and gives nil.
func takeLock(path string, exclusive, wait bool) (*os.File, error) {
	// A leftover lock file of a crashed process opens like a new one; its lock ended with the process.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		log.Warn("cache open runs without the lock", "path", path, "error", err)
		return nil, nil
	}
	if err := lockFile(f, exclusive, wait); err != nil {
		_ = f.Close()
		if errors.Is(err, errLockBusy) {
			return nil, err
		}
		log.Warn("cache open runs without the lock", "path", path, "error", err)
		return nil, nil
	}
	return f, nil
}

// closeLock releases and closes a lock that takeLock gave; nil is a lock that was not taken.
func closeLock(f *os.File) {
	if f == nil {
		return
	}
	_ = unlockFile(f) // the close releases the lock as well
	_ = f.Close()
}

// applySchema runs one schema in a transaction, so two processes that open the cache together do not interleave the drop and the create of a view.
func applySchema(d *sql.DB, schema string) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(schema); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// readStateFromFile reads the notification state from a cache file before its reseed; a version 7 read marker becomes a row that was sent and read.
func readStateFromFile(dbPath string) [][4]string {
	probe, err := sql.Open("sqlite", dbPath+"?_busy_timeout=5000")
	if err != nil {
		return nil
	}
	defer probe.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	rows, err := probe.Query(`SELECT repo_url, hash, sent_at, COALESCE(read_at, '') FROM core_notification_state`)
	if err != nil {
		rows, err = probe.Query(`SELECT repo_url, hash, COALESCE(MIN(read_at), ?), COALESCE(MIN(read_at), ?)
			FROM core_notification_reads GROUP BY repo_url, hash`, now, now)
	}
	if err != nil {
		log.Warn("notification state not kept across the reseed", "error", err)
		return nil
	}
	defer rows.Close()
	var markers [][4]string
	for rows.Next() {
		var m [4]string
		if err := rows.Scan(&m[0], &m[1], &m[2], &m[3]); err == nil {
			markers = append(markers, m)
		}
	}
	return markers
}

// restoreState writes the notification state of the deleted cache into the new one.
func restoreState(d *sql.DB, markers [][4]string) {
	if len(markers) == 0 {
		return
	}
	tx, err := d.Begin()
	if err != nil {
		log.Warn("notification state not kept across the reseed", "error", err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range markers {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO core_notification_state (repo_url, hash, sent_at, read_at) VALUES (?, ?, ?, ?)`,
			m[0], m[1], m[2], ToNullString(m[3])); err != nil {
			log.Warn("notification state not kept across the reseed", "error", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Warn("notification state not kept across the reseed", "error", err)
		return
	}
	log.Info("notification state kept across the reseed", "count", len(markers))
}

// OpenCurrent opens the cache of cacheDir only when its file exists at the present version and no process holds it for a reseed; it creates no file, reseeds nothing and waits for no lock. False with no error is a missing file.
func OpenCurrent(cacheDir string) (bool, error) {
	if DB() != nil {
		return true, nil
	}
	dbPath := filepath.Join(cacheDir, "cache.db")
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("read the cache file: %w", err)
	}
	if err := currentVersion(dbPath); err != nil {
		return false, err
	}
	// The shared lock keeps a reseed out until Open holds its own.
	lock, err := takeLock(filepath.Join(cacheDir, "cache.lock"), false, false)
	if err != nil {
		return false, errCacheHeld
	}
	defer closeLock(lock)
	if err := currentVersion(dbPath); err != nil {
		return false, err
	}
	if err := Open(cacheDir); err != nil {
		return false, fmt.Errorf("open the cache: %w", err)
	}
	return true, nil
}

// currentVersion returns an error unless the cache file has the schema version of this binary.
func currentVersion(dbPath string) error {
	v, ok := readUserVersion(dbPath)
	if !ok {
		return errors.New("cannot read the schema version of the cache file")
	}
	if v != schemaVersion {
		return fmt.Errorf("cache schema version %d is not the present %d", v, schemaVersion)
	}
	return nil
}

// needsReseed returns true when the cache file at dbPath exists but its
// PRAGMA user_version is older than schemaVersion. A non-existent file or a
// file at the current version returns false.
func needsReseed(dbPath string) bool {
	v, ok := readUserVersion(dbPath)
	return ok && v < schemaVersion
}

// readUserVersion probes a cache file for its PRAGMA user_version. Returns
// (0, false) for missing files, unreadable files, or query errors —
// callers treat that as "no opinion."
func readUserVersion(dbPath string) (int, bool) {
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		return 0, false
	}
	probe, err := sql.Open("sqlite", dbPath+"?_busy_timeout=5000")
	if err != nil {
		return 0, false
	}
	defer probe.Close()
	var version int
	if err := probe.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return 0, false
	}
	return version, true
}

// Reset closes the database and resets singleton state for testing.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	if d := dbPtr.Swap(nil); d != nil {
		_ = d.Close()
	}
	closeLock(poolLock)
	poolLock = nil
	opened = false
	initErr = nil
}

// DB returns the underlying database connection (nil if not open).
func DB() *sql.DB {
	return dbPtr.Load()
}

// ExecLocked runs fn with the current *sql.DB. The name is preserved for
// caller compatibility; the function no longer holds a process-level mutex —
// concurrency is handled by SQLite WAL and the database/sql connection pool.
func ExecLocked(fn func(*sql.DB) error) error {
	db := dbPtr.Load()
	if db == nil {
		return ErrNotOpen
	}
	return fn(db)
}

// QueryLocked runs fn with the current *sql.DB. See ExecLocked for the
// concurrency model.
func QueryLocked[T any](fn func(*sql.DB) (T, error)) (T, error) {
	db := dbPtr.Load()
	if db == nil {
		var zero T
		return zero, ErrNotOpen
	}
	return fn(db)
}

// ToNullString converts a string to sql.NullString (empty string → NULL).
func ToNullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// ToNullInt64 converts an int to sql.NullInt64 (zero → NULL).
func ToNullInt64(n int) sql.NullInt64 {
	if n == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(n), Valid: true}
}

// RunAnalyze runs SQLite ANALYZE for query optimization.
func RunAnalyze() error {
	return ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec("ANALYZE")
		return err
	})
}
