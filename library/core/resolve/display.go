// display.go - The author, the time, the actor, the adopted original, the editor, the default type and the labels that an item shows
package resolve

import (
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// Author is the display name and email of a version.
type Author struct {
	Name  string
	Email string
}

// ItemHead holds the facts that the item of each message has; a value of the extension API embeds it, and it has no method.
type ItemHead struct {
	ID          string
	Repository  protocol.RepoID
	Branch      string
	Author      Author
	Timestamp   time.Time
	Subject     string
	Body        string
	Labels      []string
	Origin      *protocol.Origin
	IsEdited    bool
	IsRetracted bool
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

// Actor returns who did the act of a version and when: the git author and time of a version with an adopts field, else the author and the time that it shows.
func Actor(e Entry) (Author, int64) {
	if e.Fields["adopts"] != "" {
		return Author{Name: e.Author, Email: e.Email}, e.Time
	}
	return DisplayAuthor(e), DisplayTime(e)
}

// ParseTime returns the Unix seconds of a time in RFC 3339 as time.Parse reads it; ok is false for any other text.
func ParseTime(value string) (int64, bool) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return 0, false
	}
	return t.Unix(), true
}

// Adopted returns the GitMsg-Ref that the adopts field of a message names by RefSection, the original of an adopted copy; ok is false when none is named.
func Adopted(fields map[string]string, refs []protocol.Ref) (protocol.Ref, bool) {
	return RefSection(fields["adopts"], refs, "")
}

// RefSection returns the first GitMsg-Ref of a message of messageRepo that a field value names: the same commit key of RefKey, else the same text for a value that RefKey reads as no commit; ok is false for an empty value and when none is named. A section with no ext, v, author, email or time is no section of protocol.ParseMessage (GITMSG.md 1.3).
func RefSection(value string, refs []protocol.Ref, messageRepo protocol.RepoID) (protocol.Ref, bool) {
	key, keyed := RefKey(value, messageRepo)
	for _, ref := range refs {
		other, ok := RefKey(ref.Ref, messageRepo)
		if keyed && ok && other.RepoURL == key.RepoURL && other.Hash == key.Hash || !keyed && value != "" && ref.Ref == value {
			return ref, true
		}
	}
	return protocol.Ref{}, false
}

// Editor returns the display author of the latest version when the key of its email (PersonKey) differs from that of the first version; ok is false when they are the same.
func Editor(first, latest Entry) (Author, bool) {
	editor := DisplayAuthor(latest)
	if PersonKey(editor.Email) == PersonKey(DisplayAuthor(first).Email) {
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
