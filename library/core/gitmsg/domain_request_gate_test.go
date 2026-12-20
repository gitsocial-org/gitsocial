// domain_request_gate_test.go - The gate that holds the request of the domain file and the writes of its answers to one function
package gitmsg

import (
	"regexp"
	"testing"
)

var (
	domainDocumentsWrite = regexp.MustCompile(`(?is)\b(INSERT(\s+OR\s+\w+)?\s+INTO|REPLACE\s+INTO|UPDATE(\s+OR\s+\w+)?|DELETE\s+FROM)\s+core_domain_documents\b`)
	domainFilePath       = regexp.MustCompile(`gitmsg-id\.json`)
)

// domainRequestOwners holds each function that may have a text of a rule, with what it does.
func domainRequestOwners() map[string]string {
	return map[string]string{
		"library/core/identity.fetchDomainDocument": "the one request of the domain file of a host and the store of its answer",
	}
}

// TestLibrary_oneDomainRequest: in the non-test source of the library and the CLI, only identity.fetchDomainDocument has an SQL text that writes a row of core_domain_documents, also joined by +, and only it has a text with the path of the domain file, so it is the one request and the one writer of the stored answers.
func TestLibrary_oneDomainRequest(t *testing.T) {
	for _, rule := range []struct {
		name    string
		pattern *regexp.Regexp
	}{
		{"writes a row of core_domain_documents", domainDocumentsWrite},
		{"has the path of the domain file", domainFilePath},
	} {
		used := map[string]bool{}
		for _, f := range parseGateFiles(t, moduleRoot(t), "library", "cli") {
			for _, owner := range sqlWriters(f, rule.pattern) {
				if _, ok := domainRequestOwners()[owner]; ok {
					used[owner] = true
					continue
				}
				t.Errorf("%s, in %s, %s: send the request and store its answer in identity.fetchDomainDocument", owner, f.name, rule.name)
			}
		}
		if len(used) == 0 {
			t.Errorf("no function %s, want identity.fetchDomainDocument", rule.name)
		}
	}
}
