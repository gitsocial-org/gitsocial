// log.go - Activity log retrieval and formatting
package social

import (
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

type GetLogsOptions struct {
	Limit    int
	Timeline bool // each ref of the workspace with its state refs, in place of the social branch alone
	Types    []LogEntryType
	After    *time.Time
	Before   *time.Time
	Author   string
}

// GetLogs retrieves activity log entries with optional filtering; the limit counts the entries that pass the filters.
func GetLogs(ws gitmsg.Workspace, opts *GetLogsOptions) Result[[]LogEntry] {
	if opts == nil {
		opts = &GetLogsOptions{Limit: 20}
	}
	if opts.Limit == 0 {
		opts.Limit = 20
	}

	gitOpts := &git.GetCommitsOptions{
		Branch:    gitmsg.GetExtBranch(ws.Dir, "social"),
		All:       opts.Timeline,
		StateRefs: opts.Timeline,
	}
	refMap := socialRefTips(ws)

	var entries []LogEntry
	// Each chunk reads the commits after the chunk before, so a filter with few matches reads the history one time.
	for chunk := opts.Limit * 2; ; chunk *= 4 {
		gitOpts.Limit = chunk
		commits, records, err := git.ReadCommits(ws.Dir, gitOpts)
		if err != nil {
			return failureWithDetails[[]LogEntry]("GIT_ERROR", "read commits", err)
		}
		entries = append(entries, logEntries(commits, refMap, opts, opts.Limit-len(entries))...)
		if len(entries) >= opts.Limit || records < chunk {
			break
		}
		gitOpts.Skip += records
	}
	return success(entries)
}

// socialRefTips maps the tip of each social state ref of the workspace to its name under refs/gitmsg/.
func socialRefTips(ws gitmsg.Workspace) map[string]string {
	refs, err := git.ListRefs(ws.Dir, "social/")
	if err != nil {
		log.Debug("list social refs failed", "error", err)
	}
	refMap := make(map[string]string)
	for _, ref := range refs {
		hash, err := git.ReadRef(ws.Dir, "refs/gitmsg/"+ref)
		if err != nil {
			log.Debug("read social ref failed", "ref", ref, "error", err)
			continue
		}
		if hash != "" {
			refMap[strings.TrimSpace(hash)] = ref
		}
	}
	return refMap
}

// logEntries returns the entries of the commits that pass the filters, at most limit of them.
func logEntries(commits []git.Commit, refMap map[string]string, opts *GetLogsOptions, limit int) []LogEntry {
	var entries []LogEntry
	for _, commit := range commits {
		entry := commitToLogEntry(commit, refMap)
		if !matchesLogFilters(entry, opts) {
			continue
		}
		entries = append(entries, entry)
		if len(entries) >= limit {
			break
		}
	}
	return entries
}

// matchesLogFilters checks if a log entry matches the filter criteria.
func matchesLogFilters(entry LogEntry, opts *GetLogsOptions) bool {
	if len(opts.Types) > 0 {
		found := false
		for _, t := range opts.Types {
			if t == entry.Type {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if opts.Author != "" && !strings.Contains(strings.ToLower(entry.Author.Email), strings.ToLower(opts.Author)) {
		return false
	}
	if opts.After != nil && entry.Timestamp.Before(*opts.After) {
		return false
	}
	if opts.Before != nil && entry.Timestamp.After(*opts.Before) {
		return false
	}
	return true
}

// commitToLogEntry converts a git commit to a LogEntry.
func commitToLogEntry(commit git.Commit, refMap map[string]string) LogEntry {
	msg := protocol.ParseMessage(commit.Message)
	entryType := detectLogEntryType(commit, msg, refMap)
	details := formatLogDetails(commit, msg, entryType)

	// An activity entry names who wrote the item: the origin author and time over the importer's.
	var header *protocol.Header
	if msg != nil {
		header = &msg.Header
	}
	authorName, authorEmail := protocol.EffectiveAuthor(header, commit.Author, commit.Email)
	return LogEntry{
		Hash:      commit.Hash,
		Timestamp: protocol.EffectiveTime(header, commit.Timestamp),
		Author: resolve.Author{
			Name:  authorName,
			Email: authorEmail,
		},
		Type:       entryType,
		Details:    details,
		Repository: extractRepoFromRefname(commit.Refname),
		PostID:     commit.Hash,
	}
}

// detectLogEntryType determines the type of activity from a commit.
func detectLogEntryType(commit git.Commit, msg *protocol.Message, refMap map[string]string) LogEntryType {
	// The ref shapes are the ones git.ListRefs returns, with refs/gitmsg/ trimmed.
	if ref, ok := refMap[commit.Hash]; ok {
		if strings.HasPrefix(ref, "social/lists/") {
			if strings.TrimSpace(commit.Message) == "" || strings.Contains(commit.Message, "deleted") || strings.Contains(commit.Message, "remove") {
				return logTypeListDelete
			}
			return logTypeListCreate
		}
		if strings.HasPrefix(ref, "social/config") {
			return logTypeConfig
		}
		return logTypeMetadata
	}

	// An entry names the item by its own header type, not by what it references.
	switch getPostType(msg) {
	case PostTypeComment:
		return logTypeComment
	case PostTypeRepost:
		return logTypeRepost
	case PostTypeQuote:
		return logTypeQuote
	}
	return logTypePost
}

// formatLogDetails creates a summary string for a log entry; the address of a state ref, such as a fork, has no user information.
func formatLogDetails(commit git.Commit, _ *protocol.Message, entryType LogEntryType) string {
	content := protocol.ExtractCleanContent(commit.Message)
	if strings.HasPrefix(commit.Refname, "refs/gitmsg/") {
		content = protocol.TextWithoutUserInformation(content)
	}
	content = text.Truncate(content, 77)
	content = strings.ReplaceAll(content, "\n", " ")

	switch entryType {
	case logTypeComment:
		return "Re: " + content
	case logTypeRepost:
		return "Repost: " + content
	case logTypeQuote:
		return "Quote: " + content
	case logTypeListCreate:
		return "Created list"
	case logTypeListDelete:
		return "Deleted list"
	case logTypeConfig:
		return "Updated config"
	case logTypeMetadata:
		return "Metadata update"
	default:
		return content
	}
}

// extractRepoFromRefname extracts the remote name from a git refname.
func extractRepoFromRefname(refname string) string {
	if refname == "" {
		return ""
	}
	if strings.HasPrefix(refname, "refs/remotes/") {
		parts := strings.SplitN(refname, "/", 4)
		if len(parts) >= 3 {
			return parts[2]
		}
	}
	return ""
}
