// resolve.go - The resolve of an email to the entry of the domain file of its host
package identity

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DNSIdentity represents a resolved identity from a well-known endpoint.
type DNSIdentity struct {
	Key  string `json:"key"`
	Repo string `json:"repo,omitempty"`
}

// ResolvedIdentity is the result of DNS resolution with metadata.
type ResolvedIdentity struct {
	Identity
	Repo     string `json:"repo,omitempty"`
	Resolved bool   `json:"resolved"`
}

// mailSubdomainPrefixes recognizes common mail-host subdomain prefixes for the
// fallback heuristic that walks one level up to the parent domain.
var mailSubdomainPrefixes = []string{"mail.", "email.", "smtp.", "imap.", "pop.", "mx."}

// ResolveIdentity sends the request for the domain file of the host of an email with no 24 hour rule and no quiet time, and for the parent of a mail subdomain with no document (specs/GITMSG.md §3.2), stores each answer, and returns the entry of the email.
func ResolveIdentity(email string) (*ResolvedIdentity, error) {
	email = NormalizeEmail(email)
	host := domainHost(email)
	if host == "" {
		return nil, fmt.Errorf("invalid email format: %s", email)
	}
	reason := fetchDomainDocument(context.Background(), host)
	rows, err := readDomainRows([]string{host})
	if err != nil {
		return nil, err
	}
	if identities, ok := freshAnswer(rows[host], time.Now()); ok && identities == "" && mailParentDomain(host) != "" {
		reason = fetchDomainDocument(context.Background(), mailParentDomain(host))
	}
	if rows, err = readDomainRows([]string{host, mailParentDomain(host)}); err != nil {
		return nil, err
	}
	identities, ok := decidingAnswer(rows, host, time.Now())
	if !ok || identities == "" {
		if reason == nil {
			reason = fmt.Errorf("no document at %s", host)
		}
		return nil, reason
	}
	entry, found := documentEntry(identities, localPart(email))
	if !found {
		return nil, fmt.Errorf("no identity for %q at %s", localPart(email), host)
	}
	if entry.Key == "" {
		return nil, fmt.Errorf("identity for %q has no key", email)
	}
	return &ResolvedIdentity{Identity: Identity{Key: entry.Key, Email: email}, Repo: entry.Repo, Resolved: true}, nil
}

// mailParentDomain returns the host without its mail prefix, one level only, when the rest has a dot, else ""; a public suffix stays a parent (mail.co.uk gives co.uk).
func mailParentDomain(host string) string {
	for _, prefix := range mailSubdomainPrefixes {
		if strings.HasPrefix(host, prefix) {
			parent := strings.TrimPrefix(host, prefix)
			if strings.Contains(parent, ".") {
				return parent
			}
			return ""
		}
	}
	return ""
}
