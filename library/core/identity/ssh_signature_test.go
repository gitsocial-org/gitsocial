// ssh_signature_test.go - Tests of the check of an SSH signature in the process, with signatures that the test makes
package identity

import (
	"crypto/dsa" //nolint:staticcheck // the refusal of a DSA key needs a DSA signature
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// sshSigParts are the fields of a test SSH signature, the bytes that it signs and the bytes after its blobs; newSSHSigParts gives the form that OpenSSH writes.
type sshSigParts struct {
	magic          [6]byte
	signedMagic    [6]byte
	version        uint32
	namespace      string
	reserved       string
	signedReserved string
	hash           string
	algorithm      string
	format         string
	publicKey      []byte
	afterBlob      []byte
	afterSignature []byte
}

// newSSHSigParts returns the parts of the signature that OpenSSH writes for git with the key of the signer.
func newSSHSigParts(signer ssh.Signer) sshSigParts {
	magic := [6]byte{'S', 'S', 'H', 'S', 'I', 'G'}
	parts := sshSigParts{magic: magic, signedMagic: magic, version: 1, namespace: "git", hash: "sha512", publicKey: signer.PublicKey().Marshal()}
	if signer.PublicKey().Type() == ssh.KeyAlgoRSA {
		parts.algorithm = ssh.KeyAlgoRSASHA512
	}
	return parts
}

// signSSH returns the armored SSH signature of the payload by the signer, with the parts that change gives.
func signSSH(t *testing.T, signer ssh.Signer, payload []byte, change func(*sshSigParts)) string {
	t.Helper()
	parts := newSSHSigParts(signer)
	if change != nil {
		change(&parts)
	}
	signed := sshSignedData(parts.signedMagic, parts.namespace, parts.signedReserved, parts.hash, payload)
	sig, err := signer.(ssh.AlgorithmSigner).SignWithAlgorithm(rand.Reader, signed, parts.algorithm)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if parts.format != "" {
		sig.Format = parts.format
	}
	blob := ssh.Marshal(struct {
		Magic     [6]byte
		Version   uint32
		PublicKey []byte
		Namespace string
		Reserved  string
		HashAlg   string
		Signature []byte
	}{parts.magic, parts.version, parts.publicKey, parts.namespace, parts.reserved, parts.hash, append(ssh.Marshal(sig), parts.afterSignature...)})
	return sshArmor(append(blob, parts.afterBlob...))
}

// sshSignedData returns the bytes that an SSH signature of the payload signs, with the hash of the payload.
func sshSignedData(magic [6]byte, namespace, reserved, hash string, payload []byte) []byte {
	var digest []byte
	if hash == "sha256" {
		d := sha256.Sum256(payload)
		digest = d[:]
	} else {
		d := sha512.Sum512(payload)
		digest = d[:]
	}
	return ssh.Marshal(struct {
		Magic     [6]byte
		Namespace string
		Reserved  string
		HashAlg   string
		Hash      []byte
	}{magic, namespace, reserved, hash, digest})
}

// sshArmor returns the armor of the blob as OpenSSH writes it, with lines of 70 characters.
func sshArmor(blob []byte) string {
	encoded := base64.StdEncoding.EncodeToString(blob)
	var out strings.Builder
	out.WriteString("-----BEGIN SSH SIGNATURE-----\n")
	for len(encoded) > 70 {
		out.WriteString(encoded[:70] + "\n")
		encoded = encoded[70:]
	}
	out.WriteString(encoded + "\n-----END SSH SIGNATURE-----\n")
	return out.String()
}

// newTestSigner returns an SSH signer of the private key.
func newTestSigner(t *testing.T, key any, err error) ssh.Signer {
	t.Helper()
	if err != nil {
		t.Fatalf("make the key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatalf("NewSignerFromKey: %v", err)
	}
	return signer
}

// skSigner signs as a security key of the type sk-ssh-ed25519@openssh.com with the application ssh: and the counter 1; noPresence leaves the user presence flag out, as a key made with no-touch-required does.
type skSigner struct {
	key        ed25519.PrivateKey
	noPresence bool
}

// PublicKey returns the security key form of the ed25519 key.
func (s skSigner) PublicKey() ssh.PublicKey {
	wire := ssh.Marshal(struct {
		Type        string
		Key         []byte
		Application string
	}{ssh.KeyAlgoSKED25519, s.key.Public().(ed25519.PublicKey), "ssh:"})
	key, err := ssh.ParsePublicKey(wire)
	if err != nil {
		panic(err)
	}
	return key
}

// skSignedData returns the bytes that a security key signs for the data, and the flags and the counter that follow the signature blob.
func skSignedData(data []byte) ([]byte, []byte) {
	application, digest := sha256.Sum256([]byte("ssh:")), sha256.Sum256(data)
	rest := []byte{0x01, 0, 0, 0, 1}
	return append(append(application[:], rest...), digest[:]...), rest
}

// Sign signs the hash of the application, the flags, the counter and the hash of the data, as a security key does.
func (s skSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	signed, rest := skSignedData(data)
	if s.noPresence {
		signed[sha256.Size], rest[0] = 0, 0
	}
	return &ssh.Signature{Format: ssh.KeyAlgoSKED25519, Blob: ed25519.Sign(s.key, signed), Rest: rest}, nil
}

// SignWithAlgorithm is Sign; a security key has one algorithm.
func (s skSigner) SignWithAlgorithm(r io.Reader, data []byte, _ string) (*ssh.Signature, error) {
	return s.Sign(r, data)
}

// skECDSASigner signs as a security key of the type sk-ecdsa-sha2-nistp256@openssh.com with the application ssh:, the user presence flag and the counter 1.
type skECDSASigner struct{ key *ecdsa.PrivateKey }

// PublicKey returns the security key form of the P-256 key.
func (s skECDSASigner) PublicKey() ssh.PublicKey {
	point, err := s.key.PublicKey.Bytes()
	if err != nil {
		panic(err)
	}
	key, err := ssh.ParsePublicKey(skECDSAKeyBlob("nistp256", point))
	if err != nil {
		panic(err)
	}
	return key
}

// skECDSAKeyBlob returns the key blob of the type sk-ecdsa-sha2-nistp256@openssh.com with the curve name, the point and the application ssh:.
func skECDSAKeyBlob(curve string, point []byte) []byte {
	return ssh.Marshal(struct {
		Type, Curve string
		Key         []byte
		Application string
	}{ssh.KeyAlgoSKECDSA256, curve, point, "ssh:"})
}

// Sign signs the SHA-256 hash of the bytes that a security key signs, as a security key does.
func (s skECDSASigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	signed, rest := skSignedData(data)
	digest := sha256.Sum256(signed)
	sigR, sigS, err := ecdsa.Sign(r, s.key, digest[:])
	if err != nil {
		return nil, err
	}
	return &ssh.Signature{Format: ssh.KeyAlgoSKECDSA256, Blob: ssh.Marshal(struct{ R, S *big.Int }{sigR, sigS}), Rest: rest}, nil
}

// SignWithAlgorithm is Sign; a security key has one algorithm.
func (s skECDSASigner) SignWithAlgorithm(r io.Reader, data []byte, _ string) (*ssh.Signature, error) {
	return s.Sign(r, data)
}

// fixedSigner gives the one signature for each data, with its public key.
type fixedSigner struct {
	key       ssh.PublicKey
	signature *ssh.Signature
}

// PublicKey returns the public key of the signer.
func (s fixedSigner) PublicKey() ssh.PublicKey { return s.key }

// Sign returns the fixed signature.
func (s fixedSigner) Sign(io.Reader, []byte) (*ssh.Signature, error) { return s.signature, nil }

// SignWithAlgorithm returns the fixed signature.
func (s fixedSigner) SignWithAlgorithm(io.Reader, []byte, string) (*ssh.Signature, error) {
	return s.signature, nil
}

// smallOrderEd25519Keys returns the eight encodings of the ed25519 points of small order, the two encodings with y of p and p+1, and the forms of these with the sign bit set.
func smallOrderEd25519Keys(t *testing.T) map[string]ed25519.PublicKey {
	t.Helper()
	keys := map[string]ed25519.PublicKey{}
	for name, encoding := range map[string]string{
		"order 1":                    "0100000000000000000000000000000000000000000000000000000000000000",
		"order 1 with the sign bit":  "0100000000000000000000000000000000000000000000000000000000000080",
		"order 2":                    "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"order 2 with the sign bit":  "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		"order 4":                    "0000000000000000000000000000000000000000000000000000000000000000",
		"order 4, the other sign":    "0000000000000000000000000000000000000000000000000000000000000080",
		"order 8":                    "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
		"order 8, the other sign":    "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85",
		"order 8, the other y":       "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
		"order 8, the other y, sign": "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa",
		"y of p":                     "edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"y of p with the sign bit":   "edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		"y of p+1":                   "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"y of p+1 with the sign bit": "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
	} {
		key, err := hex.DecodeString(encoding)
		if err != nil {
			t.Fatalf("decode %s: %v", name, err)
		}
		keys[name] = key
	}
	return keys
}

// smallOrderSignature returns the ed25519 signature of the identity point and the scalar 0, which is good for a key of small order and each message whose hash is a multiple of the order of the key.
func smallOrderSignature() []byte {
	return append([]byte{1}, make([]byte, 63)...)
}

// TestSmallOrderEd25519Keys_oneSignatureForManyMessages: for each key of smallOrderEd25519Keys, the fixed signature is good for one or more of 64 messages in ed25519.Verify, and for a key that ed25519 makes it is good for none.
func TestSmallOrderEd25519Keys_oneSignatureForManyMessages(t *testing.T) {
	good := func(key ed25519.PublicKey) int {
		count := 0
		for i := range 64 {
			if ed25519.Verify(key, fmt.Appendf(nil, "message %d", i), smallOrderSignature()) {
				count++
			}
		}
		return count
	}
	for name, key := range smallOrderEd25519Keys(t) {
		if good(key) == 0 {
			t.Errorf("%s: the fixed signature is good for no message", name)
		}
	}
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil || good(public) != 0 {
		t.Errorf("a key of ed25519: the fixed signature is good for %d messages, %v, want 0", good(public), err)
	}
}

// keygenFingerprint returns the fingerprint that ssh-keygen -lf gives for the public key, or the fingerprint of the library with no ssh-keygen.
func keygenFingerprint(t *testing.T, key ssh.PublicKey) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Log("no ssh-keygen: the fingerprint of the library")
		return ssh.FingerprintSHA256(key)
	}
	file := filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(file, ssh.MarshalAuthorizedKey(key), 0o600); err != nil {
		t.Fatalf("write the public key: %v", err)
	}
	out, err := exec.Command("ssh-keygen", "-lf", file).Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) < 2 {
		t.Fatalf("ssh-keygen -lf: %v, %q", err, out)
	}
	return fields[1]
}

