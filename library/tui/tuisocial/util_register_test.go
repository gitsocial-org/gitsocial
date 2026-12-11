// util_register_test.go - Tests for the push completion toast, the desktop messages of a fetch, the retract handler and the warning of a repository add
package tuisocial

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/client"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

func TestFormatPushCompletion_TagsAndSitePublished(t *testing.T) {
	text, tone := formatPushCompletion(PushCompletedMsg{Results: []client.Result{{
		Push: &gitmsg.PushResult{Remote: "r2", Commits: 3, Refs: 2, Tags: 1},
		Site: client.SiteOutcome{Published: true},
	}}})
	if !strings.Contains(text, "to r2") || !strings.Contains(text, "1 tags") || !strings.Contains(text, "site published") {
		t.Errorf("completion text = %q", text)
	}
	if tone != tuicore.MessageTypeSuccess {
		t.Errorf("published site tone = %v, want success", tone)
	}
}

func TestFormatPushCompletion_SiteFailureIsWarning(t *testing.T) {
	err := errors.New("bucket denied")
	text, tone := formatPushCompletion(PushCompletedMsg{Results: []client.Result{{
		Push: &gitmsg.PushResult{Remote: "r2", Commits: 1},
		Site: client.SiteOutcome{Err: err, Error: err.Error()},
	}}})
	if !strings.Contains(text, "site failed: bucket denied") {
		t.Errorf("failed-site text = %q", text)
	}
	if tone != tuicore.MessageTypeWarning {
		t.Errorf("failed site tone = %v, want warning", tone)
	}
}

func TestFormatPushCompletion_SiteSkipped(t *testing.T) {
	text, _ := formatPushCompletion(PushCompletedMsg{Results: []client.Result{{
		Push: &gitmsg.PushResult{Remote: "origin", Commits: 1},
		Site: client.SiteOutcome{Skipped: "non-s3 remote"},
	}}})
	if !strings.Contains(text, "site skipped") {
		t.Errorf("skipped-site text = %q", text)
	}
}

func TestFormatPushCompletion_NothingToPush(t *testing.T) {
	text, tone := formatPushCompletion(PushCompletedMsg{Results: []client.Result{{
		Push: &gitmsg.PushResult{Remote: "origin"},
	}}})
	if !strings.Contains(text, "Nothing to push") {
		t.Errorf("empty push text = %q", text)
	}
	if tone != tuicore.MessageTypeSuccess {
		t.Errorf("empty push tone = %v, want success", tone)
	}
}

// TestFormatPushCompletion_lfsNotSentIsWarning: LFS objects that a push did not send add their count with the warning tone.
func TestFormatPushCompletion_lfsNotSentIsWarning(t *testing.T) {
	text, tone := formatPushCompletion(PushCompletedMsg{Results: []client.Result{{
		Push:       &gitmsg.PushResult{Remote: "origin", Refs: 1},
		Site:       client.SiteOutcome{Skipped: "non-s3 remote"},
		LFSOutcome: client.LFSOutcome{LFSObjects: 3, LFSUnsent: 3, LFSError: "git-lfs is not installed: install it, then push again"},
	}}})
	if !strings.HasSuffix(text, "site skipped · 3 LFS objects not sent") {
		t.Errorf("completion text = %q, want the count of the LFS objects not sent", text)
	}
	if tone != tuicore.MessageTypeWarning {
		t.Errorf("tone = %v, want warning", tone)
	}
}

// TestFormatPushCompletion_OneLinePerRemote: a fan-out push reports every remote, in order.
func TestFormatPushCompletion_OneLinePerRemote(t *testing.T) {
	text, _ := formatPushCompletion(PushCompletedMsg{Results: []client.Result{
		{Push: &gitmsg.PushResult{Remote: "r2", Commits: 3, Refs: 1}, Site: client.SiteOutcome{Published: true}},
		{Push: &gitmsg.PushResult{Remote: "backup", Commits: 3, Refs: 1}, Site: client.SiteOutcome{Skipped: "non-s3 remote"}},
	}})
	r2 := strings.Index(text, "to r2")
	backup := strings.Index(text, "to backup")
	if r2 < 0 || backup < 0 {
		t.Fatalf("completion text = %q, want both remotes", text)
	}
	if r2 > backup {
		t.Errorf("completion text = %q, want r2 before backup", text)
	}
}

// stubContext is the AppContext the message handlers run against in tests; it records the status message.
type stubContext struct {
	state   *tuicore.State
	message string
	msgType tuicore.MessageType
}

