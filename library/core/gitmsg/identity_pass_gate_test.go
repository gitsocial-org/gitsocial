// identity_pass_gate_test.go - The gate that keeps identity.CheckRepository the one caller of the steps of the identity pass
package gitmsg

import (
	"go/ast"
	"testing"
)

// identityPkg is the import path of the identity package.
const identityPkg = "library/core/identity"

// identityPassSteps are the steps of the identity pass, which only CheckRepository calls, and the merge step of the workspace.
var identityPassSteps = map[string]bool{"BackfillSignerKeys": true, "ResolveWaiting": true, "CheckForges": true, "CheckDomains": true, "ReadMergeSigners": true}

// TestLibrary_oneIdentityPass: in the non-test Go source of the library and the CLI, no file names VerifyCandidates or VerifyCandidate, and only identity.CheckRepository names BackfillSignerKeys, ResolveWaiting, CheckForges and CheckDomains, with the one exception of BackfillSignerKeys in client.markSource, the step of a push with no check; only fetch.BackfillWorkspaceIdentity and client.markSource name ReadMergeSigners.
func TestLibrary_oneIdentityPass(t *testing.T) {
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		for _, decl := range f.ast.Decls {
			owner := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				owner = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				name := ""
				switch x := n.(type) {
				case *ast.SelectorExpr:
					if id, ok := x.X.(*ast.Ident); ok && f.imports[id.Name] == identityPkg {
						name = x.Sel.Name
					}
				case *ast.Ident:
					if f.pkg == identityPkg {
						name = x.Name
					}
				}
				switch {
				case name == "VerifyCandidates" || name == "VerifyCandidate":
					t.Errorf("%s/%s names %s in %s: the identity pass of a repository is identity.CheckRepository", f.pkg, f.name, name, owner)
				case !identityPassSteps[name]:
				case f.pkg == identityPkg && owner == "CheckRepository":
				case f.pkg == "library/client" && owner == "markSource" && (name == "BackfillSignerKeys" || name == "ReadMergeSigners"):
				case f.pkg == "library/core/fetch" && owner == "BackfillWorkspaceIdentity" && name == "ReadMergeSigners":
				case f.pkg == identityPkg && owner == name:
				default:
					t.Errorf("%s/%s names %s in %s: call identity.CheckRepository", f.pkg, f.name, name, owner)
				}
				return true
			})
		}
	}
}
