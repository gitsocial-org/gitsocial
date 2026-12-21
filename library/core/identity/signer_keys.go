// signer_keys.go - The signer keys of commits: the check of an SSH signature, the check with a key block that a forge published, else the check of git
package identity

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/identity/forge"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// init registers the schema of the forge keys, the waiting signatures and the lookups.
func init() {
	cache.RegisterSchema("identity_forge_keys", forgeKeysSchema)
}

const forgeKeysSchema = `
CREATE TABLE IF NOT EXISTS core_forge_keys (
    forge_host TEXT NOT NULL,
    login TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    key_block TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    PRIMARY KEY (forge_host, login, fingerprint)
);
CREATE TABLE IF NOT EXISTS core_signatures_waiting (
    repo_url TEXT NOT NULL,
    hash TEXT NOT NULL,
    key_id TEXT NOT NULL,
    tried_at TEXT,
    PRIMARY KEY (repo_url, hash)
);
CREATE INDEX IF NOT EXISTS idx_core_signatures_waiting_key ON core_signatures_waiting(key_id);
CREATE TABLE IF NOT EXISTS core_forge_key_lookups (
    forge_host TEXT NOT NULL,
    key_id TEXT NOT NULL,
    answer TEXT NOT NULL,
    tried_at TEXT NOT NULL,
    PRIMARY KEY (forge_host, key_id)
);
`

// SignerKeys returns the signer key of each hash that has one, by the hash as given: the key of a good SSH signature, the fingerprint from a stored key block of a forge, else the key of git; a GPG commit of its author with no stored block gets a waiting row. A failed git read is an error, and the rows stay not read.
func SignerKeys(dir string, repoURL protocol.RepoID, hashes []string) (map[string]string, error) {
	return signerKeys(dir, repoURL, hashes, map[string]bool{})
}

// signerKeys is SignerKeys with the keyring answers of the key ids that an earlier call of the same backfill read.
func signerKeys(dir string, repoURL protocol.RepoID, hashes []string, missing map[string]bool) (map[string]string, error) {
	keys, waiting, err := readSignerKeys(dir, hashes, missing)
	if err != nil {
		return nil, err
	}
	for _, raw := range waiting {
		keyID, _ := forge.SignatureKeyID(raw.Signature) // readSignerKeys keeps only a signature with a key id
		if err := writeWaiting(protocol.CommitKey{RepoURL: repoURL, Hash: raw.Hash}, keyID); err != nil {
			log.Debug("write a waiting signature", "repo", repoURL, "hash", raw.Hash, "error", err)
		}
	}
	return keys, nil
}

// SignerKeyNow returns the signer key of one commit and stores it on the rows of the commit; a GPG commit of its author with no stored key block, or one that the forge signed with no stored block of its signing login, gets the lookup with this commit as the sample, and it returns the key id when the forge gave no block with it. It writes no waiting row, and writes the merge row of a merge commit.
func SignerKeyNow(dir string, repoURL protocol.RepoID, hash string) (string, string, error) {
	keys, waiting, err := readSignerKeys(dir, []string{hash}, map[string]bool{})
	if err != nil {
		return "", "", err
	}
	if key := keys[hash]; key != "" || len(waiting) == 0 {
		storeKeyNow(protocol.CommitKey{RepoURL: repoURL, Hash: hash}, key)
		storeMergeNow(dir, protocol.CommitKey{RepoURL: repoURL, Hash: hash}, key)
		return key, "", nil
	}
	raw := waiting[0]
	signer := forge.LookupSigner(raw.CommitterEmail)
	if f, _, _, err := forge.LookupForRepo(string(repoURL)); signer == nil && (err != nil || f == nil) {
		return "", "", nil
	}
	keyID, _ := forge.SignatureKeyID(raw.Signature) // readSignerKeys keeps only a signature with a key id
	ctx, cancel := context.WithTimeout(context.Background(), forgeLookupTime)
	defer cancel()
	lookupKeyID(ctx, dir, repoURL, signer, []waitingCommit{{hash: hash, keyID: keyID, email: raw.AuthorEmail}})
	signed := map[string]string{}
	fingerprint, settled, err := checkStored(raw, signed)
	writeForgeSigned(signed)
	if err != nil || settled {
		storeKeyNow(protocol.CommitKey{RepoURL: repoURL, Hash: hash}, fingerprint)
		storeMergeNow(dir, protocol.CommitKey{RepoURL: repoURL, Hash: hash}, fingerprint)
		return fingerprint, "", nil
	}
	return "", keyID, nil
}

