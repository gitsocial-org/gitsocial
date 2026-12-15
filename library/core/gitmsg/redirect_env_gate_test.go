// redirect_env_gate_test.go - The gate that keeps the git redirect variables in core/git, core/objstore and core/site
package gitmsg

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// redirectEnvOwners returns the packages that can set, remove or name a redirect variable: core/git removes them, and the helper code of objstore and site gives git the GIT_DIR of the helper.
func redirectEnvOwners() []string {
	return []string{gitPkg, "library/core/objstore", "library/core/site"}
}

// redirectEnvNames returns the names of the variables of gitRedirectEnv in core/git, with no "=".
func redirectEnvNames(t *testing.T, files []gateFile) []string {
	t.Helper()
	var names []string
	for _, f := range files {
		if f.pkg != gitPkg {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || spec.Names[0].Name != "gitRedirectEnv" || len(spec.Values) != 1 {
				return true
			}
			list, ok := spec.Values[0].(*ast.CompositeLit)
			if !ok {
				return true
			}
			for _, elt := range list.Elts {
				if lit, ok := elt.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					value, _ := strconv.Unquote(lit.Value)
					names = append(names, strings.TrimSuffix(value, "="))
				}
			}
			return false
		})
	}
	if len(names) == 0 {
		t.Fatal("no gitRedirectEnv list in core/git")
	}
	return names
}

// redirectEnvViolations returns each place of a file outside the owners that sets or removes a redirect variable with os.Setenv or os.Unsetenv, or has a string literal that starts with one and "=".
func redirectEnvViolations(f gateFile, names []string) []string {
	for _, owner := range redirectEnvOwners() {
		if f.pkg == owner || strings.HasPrefix(f.pkg, owner+"/") {
			return nil
		}
	}
	isName := func(text string) bool {
		for _, name := range names {
			if text == name {
				return true
			}
		}
		return false
	}
	var out []string
	ast.Inspect(f.ast, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Setenv" && sel.Sel.Name != "Unsetenv") || len(n.Args) == 0 {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || f.imports[x.Name] != "os" {
				return true
			}
			if lit, ok := n.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if value, _ := strconv.Unquote(lit.Value); isName(value) {
					out = append(out, "os."+sel.Sel.Name+" of "+value+": call git.UnsetRedirectEnv")
				}
			}
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			value, _ := strconv.Unquote(n.Value)
			if name, _, ok := strings.Cut(value, "="); ok && isName(name) {
				out = append(out, "a literal "+name+"= for the environment of git: give the directory to core/git")
			}
		}
		return true
	})
	return out
}

// TestLibrary_redirectEnvOnlyInGit: in the non-test Go source of the library and the CLI, outside core/git, core/objstore and core/site, no file sets or removes a redirect variable of core/git with os.Setenv or os.Unsetenv, and no string literal starts with one of them and "="; git.UnsetRedirectEnv is the way to remove them.
func TestLibrary_redirectEnvOnlyInGit(t *testing.T) {
	files := parseGateFiles(t, moduleRoot(t), "library", "cli")
	names := redirectEnvNames(t, files)
	for _, f := range files {
		for _, v := range redirectEnvViolations(f, names) {
			t.Errorf("%s/%s %s", f.pkg, f.name, v)
		}
	}
}

// TestLibrary_redirectEnvOnlyInGit_samples: redirectEnvViolations refuses each form of a redirect variable outside the owners and accepts git.UnsetRedirectEnv, another variable and each form in an owner.
func TestLibrary_redirectEnvOnlyInGit_samples(t *testing.T) {
	names := []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"}
	check := func(pkg, body string) int {
		f := sampleGateFile(t, pkg, "package sample\nfunc sample(cmd *exec.Cmd, dir string) {\n"+body+"\n}\n")
		f.imports = map[string]string{"os": "os", "exec": "os/exec", "git": gitPkg, "goos": "os"}
		return len(redirectEnvViolations(f, names))
	}
	for _, body := range []string{
		`os.Unsetenv("GIT_DIR")`,
		`defer os.Setenv("GIT_DIR", dir)`,
		`goos.Unsetenv("GIT_WORK_TREE")`,
		`cmd.Env = append(cmd.Environ(), "GIT_DIR="+dir)`,
		`cmd.Env = []string{"GIT_INDEX_FILE=/tmp/index"}`,
	} {
		if check("cli/gitsocial", body) != 1 {
			t.Errorf("redirectEnvViolations does not refuse %q", body)
		}
	}
	for _, body := range []string{
		`git.UnsetRedirectEnv()`,
		`os.Unsetenv("GITSOCIAL_CACHE_DIR")`,
		`os.Setenv("GIT_DIRECTORY", dir)`,
		`cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")`,
		`_ = "GIT_DIR"`,
	} {
		if n := check("library/extensions/sample", body); n != 0 {
			t.Errorf("redirectEnvViolations refuses %q", body)
		}
	}
	for _, pkg := range []string{gitPkg, "library/core/objstore", "library/core/site", "library/core/objstore/locals3"} {
		if n := check(pkg, `cmd.Env = append(cmd.Environ(), "GIT_DIR="+dir); os.Unsetenv("GIT_DIR")`); n != 0 {
			t.Errorf("redirectEnvViolations refuses a redirect variable in %s", pkg)
		}
	}
}
