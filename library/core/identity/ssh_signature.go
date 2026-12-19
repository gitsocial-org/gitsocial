// ssh_signature.go - The check of the SSH signature of a commit in the process, for the one form that OpenSSH writes for git
package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"golang.org/x/crypto/ssh"
)

// The lines around an armored SSH signature, and the characters of its base64 lines.
const (
	sshArmorBegin    = "-----BEGIN SSH SIGNATURE-----\n"
	sshArmorEnd      = "-----END SSH SIGNATURE-----\n"
	sshArmorAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="
)

// sshSignerKey checks the armored SSH signature of the payload and returns the SHA256 fingerprint of its key; each other form than the one that OpenSSH writes for git is an error.
func sshSignerKey(payload []byte, signature string) (string, error) {
	raw, err := decodeSSHArmor(signature)
	if err != nil {
		return "", err
	}
	var blob struct {
		Magic     [6]byte
		Version   uint32
		PublicKey []byte
		Namespace string
		Reserved  string
		HashAlg   string
		Signature []byte
	}
	if err := ssh.Unmarshal(raw, &blob); err != nil {
		return "", fmt.Errorf("read the ssh signature: %w", err)
	}
	if string(blob.Magic[:]) != "SSHSIG" || blob.Version != 1 || blob.Namespace != "git" || blob.Reserved != "" {
		return "", errors.New("ssh signature is not a version 1 signature of git")
	}
	var digest []byte
	switch blob.HashAlg {
	case "sha256":
		sum := sha256.Sum256(payload)
		digest = sum[:]
	case "sha512":
		sum := sha512.Sum512(payload)
		digest = sum[:]
	default:
		return "", fmt.Errorf("ssh signature has the hash %q", blob.HashAlg)
	}
	key, err := ssh.ParsePublicKey(blob.PublicKey)
	if err != nil {
		return "", fmt.Errorf("read the key of the ssh signature: %w", err)
	}
	if !bytes.Equal(key.Marshal(), blob.PublicKey) {
		return "", errors.New("ssh signature has a key blob that is not canonical")
	}
	if err := checkSSHKey(key); err != nil {
		return "", err
	}
	var sig ssh.Signature
	if err := ssh.Unmarshal(blob.Signature, &sig); err != nil {
		return "", fmt.Errorf("read the ssh signature blob: %w", err)
	}
	if !sshFormatOfKey(key.Type(), sig.Format) {
		return "", fmt.Errorf("ssh signature has the format %q for the key type %q", sig.Format, key.Type())
	}
	if len(sig.Rest) > 0 && key.Type() != ssh.KeyAlgoSKED25519 && key.Type() != ssh.KeyAlgoSKECDSA256 {
		return "", errors.New("ssh signature has bytes after its signature blob")
	}
	signed := ssh.Marshal(struct {
		Magic     [6]byte
		Namespace string
		Reserved  string
		HashAlg   string
		Hash      []byte
	}{blob.Magic, "git", "", blob.HashAlg, digest})
	if err := key.Verify(signed, &sig); err != nil {
		return "", fmt.Errorf("check the ssh signature: %w", err)
	}
	return ssh.FingerprintSHA256(key), nil
}

// decodeSSHArmor returns the bytes of an armor that is the begin line, one or more lines of only base64 characters, and the end line with one newline; the base64 decode is strict.
func decodeSSHArmor(signature string) ([]byte, error) {
	body, ok := strings.CutPrefix(signature, sshArmorBegin)
	if ok {
		body, ok = strings.CutSuffix(body, "\n"+sshArmorEnd)
	}
	if !ok {
		return nil, errors.New("ssh signature has no armor of one block")
	}
	lines := strings.Split(body, "\n")
	for _, line := range lines {
		if line == "" || strings.Trim(line, sshArmorAlphabet) != "" {
			return nil, errors.New("ssh signature armor has a line that is not base64")
		}
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.Join(lines, ""))
	if err != nil {
		return nil, fmt.Errorf("read the ssh signature armor: %w", err)
	}
	return raw, nil
}

// checkSSHKey returns an error for a key type that is not in the allow list, for an ed25519 key of small order and for an RSA key of less than 1024 bits.
func checkSSHKey(key ssh.PublicKey) error {
	switch key.Type() {
	case ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoSKECDSA256:
		return nil
	case ssh.KeyAlgoED25519, ssh.KeyAlgoSKED25519:
		if crypto, ok := key.(ssh.CryptoPublicKey); ok {
			if edKey, ok := crypto.CryptoPublicKey().(ed25519.PublicKey); ok && !smallOrderEd25519(edKey) {
				return nil
			}
		}
		return errors.New("ssh signature has an ed25519 key of small order")
	case ssh.KeyAlgoRSA:
		if crypto, ok := key.(ssh.CryptoPublicKey); ok {
			if rsaKey, ok := crypto.CryptoPublicKey().(*rsa.PublicKey); ok && rsaKey.N.BitLen() >= 1024 {
				return nil
			}
		}
		return errors.New("ssh signature has an rsa key of less than 1024 bits")
	}
	return fmt.Errorf("ssh signature has the key type %q", key.Type())
}

// smallOrderEd25519 reports whether the ed25519 key is a point of small order: its y, with the sign bit cleared and mod 2^255-19, is 0, 1, p-1 or one of the two y of the points of order 8.
func smallOrderEd25519(key ed25519.PublicKey) bool {
	if len(key) != ed25519.PublicKeySize {
		return true
	}
	bigEndian := make([]byte, len(key))
	for i, b := range key {
		bigEndian[len(key)-1-i] = b
	}
	bigEndian[0] &= 0x7f
	p := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	y := new(big.Int).Mod(new(big.Int).SetBytes(bigEndian), p)
	order8, _ := new(big.Int).SetString("7a03ac9277fdc74ec6cc392cfa53202a0f67100d760b3cba4fd84d3d706a17c7", 16)
	for _, small := range []*big.Int{big.NewInt(0), big.NewInt(1), new(big.Int).Sub(p, big.NewInt(1)), order8, new(big.Int).Sub(p, order8)} {
		if y.Cmp(small) == 0 {
			return true
		}
	}
	return false
}

// sshFormatOfKey reports whether the signature format belongs to the key type: the key type itself, or SHA-256 or SHA-512 for an RSA key.
func sshFormatOfKey(keyType, format string) bool {
	if keyType == ssh.KeyAlgoRSA {
		return format == ssh.KeyAlgoRSASHA256 || format == ssh.KeyAlgoRSASHA512
	}
	return format == keyType
}