// StoreKeyOfWrite stores the signer key of a commit that a writer of the user made and cached, with the local read and no request, so its item has the key with no fetch; a GPG commit with no stored key block gets a waiting row, an unsigned write reads nothing, and a failure is a warn line.
func StoreKeyOfWrite(dir string, commit protocol.CommitKey, signing git.Signing) {
	if signing != git.Signed {
		return
	}
	keys, err := SignerKeys(dir, commit.RepoURL, []string{commit.Hash})
	if err != nil {
		log.Warn("store the signer key of a write", "repo", commit.RepoURL, "hash", commit.Hash, "error", err)
		return
	}
	storeKeyNow(commit, keys[commit.Hash])
}

// storeKeyNow sets the key that SignerKeyNow or a write found on each row of the commit, also on a row that is "no key".
func storeKeyNow(commit protocol.CommitKey, key string) {
	short, err := protocol.NormalizeHash(commit.Hash)
	if key == "" || commit.RepoURL == "" || err != nil {
		return
	}
	if err := setSignerKey(protocol.CommitKey{RepoURL: commit.RepoURL, Hash: short}, key); err != nil {
		log.Debug("store the signer key of id verify", "repo", commit.RepoURL, "hash", commit.Hash, "error", err)
	}
}

// readSignerKeys returns the key of each hash that the SSH check, a stored key block or git checks as good, and each GPG commit of its author whose key id has no stored block, and each one that the forge signed with no stored block of its signing login; git is asked only where its answer can differ from no key, and missing keeps the keyring answer of each key id for the next call. A good check with the block of a signing login writes the forge_signed row of its key.
func readSignerKeys(dir string, hashes []string, missing map[string]bool) (map[string]string, []git.RawCommit, error) {
	hashes = uniqueHashes(hashes)
	keys := make(map[string]string, len(hashes))
	if dir == "" || len(hashes) == 0 {
		return keys, nil, nil
	}
	raws, err := git.ReadRawCommits(dir, hashes)
	if err != nil {
		return nil, nil, err
	}
	var toGit, keyIDs []string
	var mayWait []git.RawCommit
	groups, signed := map[string][]string{}, map[string]string{}
	defer writeForgeSigned(signed)
	for _, raw := range raws {
		if raw.Kind == git.NoSignature {
			continue
		}
		if raw.Kind == git.SSHSignature {
			key, _, err := sshSignerKey(raw.Payload, raw.Signature)
			if err != nil {
				log.Debug("check an ssh signature", "hash", raw.Hash, "error", err)
				toGit = append(toGit, raw.Hash)
				continue
			}
			keys[raw.Hash] = key
			continue
		}
		keyID, err := forge.SignatureKeyID(raw.Signature)
		if raw.Kind != git.GPGSignature || err != nil {
			toGit = append(toGit, raw.Hash)
			continue
		}
		if signer := forge.LookupSigner(raw.CommitterEmail); signer != nil {
			if fingerprint, wait := checkSigning(raw, signer, signed); fingerprint != "" {
				keys[raw.Hash] = fingerprint
			} else if wait {
				mayWait = append(mayWait, raw)
			}
			continue
		}
		if resolve.SamePerson(raw.CommitterEmail, raw.AuthorEmail) {
			fingerprint, stored, err := checkWithStoredBlocks(raw, signed)
			if err != nil {
				log.Debug("check a signature with the stored key blocks", "hash", raw.Hash, "error", err)
			}
			if fingerprint != "" {
				keys[raw.Hash] = fingerprint
				continue
			}
			if err != nil || stored {
				toGit = append(toGit, raw.Hash)
				continue
			}
			mayWait = append(mayWait, raw)
		}
		if groups[keyID] == nil {
			keyIDs = append(keyIDs, keyID)
		}
		groups[keyID] = append(groups[keyID], raw.Hash)
	}
	if err := askKeyring(dir, keyIDs, groups, missing); err != nil {
		return nil, nil, err
	}
	for _, keyID := range keyIDs {
		if !missing[keyID] {
			toGit = append(toGit, groups[keyID]...)
		}
	}
	gitKeys, err := git.GetCommitSignerKeys(dir, toGit)
	if err != nil {
		return nil, nil, err
	}
	for _, h := range toGit {
		if key := NormalizeSignerKey(gitKeys[h]); key != "" {
			keys[h] = key
		}
	}
	var waiting []git.RawCommit
	for _, raw := range mayWait {
		if keys[raw.Hash] == "" {
			waiting = append(waiting, raw)
		}
	}
	return keys, waiting, nil
}

