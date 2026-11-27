// display.go - The author, the time, the adopted original, the editor, the default type and the labels that an item shows
package resolve

import (
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// Author is the display name and email of a version.
type Author struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// DisplayAuthor returns the author a version shows: the origin author (GITMSG.md 1.9), then the original of an adopted copy, then the git author.
func DisplayAuthor(e Entry) Author {
	a := Author{Name: e.Author, Email: e.Email}
	if e.AdoptedAuthor != "" || e.AdoptedEmail != "" {
		a = Author{Name: e.AdoptedAuthor, Email: e.AdoptedEmail}
	}
	if o := protocol.ExtractOrigin(&protocol.Header{Fields: e.Fields}); o != nil {
		if name := protocol.OriginDisplayAuthor(o); name != "" {
			a.Name = name
		}
		if o.AuthorEmail != "" {
			a.Email = o.AuthorEmail
		}
	}
	return a
}

// DisplayTime returns the Unix time a version shows: origin-time, then the time of the original of an adopted copy, then the git author time; a time that ParseTime does not read is skipped.
func DisplayTime(e Entry) int64 {
	for _, t := range []string{e.Fields["origin-time"], e.AdoptedTime} {
		if unix, ok := ParseTime(t); ok {
			return unix
		}
	}
	return e.Time
}

// ParseTime returns the Unix seconds of a time in RFC 3339 as time.Parse reads it; ok is false for any other text.
func ParseTime(value string) (int64, bool) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return 0, false
	}
	return t.Unix(), true
}

// Adopted returns the GitMsg-Ref that the adopts field of a message names, the original of an adopted copy; a reference with no ext, v, author, email or time is no reference (GITMSG.md 1.3), and ok is false when none is named.
func Adopted(fields map[string]string, refs []protocol.Ref) (protocol.Ref, bool) {
	adopts := fields["adopts"]
	if adopts == "" {
		return protocol.Ref{}, false
	}
	for _, ref := range refs {
		if ref.Ref == adopts && ref.Ext != "" && ref.V != "" && ref.Author != "" && ref.Email != "" && ref.Time != "" {
			return ref, true
		}
	}
	return protocol.Ref{}, false
}

// Editor returns the display author of the latest version when its email differs from that of the first version, compared with no case and no outer spaces; ok is false when they are the same.
func Editor(first, latest Entry) (Author, bool) {
	editor := DisplayAuthor(latest)
	if strings.EqualFold(strings.TrimSpace(editor.Email), strings.TrimSpace(DisplayAuthor(first).Email)) {
		return Author{}, false
	}
	return editor, true
}

// DefaultType returns the item type of an extension when a header names none, "" for an unknown extension.
func DefaultType(ext string) string {
	switch ext {
	case "social":
		return "post"
	case "pm":
		return "issue"
	case "review":
		return "pull-request"
	case "release", "memo":
		return ext
	}
	return ""
}

// Labels returns the entries of a labels field with no outer spaces, an empty entry dropped.
func Labels(value string) []string {
	out := []string{}
	for _, label := range strings.Split(value, ",") {
		if label = strings.TrimSpace(label); label != "" {
			out = append(out, label)
		}
	}
	return out
}
