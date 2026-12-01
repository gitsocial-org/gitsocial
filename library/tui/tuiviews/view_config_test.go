// view_config_test.go - The config view keeps a stored object out of its text edit
package tuiviews

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestConfigView_keepsTheSiteObject: the core config view lists no row for the site object, and e then enter on each row leaves the object equal.
func TestConfigView_keepsTheSiteObject(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.com"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatal(err)
		}
	}
	site := map[string]interface{}{"title": "A title", "accent": "#0a7", "publish": true}
	if err := gitmsg.WriteExtConfig(dir, "core", map[string]interface{}{"site": site, "name": "a name"}); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprint(site)
	v := NewConfigView()
	state := &tuicore.State{Workdir: dir, Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocConfig("core"))}
	v.Update(v.Activate(state)(), state)
	for _, kv := range v.keys {
		if kv.Key == "site" {
			t.Errorf("the config view lists the site object as the text %q", kv.Value)
		}
	}
	for range v.keys {
		v.Update(tea.KeyPressMsg{Code: 'e', Text: "e"}, state)
		v.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, state)
		v.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}, state)
	}
	gitmsg.InvalidateExtConfig(dir, "core")
	config, _ := gitmsg.ReadExtConfig(dir, "core")
	if got, ok := config["site"].(map[string]interface{}); !ok || fmt.Sprint(got) != want {
		t.Errorf("site after e and enter on each row = %#v, want the object %s", config["site"], want)
	}
	if strings.Contains(v.Render(state), "map[") {
		t.Error("the config view renders an object as a Go map")
	}
}
