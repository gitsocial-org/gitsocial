// keydoc.go - Types and binding collection for keybinding documentation generation
package tuikeydoc

import (
	zone "github.com/lrstanley/bubblezone/v2"

	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuimemo"
	"github.com/gitsocial-org/gitsocial/library/tui/tuipm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuirelease"
	"github.com/gitsocial-org/gitsocial/library/tui/tuireview"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
	"github.com/gitsocial-org/gitsocial/library/tui/tuiviews"
)

// KeyDoc represents a single keybinding for documentation.
type KeyDoc struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// ContextDoc represents all keybindings for a specific context.
type ContextDoc struct {
	Context   tuicore.Context `json:"context"`
	Title     string          `json:"title"`
	Component string          `json:"component,omitempty"` // "CardList", "SectionList", "VersionPicker", ""
	Keys      []KeyDoc        `json:"keys"`
}

// DomainDoc represents all contexts grouped under one domain.
type DomainDoc struct {
	Domain   string       `json:"domain"`
	Title    string       `json:"title"`
	Contexts []ContextDoc `json:"contexts"`
}

// docHost is a lightweight ViewHost for binding collection without TUI dependencies.
type docHost struct {
	state *tuicore.State
}

// AddView records a view's bindings in the documentation registry, ignoring views that carry none.
func (h *docHost) AddView(_ string, view tuicore.View) {
	if bp, ok := view.(tuicore.BindingProvider); ok {
		h.state.Registry.RegisterView(bp)
	}
}

// State returns the shared state the collected bindings live in.
func (h *docHost) State() *tuicore.State { return h.state }

// CollectAll bootstraps the registry and collects all keybindings grouped by domain.
func CollectAll() []DomainDoc {
	zone.NewGlobal()
	registry := tuicore.NewRegistry()
	state := &tuicore.State{
		Registry: registry,
	}
	host := &docHost{state: state}
	// Register core views
	host.AddView("/settings", tuiviews.NewSettingsView())
	host.AddView("/config", tuiviews.NewConfigView())
	host.AddView("/config/forks", tuiviews.NewForksView(""))
	host.AddView("/config/site", tuiviews.NewSiteView(""))
	host.AddView("/config/identity", tuiviews.NewIdentityView(""))
	host.AddView("/cache", tuiviews.NewCacheView())
	host.AddView("/analytics", tuiviews.NewAnalyticsView())
	host.AddView("/help", tuiviews.NewHelpView())
	host.AddView("/search", tuiviews.NewSearchView("", nil, nil))
	host.AddView("/search/help", tuiviews.NewSearchHelpView())
	host.AddView("/notifications", tuiviews.NewNotificationsView("", nil, nil, nil, nil))
	host.AddView("/errorlog", tuiviews.NewErrorLogView())
	host.AddView("/diff", tuiviews.NewCommitDiffView(""))
	// Register extension views
	tuisocial.Register(host)
	tuipm.Register(host)
	tuirelease.Register(host)
	tuireview.Register(host)
	tuimemo.Register(host)
	// Register global keys last (same order as app.go)
	tuicore.RegisterGlobalKeys(registry)
	// Collect per-context bindings from ViewMeta registration order
	domains := make(map[string]*DomainDoc)
	seen := make(map[tuicore.Context]bool)
	for _, meta := range tuicore.AllViewMetas() {
		if seen[meta.Context] {
			continue
		}
		seen[meta.Context] = true
		bindings := registry.ForContext(meta.Context)
		if len(bindings) == 0 {
			continue
		}
		var keys []KeyDoc
		for _, b := range bindings {
			keys = append(keys, KeyDoc{Key: b.Key, Label: b.Label})
		}
		domain := tuicore.DomainOf(meta.Context)
		ctxDoc := ContextDoc{
			Context:   meta.Context,
			Title:     meta.Title,
			Component: meta.Component,
			Keys:      keys,
		}
		if d, ok := domains[domain]; ok {
			d.Contexts = append(d.Contexts, ctxDoc)
		} else {
			domainTitle := domainTitles[domain]
			if domainTitle == "" {
				domainTitle = domain
			}
			domains[domain] = &DomainDoc{
				Domain:   domain,
				Title:    domainTitle,
				Contexts: []ContextDoc{ctxDoc},
			}
		}
	}
	// Sort by domain order
	var result []DomainDoc
	for _, d := range domainOrder {
		if doc, ok := domains[d]; ok {
			result = append(result, *doc)
		}
	}
	return result
}
