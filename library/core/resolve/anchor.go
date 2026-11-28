// anchor.go - The place of a feedback in a diff and the replacement of a suggestion (GITREVIEW.md 1.3 and 1.4)
package resolve

import (
	"strconv"
	"strings"
)

// FeedbackAnchor is the place of a feedback in a diff: its file and commit, the side of its line, new before old, the line and the end of its range on that side, the key of the diff line it answers to and the label of its chip.
type FeedbackAnchor struct {
	File   string `json:"file"`
	Commit string `json:"commit"`
	Side   string `json:"side"`
	Line   int    `json:"line"`
	End    int    `json:"end"`
	Key    string `json:"key"`
	Label  string `json:"label"`
}

// lineNumber returns a line field as strconv.Atoi reads it when it is a positive integer, 0 for any other text.
func lineNumber(value string) int {
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// Anchor returns the anchor of a feedback from its fields: the new line, else the old line, each with the end of its own side; a line that is not a positive integer is no line; the key is n or o and the line, the label file:line, file:line-end for a range, the file alone with no line and "" with no file.
func Anchor(fields map[string]string) FeedbackAnchor {
	a := FeedbackAnchor{File: fields["file"], Commit: fields["commit"]}
	if n := lineNumber(fields["new-line"]); n > 0 {
		a.Side, a.Line, a.End, a.Key = "new", n, lineNumber(fields["new-line-end"]), "n"+strconv.Itoa(n)
	} else if n := lineNumber(fields["old-line"]); n > 0 {
		a.Side, a.Line, a.End, a.Key = "old", n, lineNumber(fields["old-line-end"]), "o"+strconv.Itoa(n)
	}
	switch {
	case a.File == "":
	case a.Line == 0:
		a.Label = a.File
	case a.End > 0 && a.End != a.Line:
		a.Label = a.File + ":" + strconv.Itoa(a.Line) + "-" + strconv.Itoa(a.End)
	default:
		a.Label = a.File + ":" + strconv.Itoa(a.Line)
	}
	return a
}

// DiffLineKeys returns the anchor keys a diff line answers to: its new line, then its old line, so a context line answers to both; 0 is no line.
func DiffLineKeys(oldLine, newLine int) []string {
	keys := []string{}
	if newLine > 0 {
		keys = append(keys, "n"+strconv.Itoa(newLine))
	}
	if oldLine > 0 {
		keys = append(keys, "o"+strconv.Itoa(oldLine))
	}
	return keys
}

// Suggestion returns the replacement of a suggestion body: the text of the first suggestion fence, a fence suggestion with only spaces after it on its line, up to the next line that starts with three backticks; ok is false when the body has no such fence.
func Suggestion(body string) (string, bool) {
	const fence = "```suggestion"
	for from := 0; ; {
		i := strings.Index(body[from:], fence)
		if i < 0 {
			return "", false
		}
		rest, ok := strings.CutPrefix(strings.TrimLeft(body[from+i+len(fence):], " \t"), "\n")
		if ok {
			end := strings.Index(rest, "\n```")
			if end < 0 {
				return "", false
			}
			return rest[:end], true
		}
		from += i + 1
	}
}
