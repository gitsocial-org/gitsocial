// host_test.go - Tests for layout calculation and for the host that gives a result to the location of its command
package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

func TestNewLayout_wide(t *testing.T) {
	l := NewLayout(120, 40)
	if l.Width != 120 {
		t.Errorf("Width = %d, want 120", l.Width)
	}
	if l.Height != 40 {
		t.Errorf("Height = %d, want 40", l.Height)
	}
	if l.NavWidth != 32 {
		t.Errorf("NavWidth = %d, want 32", l.NavWidth)
	}
	if l.ContentWidth != 88 {
		t.Errorf("ContentWidth = %d, want 88", l.ContentWidth)
	}
}

func TestNewLayout_narrow(t *testing.T) {
	l := NewLayout(79, 30)
	if l.NavWidth != 0 {
		t.Errorf("NavWidth = %d, want 0 for narrow terminal", l.NavWidth)
	}
	if l.ContentWidth != 79 {
		t.Errorf("ContentWidth = %d, want 79", l.ContentWidth)
	}
}

func TestNewLayout_exactBreakpoint(t *testing.T) {
	l := NewLayout(80, 30)
	if l.NavWidth != 32 {
		t.Errorf("NavWidth = %d, want 32 at width=80", l.NavWidth)
	}
	if l.ContentWidth != 48 {
		t.Errorf("ContentWidth = %d, want 48", l.ContentWidth)
	}
}

func TestLayout_ShowNav(t *testing.T) {
	wide := NewLayout(100, 30)
	if !wide.ShowNav() {
		t.Error("ShowNav() should be true for wide layout")
	}

	narrow := NewLayout(60, 30)
	if narrow.ShowNav() {
		t.Error("ShowNav() should be false for narrow layout")
	}
}

func TestNewLayout_contentWidthConsistency(t *testing.T) {
	for _, w := range []int{60, 79, 80, 100, 120, 200} {
		l := NewLayout(w, 30)
		if l.NavWidth+l.ContentWidth != w {
			t.Errorf("NavWidth(%d) + ContentWidth(%d) = %d, want %d", l.NavWidth, l.ContentWidth, l.NavWidth+l.ContentWidth, w)
		}
	}
}

func TestBackoffInterval_growth(t *testing.T) {
	for _, c := range []struct {
		base, streak int
		want         time.Duration
	}{
		{5, 0, 5 * time.Second},
		{5, 1, 6250 * time.Millisecond},
		{5, 4, 12207031250 * time.Nanosecond},
		{5, 27, autoFetchCeiling},
		{300, 1, 375 * time.Second},
		{300, 40, autoFetchCeiling},
		{0, 0, autoFetchCeiling},
	} {
		if got := backoffInterval(c.base, c.streak); got != c.want {
			t.Errorf("backoffInterval(%d, %d) = %v, want %v", c.base, c.streak, got, c.want)
		}
	}
	if got := backoffInterval(5, 26); got >= autoFetchCeiling || got < 25*time.Minute {
		t.Errorf("backoffInterval(5, 26) = %v, want the last step under the ceiling", got)
	}
}

// activateOnlyView is a view with an Activate and no Refresh, which counts its activations.
type activateOnlyView struct{ activations int }

func (v *activateOnlyView) Update(tea.Msg, *tuicore.State) tea.Cmd { return nil }
func (v *activateOnlyView) Render(*tuicore.State) string           { return "" }
func (v *activateOnlyView) Activate(*tuicore.State) tea.Cmd {
	v.activations++
	return nil
}

func TestRefreshView_neverActivates(t *testing.T) {
	view := &activateOnlyView{}
	host := NewHost(&tuicore.State{Router: tuicore.NewRouter(tuicore.Location{Path: "/stub"}), Registry: tuicore.NewRegistry()})
	host.AddView("/stub", view)
	if cmd := host.RefreshView(); cmd != nil {
		t.Errorf("RefreshView of a view with no Refresh returned a command")
	}
	if view.activations != 0 {
		t.Errorf("RefreshView called Activate %d times, want 0", view.activations)
	}
}

// loadResult is the result of a load of a loadView, named by the ID of its location.
type loadResult struct{ id string }

// loadView loads the ID of its location with a command of one form, a plain command, a batch or a sequence, and records each result that it gets.
type loadView struct {
	form string
	got  []string
}

func (v *loadView) Update(msg tea.Msg, _ *tuicore.State) tea.Cmd {
	if r, ok := msg.(loadResult); ok {
		v.got = append(v.got, r.id)
	}
	return nil
}
func (v *loadView) Render(*tuicore.State) string { return "" }
func (v *loadView) Activate(state *tuicore.State) tea.Cmd {
	id := state.Router.Location().Param("id")
	load := func() tea.Msg { return loadResult{id} }
	other := func() tea.Msg { return nil }
	switch v.form {
	case "batch":
		return tea.Batch(load, other)
	case "sequence":
		return tea.Sequence(other, load)
	}
	return load
}

// resultsOf runs a command and each command of its batches and sequences, and returns the results in order.
func resultsOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var msgs []tea.Msg
		for _, c := range batch {
			msgs = append(msgs, resultsOf(c)...)
		}
		return msgs
	}
	if rv := reflect.ValueOf(msg); rv.Kind() == reflect.Slice && strings.HasSuffix(fmt.Sprintf("%T", msg), ".sequenceMsg") {
		var msgs []tea.Msg
		for i := 0; i < rv.Len(); i++ {
			msgs = append(msgs, resultsOf(rv.Index(i).Interface().(tea.Cmd))...)
		}
		return msgs
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}

// TestHost_resultOfAnotherLocation: a late result of location A does not reach the view at location B, in each order and for a plain command, a batch and a sequence.
func TestHost_resultOfAnotherLocation(t *testing.T) {
	for _, form := range []string{"plain", "batch", "sequence"} {
		for _, aFirst := range []bool{true, false} {
			view := &loadView{form: form}
			host := NewHost(&tuicore.State{Router: tuicore.NewRouter(tuicore.Location{Path: "/load", Params: map[string]string{"id": "A"}}), Registry: tuicore.NewRegistry()})
			host.AddView("/load", view)
			cmdA := host.ActivateView()
			host.state.Router.Replace(tuicore.Location{Path: "/load", Params: map[string]string{"id": "B"}})
			cmdB := host.ActivateView()
			order := []tea.Cmd{cmdB, cmdA}
			if aFirst {
				order = []tea.Cmd{cmdA, cmdB}
			}
			for _, cmd := range order {
				for _, msg := range resultsOf(cmd) {
					host.Update(msg)
				}
			}
			if !slices.Equal(view.got, []string{"B"}) {
				t.Errorf("%s, A first %v: the view got %v, want only B", form, aFirst, view.got)
			}
		}
	}
}

// TestHost_resultOfAViewThatIsNotActive: a result reaches its view while another view is active and the view still shows the location of the command.
func TestHost_resultOfAViewThatIsNotActive(t *testing.T) {
	view, form := &loadView{}, &activateOnlyView{}
	host := NewHost(&tuicore.State{Router: tuicore.NewRouter(tuicore.Location{Path: "/load", Params: map[string]string{"id": "A"}}), Registry: tuicore.NewRegistry()})
	host.AddView("/load", view)
	host.AddView("/form", form)
	cmd := host.ActivateView()
	host.state.Router.Push(tuicore.Location{Path: "/form"})
	host.ActivateView()
	for _, msg := range resultsOf(cmd) {
		host.Update(msg)
	}
	if !slices.Equal(view.got, []string{"A"}) {
		t.Errorf("the view under the form got %v, want A", view.got)
	}
}
