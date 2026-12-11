// fetch_close_gate_test.go - The gate that holds each fetch sequence of library/client to the one close
package gitmsg

import (
	"go/ast"
	"strings"
	"testing"
)

const clientPkg = "library/client"

// fetchCloseAllowed gives each function of library/client with a call that it makes outside the close, with its reason.
func fetchCloseAllowed() map[string]string {
	return map[string]string{
		"closeFetch cache.ReconcileVersions":             "the close",
		"closeFetch social.RecountAllInteractions":       "the close",
		"FetchForks cache.ReconcileVersions":             "the proposals attach before the heads of the fork pull requests are read",
		"FetchForks fetch.FetchForks":                    "client.Fetch closes after it in SyncWorkspace",
		"RemoveRepository social.RecountAllInteractions": "a removal is no fetch, and it returns the error of the recount",
		"SyncWorkspaceQuick fetch.SyncWorkspaceQuick":    "the quick pass reconciles before its batch counts, and the continue pass closes",
	}
}

// fetchCloseCall names a call of a fetch.Fetch* or fetch.SyncWorkspace* function, of cache.ReconcileVersions or of social.RecountAllInteractions, else an empty text.
func fetchCloseCall(f gateFile, call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	switch name := sel.Sel.Name; f.imports[x.Name] {
	case "library/core/fetch":
		if strings.HasPrefix(name, "Fetch") || strings.HasPrefix(name, "SyncWorkspace") {
			return "fetch." + name
		}
	case "library/core/cache":
		if name == "ReconcileVersions" {
			return "cache." + name
		}
	case "library/extensions/social":
		if name == "RecountAllInteractions" {
			return "social." + name
		}
	}
	return ""
}

// fetchCloseViolations returns each function of a file of library/client that calls a fetch and not closeFetch, or calls the reconcile or the recount, outside the allowed calls; used collects the allowed calls that the file has.
func fetchCloseViolations(f gateFile, used map[string]bool) []string {
	var out []string
	allowed := fetchCloseAllowed()
	for _, decl := range f.ast.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		name := funcName(fn, f.name)
		closes := false
		var calls []string
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				closes = closes || callName(call) == "closeFetch"
				if text := fetchCloseCall(f, call); text != "" {
					calls = append(calls, text)
				}
			}
			return true
		})
		for _, text := range calls {
			key := name + " " + text
			switch {
			case allowed[key] != "":
				used[key] = true
			case strings.HasPrefix(text, "fetch.") && closes:
			case strings.HasPrefix(text, "fetch."):
				out = append(out, name+" calls "+text+" and no closeFetch")
			default:
				out = append(out, name+" calls "+text+": call closeFetch")
			}
		}
	}
	return out
}

// TestLibrary_oneFetchClose: in the non-test source of library/client, each function that calls a fetch.Fetch* or fetch.SyncWorkspace* function calls closeFetch, and only closeFetch calls cache.ReconcileVersions and social.RecountAllInteractions, outside the allowed calls; each allowed call is in the code.
func TestLibrary_oneFetchClose(t *testing.T) {
	used := map[string]bool{}
	for _, f := range parseGateFiles(t, moduleRoot(t), clientPkg) {
		for _, v := range fetchCloseViolations(f, used) {
			t.Errorf("%s/%s %s", f.pkg, f.name, v)
		}
	}
	for key := range fetchCloseAllowed() {
		if !used[key] {
			t.Errorf("an allowed call is not in the code, remove it: %s", key)
		}
	}
}

// TestLibrary_oneFetchClose_samples: fetchCloseViolations refuses the deleted recount, a fetch with no close and a reconcile of its own, and accepts a fetch that closes.
func TestLibrary_oneFetchClose_samples(t *testing.T) {
	check := func(body string) int {
		f := sampleGateFile(t, clientPkg, "package client\n"+body+"\n")
		f.imports["fetch"], f.imports["cache"], f.imports["social"] = "library/core/fetch", "library/core/cache", "library/extensions/social"
		return len(fetchCloseViolations(f, map[string]bool{}))
	}
	for body, want := range map[string]int{
		"func FetchRepository() { fetch.FetchRepository(ws, d, a, b, nil, nil); recountSocialInteractions() }\nfunc recountSocialInteractions() { _ = social.RecountAllInteractions() }": 2,
		"func FetchMonth() { fetch.FetchRepositoryRange(ws, d, a, b, s, e, nil, nil) }":                                                                                                  1,
		"func repair() { _, _ = cache.ReconcileVersions() }":                                                                                                                             1,
		"func FetchRepository() { fetch.FetchRepository(ws, d, a, b, nil, nil); closeFetch() }":                                                                                          0,
	} {
		if got := check(body); got != want {
			t.Errorf("fetchCloseViolations gives %d violations for %q, want %d", got, body, want)
		}
	}
}
