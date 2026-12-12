// log_actor_test.go - Tests that the activity log names the actor of each commit
package social

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// TestLogEntry_adoptionNamesTheAdopter: the log entry of an adoption commit, also of an imported original, names the person who adopted it at the time of the commit, and an import names the origin author at the origin time.
func TestLogEntry_adoptionNamesTheAdopter(t *testing.T) {
	ref := "https://example.test/bob/fork#commit:b0b000000001@gitmsg/pm"
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name, message, author, email string
		when                         time.Time
	}{
		{"an adoption", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; state=\"open\"; v=\"0.1.0\"\n" +
			"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Bob\"; email=\"bob@example.test\"; time=\"2025-01-20T10:00:00Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Crash",
			"Maintainer", "maint@example.test", at},
		{"an import", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; origin-time=\"2024-01-01T00:00:00Z\"; state=\"open\"; v=\"0.1.0\"",
			"Carol", "carol@example.test", time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"an adoption of an import", "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; origin-author-email=\"carol@example.test\"; origin-author-name=\"Carol\"; origin-time=\"2024-01-01T00:00:00Z\"; state=\"open\"; v=\"0.1.0\"\n" +
			"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Carol\"; email=\"carol@example.test\"; time=\"2024-01-01T00:00:00Z\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Crash",
			"Maintainer", "maint@example.test", at},
	} {
		t.Run(tt.name, func(t *testing.T) {
			entry := commitToLogEntry(git.Commit{Hash: "c0b000000001", Author: "Maintainer", Email: "maint@example.test", Message: tt.message, Timestamp: at, Refname: "refs/gitmsg/pm"}, nil)
			if entry.Author.Name != tt.author || entry.Author.Email != tt.email || !entry.Timestamp.Equal(tt.when) {
				t.Errorf("entry %+v at %v, want %s <%s> at %v", entry.Author, entry.Timestamp, tt.author, tt.email, tt.when)
			}
		})
	}
}
