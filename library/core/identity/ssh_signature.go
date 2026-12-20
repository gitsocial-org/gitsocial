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
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// The lines around an armored SSH signature, and the characters of its base64 lines.
const (
	sshArmorBegin    = "-----BEGIN SSH SIGNATURE-----\n"
	sshArmorEnd      = "-----END SSH SIGNATURE-----\n"
	sshArmorAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="
)

// errEntryGPG is the error of id entry for a GPG signature, which a reader with no keyring cannot check.
var errEntryGPG = errors.New("the own domain flow needs an SSH signature: a reader with no keyring cannot check a GPG signature")

// DomainEntry returns the address of the domain file of the author email that the git config of the directory writes, with userEmail the user.email of the workspace, and its entry there: the person key of the local part with the public key of a test signature, which no ref names; it sends no request and writes no cache row.
func DomainEntry(dir, userEmail string) (string, map[string]DNSIdentity, error) {
	if !authorEmailSet(dir, userEmail) {
		return "", nil, errors.New("no author email is set: run git config user.email <you>@<domain>")
	}
	if format := git.GetGitConfig(dir, "gpg.format"); format == "" || format == "openpgp" {
		return "", nil, errEntryGPG
	}
	object, err := git.CheckSign(dir, "unlock the key with ssh-add")
	if err != nil {
		return "", nil, fmt.Errorf("test signature: %w", err)
	}
	raws, err := git.ReadRawCommits(dir, []string{object})
	if err != nil {
		return "", nil, fmt.Errorf("read the test signature: %w", err)
	}
	if len(raws) != 1 {
		return "", nil, fmt.Errorf("read the test signature: no commit %s", object)
	}
	switch raws[0].Kind {
	case git.SSHSignature:
	case git.GPGSignature:
		return "", nil, errEntryGPG
	default:
		return "", nil, errors.New("check the test signature: the signature is not an ssh signature")
	}
	email := raws[0].AuthorEmail
	local, err := entryName(email)
	if err != nil {
		return "", nil, err
	}
	host := domainHost(email)
	if host == "" {
		return "", nil, fmt.Errorf("the email %q has no host for a domain file", email)
	}
	_, key, err := sshSignerKey(raws[0].Payload, raws[0].Signature)
	if err != nil {
		return "", nil, fmt.Errorf("check the test signature: %w", err)
	}
	return domainFileAddress(host), map[string]DNSIdentity{local: {Key: key}}, nil
}

// authorEmailSet reports whether git has an author email that it does not guess: GIT_AUTHOR_EMAIL, author.email, user.email or EMAIL.
func authorEmailSet(dir, userEmail string) bool {
	return os.Getenv("GIT_AUTHOR_EMAIL") != "" || git.GetGitConfig(dir, "author.email") != "" || userEmail != "" || os.Getenv("EMAIL") != ""
}

// entryName returns the name of the entry of an email in a domain file, the local part of its person key, which documentEntry finds for that email alone; a space or a quote in it is an error, because the person key of the name then differs from the name or names another address.
func entryName(email string) (string, error) {
	local := localPart(email)
	switch {
	case !utf8.ValidString(local):
		return "", fmt.Errorf("the local part of %q is not valid UTF-8", email)
	case local == "":
		return "", fmt.Errorf("the email %q has an empty local part", email)
	case strings.ContainsAny(local, " \t\r\n\"\\") || resolve.PersonKey(local) != local:
		return "", fmt.Errorf("the local part of %q has a space or a quote: use an author email with none", email)
	}
	return local, nil
}

// sshSignerKey checks the armored SSH signature of the payload and returns the SHA256 fingerprint of its key and the public key text of a domain file, the type and the base64 of the key; each other form than the one that OpenSSH writes for git is an error.
func sshSignerKey(payload []byte, signature string) (string, string, error) {
	raw, err := decodeSSHArmor(signature)
	if err != nil {
		return "", "", err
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
		return "", "", fmt.Errorf("read the ssh signature: %w", err)
	}
	if string(blob.Magic[:]) != "SSHSIG" || blob.Version != 1 || blob.Namespace != "git" || blob.Reserved != "" {
		return "", "", errors.New("ssh signature is not a version 1 signature of git")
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
		return "", "", fmt.Errorf("ssh signature has the hash %q", blob.HashAlg)
	}
	key, err := ssh.ParsePublicKey(blob.PublicKey)
	if err != nil {
		return "", "", fmt.Errorf("read the key of the ssh signature: %w", err)
	}
	if !bytes.Equal(key.Marshal(), blob.PublicKey) {
		return "", "", errors.New("ssh signature has a key blob that is not canonical")
	}
	if err := checkSSHKey(key); err != nil {
		return "", "", err
	}
	var sig ssh.Signature
	if err := ssh.Unmarshal(blob.Signature, &sig); err != nil {
		return "", "", fmt.Errorf("read the ssh signature blob: %w", err)
	}
	if !sshFormatOfKey(key.Type(), sig.Format) {
		return "", "", fmt.Errorf("ssh signature has the format %q for the key type %q", sig.Format, key.Type())
	}
	if len(sig.Rest) > 0 && key.Type() != ssh.KeyAlgoSKED25519 && key.Type() != ssh.KeyAlgoSKECDSA256 {
		return "", "", errors.New("ssh signature has bytes after its signature blob")
	}
	signed := ssh.Marshal(struct {
		Magic     [6]byte
		Namespace string
		Reserved  string
		HashAlg   string
		Hash      []byte
	}{blob.Magic, "git", "", blob.HashAlg, digest})
	if err := key.Verify(signed, &sig); err != nil {
		return "", "", fmt.Errorf("check the ssh signature: %w", err)
	}
	return ssh.FingerprintSHA256(key), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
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
