// address_gate_test.go - The gate that holds each protocol.Address to a text that enters and to the one fallback
package gitmsg

import (
	"go/ast"
	"slices"
	"strings"
	"testing"
)

const (
	protocolPkg        = "library/core/protocol"
	identityConversion = "identity"
)

// TestLibrary_addressAtTheGitBoundary: a conversion to protocol.Address outside core/protocol and core/git is only in a listed entry of a text, no conversion takes an identity, a call of protocol.AddressOfIdentity is only in a listed place, and each listed line is in the code.
func TestLibrary_addressAtTheGitBoundary(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	used := map[string]bool{}
	allowed := map[string]map[string]string{"protocol.Address": addressEntries(), "protocol.AddressOfIdentity": addressFallbacks()}
	for _, f := range files {
		for _, found := range addressCalls(f) {
			owner, callee, _ := strings.Cut(found, " ")
			if callee == identityConversion {
				t.Errorf("an identity of protocol.NormalizeURL is converted to protocol.Address in %s: give git the stored address", owner)
				continue
			}
			if _, ok := allowed[callee][owner]; ok {
				used[owner+"/"+callee] = true
				continue
			}
			t.Errorf("%s in %s is not on the allowed list of %s: give git the stored address", callee, owner, callee)
		}
	}
	for owner := range addressEntries() {
		if !used[owner+"/protocol.Address"] {
			t.Errorf("an entry on the allowed list has no conversion to protocol.Address, remove it: %s", owner)
		}
	}
	for owner := range addressFallbacks() {
		if !used[owner+"/protocol.AddressOfIdentity"] {
			t.Errorf("a fallback on the allowed list has no call of protocol.AddressOfIdentity, remove it: %s", owner)
		}
	}
}

// addressEntries holds each function that converts a text to protocol.Address, with the text that enters there.
func addressEntries() map[string]string {
	return map[string]string{
		"library/core/gitmsg.forkIdentities":            "the message of a fork state ref",
		"library/core/gitmsg.RegisterFork":              "the user argument of a new fork",
		"library/extensions/memo.AddInherit":            "the user argument of a new memo inherit",
		"library/core/gitmsg.readRemotesAndEmail":       "the URL of a git remote of the workspace",
		"library/extensions/social.AddRepositoryToList": "the user argument of a new list member",
		"library/extensions/social.MemberAddress":       "the repository part of a list member",
		"library/extensions/social.RepositoryAddress":   "the URL of a git remote of the workspace",
		"library/tui.Model.exportArtifact":              "the URL of the git remote of a storage clone",
		"cli/gitsocial.classifyMirrorArgs":              "the user argument of a forge URL",
		"cli/gitsocial.importSource":                    "the user argument of an import",
		"cli/gitsocial.repositoryArgument":              "the user argument of a fetch",
		"cli/gitsocial.newPMIssueListCmd":               "the user argument --repo",
		"cli/gitsocial.newPMMilestoneListCmd":           "the user argument --repo",
		"cli/gitsocial.newPMSprintListCmd":              "the user argument --repo",
		"cli/gitsocial.newReviewPRListCmd":              "the user argument --repo",
		"cli/gitsocial.newReleaseListCmd":               "the user argument --repo",
	}
}

// addressFallbacks holds each function that calls protocol.AddressOfIdentity, with why the repository can have no stored address there.
func addressFallbacks() map[string]string {
	return map[string]string{
		"library/extensions/social.RepositoryAddress": "a repository that only a message or a TUI location names: no fork, git remote or list member, and not the workspace",
	}
}

// addressCalls returns "owner callee" for each conversion to protocol.Address outside core/protocol and core/git, each conversion of an identity, and each call of protocol.AddressOfIdentity, in each declaration of one parsed file.
// Not seen: an alias of the type, a generic conversion, a parse into an address, and an exported helper that takes any text.
func addressCalls(f gateFile) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		owner := f.pkg + ".package-level"
		if d, ok := decl.(*ast.FuncDecl); ok {
			owner = f.pkg + "." + funcName(d, f.name)
		}
		identities := map[string]bool{}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range n.Rhs {
					if i >= len(n.Lhs) {
						break
					}
					if id, ok := n.Lhs[i].(*ast.Ident); ok && protocolCall(f, rhs, "NormalizeURL") {
						identities[id.Name] = true
					}
				}
			case *ast.ValueSpec:
				for i, value := range n.Values {
					if i < len(n.Names) && protocolCall(f, value, "NormalizeURL") {
						identities[n.Names[i].Name] = true
					}
				}
			case *ast.CallExpr:
				switch {
				case protocolCall(f, n, "AddressOfIdentity"):
					out = append(out, owner+" protocol.AddressOfIdentity")
				case protocolCall(f, n, "Address") && len(n.Args) == 1 && isIdentity(f, n.Args[0], identities):
					out = append(out, owner+" "+identityConversion)
				case protocolCall(f, n, "Address") && !slices.Contains([]string{protocolPkg, gitPkg}, f.pkg):
					out = append(out, owner+" protocol.Address")
				}
			}
			return true
		})
	}
	return out
}

// protocolCall reports whether an expression is a call of the named function or type of core/protocol, in parentheses or not.
func protocolCall(f gateFile, expr ast.Expr, name string) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && f.imports[x.Name] == protocolPkg
}

// isIdentity reports whether an expression is a call of protocol.NormalizeURL or a name that one was assigned to in the same declaration.
func isIdentity(f gateFile, expr ast.Expr, identities map[string]bool) bool {
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
		return identities[id.Name]
	}
	return protocolCall(f, expr, "NormalizeURL")
}
