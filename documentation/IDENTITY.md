# Identity Verification

GitSocial verifies a signed commit when an enabled source attests its signing key and author email as a pair ([GITMSG.md §3.2](../specs/GITMSG.md#32-identity-verification)).

[Sources](#sources) · [Commands](#commands) · [Reference](#reference)

## Sources

A binding is the pair of a signing key and an author email, and one enabled source that attests a binding is enough to verify it. The verification applies to the pair: each commit that has that key and that email is verified and shows a ⚿ badge adjacent to the author. Known limit: the site shows no badge, because the page and the app read no signer key and no binding. Known limit: the badge of an issue or a pull request applies to the signature of its first version, not of a later edit.

A commit has a signer key in two ways: git checks its signature and finds it good, or GitSocial checks its GPG signature with a key block that the forge publishes. A bad signature, such as a signature block copied from another commit, gets no badge. An SSH signature has a key only when the git config has `gpg.ssh.allowedSignersFile`, and an empty file is sufficient.

A GPG commit whose key is not in your keyring needs no `gpg` and no import. When a fetch reads such a commit, it is a waiting signature: it has no key and no badge yet, and GitSocial looks up the key block of its key id at the forge. When the block is stored, the next step of the fetch checks the commit, and the commit gets its key and its badge. A later load of the view shows the badge. The lookup asks the forge in this order, and stops at the first block that has the key id:

1. The key block of the owner of the repository.
2. The key block of the login of the noreply author email (`<login>@` or `<digits>+<login>@users.noreply.github.com`) of the sample commit. The sample commit is the oldest waiting commit of the key id that the commits API did not get in the last 24 hours.
3. The commits API for the sample commit, then the key block of the login that the forge names. When the answer deletes the waiting row of the sample commit, the lookup goes on with the next sample commit, at most 5 for a key id in a call.

A forge that gives no answer stops each lookup to its host for 1 hour. Each pair of key and email needs one request of the commits API, a noreply email also, so a repository with many signers gets its badges over several fetches.

Each source is independent: a negative result from one source has no effect on a different source. An unsigned commit is not verified, and GitSocial does not reject it.

| Source | Endpoint | Default |
|---|---|---|
| Forge GPG endpoint | the key blocks that the lookup stores from `https://github.com/<login>.gpg`, GPG keys and noreply emails only | on |
| Forge commits API | `https://api.github.com/repos/<owner>/<repo>/commits/<sha>`, all signature formats | on |
| Domain source | `https://<domain>/.well-known/gitmsg-id.json`, the source that the protocol defines | off |

GitHub is the only forge adapter at this time, so a repository on a different host uses the domain source.

The domain source is off by default. To enable it, run `gitsocial settings set identity.dns_verification true`, or use the `d` key in the Identity view of the TUI; the change is immediate. When it is off, GitSocial ignores the domain bindings in the cache.

A domain attests only its own addresses, so the person who controls the domain controls the badge. Read the address: the badge does not show the difference between `alice@examp1e.com` and `alice@example.com`.

## Commands

```
gitsocial id verify <commit>         # the commit's binding and the source that attested it
gitsocial id resolve <email>         # the domain document for an address
```

To sign commits, set `user.signingkey` and `gpg.format` in the git config; SSH keys and GPG keys both work. The GitHub commits API allows 60 requests each hour without a token and 5,000 with a token. Before you fetch many repositories, set `GITHUB_TOKEN` or `GH_TOKEN`, or run `gh auth login`.

## Reference

| Topic | Rule |
|---|---|
| Mail subdomains | If `mail.example.com` has no document for `alice@mail.example.com`, GitSocial tries `example.com` one time ([GITMSG.md §3.2](../specs/GITMSG.md#32-identity-verification)). Prefixes: `mail.`, `email.`, `smtp.`, `imap.`, `pop.`, `mx.` |
| Binding cache | `core_verified_bindings` ([ARCHITECTURE.md](ARCHITECTURE.md#schema)), for each source: 24 hours for a verified result, 1 hour for a negative result. Known limit: a verified binding stays valid for the readers of a badge until the next verification writes the row again; only the lookup before a new verification applies the time limit |
| Signer key of an older row | One call of `identity.BackfillSignerKeys` reads the signer key of at most 5,000 cached commits of a repository that have no stored key, and the next call reads the next 5,000. Each ingest of a fetch calls it one time, so a fork fetch calls it one time for each data ref |
| Signer key of the workspace | The ingest of the workspace stores no signer key. `fetch.BackfillWorkspaceIdentity` writes the keys: `client.Fetch` calls it, thus `fetch`, `social fetch`, `serve` and the fetch of the TUI, and the TUI also calls it at its start and after an import. Known limit: the local sync of each other command writes no key |
| Cache scope | A binding applies to the key and the email, so a change of repository or fork does not remove it from the cache |
| Good signature | Git gives a signer key only for the result `G`, `U` or `Y` of `%G?`; `B`, `E`, `X`, `R` and `N` give no key. A key that expired after the signature keeps its commits (`TestGetCommitSignerKeys_onlyAGoodSignature`, `TestGetCommitSignerKeys_copiedSignature`) |
| One source of signer keys | `identity.SignerKeys` gives the signer keys to the fetch and the backfill, and `identity.SignerKeyNow` to `id verify`; no other package calls `git.GetCommitSignerKeys` (`TestLibrary_oneSignerKeyReader`) |
| Key of a stored block | A key of git wins. Else a GPG commit whose key id ends a fingerprint of a stored block gets the fingerprint of the key that signed, a subkey included, with no `gpg` and no request. A copied signature block gets no key (`TestSignerKeys_storedBlockGivesTheKey`, `TestSignerKeys_copiedSignatureWithAStoredBlock`) |
| Waiting signature | A GPG commit with no stored block of its key id is stored with no key and has a row in `core_signatures_waiting`. A commit whose committer email is not its author email gets no key and does not wait (`TestSignerKeys_committerIsNotTheAuthor`) |
| Check of a waiting signature | After the processors of each ingest, and after the workspace backfill, `identity.ResolveWaiting` runs the lookups, then checks each waiting commit whose key id has a stored block. A good check sets the key on each branch of the commit; the row is deleted, also for a bad check and for a commit that the directory does not have (`TestResolveWaiting_eachPathEndsWithABadge`, `TestResolveWaiting_missingCommit`, `TestInsertAndDispatch_lookupAfterTheProcessors`) |
| Lookup | One context of 10 seconds for the lookups of a call, serial, the key id with the most waiting rows first. One lookup serves each waiting commit of the key id. A repository on a host with no forge adapter has no lookup (`TestResolveWaiting_oneLookupForEachKeyId`, `TestResolveWaiting_noAdapter`) |
| Lookup times | A stored block is used for 24 hours, then asked again. A host with no answer gets no lookup for 1 hour, also for another repository. A commit that the commits API does not find is not asked again for 24 hours (`TestResolveWaiting_answers`, `TestResolveWaiting_noAnswerStopsTheHost`) |
| Commits API answer of a lookup | An answer that is not verified, has no login, or has a committer email that is not the author email deletes the waiting row of its commit only, and so does a verified answer whose login has no block with the key id. The lookup then goes on with the next sample commit, at most 5 for a key id in a call. After a verified answer, a good check of the commit with the block writes the `forge_api` binding of the fingerprint and the author email, so the next verification sends no request (`TestResolveWaiting_answers`, `TestResolveWaiting_copiedBlockRemovesNoBadge`, `TestResolveWaiting_copiesDoNotDelayABadge`, `TestResolveWaiting_writesTheBinding`) |
| Text of a commit | A noreply login has 1 to 39 letters, digits and hyphens; another login gives no request. A key block that does not parse is a block with no key. Only an answer of the forge writes the `no_answer` row of a host: the end of the 10 seconds of a call writes no row. The noreply step asks one login for a key id in a call (`TestNoreplyLogin`, `TestResolveWaiting_textOfACommitStopsNoHost`, `TestResolveWaiting_ownLimitWritesNoRow`) |
| One reader | `core/git` is the one reader of a signature: `git.GetCommitSignerKeys` reads the check of git, and `git.ReadRawCommits` reads the payload and the signature of a GPG commit with no trim. No other package of the library and the CLI has a literal with `%G`, `verify-commit`, `--show-signature` or `gpgsig`; the fixtures of `internal/testutil` can have `gpgsig` (`TestLibrary_oneSignerKeyReader`, `TestReadRawCommits_exactBytes`) |
| Forge GPG endpoint | The source sends no request. It binds a noreply email only when a stored block of its login holds the signer key, with no case. It binds no user id email of a block, because an account can upload a key with the email of another person; a real email gets its binding from the commits API or the domain source (`TestVerifyBinding_forgeGPGBindsOnlyTheNoreplyOfTheLogin`, `TestVerifyBinding_noreplyOfAnotherLogin`) |
| Forge commits API | A verified answer binds only when its committer email is not empty and is the author email of the commit (`TestVerifyBinding_committerIsNotTheAuthor`). Known limit: these commits get no binding from this source: a commit that GitHub signed on the web, a squash merge, a commit of a bot, a commit that a maintainer rebased, and a commit whose author and committer emails differ |
| Subkey | A forge GPG binding of a commit signed by a subkey keeps the signer key, so each reader finds it, and no check sends a forge request (`TestVerifyBinding_forgeGPGSubkey`) |
| Tables | `core_forge_keys` holds one fetched block for each login, a row for each key and subkey, or one row with no fingerprint for a login with no key. `core_signatures_waiting` holds the waiting commits, and `core_forge_key_lookups` the answer `no_answer` of a host. The delete of a repository deletes its waiting rows ([ARCHITECTURE.md](ARCHITECTURE.md#schema), `TestDeleteRepository_deletesTheWaitingRows`) |
| Several forges | The forge host is the scope of each row, and rows do not replace each other; one row that attests the binding is enough |
| Different results | Two readers with different trusted sources can get different results for the same commit, and the protocol allows this |
| Known limits of the forge key check | Only GPG signatures and only GitHub: an SSH signature and a commit of another forge or of no forge need git. A web commit of GitHub, a squash merge and a commit of a bot get no badge. Between the ingest and the end of the lookup, a commit shows no badge. A key that an account removes stays in the table, and its commits keep their key. A commit that the forge verified with a key that its account removed later gets no badge. A followed repository with many forged signature blocks uses the request allowance of the reader, one request for each forged commit, one time; the badges of other signers then come later, and no wrong badge shows. The block comes from the forge over HTTPS, so a reader trusts the forge for it. The first open after the update deletes the cache again and keeps the notification state. No test covers a v3 signature packet, a signature that expired with its key, status 422 for a commit that is not pushed, or Windows |
| TUI | The Identity view ([TUI-KEYS.md](TUI-KEYS.md#core-views)) shows your binding and the source that attested it |
