// view_detail_keys_test.go - Tests that the keys of the milestone and sprint detail are their bindings, and the footer shows a key only when it acts
package tuipm

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// detailKeyCase is one detail view in one state: a press of a key on a fresh view, its bindings and its footer.
type detailKeyCase struct {
	name     string
	press    func(r rune) bool
	bindings []tuicore.Binding
	footer   func() string
}

// detailKeyCases gives the milestone detail and the sprint detail of an own item in each state.
func detailKeyCases(t *testing.T) []detailKeyCase {
	const repo = "https://forge.example/team/app"
	var cases []detailKeyCase
	for _, s := range []pm.State{pm.StateOpen, pm.StateClosed, pm.StateCancelled} {
		fresh := func() *milestoneDetailView {
			v := newMilestoneDetailView(t.TempDir())
			v.workspaceURL, v.loaded = repo, true
			v.milestone = &pm.Milestone{ItemHead: resolve.ItemHead{ID: repo + "#commit:aaaaaaaaaaaa@gitmsg/pm", Repository: repo}, Subject: "v1", State: s}
			v.SetSize(160, 40)
			return v
		}
		cases = append(cases, detailKeyCase{
			name:     "milestone " + string(s),
			press:    func(r rune) bool { v := fresh(); pressKey(v, r, &tuicore.State{}); return v.confirm.IsActive() },
			bindings: fresh().Bindings(),
			footer:   func() string { return detailFooter(fresh()) },
		})
	}
	for _, s := range []pm.SprintState{pm.SprintStatePlanned, pm.SprintStateActive, pm.SprintStateCompleted} {
		fresh := func() *sprintDetailView {
			v := newSprintDetailView(t.TempDir())
			v.workspaceURL, v.loaded = repo, true
			v.sprint = &pm.Sprint{ItemHead: resolve.ItemHead{ID: repo + "#commit:bbbbbbbbbbbb@gitmsg/pm", Repository: repo}, Subject: "Sprint 1", State: s}
			v.SetSize(160, 40)
			return v
		}
		cases = append(cases, detailKeyCase{
			name:     "sprint " + string(s),
			press:    func(r rune) bool { v := fresh(); pressKey(v, r, &tuicore.State{}); return v.confirm.IsActive() },
			bindings: fresh().Bindings(),
			footer:   func() string { return detailFooter(fresh()) },
		})
	}
	return cases
}

// detailFooter renders a view with its own bindings and gives the text of its last line, the footer.
func detailFooter(view interface {
	tuicore.BindingProvider
	Render(*tuicore.State) string
}) string {
	registry := tuicore.NewRegistry()
	registry.RegisterView(view)
	out := ansi.Strip(view.Render(&tuicore.State{Width: 160, Height: 40, Registry: registry}))
	lines := strings.Split(strings.TrimRight(out, "\n "), "\n")
	return lines[len(lines)-1]
}

// TestPMDetailKeys_eachActionHasABinding checks that each letter that opens a dialog on the milestone or sprint detail has a binding, and that the footer shows the binding of such a key only in a state where the key opens the dialog.
func TestPMDetailKeys_eachActionHasABinding(t *testing.T) {
	cases := detailKeyCases(t)
	acts := make([]map[string]bool, len(cases))
	dialogKeys := map[string]map[string]bool{}
	for i, c := range cases {
		kind, _, _ := strings.Cut(c.name, " ")
		if dialogKeys[kind] == nil {
			dialogKeys[kind] = map[string]bool{}
		}
		acts[i] = map[string]bool{}
		for _, r := range "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ" {
			if c.press(r) {
				acts[i][string(r)] = true
				dialogKeys[kind][string(r)] = true
			}
		}
	}
	for i, c := range cases {
		kind, _, _ := strings.Cut(c.name, " ")
		bound := map[string]string{}
		for _, b := range c.bindings {
			bound[b.Key] = b.Label
		}
		footer := c.footer()
		for key := range dialogKeys[kind] {
			label, ok := bound[key]
			if !ok {
				t.Errorf("%s: the key %s opens a dialog and has no binding", c.name, key)
				continue
			}
			if strings.Contains(footer, key+":"+label) && !acts[i][key] {
				t.Errorf("%s: the footer %q shows %s:%s, whose key does nothing in this state", c.name, footer, key, label)
			}
		}
	}
}