func (c *stubContext) Workdir() string                       { return "" }
func (c *stubContext) CacheDir() string                      { return "" }
func (c *stubContext) IsFetching() bool                      { return false }
func (c *stubContext) SetFetching(bool)                      {}
func (c *stubContext) IsPushing() bool                       { return false }
func (c *stubContext) SetPushing(bool)                       {}
func (c *stubContext) Router() *tuicore.Router               { return nil }
func (c *stubContext) Host() tuicore.HostContext             { return c }
func (c *stubContext) Nav() tuicore.NavContext               { return nil }
func (c *stubContext) LoadLists() tea.Cmd                    { return nil }
func (c *stubContext) LoadUnreadCount() tea.Cmd              { return nil }
func (c *stubContext) LoadUnpushedCount() tea.Cmd            { return nil }
func (c *stubContext) RefreshTimeline() tea.Cmd              { return nil }
func (c *stubContext) RefreshCacheSize() tea.Cmd             { return nil }
func (c *stubContext) FetchRepo(string) tea.Cmd              { return nil }
func (c *stubContext) SetFetchStatus(time.Time, int)         {}
func (c *stubContext) SetFetchingInfo(int, int)              {}
func (c *stubContext) SetSaving(bool)                        {}
func (c *stubContext) SetRetracting(bool)                    {}
func (c *stubContext) Update(tea.Msg) tea.Cmd                { return nil }
func (c *stubContext) ActivateView() tea.Cmd                 { return nil }
func (c *stubContext) RefreshView() tea.Cmd                  { return nil }
func (c *stubContext) GetSourceItem(int) (string, int, bool) { return "", 0, false }
func (c *stubContext) UpdateSourceIndex(int, int)            {}
func (c *stubContext) State() *tuicore.State                 { return c.state }

func (c *stubContext) SetMessage(msg string, msgType tuicore.MessageType) {
	c.message, c.msgType = msg, msgType
}

func (c *stubContext) SetMessageWithTimeout(msg string, msgType tuicore.MessageType, _ time.Duration) tea.Cmd {
	c.SetMessage(msg, msgType)
	return nil
}

// TestPostRetracted_errorShowsItsText: a failed retraction of a post shows the error text, as the other retract handlers do.
func TestPostRetracted_errorShowsItsText(t *testing.T) {
	err := errors.New("post not found")
	ctx := &stubContext{state: &tuicore.State{}}
	handled, cmd := handleSocialMessages(postRetractedMsg{PostID: "#commit:0123456789ab", Err: err}, ctx)
	if !handled || cmd != nil {
		t.Errorf("handled = %v, cmd = %v, want true and no command", handled, cmd != nil)
	}
	if ctx.message != err.Error() || ctx.msgType != tuicore.MessageTypeError {
		t.Errorf("message = %q (%v), want the error text", ctx.message, ctx.msgType)
	}
}

// TestRepoAdd_warnsByTheCode: an add of a repository that the list has gives the warning from the add command of the list and of the picker, also when the text of the error changes.
func TestRepoAdd_warnsByTheCode(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "me@example.com"}, {"config", "user.name", "Me"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	address := "file://" + filepath.Join(t.TempDir(), "o", "alpha")
	ws := gitmsg.ReadWorkspace(dir)
	if res := social.CreateList(ws, "reading", "Reading"); !res.Success {
		t.Fatalf("CreateList: %s", res.Error.Text())
	}
	if res, _ := social.AddRepositoryToList(ws, "reading", address, "main", false); !res.Success {
		t.Fatalf("AddRepositoryToList: %s", res.Error.Text())
	}
	repos := newListReposView(dir)
	repos.list = social.List{ID: "reading", Name: "Reading"}
	picker := newListPickerView(dir)
	picker.followRepoURL = protocol.NormalizeURL(address)
	for name, cmd := range map[string]tea.Cmd{"list": repos.addRepo(address, "main", false), "picker": picker.addRepoToList("reading", "Reading")} {
		msg, ok := cmd().(repoAddedMsg)
		if !ok || msg.Err == nil {
			t.Fatalf("%s: add = %+v, want a refusal", name, msg)
		}
		msg.Err = fmt.Errorf("another text: %w", msg.Err)
		ctx := &stubContext{state: &tuicore.State{}}
		handleSocialMessages(msg, ctx)
		if !strings.HasPrefix(ctx.message, "Already in Reading: ") || ctx.msgType != tuicore.MessageTypeWarning {
			t.Errorf("%s: message = %q (%v), want the warning Already in Reading", name, ctx.message, ctx.msgType)
		}
	}
}
