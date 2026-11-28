// site_pages_thread_test.go - Tests for the thread assembly of the static pages through resolve
package site

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// threadMsg builds a page message of ext from a 12-character tag, a time and the fields of its header line.
func threadMsg(ext, tag string, ts int64, fields string) sitePageMsg {
	sha := tag + strings.Repeat("0", 28)
	m := sitePageMsg{Ext: ext, SHA: sha, Short: sha[:12], Author: "Ada", Email: "ada@example.com", TS: ts}
	if fields != "" {
		m.Header = protocol.ParseHeader(`GitMsg: ext="` + ext + `"; ` + fields + `; v="0.1.0"`)
	}
	return m
}

// replyRows lists the replies of a root as "short depth".
func replyRows(it *sitePageItem) []string {
	out := make([]string, 0, len(it.Replies))
	for _, r := range it.Replies {
		out = append(out, fmt.Sprintf("%s %d", r.Msg.Short, r.Depth))
	}
	return out
}

// TestBuildSitePageThreads_threadsAndCounts asserts the page builder places the members of resolve.Threads under their roots in the order of resolve.OrderThread and carries resolve.InteractionCounts: a retracted comment keeps its live reply under it, and a repost, a quote and a comment with no original are no replies.
func TestBuildSitePageThreads_threadsAndCounts(t *testing.T) {
	ref := func(tag, ext string) string { return "#commit:" + tag + "@gitmsg/" + ext }
	roots := buildSitePageThreads(map[string][]sitePageMsg{
		"social": {
			threadMsg("social", "aa0000000001", 100, ""),
			threadMsg("social", "cc0000000002", 120, `type="comment"; original="`+ref("aa0000000001", "social")+`"`),
			threadMsg("social", "cc0000000001", 110, `type="comment"; original="`+ref("aa0000000001", "social")+`"`),
			threadMsg("social", "cc0000000003", 130, `type="comment"; reply-to="`+ref("cc0000000001", "social")+`"; original="`+ref("aa0000000001", "social")+`"`),
			threadMsg("social", "dd0000000001", 140, `edits="`+ref("cc0000000001", "social")+`"; original="`+ref("aa0000000001", "social")+`"; retracted="true"`),
			threadMsg("social", "cc0000000004", 150, `type="comment"; reply-to="`+ref("cc0000000002", "social")+`"`),
			threadMsg("social", "ee0000000001", 160, `type="repost"; original="`+ref("aa0000000001", "social")+`"`),
			threadMsg("social", "ee0000000002", 170, `type="quote"; original="`+ref("aa0000000001", "social")+`"`),
			threadMsg("social", "cc0000000005", 180, `type="comment"; original="`+ref("bb0000000001", "pm")+`"`),
		},
		"pm": {threadMsg("pm", "bb0000000001", 90, `type="issue"; state="open"`)},
	})
	byShort := map[string]*sitePageItem{}
	for _, rs := range roots {
		for _, r := range rs {
			byShort[r.Msg.Short] = r
		}
	}
	post, issue := byShort["aa0000000001"], byShort["bb0000000001"]
	if post == nil || issue == nil || len(roots["social"]) != 3 {
		t.Fatalf("roots = %v, want the post, the repost and the quote in social and the issue in pm", byShort)
	}
	if got, want := replyRows(post), []string{"cc0000000001 0", "cc0000000003 1", "cc0000000002 0"}; !slices.Equal(got, want) {
		t.Errorf("post replies = %v, want %v", got, want)
	}
	if !post.Replies[0].Retracted || post.Replies[1].parent != post.Replies[0] {
		t.Error("the retracted comment must stay with its flag and its live reply under it")
	}
	if got, want := post.Counts, (resolve.Counts{Comments: 2, Reposts: 1, Quotes: 1}); got != want {
		t.Errorf("post counts = %+v, want %+v", got, want)
	}
	if got, want := replyRows(issue), []string{"cc0000000005 0"}; !slices.Equal(got, want) || issue.Counts.Comments != 1 {
		t.Errorf("issue replies = %v with %d comments, want %v with 1", got, issue.Counts.Comments, want)
	}
	entry := buildSiteListEntry(post, nil, nil, siteEntryTallies(roots)[post.Msg.Short], nil)
	got := make([]string, 0, len(entry.Chips))
	for _, chip := range entry.Chips {
		got = append(got, chipLabelText(chip))
	}
	if want := []string{"↩ 2", "↻ 1", "❞ 1"}; !slices.Equal(got, want) {
		t.Errorf("post chips = %q, want %q", got, want)
	}
}

