// verify_now.go - The check of id verify: the forge sources, then one domain request with no 24 hour rule and no quiet time
package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// VerifyNow checks the pair of a commit against the forge sources and, when no forge attests it, the key is no forge key and the domain source is on, asks the host of the email and the parent of a mail subdomain with no document, then writes the dns row of a changed result; with no answer it keeps a positive row, and with none it returns the error "no answer from <host>".
func VerifyNow(signerKey, email string, commit protocol.CommitKey) (*Binding, error) {
	b, err := VerifyBinding(signerKey, email, commit.RepoURL, commit.Hash)
	if err != nil || b.Verified || !dnsEnabled.Load() || isForgeKey(signerKey) {
		return b, err
	}
	signerKey, email = NormalizeSignerKey(signerKey), NormalizeEmail(email)
	host, parent := domainHost(email), ""
	if host != "" {
		parent = mailParentDomain(host)
		if errors.Is(fetchDomainDocument(context.Background(), host), errDomainRefused) {
			return b, nil
		}
		rows, err := readDomainRows([]string{host})
		if err != nil {
			return b, err
		}
		if identities, ok := freshAnswer(rows[host], time.Now()); ok && identities == "" && parent != "" {
			_ = fetchDomainDocument(context.Background(), parent) // the stored answer gives the result
		}
	}
	rows, err := readDomainRows([]string{host, parent})
	if err != nil {
		return b, err
	}
	now := time.Now()
	result := resultOfRows(rows, host, localPart(email), signerKey, now)
	if result != domainUnknown {
		if err := writeDomainResult(signerKey, email, result, now); err != nil {
			return b, fmt.Errorf("write the dns row: %w", err)
		}
	}
	if result == domainAttested {
		return &Binding{KeyFingerprint: signerKey, Email: email, Source: SourceDNS, ResolvedAt: now.UTC(), Verified: true}, nil
	}
	if result == domainDenied {
		return b, nil
	}
	for _, row := range loadBindings(email, signerKey) {
		if row.Source == SourceDNS && row.Verified {
			return &row, nil
		}
	}
	if _, ok := freshAnswer(rows[host], now); ok {
		host = parent
	}
	return b, fmt.Errorf("no answer from %s", host)
}
