// domain_request_gate_test.go - The gate that holds the request of the domain file and the writes of its answers to one function
package gitmsg

import (
	"go/ast"
	"regexp"
	"slices"
	"testing"
)

var (
	domainDocumentsWrite = regexp.MustCompile(`(?is)\b(INSERT(\s+OR\s+\w+)?\s+INTO|REPLACE\s+INTO|UPDATE(\s+OR\s+\w+)?|DELETE\s+FROM)\s+core_domain_documents\b`)
	domainFilePath       = regexp.MustCompile(`gitmsg-id\.json`)
)

// TestLibrary_oneDomainRequest: in the non-test source of the library and the CLI, only identity.fetchDomainDocument writes a row of core_domain_documents and only the pass deletes one, with an SQL text also joined by +, only identity.domainFileAddress has a text with the path of the domain file, and only the request function and identity.DomainEntry name domainFileAddress, so the request is the one request of the file.
func TestLibrary_oneDomainRequest(t *testing.T) {
	for _, rule := range []struct {
		name, hint string
		pattern    *regexp.Regexp
		owners     []string
	}{
		{"writes a row of core_domain_documents", "send the request and store its answer in identity.fetchDomainDocument", domainDocumentsWrite, []string{"library/core/identity.fetchDomainDocument", "library/core/identity.deleteOldDomainAnswers"}},
		{"has the path of the domain file", "take the address from identity.domainFileAddress", domainFilePath, []string{"library/core/identity.domainFileAddress"}},
	} {
		used := map[string]bool{}
		for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
			for _, owner := range sqlWriters(f, rule.pattern) {
				if slices.Contains(rule.owners, owner) {
					used[owner] = true
					continue
				}
				t.Errorf("%s, in %s, %s: %s", owner, f.name, rule.name, rule.hint)
			}
		}
		for _, owner := range rule.owners {
			if !used[owner] {
				t.Errorf("%s no longer %s: change the owners of the gate", owner, rule.name)
			}
		}
	}
	users := []string{"library/core/identity.DomainEntry", "library/core/identity.fetchDomainDocument"}
	got := make([]string, 0, len(users))
	for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
		got = append(got, domainAddressUsers(f)...)
	}
	slices.Sort(got)
	if !slices.Equal(got, users) {
		t.Errorf("the functions that name domainFileAddress are %v, want only %v: send the request of the domain file in identity.fetchDomainDocument", got, users)
	}
}

// domainAddressUsers returns each function, and each declaration outside a function, that names domainFileAddress, other than its own declaration.
func domainAddressUsers(f gateFile) []string {
	var users []string
	for _, decl := range f.ast.Decls {
		owner := f.pkg + "."
		if fn, ok := decl.(*ast.FuncDecl); ok {
			if fn.Name.Name == "domainFileAddress" {
				continue
			}
			owner += fn.Name.Name
		}
		named := false
		ast.Inspect(decl, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "domainFileAddress" {
				named = true
			}
			return !named
		})
		if named {
			users = append(users, owner)
		}
	}
	return users
}
