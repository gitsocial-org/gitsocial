// schema.go - Review extension database schema
package review

import (
	"github.com/gitsocial-org/gitsocial/library/core/cache"
)

// init registers the review schema.
func init() {
	cache.RegisterSchema("review", schema)
}

const branchObservationsSchema = `
CREATE TABLE IF NOT EXISTS review_branch_observations (
    repo_url    TEXT NOT NULL,
    branch      TEXT NOT NULL,
    tip         TEXT,
    branch_exists INTEGER NOT NULL DEFAULT 1,
    observed_at TEXT NOT NULL,
    PRIMARY KEY (repo_url, branch)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_review_branch_obs_missing
    ON review_branch_observations(repo_url, branch)
    WHERE branch_exists = 0;
`

// schema is the full review shape: the item tables, the resolved view and the observations table.
const schema = reviewTables + branchObservationsSchema

const reviewTables = `
-- Extension: Review items (pull requests and feedback)
CREATE TABLE IF NOT EXISTS review_items (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    branch TEXT NOT NULL,
    type TEXT NOT NULL,
    state TEXT,
    draft INTEGER DEFAULT 0,
    base TEXT,
    base_tip TEXT,
    head TEXT,
    head_tip TEXT,
    depends_on TEXT,
    closes TEXT,
    reviewers TEXT,
    pull_request_repo_url TEXT,
    pull_request_hash TEXT,
    pull_request_branch TEXT,
    commit_ref TEXT,
    file TEXT,
    old_line INTEGER,
    new_line INTEGER,
    old_line_end INTEGER,
    new_line_end INTEGER,
    review_state TEXT,
    suggestion INTEGER DEFAULT 0,
    PRIMARY KEY (repo_url, hash, branch),
    FOREIGN KEY (repo_url, hash, branch) REFERENCES core_commits(repo_url, hash, branch)
);
CREATE INDEX IF NOT EXISTS idx_review_type ON review_items(type);
CREATE INDEX IF NOT EXISTS idx_review_state ON review_items(state);
CREATE INDEX IF NOT EXISTS idx_review_pr ON review_items(pull_request_repo_url, pull_request_hash, pull_request_branch);
CREATE INDEX IF NOT EXISTS idx_review_file ON review_items(file);

-- Extension: Review reviewers, normalized for search beside review_items.reviewers.
CREATE TABLE IF NOT EXISTS review_reviewers (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    branch TEXT NOT NULL,
    email TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash, branch, email),
    FOREIGN KEY (repo_url, hash, branch) REFERENCES review_items(repo_url, hash, branch)
);
CREATE INDEX IF NOT EXISTS idx_review_reviewers_email ON review_reviewers(email);

-- Extension: Review resolved view. applyEditToCanonical keeps the canonical's mutable columns current.
DROP VIEW IF EXISTS review_items_resolved;
CREATE VIEW review_items_resolved AS
SELECT
    c.repo_url,
    c.hash,
    c.branch,
    c.effective_message AS resolved_message,
    c.message AS raw_message,
    c.edits,
    c.is_retracted,
    c.has_edits,
    c.is_edit_commit,
    c.effective_author_name AS author_name,
    c.effective_author_email AS author_email,
    c.effective_timestamp AS timestamp,
    c.actor_author_name AS actor_name,
    c.actor_author_email AS actor_email,
    c.actor_timestamp AS actor_timestamp,
    c.author_name AS git_author_name,
    c.author_email AS git_author_email,
    c.is_virtual,
    c.stale_since,
    p.type,
    p.state,
    p.draft,
    p.base,
    p.base_tip,
    p.head,
    p.head_tip,
    p.depends_on,
    p.closes,
    p.reviewers,
    p.pull_request_repo_url,
    p.pull_request_hash,
    p.pull_request_branch,
    p.commit_ref,
    p.file,
    p.old_line,
    p.new_line,
    p.old_line_end,
    p.new_line_end,
    p.review_state,
    p.suggestion,
    c.labels,
    COALESCE(si.comments, 0) as comments
FROM core_commits c
INNER JOIN review_items p ON c.repo_url = p.repo_url AND c.hash = p.hash AND c.branch = p.branch
LEFT JOIN social_interactions si ON c.repo_url = si.repo_url AND c.hash = si.hash AND c.branch = si.branch;
`
