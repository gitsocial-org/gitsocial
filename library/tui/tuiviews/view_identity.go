// view_identity.go - Passive status view showing the workspace user's verification state
package tuiviews

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/identity"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

var CoreIdentity = tuicore.RegisterContext("core.identity")

// init registers the identity view at /config/identity.
func init() {
	tuicore.RegisterViewMeta(tuicore.ViewMeta{Path: "/config/identity", Context: CoreIdentity, Title: "Identity", Icon: "⚿", NavItemID: "identity"})
}

// IdentityView shows the user's git signing config and the cached binding for
// their (signing key, email) pair. Verification of the user's own binding is
// driven by the background verifier; this view adds an on-demand email lookup
// (`r`) mirroring the `id resolve` CLI verb.
type IdentityView struct {
	workdir    string
	loaded     *identityLoadedMsg // the git config and the binding of the last load
	input      textinput.Model
	resolving  bool
	resolved   *identity.ResolvedIdentity
	resolveErr string
}

// NewIdentityView creates the identity status + lookup view.
func NewIdentityView(workdir string) *IdentityView {
	input := textinput.New()
	input.CharLimit = 254
	input.Prompt = "> "
	tuicore.StyleTextInput(&input, tuicore.Dim, lipgloss.NewStyle(), tuicore.Dim)
	return &IdentityView{workdir: workdir, input: input}
}

// SetSize is unused for this view.
func (v *IdentityView) SetSize(width, height int) {}

// Activate starts the load of the signing configuration and its binding.
func (v *IdentityView) Activate(state *tuicore.State) tea.Cmd {
	v.loaded = nil
	return loadIdentity(v.workdir)
}

// Refresh loads the signing configuration again and keeps an open lookup with its typed text.
func (v *IdentityView) Refresh(state *tuicore.State) tea.Cmd {
	return loadIdentity(v.workdir)
}

// identityLoadedMsg carries the git config of the signing key, the signer key of the cache and its binding.
type identityLoadedMsg struct {
	name, email, signingKey, format, gpgsign, signerKey string
	binding                                             *identity.Binding
}

// loadIdentity reads the workspace value, the git config of the signing key and the binding of the signer key.
func loadIdentity(workdir string) tea.Cmd {
	return func() tea.Msg {
		ws := gitmsg.ReadWorkspace(workdir)
		msg := identityLoadedMsg{name: git.GetUserName(workdir), email: ws.Email, signingKey: git.GetGitConfig(workdir, "user.signingkey"), format: git.GetGitConfig(workdir, "gpg.format")}
		if msg.format == "" {
			msg.format = "gpg"
		}
		if msg.email == "" || msg.signingKey == "" {
			return msg
		}
		if msg.signerKey = identity.FindUserSignerKey(ws.RepoURL, msg.email); msg.signerKey == "" {
			msg.gpgsign = git.GetGitConfig(workdir, "commit.gpgsign")
			return msg
		}
		msg.binding = identity.LookupBinding(msg.signerKey, msg.email)
		return msg
	}
}

// Update handles policy toggles and the on-demand email lookup.
func (v *IdentityView) Update(msg tea.Msg, state *tuicore.State) tea.Cmd {
	switch msg := msg.(type) {
	case identityLoadedMsg:
		v.loaded = &msg
		return nil
	case identityResolvedMsg:
		v.resolving = false
		v.input.Blur()
		if msg.err != nil {
			v.resolveErr = msg.err.Error()
			v.resolved = nil
		} else {
			v.resolveErr = ""
			v.resolved = msg.resolved
		}
		return nil
	case tea.KeyPressMsg:
		if v.resolving {
			switch msg.String() {
			case "esc":
				v.resolving = false
				v.input.Blur()
				return nil
			case "enter":
				email := strings.TrimSpace(v.input.Value())
				if email == "" {
					return nil
				}
				return doResolveIdentity(email)
			}
			var cmd tea.Cmd
			v.input, cmd = v.input.Update(msg)
			return cmd
		}
		switch msg.String() {
		case "d":
			v.toggleDNSVerification()
			return loadIdentity(v.workdir)
		case "r":
			v.resolving = true
			v.resolveErr = ""
			v.input.SetValue("")
			return v.input.Focus()
		}
	default:
		if v.resolving {
			var cmd tea.Cmd
			v.input, cmd = v.input.Update(msg)
			return cmd
		}
	}
	return nil
}

