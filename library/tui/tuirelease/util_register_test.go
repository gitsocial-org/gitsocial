// util_register_test.go - Tests for release card conversion and helpers
package tuirelease

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestResultMessage_latestNotice: the toast of a write that changes the latest stable release is a warning with the notice of the CLI, the toast of another write is a success, and with no stable release before there is no notice.
func TestResultMessage_latestNotice(t *testing.T) {
	notice := release.LatestNotice(result.Ok("2.0.0"), result.Ok("1.0.0"))
	if text, kind := resultMessage("Release retracted", notice); kind != tuicore.MessageTypeWarning || text != "Release retracted: "+notice {
		t.Errorf("resultMessage() = %q, %v, want a warning with the notice", text, kind)
	}
	if text, kind := resultMessage("Release retracted", release.LatestNotice(result.Ok("1.0.0"), result.Ok("1.0.0"))); kind != tuicore.MessageTypeSuccess || text != "Release retracted" {
		t.Errorf("resultMessage() = %q, %v, want a success with no notice", text, kind)
	}
	if notice := release.LatestNotice(result.Ok(""), result.Ok("1.0.0")); notice != "" {
		t.Errorf("LatestNotice() with no stable release before = %q, want none", notice)
	}
}

func TestReleaseDimmedChecker(t *testing.T) {
	active := release.Release{ItemHead: resolve.ItemHead{IsRetracted: false}}
	if releaseDimmedChecker(active) {
		t.Error("active release should not be dimmed")
	}

	retracted := release.Release{ItemHead: resolve.ItemHead{IsRetracted: true}}
	if !releaseDimmedChecker(retracted) {
		t.Error("retracted release should be dimmed")
	}

	wrapped := releaseItemData{Release: release.Release{ItemHead: resolve.ItemHead{IsRetracted: true}}}
	if !releaseDimmedChecker(wrapped) {
		t.Error("wrapped retracted release should be dimmed")
	}

	if releaseDimmedChecker("invalid") {
		t.Error("invalid type should not be dimmed")
	}
}

func TestReleaseToCard_basic(t *testing.T) {
	rel := release.Release{
		ItemHead: resolve.ItemHead{
			Subject:   "Initial release",
			Author:    resolve.Author{Name: "Alice", Email: "alice@test.com"},
			Timestamp: time.Date(2025, 6, 15, 12, 0, 0, 0, time.UTC),
		},
		Version: "1.0.0",
		Tag:     "v1.0.0",
	}

	card := releaseToCardWithOptions(rel, releaseToCardOptions{})
	if card.Header.Icon != "⏏" {
		t.Errorf("Icon = %q, want ⏏", card.Header.Icon)
	}
	if card.Header.Title != "1.0.0 Initial release" {
		t.Errorf("Title = %q, want '1.0.0 Initial release'", card.Header.Title)
	}
}

func TestReleaseToCard_prerelease(t *testing.T) {
	rel := release.Release{
		ItemHead:   resolve.ItemHead{Subject: "Beta"},
		Prerelease: true,
	}
	card := releaseToCardWithOptions(rel, releaseToCardOptions{})
	if card.Header.Icon != "⏏" {
		t.Errorf("Icon = %q, want ⏏ for prerelease", card.Header.Icon)
	}
	if card.Header.Badge != "pre-release" {
		t.Errorf("Badge = %q, want 'pre-release'", card.Header.Badge)
	}
}

func TestReleaseToCard_noVersion(t *testing.T) {
	rel := release.Release{ItemHead: resolve.ItemHead{Subject: "Hotfix"}}
	card := releaseToCardWithOptions(rel, releaseToCardOptions{})
	if card.Header.Title != "Hotfix" {
		t.Errorf("Title = %q, want 'Hotfix' (no version prefix)", card.Header.Title)
	}
}

func TestReleaseToCardWithOptions_showEmail(t *testing.T) {
	rel := release.Release{
		ItemHead: resolve.ItemHead{
			Subject: "Release",
			Author:  resolve.Author{Name: "Bob", Email: "bob@test.com"},
		},
	}
	card := releaseToCardWithOptions(rel, releaseToCardOptions{ShowEmail: true})
	found := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "Bob <bob@test.com>" {
			found = true
		}
	}
	if !found {
		t.Error("ShowEmail=true should include email in subtitle")
	}
}

func TestReleaseToCard_withComments(t *testing.T) {
	rel := release.Release{
		ItemHead: resolve.ItemHead{
			Subject: "Release",
			ID:      "test-id",
		},
		Comments: 5,
	}
	card := releaseToCardWithOptions(rel, releaseToCardOptions{})
	found := false
	for _, p := range card.Header.Subtitle {
		if p.Text == "↩ 5" {
			found = true
			if p.Link == nil {
				t.Error("comment count should have a link")
			}
		}
	}
	if !found {
		t.Error("should include comment count in subtitle")
	}
}

func TestReleaseToCard_body(t *testing.T) {
	rel := release.Release{
		ItemHead: resolve.ItemHead{
			Subject: "v2.0",
			Body:    "Major update with breaking changes",
		},
	}
	card := releaseToCardWithOptions(rel, releaseToCardOptions{})
	if card.Content.Text != "Major update with breaking changes" {
		t.Errorf("Content.Text = %q", card.Content.Text)
	}
}

func TestReleaseCardRenderer_invalidType(t *testing.T) {
	card := releaseCardRenderer("not a release", nil)
	if card.Header.Title != "Invalid release" {
		t.Errorf("Title = %q, want 'Invalid release'", card.Header.Title)
	}
}

// TestReleaseToCard_meByKey: the me mark of a release card finds the user in another case of the email.
func TestReleaseToCard_meByKey(t *testing.T) {
	if !releaseToCardWithOptions(release.Release{ItemHead: resolve.ItemHead{Author: resolve.Author{Email: "Bob@Example.com"}}}, releaseToCardOptions{UserEmail: "bob@example.com"}).Header.IsMe {
		t.Error("release card has no me mark")
	}
}
