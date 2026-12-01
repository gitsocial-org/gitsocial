// person.go - The key of a person: one rule for each comparison of two emails
package resolve

import (
	"slices"
	"strings"
)

// PersonKey returns the key of the person of an email: no outer space, tab, carriage return or newline, and the letters A to Z in lower case; each other character stays.
func PersonKey(email string) string {
	email = strings.Trim(email, " \t\r\n")
	var b strings.Builder
	b.Grow(len(email))
	for i := 0; i < len(email); i++ {
		c := email[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

// SamePerson reports whether two emails name one person: their keys are equal and not empty.
func SamePerson(a, b string) bool {
	key := PersonKey(a)
	return key != "" && key == PersonKey(b)
}

// HasPerson reports whether one entry of a list of emails names the same person as email.
func HasPerson(emails []string, email string) bool {
	return slices.ContainsFunc(emails, func(e string) bool { return SamePerson(e, email) })
}