// IsInputActive returns true only while the email-resolve prompt is open.
func (v *IdentityView) IsInputActive() bool { return v.resolving }

// Bindings returns the policy-toggle and lookup keys.
func (v *IdentityView) Bindings() []tuicore.Binding {
	noop := func(*tuicore.HandlerContext) (bool, tea.Cmd) { return false, nil }
	return []tuicore.Binding{
		{Key: "d", Label: "toggle DNS verification", Contexts: []tuicore.Context{CoreIdentity}, Handler: noop},
		{Key: "r", Label: "resolve email", Contexts: []tuicore.Context{CoreIdentity}, Handler: noop},
	}
}

// doResolveIdentity resolves an email to its declared identity via the DNS
// well-known endpoint (mirrors `gitsocial id resolve`). Runs async; reports
// through identityResolvedMsg.
func doResolveIdentity(email string) tea.Cmd {
	return func() tea.Msg {
		resolved, err := identity.ResolveIdentity(email)
		return identityResolvedMsg{resolved: resolved, err: err}
	}
}

// identityResolvedMsg carries the result of an async email resolve.
type identityResolvedMsg struct {
	resolved *identity.ResolvedIdentity
	err      error
}

// toggleDNSVerification flips identity.dns_verification through the settings
// Manager (lands in the personal repo) and syncs the in-process verifier flag.
func (v *IdentityView) toggleDNSVerification() {
	next := !identity.IsDNSVerificationEnabled()
	val := "false"
	if next {
		val = "true"
	}
	if err := settings.NewManager().Write("identity.dns_verification", val); err != nil {
		return
	}
	identity.SetDNSVerificationEnabled(next)
}

