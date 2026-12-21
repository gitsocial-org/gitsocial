// site_pass_gate_test.go - The gate that holds the site to one sequence of a pass
package gitmsg

import (
	"go/ast"
	"slices"
	"testing"
)

// sitePassParts are the steps of a site pass, each called only from the one function of the pass.
var sitePassParts = []string{"writeSiteHead", "syncAvatarStore", "syncSiteMarks", "siteMaintenanceUpToDate", "RebuildRefManifest", "ensureSiteShell", "writeSitePMConfig", "writeSiteCustomization", "writeSiteTags", "updateSiteItems", "writeSiteStats", "siteItemsBootstrapPending", "rebuildSitePages", "maintainSiteForks", "writeSitePushState"}

// sitePassShellUpload is the upload of the shell, which the pass calls for a repair and ensureSiteShell for a new version.
const sitePassShellUpload = "uploadSiteFiles"

// sitePassEntryCalls are the functions of package site that an entry of a pass can call: the read of the inputs, the pass, and the readers of what only the entry knows.
var sitePassEntryCalls = []string{"readPassInputs", "sitePass", "siteEnabled", "workspaceAvatarStore"}

// TestLibrary_oneSitePass: in the non-test source, each step of a site pass is called from sitePass alone, sitePass from the two entries of a pass, and an entry calls no other function of package site, so a second sequence of the steps and a writer of one entry cannot exist.
func TestLibrary_oneSitePass(t *testing.T) {
	callers := map[string][]string{}
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	siteFuncs := map[string]bool{}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && f.pkg == "library/core/site" {
				siteFuncs[fn.Name.Name] = true
			}
		}
	}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if entry := f.pkg == "library/core/site" && (fn.Name.Name == "PostPushMaintenance" || fn.Name.Name == "Rebuild"); entry {
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if id, ok := call.Fun.(*ast.Ident); ok && siteFuncs[id.Name] && !slices.Contains(sitePassEntryCalls, id.Name) {
							t.Errorf("the entry %s calls %s, want only %v", fn.Name.Name, id.Name, sitePassEntryCalls)
						}
					}
					return true
				})
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				name := ""
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					name = fun.Name
				case *ast.SelectorExpr:
					name = fun.Sel.Name
				}
				if name == "sitePass" || name == sitePassShellUpload || slices.Contains(sitePassParts, name) {
					caller := f.pkg + "." + fn.Name.Name
					if !slices.Contains(callers[name], caller) {
						callers[name] = append(callers[name], caller)
					}
				}
				return true
			})
		}
	}
	for _, part := range sitePassParts {
		if got := callers[part]; !slices.Equal(got, []string{"library/core/site.sitePass"}) {
			t.Errorf("%s is called from %v, want sitePass alone", part, got)
		}
	}
	if got, want := slices.Sorted(slices.Values(callers[sitePassShellUpload])), []string{"library/core/site.ensureSiteShell", "library/core/site.sitePass"}; !slices.Equal(got, want) {
		t.Errorf("%s is called from %v, want %v", sitePassShellUpload, got, want)
	}
	got := slices.Sorted(slices.Values(callers["sitePass"]))
	if want := []string{"library/core/site.PostPushMaintenance", "library/core/site.Rebuild"}; !slices.Equal(got, want) {
		t.Errorf("sitePass is called from %v, want %v", got, want)
	}
}