// TestSSHSignerKey_goodSignature: a good signature of an ed25519, ECDSA, RSA or software security key of ed25519 or ECDSA, made in the process or by ssh-keygen, gives the fingerprint that ssh-keygen -lf gives.
func TestSSHSignerKey_goodSignature(t *testing.T) {
	payload := []byte("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n\nsigned\n")
	_, edKey, edErr := ed25519.GenerateKey(rand.Reader)
	_, skKey, skErr := ed25519.GenerateKey(rand.Reader)
	if skErr != nil {
		t.Fatalf("make the key: %v", skErr)
	}
	p256, p256Err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, p384Err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	p521, p521Err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	skP256, skP256Err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if skP256Err != nil {
		t.Fatalf("make the key: %v", skP256Err)
	}
	rsaKey, rsaErr := rsa.GenerateKey(rand.Reader, 2048)
	rsaSigner := newTestSigner(t, rsaKey, rsaErr)
	for _, tt := range []struct {
		name   string
		signer ssh.Signer
		change func(*sshSigParts)
	}{
		{"ed25519", newTestSigner(t, edKey, edErr), nil},
		{"ed25519 with sha256", newTestSigner(t, edKey, edErr), func(p *sshSigParts) { p.hash = "sha256" }},
		{"ECDSA P-256", newTestSigner(t, p256, p256Err), nil},
		{"ECDSA P-384", newTestSigner(t, p384, p384Err), nil},
		{"ECDSA P-521", newTestSigner(t, p521, p521Err), nil},
		{"RSA with SHA-512", rsaSigner, nil},
		{"RSA with SHA-256", rsaSigner, func(p *sshSigParts) { p.algorithm = ssh.KeyAlgoRSASHA256 }},
		{"a software security key", skSigner{key: skKey}, nil},
		{"a software security key of ECDSA", skECDSASigner{skP256}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			key, public, err := sshSignerKey(payload, signSSH(t, tt.signer, payload, tt.change))
			if want := keygenFingerprint(t, tt.signer.PublicKey()); err != nil || key != want {
				t.Errorf("sshSignerKey() = %q, %v, want %q", key, err, want)
			}
			if want := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(tt.signer.PublicKey()))); public != want {
				t.Errorf("sshSignerKey() public key = %q, want %q", public, want)
			}
		})
	}
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Log("no ssh-keygen: no signature of ssh-keygen")
		return
	}
	for _, keyType := range []string{"ed25519", "ecdsa", "rsa"} {
		t.Run("ssh-keygen "+keyType, func(t *testing.T) {
			dir := t.TempDir()
			key, file := filepath.Join(dir, "key"), filepath.Join(dir, "payload")
			if out, err := exec.Command("ssh-keygen", "-q", "-t", keyType, "-N", "", "-f", key).CombinedOutput(); err != nil {
				t.Fatalf("ssh-keygen: %v\n%s", err, out)
			}
			if err := os.WriteFile(file, payload, 0o600); err != nil {
				t.Fatalf("write the payload: %v", err)
			}
			if out, err := exec.Command("ssh-keygen", "-Y", "sign", "-n", "git", "-f", key, file).CombinedOutput(); err != nil {
				t.Fatalf("ssh-keygen -Y sign: %v\n%s", err, out)
			}
			signature, err := os.ReadFile(file + ".sig")
			if err != nil {
				t.Fatalf("read the signature: %v", err)
			}
			out, err := exec.Command("ssh-keygen", "-lf", key+".pub").Output()
			fields := strings.Fields(string(out))
			if err != nil || len(fields) < 2 {
				t.Fatalf("ssh-keygen -lf: %v, %q", err, out)
			}
			if got, _, err := sshSignerKey(payload, string(signature)); err != nil || got != fields[1] {
				t.Errorf("sshSignerKey() = %q, %v, want %q", got, err, fields[1])
			}
			pub, err := os.ReadFile(key + ".pub")
			pubFields := strings.Fields(string(pub))
			if _, public, _ := sshSignerKey(payload, string(signature)); err != nil || len(pubFields) < 2 || public != pubFields[0]+" "+pubFields[1] {
				t.Errorf("sshSignerKey() public key = %q, %v, want the type and the key of the .pub file %q", public, err, pub)
			}
		})
	}
}

