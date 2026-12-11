// run_error_gate_test.go - The gate that holds each RunE of the CLI to an exit error
package gitmsg

import (
	"go/ast"
	"testing"
)

// TestLibrary_runEReturnsAnExitError: each return of a RunE or a PreRunE of the CLI gives nil, exit, failError, or a CLI function or a variable whose own returns pass the same rule, so main gives the usage and exit code 2 only to an error of cobra.
func TestLibrary_runEReturnsAnExitError(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "cli/gitsocial")
	funcs := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				funcs[fn.Name.Name] = fn
			}
		}
	}
	// exit makes an exit error, and failError passes an exit error and prints each other error.
	passes := map[string]bool{"exit": true, "failError": true}
	var bodyPasses func(body *ast.BlockStmt) []string
	callPasses := func(call *ast.CallExpr) bool {
		name := callName(call)
		if done, ok := passes[name]; ok {
			return done
		}
		fn := funcs[name]
		if fn == nil {
			return false
		}
		passes[name] = true
		passes[name] = len(bodyPasses(fn.Body)) == 0
		return passes[name]
	}
	bodyPasses = func(body *ast.BlockStmt) []string {
		sets := map[*ast.Object][]ast.Expr{} //nolint:staticcheck // the parser scope of a name is enough to tell two variables of one name apart
		var results []ast.Expr
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				if len(n.Results) > 0 {
					results = append(results, n.Results[len(n.Results)-1])
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Obj != nil {
						sets[id.Obj] = append(sets[id.Obj], n.Rhs[min(i, len(n.Rhs)-1)])
					}
				}
			}
			return true
		})
		var bad []string
		for _, result := range results {
			switch e := result.(type) {
			case *ast.CallExpr:
				if !callPasses(e) {
					bad = append(bad, callName(e)+"(...)")
				}
			case *ast.Ident:
				if e.Name == "nil" {
					continue
				}
				ok := e.Obj != nil && len(sets[e.Obj]) > 0
				for _, value := range sets[e.Obj] {
					call, isCall := value.(*ast.CallExpr)
					ok = ok && isCall && callPasses(call)
				}
				if !ok {
					bad = append(bad, e.Name)
				}
			default:
				bad = append(bad, "an expression")
			}
		}
		return bad
	}
	bodies := 0
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			if key, ok := kv.Key.(*ast.Ident); !ok || (key.Name != "RunE" && key.Name != "PreRunE") {
				return true
			}
			var body *ast.BlockStmt
			switch value := kv.Value.(type) {
			case *ast.FuncLit:
				body = value.Body
			case *ast.Ident:
				if fn := funcs[value.Name]; fn != nil {
					body = fn.Body
				}
			}
			if body == nil {
				t.Errorf("%s/%s: a RunE that the gate cannot read", f.pkg, f.name)
				return true
			}
			bodies++
			for _, bad := range bodyPasses(body) {
				t.Errorf("%s/%s: a RunE returns %s, which can be an error that is not an exit error: wrap it with failError", f.pkg, f.name, bad)
			}
			return true
		})
	}
	if bodies == 0 {
		t.Error("no RunE found: the gate reads nothing")
	}
}

// callName gives the name of a function that a call names with no package or receiver, else an empty text.
func callName(call *ast.CallExpr) string {
	if fn, ok := call.Fun.(*ast.Ident); ok {
		return fn.Name
	}
	return ""
}

// TestLibrary_oneFailedResultPrinter: in the non-test source of the CLI, only failResult calls ExitCode, so failResult prints each failed library result and gives its exit code.
func TestLibrary_oneFailedResultPrinter(t *testing.T) {
	calls := 0
	for _, f := range parseGateFiles(t, moduleRoot(t), "cli/gitsocial") {
		for _, decl := range f.ast.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && callName(call) == "ExitCode" {
					if fn.Name.Name != "failResult" {
						t.Errorf("%s/%s: %s calls ExitCode: return failResult(cmd, result.Error)", f.pkg, f.name, fn.Name.Name)
					}
					calls++
				}
				return true
			})
		}
	}
	if calls == 0 {
		t.Error("no call of ExitCode found: the gate reads nothing")
	}
}
