// unpushed_mark_gate_test.go - The gate that keeps the unpushed mark of an item in the markers of its extension
package gitmsg

import (
	"go/ast"
	"slices"
	"sort"
	"strings"
	"testing"
)

// TestLibrary_unpushedMarkByTheLibrary: in pm, release and review, each exported function that returns an issue, a milestone, a sprint, a release or a pull request calls a marker of its package or an exported function of the package that returns one, the converters excepted; only a marker assigns IsUnpushed there, and no file of the CLI and the TUI assigns it.
func TestLibrary_unpushedMarkByTheLibrary(t *testing.T) {
	values := []string{"Issue", "Milestone", "Sprint", "Release", "PullRequest", "BoardView", "StackEntry"}
	markers := []string{"markIssues", "markMilestones", "markSprints", "markReleases", "markPullRequests"}
	converters := []string{"PMItemToIssue", "PMItemToMilestone", "PMItemToSprint", "ReleaseItemToRelease", "ReviewItemToPullRequest"}
	extensions := []string{"library/extensions/pm", "library/extensions/release", "library/extensions/review"}
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	returners := map[string][]string{}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && slices.Contains(extensions, f.pkg) && returnsValue(fn, values) {
				returners[f.pkg] = append(returners[f.pkg], fn.Name.Name)
			}
		}
	}
	var got []string
	for _, f := range files {
		extension := slices.Contains(extensions, f.pkg)
		client := strings.HasPrefix(f.pkg, "cli/") || f.pkg == "library/tui" || strings.HasPrefix(f.pkg, "library/tui/")
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if (extension && !slices.Contains(markers, fn.Name.Name) || client) && assignsField(fn.Body, "IsUnpushed") {
				got = append(got, f.pkg+"/"+f.name+":"+fn.Name.Name+" assigns IsUnpushed")
			}
			if !extension || !returnsValue(fn, values) || slices.Contains(converters, fn.Name.Name) {
				continue
			}
			marks := slices.ContainsFunc(markers, func(name string) bool { return callsFunc(fn.Body, name) })
			delegates := slices.ContainsFunc(returners[f.pkg], func(name string) bool {
				return name != fn.Name.Name && !slices.Contains(converters, name) && callsFunc(fn.Body, name)
			})
			if !marks && !delegates {
				got = append(got, f.pkg+"/"+f.name+":"+fn.Name.Name+" returns a value with no marker")
			}
		}
	}
	sort.Strings(got)
	if len(got) > 0 {
		t.Errorf("the unpushed mark has %d places outside the markers, want none: a function that returns an item marks it with the marker of its package\n  %s", len(got), strings.Join(got, "\n  "))
	}
}

// returnsValue reports whether an exported function with no receiver has one of the value types in its result.
func returnsValue(fn *ast.FuncDecl, values []string) bool {
	if fn.Recv != nil || !fn.Name.IsExported() || fn.Type.Results == nil {
		return false
	}
	return slices.ContainsFunc(values, func(name string) bool { return namesIdent(fn.Type.Results, name) })
}

// assignsField reports whether a body assigns to a field of the name.
func assignsField(body *ast.BlockStmt, field string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if assign, ok := n.(*ast.AssignStmt); ok {
			for _, left := range assign.Lhs {
				if sel, ok := left.(*ast.SelectorExpr); ok && sel.Sel.Name == field {
					found = true
				}
			}
		}
		return !found
	})
	return found
}
