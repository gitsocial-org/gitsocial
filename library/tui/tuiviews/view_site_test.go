// view_site_test.go - The site view changes one key of the site object
package tuiviews

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/site"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestSiteView_editKeepsAnUnknownKey: an edit of the site view keeps a key of the site object that is no site key, and an empty value clears its key.
func TestSiteView_editKeepsAnUnknownKey(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.com"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatal(err)
		}
	}
	if err := gitmsg.WriteExtConfig(dir, "core", map[string]interface{}{"site": map[string]interface{}{"title": "T", "accent": "#0a7", "extra": "x"}}); err != nil {
		t.Fatal(err)
	}
	v := NewSiteView(dir)
	state := &tuicore.State{Workdir: dir, Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocConfig("core"))}
	v.Activate(state)
	edit := func(value string) {
		v.Update(tea.KeyPressMsg{Code: 'e', Text: "e"}, state)
		v.input.SetValue(value)
		v.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, state)
		if v.err != "" {
			t.Fatalf("edit to %q: %s", value, v.err)
		}
	}
	edit("New title")
	v.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}, state)
	edit("")
	gitmsg.InvalidateExtConfig(dir, "core")
	config, _ := gitmsg.ReadExtConfig(dir, "core")
	want := map[string]interface{}{"title": "New title", "extra": "x"}
	if got, _ := config["site"].(map[string]interface{}); !reflect.DeepEqual(got, want) {
		t.Errorf("site after an edit of title and a clear of accent = %v, want %v", config["site"], want)
	}
	v.Update(tea.KeyPressMsg{Code: 'e', Text: "e"}, state)
	v.input.SetValue("red")
	v.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, state)
	if v.err == "" || !v.editMode {
		t.Errorf("an accent that is not valid: err %q, edit mode %v, want the error and the form kept open", v.err, v.editMode)
	}
}

// TestSiteView_keysAreTheSiteKeys: the rows of the site view are the site keys in their order, and each row edits its own field.
func TestSiteView_keysAreTheSiteKeys(t *testing.T) {
	var c site.SiteCustomization
	labels := make([]string, 0, len(siteFields))
	for _, f := range siteFields {
		labels = append(labels, f.label)
		*f.get(&c) = f.label
	}
	if !reflect.DeepEqual(labels, site.SiteKeys()) {
		t.Errorf("the rows of the site view = %v, want %v", labels, site.SiteKeys())
	}
	for _, key := range site.SiteKeys() {
		if got := site.SiteValue(c, key); got != key {
			t.Errorf("the row %s edits the field of %s", key, got)
		}
	}
}

// TestSiteView_publishTextNamesThePush: the key p of the site view starts the push of the TUI, which sends the config ref, and the text names that push, not a site-only pass that keeps the config of the bucket.
func TestSiteView_publishTextNamesThePush(t *testing.T) {
	v := NewSiteView(t.TempDir())
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocConfig("core"))}
	text := v.Render(state)
	if !strings.Contains(text, "publish with 'p' or `gitsocial push`.") || strings.Contains(text, "--site-only") {
		t.Errorf("the site view text does not name the push that sends the config:\n%s", text)
	}
	started := false
	for _, b := range v.Bindings() {
		if b.Key == "p" {
			b.Handler(&tuicore.HandlerContext{StartPush: func() tea.Cmd { started = true; return nil }})
		}
	}
	if !started {
		t.Error("the key p of the site view does not start the push of the TUI")
	}
}
