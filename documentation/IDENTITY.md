# Identity Verification

GitSocial verifies a signed commit when an enabled source attests its signing key and author email as a pair ([GITMSG.md §3.2](../specs/GITMSG.md#32-identity-verification)).

[Sources](#sources) · [Commands](#commands) · [Reference](#reference)

## Sources

A binding is the pair of a signing key and an author email, and one enabled source that attests a binding is enough to verify it. The verification applies to the pair: each commit that has that key and that email is verified and shows a ⚿ badge adjacent to the author. Known limit: the site shows no badge, because the page and the app read no signer key and no binding. Known limit: the badge of an issue or a pull request applies to the signature of its first version, not of a later edit.

A commit has a signer key only when git checks its signature and finds it good. A bad signature, such as a signature block copied from another commit, gets no badge. A signature that git cannot check, such as one from a key that is not in your GPG keyring, also gets no badge. An SSH signature has a key only when the git config has `gpg.ssh.allowedSignersFile`, and an empty file is sufficient.

Known limit: a GPG badge shows only when the public key of the signer is in your keyring, and a key that you import later does not change a commit that GitSocial already read. To get the badges of a signer, import the key with `gpg --import`, then delete the cache.

Each source is independent: a negative result from one source has no effect on a different source. An unsigned commit is not verified, and GitSocial does not reject it.

| Source | Endpoint | Default |
|---|---|---|
| Forge GPG endpoint | `https://github.com/<user>.gpg`, GPG keys only | on |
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
| Good signature | A commit has a signer key only for the result `G`, `U` or `Y` of `%G?`; `B`, `E`, `X`, `R` and `N` give no key. A key that expired after the signature keeps its commits (`TestGetCommitSignerKeys_onlyAGoodSignature`, `TestGetCommitSignerKeys_copiedSignature`) |
| One reader | `core/git` is the one reader of a signature: `git.GetCommitSignerKeys` reads the check of git, and `git.ReadRawCommits` reads the payload and the signature of a GPG commit with no trim. No other package of the library and the CLI has a literal with `%G`, `verify-commit`, `--show-signature` or `gpgsig`; the fixtures of `internal/testutil` can have `gpgsig` (`TestLibrary_oneSignerKeyReader`, `TestReadRawCommits_exactBytes`) |
| Forge GPG endpoint | A key of the repository owner binds each email of its key block on the forge. A noreply email (`<login>@` or `<digits>+<login>@users.noreply.github.com`) binds only when the login is the owner, with no case (`TestVerifyBinding_noreplyOfAnotherLogin`). Known limit: if the forge publishes an email of a key that it did not check, an owner can get the badge of another person in the repository of the owner |
| Forge commits API | A verified answer binds only when its committer email is not empty and is the author email of the commit (`TestVerifyBinding_committerIsNotTheAuthor`). Known limit: these commits get no binding from this source: a commit that GitHub signed on the web, a squash merge, a commit of a bot, a commit that a maintainer rebased, and a commit whose author and committer emails differ |
| Subkey | A forge GPG binding of a commit signed by a subkey keeps the signer key, so each reader finds it and the next check sends no forge request (`TestVerifyBinding_forgeGPGSubkey`) |
| Several forges | The forge host is the scope of each row, and rows do not replace each other; one row that attests the binding is enough |
| Different results | Two readers with different trusted sources can get different results for the same commit, and the protocol allows this |
| TUI | The Identity view ([TUI-KEYS.md](TUI-KEYS.md#core-views)) shows your binding and the source that attested it |
