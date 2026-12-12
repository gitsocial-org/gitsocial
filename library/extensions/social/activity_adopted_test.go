// activity_adopted_test.go - Tests that an activity event of an adopted copy is the act of the person who adopted it
package social

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// adoptedActivity builds an adopted copy of an issue of Bob by the given adopter at the given second; the original has the given time.
func adoptedActivity(repoURL, hash, adopter string, second int, original time.Time) cache.Commit {
	ref := "https://example.test/bob/fork#commit:b0b000000001@gitmsg/pm"
	msg := "Crash\n\nGitMsg: ext=\"pm\"; type=\"issue\"; adopts=\"" + ref + "\"; state=\"open\"; v=\"0.1.0\"\n" +
		"GitMsg-Ref: ext=\"pm\"; type=\"issue\"; author=\"Bob\"; email=\"bob@example.test\"; time=\"" + original.Format(time.RFC3339) + "\"; ref=\"" + ref + "\"; v=\"0.1.0\"\n > Crash"
	return cache.Commit{Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: "gitmsg/pm", AuthorName: adopter, AuthorEmail: adopter, Message: msg, Timestamp: activityBase.Add(time.Duration(second) * time.Second)}
}

// TestLevel_allAdoptedCopy: at the level all, the adoption is an act of the adopter at the time of the copy: the own adoption gives no event, an adoption by another person after the set time gives one with that person and that time, also when the original is older.
func TestLevel_allAdoptedCopy(t *testing.T) {
	workdir, workspaceURL, userEmail := activityWorkspace(t)
	insertActivity(t,
		adoptedActivity(workspaceURL, "ad0000000001", userEmail, 20, activityBase.Add(5*time.Second)),
		adoptedActivity(workspaceURL, "ad0000000002", "c@example.com", 30, activityBase.Add(-1000*time.Second)),
		adoptedActivity(workspaceURL, "ad0000000003", "c@example.com", 40, activityBase.Add(6*time.Second)),
	)
	setAll(t, workspaceURL, -10)
	items, err := (&notificationProvider{}).GetNotifications(gitmsg.ReadWorkspace(workdir), notifications.Filter{})
	if err != nil {
		t.Fatalf("GetNotifications() error = %v", err)
	}
	var got []string
	for _, n := range items {
		if n.Type != string(NotificationTypeActivity) {
			continue
		}
		got = append(got, n.Hash)
		want := activityBase.Add(30 * time.Second)
		if n.Hash == "ad0000000003" {
			want = activityBase.Add(40 * time.Second)
		}
		if n.Actor.Email != "c@example.com" || !n.Timestamp.Equal(want) {
			t.Errorf("event %s: actor %+v at %v, want c@example.com at %v", n.Hash, n.Actor, n.Timestamp, want)
		}
	}
	if slices.Sort(got); !slices.Equal(got, []string{"ad0000000002", "ad0000000003"}) {
		t.Errorf("activity events = %v, want the two adoptions by another person", got)
	}
}

// TestLevel_allAdoptedImportAfterTheReseed: an adoption of an imported item by another person whose origin time is before the set time and whose copy is after it gives one activity event, at the time of the copy.
func TestLevel_allAdoptedImportAfterTheReseed(t *testing.T) {
	workdir, workspaceURL, _ := activityWorkspace(t)
	adoption := adoptedActivity(workspaceURL, "ad0000000004", "c@example.com", 30, activityBase.Add(-1000*time.Second))
	origin := `origin-author-email="carol@example.test"; origin-author-name="Carol"; origin-time="` + activityBase.Add(-2000*time.Second).Format(time.RFC3339) + `"; state="open"; `
	adoption.Message = strings.Replace(adoption.Message, `state="open"; `, origin, 1)
	insertActivity(t, adoption)
	setAll(t, workspaceURL, -10)
	if activity, _ := activityHashes(t, workdir, false); !slices.Equal(activity, []string{"ad0000000004"}) {
		t.Errorf("activity events = %v, want the one adoption of the import", activity)
	}
}
