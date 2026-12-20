// domain_request_gate_test.go - The gate that holds the request of the domain file and the writes of its answers to one function
package gitmsg

import (
	"regexp"
	"slices"
	"testing"
)

var (
	domainDocumentsWrite = regexp.MustCompile(`(?is)\b(INSERT(\s+OR\s+\w+)?\s+INTO|REPLACE\s+INTO|UPDATE(\s+OR\s+\w+)?|DELETE\s+FROM)\s+core_domain_documents\b`)
	domainFilePath       = regexp.MustCompile(`gitmsg-id\.json`)
)

// TestLibrary_oneDomainRequest: in the non-test source of the library and the CLI, only identity.fetchDomainDocument writes a row of core_domain_documents and only the pass deletes one, with an SQL text also joined by +, and only identity.fetchDomainDocument has a text with the path of the domain file, so it is the one request and the one writer of the stored answers.
func TestLibrary_oneDomainRequest(t *testing.T) {
	for _, rule := range []struct {
		name    string
		pattern *regexp.Regexp
		owners  []string
	}{
		{"writes a row of core_domain_documents", domainDocumentsWrite, []string{"library/core/identity.fetchDomainDocument", "library/core/identity.deleteOldDomainAnswers"}},
		{"has the path of the domain file", domainFilePath, []string{"library/core/identity.fetchDomainDocument"}},
	} {
		used := map[string]bool{}
		for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
			for _, owner := range sqlWriters(f, rule.pattern) {
				if slices.Contains(rule.owners, owner) {
					used[owner] = true
					continue
				}
				t.Errorf("%s, in %s, %s: send the request and store its answer in identity.fetchDomainDocument", owner, f.name, rule.name)
			}
		}
		for _, owner := range rule.owners {
			if !used[owner] {
				t.Errorf("%s no longer %s: change the owners of the gate", owner, rule.name)
			}
		}
	}
}