// askKeyring sets in missing whether the keyring does not have the key of each key id that missing does not hold: gpg must report that key id as not in the keyring for the first commit of its group.
func askKeyring(dir string, keyIDs []string, groups map[string][]string, missing map[string]bool) error {
	var samples []string
	for _, keyID := range keyIDs {
		if _, ok := missing[keyID]; !ok {
			samples = append(samples, groups[keyID][0])
		}
	}
	if len(samples) == 0 {
		return nil
	}
	answers, err := git.MissingKeyIDs(dir, samples)
	if err != nil {
		return err
	}
	for _, keyID := range keyIDs {
		if _, ok := missing[keyID]; !ok {
			missing[keyID] = strings.EqualFold(answers[groups[keyID][0]], keyID)
		}
	}
	return nil
}

// gpgCommits returns the GPG commits of the raw commits, in their order.
func gpgCommits(raws []git.RawCommit) []git.RawCommit {
	var out []git.RawCommit
	for _, raw := range raws {
		if raw.Kind == git.GPGSignature {
			out = append(out, raw)
		}
	}
	return out
}

// uniqueHashes returns the hashes with no empty entry and no second copy, in their order.
func uniqueHashes(hashes []string) []string {
	seen := make(map[string]bool, len(hashes))
	out := make([]string, 0, len(hashes))
	for _, h := range hashes {
		if h != "" && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// checkStored checks a GPG commit with the stored key blocks: a commit that the forge signed with the block of its signing login only, each other commit with each block of its key id; settled is false when the commit waits for a block.
func checkStored(raw git.RawCommit, signed map[string]string) (string, bool, error) {
	if signer := forge.LookupSigner(raw.CommitterEmail); signer != nil {
		fingerprint, wait := checkSigning(raw, signer, signed)
		return fingerprint, !wait, nil
	}
	return checkWithStoredBlocks(raw, signed)
}

// isSigningLogin reports whether the login is the signing login of the forge of the host.
func isSigningLogin(host, login string) bool {
	f := forge.Lookup(host)
	return f != nil && f.SigningLogin() != "" && strings.EqualFold(f.SigningLogin(), login)
}

// checkWithStoredBlocks checks the signature of the commit with each stored key block that has its key id, and returns the fingerprint of the first good check and whether a block was stored; a good check with the block of a signing login adds its key and forge host to signed.
func checkWithStoredBlocks(raw git.RawCommit, signed map[string]string) (string, bool, error) {
	keyID, err := forge.SignatureKeyID(raw.Signature)
	if err != nil {
		return "", false, err
	}
	blocks, err := storedBlocks(keyID)
	if err != nil {
		return "", false, err
	}
	for _, b := range blocks {
		if fingerprint, err := forge.VerifySignature(b[2], raw.Payload, raw.Signature); err == nil {
			if isSigningLogin(b[0], b[1]) {
				signed[fingerprint] = b[0]
			}
			return fingerprint, true, nil
		}
	}
	return "", len(blocks) > 0, nil
}

// checkSigning checks a commit that the forge signed with the stored block of its signing login only, and returns the fingerprint of a good check; wait is true when no block with a key is stored, and when the block has no key of the key id and the commit is newer than the block.
func checkSigning(raw git.RawCommit, signer forge.Forge, signed map[string]string) (string, bool) {
	keyID, err := forge.SignatureKeyID(raw.Signature)
	if err != nil {
		return "", false
	}
	host := strings.ToLower(signer.Host())
	block, fetchedAt, has, err := signingBlock(host, strings.ToLower(signer.SigningLogin()), keyID)
	switch {
	case err != nil:
		log.Debug("read the stored block of a signing login", "host", host, "error", err)
		return "", true
	case block == "":
		return "", true
	case !has:
		return "", raw.CommitterTime > fetchedAt.Unix()
	}
	fingerprint, err := forge.VerifySignature(block, raw.Payload, raw.Signature)
	if err != nil {
		log.Debug("check a signature with the block of a signing login", "hash", raw.Hash, "error", err)
		return "", false
	}
	signed[fingerprint] = host
	return fingerprint, false
}

// signingBlock returns the stored block of the login on the host with a key, "" for none, the time of its fetch, and whether it holds the key id.
func signingBlock(host, login, keyID string) (string, time.Time, bool, error) {
	var block, fetchedAt string
	has, err := cache.QueryLocked(func(db *sql.DB) (bool, error) {
		rows, err := db.Query(`SELECT key_block, fetched_at, fingerprint FROM core_forge_keys WHERE forge_host = ? AND login = ? AND fingerprint != ''`, host, login)
		if err != nil {
			return false, fmt.Errorf("read the block of %s: %w", login, err)
		}
		defer rows.Close()
		has := false
		for rows.Next() {
			var fingerprint string
			if err := rows.Scan(&block, &fetchedAt, &fingerprint); err != nil {
				return false, fmt.Errorf("read a key of the block of %s: %w", login, err)
			}
			has = has || strings.HasSuffix(fingerprint, keyID)
		}
		return has, rows.Err()
	})
	at, _ := time.Parse(time.RFC3339, fetchedAt) // a time that does not parse is old
	return block, at, has, err
}

// writeForgeSigned writes the forge_signed row of each key of a good check with the block of a signing login, with its forge host and no email, and keeps a row that is there.
func writeForgeSigned(signed map[string]string) {
	if len(signed) == 0 {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	err := cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		for fingerprint, host := range signed {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, '', ?, ?, 1, ?)`, fingerprint, string(SourceForgeSigned), host, now); err != nil {
				return fmt.Errorf("write the forge_signed row of %s: %w", fingerprint, err)
			}
		}
		return tx.Commit()
	})
	if err != nil {
		log.Debug("write the forge_signed rows", "error", err)
	}
}

// storedBlocks returns the host, the login and the block of each stored key block with a key whose fingerprint ends in the key id, on each host.
func storedBlocks(keyID string) ([][3]string, error) {
	return cache.QueryLocked(func(db *sql.DB) ([][3]string, error) {
		rows, err := db.Query(`SELECT DISTINCT forge_host, login, key_block FROM core_forge_keys WHERE fingerprint != '' AND substr(fingerprint, -16) = ? ORDER BY forge_host, login`, keyID)
		if err != nil {
			return nil, fmt.Errorf("read the stored key blocks: %w", err)
		}
		defer rows.Close()
		var out [][3]string
		for rows.Next() {
			var b [3]string
			if err := rows.Scan(&b[0], &b[1], &b[2]); err != nil {
				return nil, fmt.Errorf("read a stored key block: %w", err)
			}
			out = append(out, b)
		}
		return out, rows.Err()
	})
}

// storeForgeBlock replaces the stored key block of the login on the host: one row for each key and subkey, or one row with no fingerprint for a block with no key or that does not parse; each key of the block of a signing login gets its forge_signed row.
func storeForgeBlock(host, login, block string) error {
	var fingerprints []string
	if strings.TrimSpace(block) != "" {
		keys, err := forge.ParseGPGKeys(block)
		if err != nil {
			log.Debug("a key block that does not parse has no key", "host", host, "user", login, "error", err)
			block = ""
		}
		for _, k := range keys {
			fingerprints = append(append(fingerprints, k.Fingerprint), k.Subkeys...)
		}
	}
	if len(fingerprints) == 0 {
		fingerprints = []string{""}
	}
	host, login = strings.ToLower(host), strings.ToLower(login)
	now := time.Now().UTC().Format(time.RFC3339)
	return cache.ExecLocked(func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.Exec(`DELETE FROM core_forge_keys WHERE forge_host = ? AND login = ?`, host, login); err != nil {
			return fmt.Errorf("delete the key block of %s: %w", login, err)
		}
		signing := isSigningLogin(host, login)
		for _, fingerprint := range fingerprints {
			if _, err := tx.Exec(`INSERT OR REPLACE INTO core_forge_keys (forge_host, login, fingerprint, key_block, fetched_at) VALUES (?, ?, ?, ?, ?)`, host, login, fingerprint, block, now); err != nil {
				return fmt.Errorf("store the key block of %s: %w", login, err)
			}
			if !signing || fingerprint == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, '', ?, ?, 1, ?)`, fingerprint, string(SourceForgeSigned), host, now); err != nil {
				return fmt.Errorf("write the forge_signed row of %s: %w", fingerprint, err)
			}
		}
		return tx.Commit()
	})
}

