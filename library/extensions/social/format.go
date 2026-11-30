// format.go - Text formatting for posts, timelines, and lists
package social

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/text"
)

var mdImageRe = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)(?:\{[^}]*\})?`)

// FormatPost formats a post for text display with author, content, and stats.
func FormatPost(ws gitmsg.Workspace, post Post) string {
	var lines []string

	displayName, displayTime := post.Author.Name, post.Timestamp
	if a := protocol.OriginDisplayAuthor(post.Origin); a != "" {
		displayName = a
		if post.Origin.Time != "" {
			if t, err := time.Parse(time.RFC3339, post.Origin.Time); err == nil {
				displayTime = t
			}
		}
	}
	header := fmt.Sprintf("%s · %s", displayName, relativeTime(ws, displayTime, true))
	if post.IsEdited {
		header += " (edited)"
	}
	lines = append(lines, header)

	if post.IsRetracted {
		lines = append(lines, "[retracted]")
		return strings.Join(lines, "\n")
	}

	content := strings.TrimSpace(post.Content)
	if post.Action != "" {
		content = ActionText(post)
	}
	content = mdImageRe.ReplaceAllStringFunc(content, func(match string) string {
		subs := mdImageRe.FindStringSubmatch(match)
		label := "IMAGE"
		if subs[1] != "" {
			label = "IMAGE: " + subs[1]
		}
		return "[" + label + "] (" + subs[2] + ")"
	})
	content = text.Truncate(content, 200)
	lines = append(lines, content)

	if len(post.Labels) > 0 {
		lines = append(lines, "  "+strings.Join(post.Labels, " · "))
	}

	var stats []string
	if post.Interactions.Comments > 0 {
		stats = append(stats, fmt.Sprintf("%d comments", post.Interactions.Comments))
	}
	if post.Interactions.Reposts > 0 {
		stats = append(stats, fmt.Sprintf("%d reposts", post.Interactions.Reposts))
	}
	if post.Interactions.Quotes > 0 {
		stats = append(stats, fmt.Sprintf("%d quotes", post.Interactions.Quotes))
	}
	if len(stats) > 0 {
		lines = append(lines, "  "+strings.Join(stats, " · "))
	}

	repoName := post.Display.RepositoryName
	if repoName == "" {
		repoName = string(post.Repository)
	}
	hash := post.Display.CommitHash
	if hash == "" {
		hash = post.ID
	}
	lines = append(lines, fmt.Sprintf("  %s · %s", repoName, hash))

	return strings.Join(lines, "\n")
}

// ActionLine returns the text of an action entry without its actor and time: the verb, the type and subject of the item, and the issues a merge closes.
func ActionLine(post Post) string {
	verb := post.Action
	switch post.Action {
	case "changes-requested":
		verb = "requested changes on"
	case "ready":
		verb = "marked ready"
	case "review-requested":
		verb = "requested a review of"
	}
	itemType := strings.ReplaceAll(post.HeaderType, "-", " ")
	if post.HeaderType == "feedback" {
		itemType = "pull request"
	}
	line := verb + " " + itemType
	if post.ActionSubject != "" {
		line += " \"" + post.ActionSubject + "\""
	}
	if len(post.Closes) > 0 {
		short := make([]string, 0, len(post.Closes))
		for _, ref := range post.Closes {
			short = append(short, "#"+text.Truncate(protocol.ParseRef(strings.TrimSpace(ref)).Value, 7))
		}
		line += " · closes " + strings.Join(short, ", ")
	}
	return line
}

// ActionText returns the action line of an entry and, for a review, the first line of its text below it.
func ActionText(post Post) string {
	line := ActionLine(post)
	if post.HeaderType != "feedback" {
		return line
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(post.Content), "\n"); first != "" {
		return line + "\n" + first
	}
	return line
}

// FormatTimeline formats a list of posts as a separated timeline.
func FormatTimeline(ws gitmsg.Workspace, posts []Post) string {
	if len(posts) == 0 {
		return "No posts found."
	}

	parts := make([]string, 0, len(posts))
	for _, post := range posts {
		parts = append(parts, FormatPost(ws, post))
	}
	return strings.Join(parts, "\n\n---\n\n")
}

// FormatList formats a single list with its ID, name, and repository count.
func FormatList(list List) string {
	var lines []string

	lines = append(lines, fmt.Sprintf("%s (%s)", list.ID, list.Name))
	lines = append(lines, fmt.Sprintf("  %d repositories", len(list.Repositories)))

	if list.IsFollowedLocally {
		lines = append(lines, "  [followed]")
	}
	if list.IsUnpushed {
		lines = append(lines, "  [⇡]")
	}

	return strings.Join(lines, "\n")
}

// FormatLists formats multiple lists for text display.
func FormatLists(lists []List) string {
	if len(lists) == 0 {
		return "No lists found."
	}

	parts := make([]string, 0, len(lists))
	for _, list := range lists {
		parts = append(parts, FormatList(list))
	}
	return strings.Join(parts, "\n\n")
}

// formatRepository formats a repository with its URL, branch, and lists.
func formatRepository(repo Repository) string {
	var lines []string
	lines = append(lines, repo.Name)
	lines = append(lines, fmt.Sprintf("  %s", repo.URL))
	if repo.Branch != "" {
		lines = append(lines, fmt.Sprintf("  branch: %s", repo.Branch))
	}
	if len(repo.Lists) > 0 {
		lines = append(lines, fmt.Sprintf("  lists: %s", strings.Join(repo.Lists, ", ")))
	}
	return strings.Join(lines, "\n")
}

// FormatRepositories formats multiple repositories for text display.
func FormatRepositories(repos []Repository) string {
	if len(repos) == 0 {
		return "No repositories found."
	}
	parts := make([]string, 0, len(repos))
	for _, repo := range repos {
		parts = append(parts, formatRepository(repo))
	}
	return strings.Join(parts, "\n\n")
}

// formatRelatedRepository formats a related repository with its relationships.
func formatRelatedRepository(repo RelatedRepository) string {
	var lines []string
	lines = append(lines, repo.Name)
	lines = append(lines, fmt.Sprintf("  %s", repo.URL))
	if len(repo.Relationships.SharedLists) > 0 {
		lines = append(lines, fmt.Sprintf("  shared lists: %s", strings.Join(repo.Relationships.SharedLists, ", ")))
	}
	if len(repo.Relationships.SharedAuthors) > 0 {
		lines = append(lines, fmt.Sprintf("  shared authors: %s", strings.Join(repo.Relationships.SharedAuthors, ", ")))
	}
	return strings.Join(lines, "\n")
}

// FormatRelatedRepositories formats multiple related repositories for text display.
func FormatRelatedRepositories(repos []RelatedRepository) string {
	if len(repos) == 0 {
		return "No related repositories found."
	}
	var parts []string
	for _, repo := range repos {
		parts = append(parts, formatRelatedRepository(repo))
	}
	return strings.Join(parts, "\n\n")
}

// formatLogEntry formats a single log entry as a compact line.
func formatLogEntry(ws gitmsg.Workspace, entry LogEntry) string {
	hash := entry.Hash
	if len(hash) > 7 {
		hash = hash[:7]
	}
	date := relativeTime(ws, entry.Timestamp, true)
	return fmt.Sprintf("%s %s %-18s %s: %s", hash, date, entry.Type, entry.Author.Name, entry.Details)
}

// FormatLogs formats multiple log entries for text display.
func FormatLogs(ws gitmsg.Workspace, entries []LogEntry) string {
	if len(entries) == 0 {
		return "No activity found."
	}
	var lines []string
	for _, entry := range entries {
		lines = append(lines, formatLogEntry(ws, entry))
	}
	return strings.Join(lines, "\n")
}
