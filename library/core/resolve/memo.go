// memo.go - The expiry of a memo from its expires/ labels
package resolve

import "strings"

// Expired reports whether a memo is expired on the date today, in the form YYYY-MM-DD: a label expires/<value> whose first ten characters are a date (DueDate) before today; a memo is live through the day of its date, and a value that is no date never expires.
func Expired(labels []string, today string) bool {
	for _, label := range labels {
		value, ok := strings.CutPrefix(strings.TrimSpace(label), "expires/")
		if !ok || len(value) < 10 {
			continue
		}
		if date := value[:10]; DueDate(date) && date < today {
			return true
		}
	}
	return false
}