// TestSSHSignerKey_securityKeyNeedsUserPresence: a signature of a security key with no user presence flag gets no key from the check, and the same key with the flag gets one.
func TestSSHSignerKey_securityKeyNeedsUserPresence(t *testing.T) {
	payload := []byte("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n\nsigned\n")
	_, skKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if key, _, err := sshSignerKey(payload, signSSH(t, skSigner{key: skKey, noPresence: true}, payload, nil)); err == nil || key != "" {
		t.Errorf("no user presence = %q, %v, want no key and an error", key, err)
	}
	if key, _, err := sshSignerKey(payload, signSSH(t, skSigner{key: skKey}, payload, nil)); err != nil || key == "" {
		t.Errorf("user presence = %q, %v, want a key", key, err)
	}
}

// TestSSHSignerKey_refuses: each form of a signature that OpenSSH does not write for git, and each signature that is not good for the payload, gives an error and no key.
func TestSSHSignerKey_refuses(t *testing.T) {
	payload := []byte("tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n\nsigned\n")
	_, edKey, edErr := ed25519.GenerateKey(rand.Reader)
	ed := newTestSigner(t, edKey, edErr)
	rsaKey, rsaErr := rsa.GenerateKey(rand.Reader, 2048)
	rsaSigner := newTestSigner(t, rsaKey, rsaErr)
	good := signSSH(t, ed, payload, nil)
	other := signSSH(t, ed, []byte("another payload\n"), nil)
	_, caKey, caErr := ed25519.GenerateKey(rand.Reader)
	cert := &ssh.Certificate{Key: ed.PublicKey(), CertType: ssh.UserCert, KeyId: "signer", ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, newTestSigner(t, caKey, caErr)); err != nil {
		t.Fatalf("SignCert: %v", err)
	}
	var dsaKey dsa.PrivateKey
	if err := dsa.GenerateParameters(&dsaKey.Parameters, rand.Reader, dsa.L1024N160); err != nil {
		t.Fatalf("dsa parameters: %v", err)
	}
	dsaErr := dsa.GenerateKey(&dsaKey, rand.Reader)
	t.Setenv("GODEBUG", "rsa1024min=0")
	smallKey, smallErr := rsa.GenerateKey(rand.Reader, 768)
	small := newTestSigner(t, smallKey, smallErr)
	key1023, err1023 := rsa.GenerateKey(rand.Reader, 1023)
	p384Signer, otherCurve := p384UnderP256(t)
	skP256, skP256Err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if skP256Err != nil {
		t.Fatalf("make the key: %v", skP256Err)
	}
	skPoint, skPointErr := skP256.PublicKey.Bytes()
	if skPointErr != nil {
		t.Fatalf("the point of the key: %v", skPointErr)
	}
	otherMagic := [6]byte{'S', 'S', 'H', 'S', 'I', 'H'}
	vtBlock := strings.Replace(other, "\n", "\n\v", 2)
	lines := strings.Split(good, "\n")
	padding := strings.Index(good, "=")
	if padding < 1 {
		t.Fatalf("the good armor has no padding: %q", good)
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	looseBits := good[:padding-1] + string(alphabet[strings.IndexByte(alphabet, good[padding-1])|1]) + good[padding:]
	for _, tt := range []struct {
		name, signature string
	}{
		{"another payload", other},
		{"another namespace", signSSH(t, ed, payload, func(p *sshSigParts) { p.namespace = "file" })},
		{"version 0", signSSH(t, ed, payload, func(p *sshSigParts) { p.version = 0 })},
		{"version 2", signSSH(t, ed, payload, func(p *sshSigParts) { p.version = 2 })},
		{"an unknown hash", signSSH(t, ed, payload, func(p *sshSigParts) { p.hash = "sha384" })},
		{"a reserved field in the blob only", signSSH(t, ed, payload, func(p *sshSigParts) { p.reserved = "x" })},
		{"a reserved field in the blob and the signed bytes", signSSH(t, ed, payload, func(p *sshSigParts) { p.reserved, p.signedReserved = "x", "x" })},
		{"bytes after the blob", signSSH(t, ed, payload, func(p *sshSigParts) { p.afterBlob = []byte{0} })},
		{"bytes after the signature blob", signSSH(t, ed, payload, func(p *sshSigParts) { p.afterSignature = []byte{0} })},
		{"text before the armor", "x\n" + good},
		{"text after the armor", good + "x\n"},
		{"a header line in the armor", strings.Replace(good, "-----\n", "-----\nComment: x\n", 1)},
		{"a second block after a first one with a vertical tab", vtBlock + good},
		{"an armor with no newline at its end", strings.TrimSuffix(good, "\n")},
		{"an empty line in the armor", strings.Join(append([]string{lines[0], ""}, lines[1:]...), "\n")},
		{"a carriage return in a base64 line", strings.Join(append([]string{lines[0], lines[1] + "\r"}, lines[2:]...), "\n")},
		{"base64 with padding bits that are not zero", looseBits},
		{"a certificate", signSSH(t, ed, payload, func(p *sshSigParts) { p.publicKey = cert.Marshal() })},
		{"DSA", signSSH(t, newTestSigner(t, &dsaKey, dsaErr), payload, nil)},
		{"RSA below 1024 bits", signSSH(t, small, payload, nil)},
		{"RSA of 1023 bits", signSSH(t, newTestSigner(t, key1023, err1023), payload, nil)},
		{"another magic in the blob only", signSSH(t, ed, payload, func(p *sshSigParts) { p.magic = otherMagic })},
		{"another magic in the blob and the signed bytes", signSSH(t, ed, payload, func(p *sshSigParts) { p.magic, p.signedMagic = otherMagic, otherMagic })},
		{"an ECDSA key blob of P-384 with the type name of P-256", signSSH(t, p384Signer, payload, func(p *sshSigParts) { p.publicKey = otherCurve })},
		{"a security key of ECDSA with the curve name nistp384", signSSH(t, skECDSASigner{skP256}, payload, func(p *sshSigParts) { p.publicKey = skECDSAKeyBlob("nistp384", skPoint) })},
		{"RSA with SHA-1", signSSH(t, rsaSigner, payload, func(p *sshSigParts) { p.algorithm = ssh.KeyAlgoRSA })},
		{"a format that is not the key type", signSSH(t, ed, payload, func(p *sshSigParts) { p.format = ssh.KeyAlgoSKED25519 })},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if key, public, err := sshSignerKey(payload, tt.signature); err == nil || key != "" || public != "" {
				t.Errorf("sshSignerKey() = %q, %v, want an error", key, err)
			}
		})
	}
	for name, small := range smallOrderEd25519Keys(t) {
		for _, keyType := range []string{ssh.KeyAlgoED25519, ssh.KeyAlgoSKED25519} {
			t.Run(keyType+" of "+name, func(t *testing.T) {
				signer := smallOrderSigner(t, keyType, small)
				payload := goodPayloadOf(t, signer)
				if key, public, err := sshSignerKey(payload, signSSH(t, signer, payload, nil)); err == nil || key != "" || public != "" {
					t.Errorf("sshSignerKey() = %q, %v, want an error", key, err)
				}
			})
		}
	}
	if key, _, err := sshSignerKey(payload, good); err != nil || key != ssh.FingerprintSHA256(ed.PublicKey()) {
		t.Errorf("sshSignerKey() of the good signature = %q, %v, want its key", key, err)
	}
}

