// signature.go - The check of a GPG signature of a commit against a key block of a forge
package forge

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	pgperrors "github.com/ProtonMail/go-crypto/openpgp/errors"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// VerifySignature checks the armored signature over the payload with the keys of the block, and returns the upper-case fingerprint of the one key of the block that made it; a key that expired after the signature is good.
func VerifySignature(keyBlock string, payload []byte, signature string) (string, error) {
	ring, err := readKeyRing([]byte(keyBlock))
	if err != nil {
		return "", err
	}
	body, _, err := readSignature(signature)
	if err != nil {
		return "", err
	}
	sig, entity, err := openpgp.VerifyDetachedSignature(ring, bytes.NewReader(payload), bytes.NewReader(body), nil)
	if err != nil && !errors.Is(err, pgperrors.ErrKeyExpired) {
		return "", fmt.Errorf("check signature: %w", err)
	}
	if sig == nil || entity == nil || (sig.SigType != packet.SigTypeBinary && sig.SigType != packet.SigTypeText) {
		return "", fmt.Errorf("check signature: no signer of a binary or text signature")
	}
	var found []*packet.PublicKey
	for _, key := range (openpgp.EntityList{entity}).KeysByIdUsage(*sig.IssuerKeyId, packet.KeyFlagSign) {
		if sig.IssuerFingerprint == nil || bytes.Equal(sig.IssuerFingerprint, key.PublicKey.Fingerprint) {
			found = append(found, key.PublicKey)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("check signature: %d keys of the signer have the key id", len(found))
	}
	return strings.ToUpper(hex.EncodeToString(found[0].Fingerprint)), nil
}

// SignatureKeyID returns the issuer key id of an armored signature, 16 upper-case hex characters.
func SignatureKeyID(signature string) (string, error) {
	_, sig, err := readSignature(signature)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%016X", *sig.IssuerKeyId), nil
}

// readSignature decodes an armored signature that holds one signature packet with an issuer key id and no other packet, and returns its body and the packet; an issuer fingerprint must end with the issuer key id.
func readSignature(signature string) ([]byte, *packet.Signature, error) {
	block, err := armor.Decode(strings.NewReader(signature))
	if err != nil {
		return nil, nil, fmt.Errorf("read signature: %w", err)
	}
	if block.Type != openpgp.SignatureType {
		return nil, nil, fmt.Errorf("read signature: a block of the type %s", block.Type)
	}
	body, err := io.ReadAll(block.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read signature: %w", err)
	}
	packets := packet.NewReader(bytes.NewReader(body))
	first, err := packets.Next()
	if err != nil {
		return nil, nil, fmt.Errorf("read signature: %w", err)
	}
	sig, ok := first.(*packet.Signature)
	if !ok || sig.IssuerKeyId == nil {
		return nil, nil, fmt.Errorf("read signature: no signature packet with an issuer")
	}
	if _, err := packets.Next(); !errors.Is(err, io.EOF) {
		return nil, nil, fmt.Errorf("read signature: more than one packet")
	}
	keyID := fmt.Sprintf("%016X", *sig.IssuerKeyId)
	if sig.IssuerFingerprint != nil && !strings.HasSuffix(strings.ToUpper(hex.EncodeToString(sig.IssuerFingerprint)), keyID) {
		return nil, nil, fmt.Errorf("read signature: the issuer key id is not the end of the issuer fingerprint")
	}
	return body, sig, nil
}

// readKeyRing reads an armored or a binary key block; an armored text gives the keys of its first block.
func readKeyRing(block []byte) (openpgp.EntityList, error) {
	if bytes.HasPrefix(bytes.TrimSpace(block), []byte("-----BEGIN")) {
		ring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(block))
		if err != nil {
			return nil, fmt.Errorf("parse keyring: %w", err)
		}
		return ring, nil
	}
	ring, err := openpgp.ReadKeyRing(bytes.NewReader(block))
	if err != nil {
		return nil, fmt.Errorf("parse keyring: %w", err)
	}
	return ring, nil
}
