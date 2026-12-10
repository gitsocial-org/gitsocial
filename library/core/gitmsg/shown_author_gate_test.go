// shown_author_gate_test.go - The gate that holds the shown author and time of an item to the cache and core/resolve
package gitmsg

import (
	"go/ast"
	"slices"
	"testing"
)

// originAuthorFields are the origin fields that give the shown author and time.
var originAuthorFields = []string{"origin-author-name", "origin-author-email", "origin-time"}

// tuicorePkg is the package of the TUI that owns the text of the row Origin.
const tuicorePkg = "library/tui/tuicore"

// shownAuthorAllowed holds each place outside core/protocol, core/resolve and core/cache that reads an origin author or the adopted original, with the reason.
func shownAuthorAllowed() map[string]string {
	return map[string]string{
		"library/tui/tuicore.FormatOriginAuthorDisplay": "the row Origin of a detail, the record of the import and not the shown author",
		"library/tui/tuicore.RenderOriginRows":          "the row Origin of a detail, the record of the import and not the shown author",
		"library/core/site.adoptedOf":                   "the site reads the messages of a bucket with no cache, and finds the original of an adopted copy with resolve.Adopted",
		"library/core/site.sitePageIsBotAuthor":         "the bot chip of the site reads the origin email of an import, not the shown author",
		"library/core/site.siteItemChips":               "the provenance chip of the site reads the origin fields of an import, not the shown author",
		"library/core/search.scanItem":                  "the adopter of a search result is set when resolve.Adopted finds the section of the original",
		"library/extensions/pm.scanResolvedRow":         "the adopter of an issue is set when resolve.Adopted finds the section of the original",
		"library/extensions/review.scanReviewRow":       "the adopter of a pull request is set when resolve.Adopted finds the section of the original",
		"library/import.buildOrigin":                    "the import writes the origin fields",
		"library/import.buildStateChangeOrigin":         "the import writes the origin fields",
		"library/import.collectAvatarAuthors":           "the import finds the avatar of the origin author",
	}
}

// shownAuthorReaders returns each place of one parsed file that reads an origin author or the adopted original by hand: a call of protocol.OriginDisplayAuthor, the deleted protocol.EffectiveAuthor and EffectiveTime, or resolve.Adopted, a read of the deleted fields OriginalAuthor and OriginalTime, a call of tuicore.FormatOriginAuthorDisplay outside util_origin.go, a read of AuthorName, AuthorEmail or Time of an origin, and an origin author field as the key of an index; a place is a function, or the file for a declaration outside a function.
func shownAuthorReaders(f gateFile) []string {
	var out []string
	for _, decl := range f.ast.Decls {
		owner := f.pkg + "." + f.name
		if fn, ok := decl.(*ast.FuncDecl); ok {
			owner = f.pkg + "." + funcName(fn, f.name)
		}
		origins := originNames(f, decl)
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if isPkgCall(f, n, protocolPkg, "OriginDisplayAuthor", "EffectiveAuthor", "EffectiveTime") || isPkgCall(f, n, resolvePkg, "Adopted") || isOriginTextCall(f, n) {
					out = append(out, owner)
				}
			case *ast.SelectorExpr:
				if slices.Contains([]string{"AuthorName", "AuthorEmail", "Time"}, n.Sel.Name) && isOriginValue(f, n.X, origins) || slices.Contains([]string{"OriginalAuthor", "OriginalTime"}, n.Sel.Name) {
					out = append(out, owner)
				}
			case *ast.IndexExpr:
				if lit, ok := n.Index.(*ast.BasicLit); ok {
					if text, ok := stringLit(lit); ok && slices.Contains(originAuthorFields, text) {
						out = append(out, owner)
					}
				}
			}
			return true
		})
	}
	return slices.Compact(out)
}

// isOriginTextCall reports whether a call is tuicore.FormatOriginAuthorDisplay outside util_origin.go, the file of the row Origin.
func isOriginTextCall(f gateFile, call *ast.CallExpr) bool {
	if f.pkg == tuicorePkg {
		id, ok := call.Fun.(*ast.Ident)
		return ok && id.Name == "FormatOriginAuthorDisplay" && f.name != "util_origin.go"
	}
	return isPkgCall(f, call, tuicorePkg, "FormatOriginAuthorDisplay")
}

// isOriginType reports whether a type expression is protocol.Origin or a pointer to it.
func isOriginType(f gateFile, expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && f.imports[x.Name] == protocolPkg && sel.Sel.Name == "Origin"
}