// TestBuildSitePageThreads_feedbackThread asserts a comment on a feedback is on the page of the pull request one level under the feedback, and that the reply chip counts each live feedback and the comments of its thread.
func TestBuildSitePageThreads_feedbackThread(t *testing.T) {
	ref := func(tag, ext string) string { return "#commit:" + tag + "@gitmsg/" + ext }
	pr := ref("ba0000000001", "review")
	roots := buildSitePageThreads(map[string][]sitePageMsg{
		"review": {
			threadMsg("review", "ba0000000001", 100, `type="pull-request"; state="open"`),
			threadMsg("review", "fb0000000001", 110, `type="feedback"; pull-request="`+pr+`"; review-state="approved"`),
			threadMsg("review", "fb0000000002", 140, `type="feedback"; pull-request="`+pr+`"`),
			threadMsg("review", "dd0000000001", 150, `edits="`+ref("fb0000000002", "review")+`"; pull-request="`+pr+`"; retracted="true"`),
		},
		"social": {
			threadMsg("social", "cc0000000001", 120, `type="comment"; original="`+ref("fb0000000001", "review")+`"`),
			threadMsg("social", "cc0000000002", 130, `type="comment"; reply-to="`+ref("cc0000000001", "social")+`"; original="`+ref("fb0000000001", "review")+`"`),
		},
	})
	if len(roots["review"]) != 1 || len(roots["social"]) != 0 {
		t.Fatalf("roots = %v, want the pull request alone", roots)
	}
	page := roots["review"][0]
	if got, want := replyRows(page), []string{"fb0000000001 0", "cc0000000001 1", "cc0000000002 2", "fb0000000002 0"}; !slices.Equal(got, want) {
		t.Errorf("pull request replies = %v, want %v", got, want)
	}
	entry := buildSiteListEntry(page, nil, nil, siteEntryCounts{}, nil)
	var got []string
	for _, chip := range entry.Chips {
		if chip.Kind == "count" {
			got = append(got, chipLabelText(chip))
		}
	}
	if want := []string{"↩ 3", "✓ 1"}; !slices.Equal(got, want) {
		t.Errorf("pull request chips = %q, want %q: the live feedback and its two comments, and no retracted feedback", got, want)
	}
}

// TestAffectedSitePageRoots_commentRepostEdit asserts a new comment marks the page of its root, a new repost its own page and the page of the item it names, and a new edit the page of its item.
func TestAffectedSitePageRoots_commentRepostEdit(t *testing.T) {
	ref := func(tag string) string { return "#commit:" + tag + "@gitmsg/social" }
	roots := buildSitePageThreads(map[string][]sitePageMsg{"social": {
		threadMsg("social", "aa0000000001", 100, ""),
		threadMsg("social", "aa0000000002", 110, ""),
		threadMsg("social", "cc0000000001", 120, `type="comment"; original="`+ref("aa0000000001")+`"`),
		threadMsg("social", "ee0000000001", 130, `type="repost"; original="`+ref("aa0000000001")+`"`),
		threadMsg("social", "dd0000000001", 140, `edits="`+ref("aa0000000002")+`"`),
	}})
	for _, tc := range []struct {
		delta string
		want  []string
	}{
		{"cc0000000001", []string{"aa0000000001"}},
		{"ee0000000001", []string{"ee0000000001", "aa0000000001"}},
		{"dd0000000001", []string{"aa0000000002"}},
	} {
		var got []string
		for _, r := range affectedSitePageRoots(roots, map[string]bool{tc.delta: true}) {
			got = append(got, r.Msg.Short)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("affectedSitePageRoots(%s) = %v, want %v", tc.delta, got, tc.want)
		}
	}
}
