// keydoc_views_test.go - Tests that the key document holds the bindings of each view of the app
package tui

import (
	"slices"
	"testing"

	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuikeydoc"
)

// TestKeyDoc_eachViewOfTheApp checks that the bindings of each context in the registry of the app are the bindings of that context in the key document, in any order.
func TestKeyDoc_eachViewOfTheApp(t *testing.T) {
	zone.NewGlobal()
	workdir := t.TempDir()
	if err := git.Init(workdir, "main"); err != nil {
		t.Fatal(err)
	}
	m := NewModel(workdir, t.TempDir())
	docs := map[tuicore.Context][]string{}
	for _, domain := range tuikeydoc.CollectAll() {
		for _, ctx := range domain.Contexts {
			for _, k := range ctx.Keys {
				docs[ctx.Context] = append(docs[ctx.Context], k.Key+" "+k.Label)
			}
		}
	}
	for _, meta := range tuicore.AllViewMetas() {
		bindings := m.host.State().Registry.ForContext(meta.Context)
		app := make([]string, 0, len(bindings))
		for _, b := range bindings {
			app = append(app, b.Key+" "+b.Label)
		}
		slices.Sort(app)
		slices.Sort(docs[meta.Context])
		if !slices.Equal(app, docs[meta.Context]) {
			t.Errorf("context %s: the app has %q, the key document has %q", meta.Context, app, docs[meta.Context])
		}
	}
}