// Render renders the view.
func (v *IdentityView) Render(state *tuicore.State) string {
	wrapper := tuicore.NewViewWrapper(state)
	rs := tuicore.RowStylesWithWidths(16, 0)
	verified := lipgloss.NewStyle().Foreground(tuicore.IdentityMe)

	if v.loaded == nil {
		return wrapper.Render(tuicore.Dim.Render("Loading identity..."), tuicore.RenderFooter(state.Registry, CoreIdentity, nil))
	}
	var b strings.Builder

	b.WriteString(tuicore.RenderHeader(rs, "Git Signing Configuration"))
	b.WriteString("\n")

	name, email, signingKey, signingFormat := v.loaded.name, v.loaded.email, v.loaded.signingKey, v.loaded.format

	if name != "" {
		b.WriteString(tuicore.RenderRow(rs, "Name", name, "", false))
		b.WriteString("\n")
	}
	if email != "" {
		b.WriteString(tuicore.RenderRow(rs, "Email", email, "", false))
		b.WriteString("\n")
	} else {
		b.WriteString(tuicore.RenderRow(rs, "Email", tuicore.Dim.Render("not configured (set git config user.email)"), "", false))
		b.WriteString("\n")
	}
	if signingKey != "" {
		b.WriteString(tuicore.RenderRow(rs, "Signing key", truncateKeyDisplay(signingKey), "", false))
		b.WriteString("\n")
		b.WriteString(tuicore.RenderRow(rs, "Format", signingFormat, "", false))
		b.WriteString("\n")
	} else {
		b.WriteString(tuicore.RenderRow(rs, "Signing key", tuicore.Dim.Render("not configured (set git config user.signingkey)"), "", false))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(tuicore.RenderHeader(rs, "Verification Status"))
	b.WriteString("\n")

	if email == "" || signingKey == "" {
		b.WriteString("  ")
		b.WriteString(tuicore.Dim.Render("configure name, email, and signing key to enable verification"))
		b.WriteString("\n")
	} else {
		if v.loaded.signerKey == "" {
			if v.loaded.gpgsign != "true" {
				b.WriteString(tuicore.RenderRow(rs, "Status", tuicore.Dim.Render("commits are not auto-signed (set commit.gpgsign=true)"), "", false))
			} else {
				b.WriteString(tuicore.RenderRow(rs, "Status", tuicore.Dim.Render("no signed commits cached (run gitsocial fetch)"), "", false))
			}
			b.WriteString("\n")
		} else {
			binding := v.loaded.binding
			statusText, ok := identityStatusText(binding)
			if ok {
				b.WriteString(tuicore.RenderRow(rs, "Status", verified.Render(tuicore.SafeIcon("⚿")+" "+statusText), "", false))
			} else {
				b.WriteString(tuicore.RenderRow(rs, "Status", tuicore.Dim.Render(statusText), "", false))
			}
			b.WriteString("\n")
			if binding != nil && binding.ForgeHost != "" {
				b.WriteString(tuicore.RenderRow(rs, "Forge", binding.ForgeHost, "", false))
				b.WriteString("\n")
			}
			if binding != nil && binding.ForgeAccount != "" {
				b.WriteString(tuicore.RenderRow(rs, "Account", binding.ForgeAccount, "", false))
				b.WriteString("\n")
			}
		}
	}

	b.WriteString("\n")
	b.WriteString(tuicore.RenderHeader(rs, "Policies"))
	b.WriteString("\n")
	dnsState := "off"
	if identity.IsDNSVerificationEnabled() {
		dnsState = "on"
	}
	b.WriteString(tuicore.RenderRow(rs, "DNS verification", dnsState+"  "+tuicore.Dim.Render("(d to toggle)"), "", false))
	b.WriteString("\n")

	b.WriteString("\n")
	b.WriteString(tuicore.RenderHeader(rs, "Identity Lookup"))
	b.WriteString("\n")
	if v.resolving {
		b.WriteString(tuicore.RenderRow(rs, "Resolve email", v.input.View(), "", false))
		b.WriteString("\n")
	} else {
		b.WriteString(tuicore.RenderRow(rs, "Resolve email", tuicore.Dim.Render("(r to look up an email via DNS)"), "", false))
		b.WriteString("\n")
	}
	if v.resolveErr != "" {
		b.WriteString("  ")
		b.WriteString(lipgloss.NewStyle().Foreground(tuicore.StatusError).Render("Error: " + v.resolveErr))
		b.WriteString("\n")
	} else if v.resolved != nil {
		b.WriteString(tuicore.RenderRow(rs, "  Email", v.resolved.Email, "", false))
		b.WriteString("\n")
		b.WriteString(tuicore.RenderRow(rs, "  Key", truncateKeyDisplay(v.resolved.Key), "", false))
		b.WriteString("\n")
		b.WriteString(tuicore.RenderRow(rs, "  Type", v.resolved.KeyType(), "", false))
		b.WriteString("\n")
		if v.resolved.Repo != "" {
			b.WriteString(tuicore.RenderRow(rs, "  Repo", v.resolved.Repo, "", false))
			b.WriteString("\n")
		}
		src := "fetched"
		if v.resolved.Cached {
			src = "cached"
		}
		b.WriteString(tuicore.RenderRow(rs, "  Source", src, "", false))
		b.WriteString("\n")
	}

	footer := tuicore.RenderFooter(state.Registry, CoreIdentity, nil)
	if v.resolving {
		footer = tuicore.Dim.Render("type an email · enter to resolve · esc to cancel")
	}
	return wrapper.Render(b.String(), footer)
}

// identityStatusText returns a short status label and whether it represents a
// verified state (suitable for ⚿ rendering).
func identityStatusText(b *identity.Binding) (string, bool) {
	if b == nil {
		return "no cached attestation (run gitsocial fetch)", false
	}
	if !b.Verified {
		return "no attestation source affirmed this binding", false
	}
	switch b.Source {
	case identity.SourceForgeGPG:
		return "verified (forge GPG)", true
	case identity.SourceForgeAPI:
		return "verified (forge API)", true
	case identity.SourceDNS:
		return "verified (DNS)", true
	default:
		return "verified", true
	}
}

// truncateKeyDisplay shortens a key for display.
func truncateKeyDisplay(key string) string {
	parts := strings.Fields(key)
	if len(parts) < 2 {
		if len(key) > 32 {
			return key[:16] + "..." + key[len(key)-12:]
		}
		return key
	}
	b64 := parts[1]
	if len(b64) > 16 {
		b64 = b64[:8] + "..." + b64[len(b64)-4:]
	}
	return parts[0] + " " + b64
}
