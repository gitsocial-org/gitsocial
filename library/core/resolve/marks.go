// marks.go - The verified marks of an item for the version that shows (GITMSG.md 3.2)
package resolve

import "github.com/gitsocial-org/gitsocial/library/core/protocol"

// Marks returns the verified marks of an item for its first version and the version that shows, the first version or its latest same-repository edit; attested gives the email that the signer key of a commit is bound to, "" for none. The author mark covers the shown author, the editor mark an editor who is another person, and the adopter mark the git author of a copy, which has no author mark.
func Marks(first, shown Entry, attested func(hash string) string) (author, editor, adopter bool) {
	signed := func(e Entry) bool { return SamePerson(attested(e.Hash), e.Email) }
	covers := func(e Entry) bool { return signed(e) && showsGitAuthor(e) }
	edited := shown.Hash != first.Hash
	if first.Fields["adopts"] != "" {
		adopter = signed(first) && (!edited || signed(shown))
		return false, edited && !SamePerson(first.Email, shown.Email) && covers(shown), adopter
	}
	if !edited {
		return covers(first), false, false
	}
	_, other := Editor(first, shown)
	return covers(first) && covers(shown), other && covers(shown), false
}

// showsGitAuthor reports whether the author that a version shows is its git author: the same person by email, and no origin name with no origin email.
func showsGitAuthor(e Entry) bool {
	if o := protocol.ExtractOrigin(&protocol.Header{Fields: e.Fields}); o != nil && o.AuthorName != "" && o.AuthorEmail == "" {
		return false
	}
	return SamePerson(DisplayAuthor(e).Email, e.Email)
}
