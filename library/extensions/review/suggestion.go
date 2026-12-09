// suggestion.go - Parse and apply code suggestions from review feedback
package review

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

// ApplySuggestion applies a suggestion to the working tree without committing.
func ApplySuggestion(ws gitmsg.Workspace, feedback Feedback) Result[string] {
	if !feedback.Suggestion {
		return result.Err[string]("NOT_SUGGESTION", "feedback is not a suggestion")
	}
	if feedback.File == "" {
		return result.Err[string]("NOT_SUGGESTION", "feedback has no file reference")
	}
	suggested, _ := resolve.Suggestion(feedback.Content)
	if suggested == "" {
		return result.Err[string]("PARSE_ERROR", "could not parse suggestion code from feedback content")
	}
	startLine, endLine := SuggestionRange(feedback)
	if startLine <= 0 {
		return result.Err[string]("NOT_SUGGESTION", "feedback has no line reference")
	}
	clean := filepath.Clean(feedback.File)
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return result.Err[string]("INVALID_PATH", "file path must be relative and within the repository")
	}
	filePath := filepath.Join(ws.Dir, clean)
	data, err := os.ReadFile(filePath)
	if err != nil {
		return result.Err[string]("FILE_ERROR", fmt.Sprintf("read file: %s", err))
	}
	lines := strings.Split(string(data), "\n")
	if startLine > len(lines) {
		return result.Err[string]("RANGE_ERROR", fmt.Sprintf("start line %d exceeds file length %d", startLine, len(lines)))
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	suggestedLines := strings.Split(suggested, "\n")
	// Replace lines[startLine-1:endLine] with suggestedLines
	newLines := make([]string, 0, len(lines)-endLine+startLine-1+len(suggestedLines))
	newLines = append(newLines, lines[:startLine-1]...)
	newLines = append(newLines, suggestedLines...)
	newLines = append(newLines, lines[endLine:]...)
	info, err := os.Stat(filePath)
	perm := os.FileMode(0644)
	if err == nil {
		perm = info.Mode()
	}
	if err := os.WriteFile(filePath, []byte(strings.Join(newLines, "\n")), perm); err != nil {
		return result.Err[string]("WRITE_ERROR", fmt.Sprintf("write file: %s", err))
	}
	return result.Ok(feedback.File)
}

// SuggestionRange returns the first and the last line that a suggestion replaces: the new line, else the old line, to new-line-end; an end of 0 or below the line is the one line.
func SuggestionRange(feedback Feedback) (start, end int) {
	start = feedback.NewLine
	if start <= 0 {
		start = feedback.OldLine
	}
	return start, max(feedback.NewLineEnd, start)
}