// writeWaiting writes the waiting row of a commit with its key id, and keeps a row that is already there.
func writeWaiting(commit protocol.CommitKey, keyID string) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT OR IGNORE INTO core_signatures_waiting (repo_url, hash, key_id) VALUES (?, ?, ?)`, commit.RepoURL, commit.Hash, keyID); err != nil {
			return fmt.Errorf("write the waiting signature of %s: %w", commit.Hash, err)
		}
		return nil
	})
}

// ResolveWaiting runs the lookups of the waiting commits of the repository, then checks each one whose key id now has a stored key block: a good check sets its signer key on each branch, and each checked row is deleted.
func ResolveWaiting(dir string, repoURL protocol.RepoID) {
	if dir == "" || repoURL == "" {
		return
	}
	lookupWaiting(dir, repoURL)
	hashes, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT w.hash FROM core_signatures_waiting w WHERE w.repo_url = ? AND EXISTS (
			SELECT 1 FROM core_forge_keys k WHERE k.fingerprint != '' AND substr(k.fingerprint, -16) = w.key_id)`, repoURL)
		if err != nil {
			return nil, fmt.Errorf("read the waiting signatures: %w", err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				return nil, fmt.Errorf("read a waiting signature: %w", err)
			}
			out = append(out, h)
		}
		return out, rows.Err()
	})
	if err != nil || len(hashes) == 0 {
		if err != nil {
			log.Debug("resolve the waiting signatures", "repo", repoURL, "error", err)
		}
		return
	}
	raws, err := git.ReadRawCommits(dir, hashes)
	if err != nil {
		log.Debug("read the waiting commits", "repo", repoURL, "error", err)
		return
	}
	signed := map[string]string{}
	defer writeForgeSigned(signed)
	for _, raw := range gpgCommits(raws) {
		fingerprint, _, err := checkStored(raw, signed)
		if err != nil || fingerprint == "" {
			continue
		}
		if err := setSignerKey(protocol.CommitKey{RepoURL: repoURL, Hash: raw.Hash}, fingerprint); err != nil {
			log.Debug("set the signer key of a waiting commit", "repo", repoURL, "hash", raw.Hash, "error", err)
		}
	}
	if err := deleteWaiting(repoURL, hashes); err != nil {
		log.Debug("delete the checked waiting signatures", "repo", repoURL, "error", err)
	}
}

// setSignerKey sets the signer key of the commit on each branch of the repository.
func setSignerKey(commit protocol.CommitKey, key string) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`UPDATE core_commits SET signer_key = ? WHERE repo_url = ? AND hash = ?`, key, commit.RepoURL, commit.Hash); err != nil {
			return fmt.Errorf("set the signer key of %s: %w", commit.Hash, err)
		}
		return nil
	})
}

// deleteWaiting deletes the waiting rows of the hashes of the repository.
func deleteWaiting(repoURL protocol.RepoID, hashes []string) error {
	return cache.ExecLocked(func(db *sql.DB) error {
		for _, h := range hashes {
			if _, err := db.Exec(`DELETE FROM core_signatures_waiting WHERE repo_url = ? AND hash = ?`, repoURL, h); err != nil {
				return fmt.Errorf("delete the waiting signature of %s: %w", h, err)
			}
		}
		return nil
	})
}