// originNames returns the local names of a declaration that hold an origin: a parameter or a variable of type protocol.Origin, and a name assigned from an origin.
func originNames(f gateFile, decl ast.Decl) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(decl, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Field:
			if isOriginType(f, n.Type) {
				for _, name := range n.Names {
					names[name.Name] = true
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if n.Type != nil && isOriginType(f, n.Type) || i < len(n.Values) && isOriginValue(f, n.Values[i], names) {
					names[name.Name] = true
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && len(n.Rhs) == len(n.Lhs) && isOriginValue(f, n.Rhs[i], names) {
					names[id.Name] = true
				}
			}
		}
		return true
	})
	return names
}

// isOriginValue reports whether an expression is an origin: a field Origin, a call of protocol.ExtractOrigin, a literal of protocol.Origin, or a local name that holds an origin.
func isOriginValue(f gateFile, expr ast.Expr, origins map[string]bool) bool {
	expr = ast.Unparen(expr)
	if u, ok := expr.(*ast.UnaryExpr); ok {
		expr = u.X
	}
	switch x := expr.(type) {
	case *ast.CompositeLit:
		return x.Type != nil && isOriginType(f, x.Type)
	case *ast.SelectorExpr:
		return x.Sel.Name == "Origin"
	case *ast.CallExpr:
		return isPkgCall(f, x, protocolPkg, "ExtractOrigin")
	case *ast.Ident:
		return origins[x.Name]
	}
	return false
}

// TestLibrary_oneShownAuthor: outside core/protocol, core/resolve, core/cache and shownAuthorAllowed, no non-test Go file of the library or the CLI reads an origin author or calls the shown author rule: a client shows Author and Timestamp of the library item.
func TestLibrary_oneShownAuthor(t *testing.T) {
	used := map[string]bool{}
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		if slices.Contains([]string{protocolPkg, resolvePkg, "library/core/cache"}, f.pkg) {
			continue
		}
		for _, owner := range shownAuthorReaders(f) {
			if _, ok := shownAuthorAllowed()[owner]; ok {
				used[owner] = true
				continue
			}
			t.Errorf("%s, in %s, reads the origin author or the shown author rule itself: show Author and Timestamp of the item, which the cache gives", owner, f.name)
		}
	}
	for owner := range shownAuthorAllowed() {
		if !used[owner] {
			t.Errorf("an entry of shownAuthorAllowed is not in the code, remove it: %s", owner)
		}
	}
}

// TestLibrary_oneShownAuthor_samples: shownAuthorReaders refuses each sample read of an origin author and accepts each other read.
func TestLibrary_oneShownAuthor_samples(t *testing.T) {
	check := func(body string) int {
		f := sampleGateFile(t, "library/tui/sample", "package sample\nfunc sample(item Item, origin *protocol.Origin, h map[string]string, msg protocol.Message, flags Flags) string {\n"+body+"\nreturn \"\"\n}\n")
		return len(shownAuthorReaders(f))
	}
	for _, body := range []string{
		`return protocol.OriginDisplayAuthor(item.Origin)`,
		`return item.Origin.AuthorEmail`,
		`return origin.AuthorName`,
		`if item.Origin != nil && item.Origin.Time != "" { return "x" }`,
		`return h["origin-author-email"]`,
		`if a := tuicore.FormatOriginAuthorDisplay(item.Origin, true); a != "" { return a }`,
		`return protocol.ExtractOrigin(&msg.Header).AuthorName`,
		`if o := protocol.ExtractOrigin(&msg.Header); o != nil { return o.AuthorEmail }`,
		`if o := item.Origin; o != nil && o.AuthorEmail != "" { return o.AuthorEmail }`,
		`imported := item.Origin; return imported.Time`,
		`var o *protocol.Origin = item.Origin; return o.AuthorName`,
		`o := &protocol.Origin{}; return o.AuthorName`,
		`ref, _ := resolve.Adopted(h, nil); return ref.Author`,
		`a, _ := protocol.EffectiveAuthor(&msg.Header, "", ""); return a`,
		`return item.OriginalAuthor.Name`,
	} {
		if check(body) != 1 {
			t.Errorf("shownAuthorReaders does not refuse %q", body)
		}
	}
	for _, body := range []string{
		`return item.Author.Name`,
		`return item.Origin.URL`,
		`return item.Origin.Platform`,
		`return h["origin-url"]`,
		`_ = item.Timestamp`,
		`t := item.Start; return t.Time`,
		`return []string{"origin-author-name", "origin-time"}[0]`,
		`flags.String("origin-time", "", "the time of the origin"); return ""`,
		`return resolve.DisplayAuthor(resolve.Entry{}).Name`,
		`_ = resolve.DisplayTime(resolve.Entry{})`,
	} {
		if n := check(body); n != 0 {
			t.Errorf("shownAuthorReaders refuses the correct form %q", body)
		}
	}
}