// p384UnderP256 returns a signer of a P-384 key and its key blob with the type name of P-256, the form that ssh-keygen refuses.
func p384UnderP256(t *testing.T) (ssh.Signer, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	signer := newTestSigner(t, key, err)
	var blob struct {
		Type, Curve string
		Point       []byte
	}
	if err := ssh.Unmarshal(signer.PublicKey().Marshal(), &blob); err != nil {
		t.Fatalf("read the P-384 key: %v", err)
	}
	blob.Type = ssh.KeyAlgoECDSA256
	return signer, ssh.Marshal(blob)
}

// smallOrderSigner returns a signer of the ed25519 key of small order as a key of the type ssh-ed25519 or sk-ssh-ed25519@openssh.com, with the fixed signature of smallOrderSignature.
func smallOrderSigner(t *testing.T, keyType string, small ed25519.PublicKey) fixedSigner {
	t.Helper()
	wire := ssh.Marshal(struct {
		Type string
		Key  []byte
	}{keyType, small})
	signature := &ssh.Signature{Format: keyType, Blob: smallOrderSignature()}
	if keyType == ssh.KeyAlgoSKED25519 {
		wire = ssh.Marshal(struct {
			Type        string
			Key         []byte
			Application string
		}{keyType, small, "ssh:"})
		_, signature.Rest = skSignedData(nil)
	}
	key, err := ssh.ParsePublicKey(wire)
	if err != nil {
		t.Fatalf("ParsePublicKey: %v", err)
	}
	return fixedSigner{key, signature}
}

// goodPayloadOf returns the first of 64 payloads for which the key of the signer finds its signature good, as the library checks it.
func goodPayloadOf(t *testing.T, signer fixedSigner) []byte {
	t.Helper()
	parts := newSSHSigParts(signer)
	for i := range 64 {
		payload := fmt.Appendf(nil, "tree 4b825dc642cb6eb9a060e54bf8d69288fbee4904\n\nsigned %d\n", i)
		if signer.key.Verify(sshSignedData(parts.signedMagic, parts.namespace, parts.signedReserved, parts.hash, payload), signer.signature) == nil {
			return payload
		}
	}
	t.Fatalf("the signature is good for none of 64 payloads")
	return nil
}
