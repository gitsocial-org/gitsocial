# CLI

The gitsocial command line has global flags, core commands, an import command, scripting support, exit codes and environment variables.

[Command Structure](#command-structure) · [Core Commands](#core-commands) · [Import](#import) · [Scripting](#scripting) · [Reference Format](#reference-format) · [Exit Codes](#exit-codes) · [Environment Variables](#environment-variables)

## Command Structure

```
gitsocial [--json] <command> [subcommand] [args] [flags]
```

`--help` on a command shows all its flags. Global flags:

- `--json` - JSON output: stdout holds one JSON document, the result of the command or `{"error": "<text>"}`, and a warning or a hint goes to stderr
- `--workdir, -C <path>` - run in another directory; `gitsocial` does not obey `GIT_DIR`, `GIT_WORK_TREE` and the other variables that point git at another repository, so `-C` names the repository
- `--cache-dir <path>` - cache directory (default `$GITSOCIAL_CACHE_DIR`, else `~/.cache/gitsocial`); each git process of the command gets it in `GITSOCIAL_CACHE_DIR`, so the remote helper uses the same cache; the memo sessions are in its `memo/session` when `MEMO_SESSION_DIR` is not set
- `--help`, `--version`

| Extension | Doc | Covers |
|---|---|---|
| `social` | [SOCIAL.md](SOCIAL.md) | posts, comments, lists, timeline, followers |
| `pm` | [PM.md](PM.md) | issues, milestones, sprints, boards |
| `review` | [REVIEW.md](REVIEW.md) | pull requests, feedback, forks |
| `release` | [RELEASE.md](RELEASE.md) | releases, artifacts, SBOM |
| `memo` | [MEMO.md](MEMO.md) | memos across tiers |

Each extension has `init`, `status` and `config`, and `memo` has one `init` for each tier. Content is on `gitmsg/<extension>`, and only `social init` takes `-b` to name another branch.

Each command needs a repository, the items of the workspace, or nothing. Outside a repository, a command that needs a repository or the items stops with exit code 5; only an unknown flag or a wrong count of arguments is an error before it. Before a command that needs the items reads them, it syncs the commits of the workspace into the cache, so a reference finds an item of a new clone with a new cache. A command that reads or writes the items of the workspace in the cache needs the items. When the sync fails, the command reads the cache as it is. These commands need nothing and run in each directory: `clone`, `fork create`, `id resolve`, `mirror`, `settings`, `personal`, `config credentials`, `docs`, the memo commands other than `status`, `project init` and `inherit`, and `list` of `pm issue`, `pm milestone`, `pm sprint`, `review pr` and `release`, which read another repository with `--repo`. `memo create --scope project` needs a repository, and the other lists need one when they have no `--repo`. In a repository, the memo commands that read a memo sync the workspace, for a memo of the project tier.

| Rule | Test |
|---|---|
| Each runnable command needs nothing, a repository or the items, and only the listed commands need nothing | `TestCommandTree_eachCommandDeclaresItsNeed` |
| Outside a repository, a command that needs a repository or the items is exit code 5 with one error line, and no warning, log line or usage | `TestCommandTree_needsARepository`, `TestCLI_outsideARepository` |
| In a clone that plain git made, with a new cache, a reader and a writer of a reference of each extension, `show`, and each list with no `--repo` find the items with no command before them | `TestCLI_referenceAfterAPlainFetch` |
| In a clone that plain git made, with a new cache, `memo show`, `edit`, `retract` and `promote` find a memo of the project tier | `TestCLI_memoOfAPlainClone` |
| In a clone that plain git made, with a new cache, `status`, `social status`, `notifications` and `notifications count` show the items of the workspace | `TestCLI_workspaceReadersOfAPlainClone` |
| `search`, `explore` and `social timeline` with a list sync the workspace one time | `TestCLI_oneSyncForAList` |
| A memo command outside a repository reads no inherit refs | `TestCLI_memoOutsideARepository` |
| With `GIT_DIR=.git`, or an absolute `GIT_DIR` of another repository, `settings get` and `settings set` use the personal repository, and the other repository gets no config ref | `TestCLI_personalSettingWithARelativeGitDir`, `TestCLI_personalSettingWithAnAbsoluteGitDir` |

Known limits of the redirect variables: a `gitsocial` command in a pre-commit hook of `git commit -a` reads the index of the repository, not the temporary index of the commit, and a command in a pre-receive hook does not see the objects of the push, which git keeps in quarantine until the hook ends.

Known limit: a command that needs the items and did not sync before costs one workspace sync more, about 18 ms on a repository of 30,000 commits and 301 branches with a warm cache, and the first command on a new cache pays the full sync.

## Core Commands

### gitsocial status

Shows the repository, the cache, and each extension's branch, last fetch and item counts.

```
gitsocial status
```

The social line `Items: <n> (<a> list, <b> workspace)` counts each social item of the cache, the items of the repositories of the lists of the workspace, and the items of the workspace.

### gitsocial doctor

Checks the setup of the repository and reports each problem, with the command that repairs it when there is one. It repairs nothing and uses no network.

```
gitsocial doctor
```

Each check gives one line, `<mark> <check>: <result>`. A check of more than one subject gives a line `<mark> <check>: <subject>: <result>` for each subject with a problem, and one line when it has none. A repair is on the line below its problem. The last line is `No problems found` or the counts, such as `1 error, 2 warnings`.

```
✗ user: no user.email
    repair: git config user.email <email>
✓ signing: skipped, no user.email
✓ config: initialized: social, pm; not initialized: core, review, release, memo; personal repository: yes
! credentials: archive: no key pair for s3.example.com: a push to archive fails
    repair: gitsocial config credentials set archive
✓ push-remote: origin
✓ cache: /home/ada/.cache/gitsocial, 4.2MB, 1200 items, 3 repositories
! remotes: https://example.com/ada/tools: no answer since 2026-01-02, 5 tries, fork: could not resolve host
    repair: gitsocial fetch --no-wait asks it again; gitsocial fork remove https://example.com/ada/tools
1 error, 2 warnings
```

| Check | Reads | Problem |
|---|---|---|
| `user` | `user.email` of the git config | error: no email |
| `signing` | `commit.gpgsign`, and a test signature when it is on | error: the test signature fails, with the text of git; skipped with no `user.email` |
| `config` | the config refs of `core`, `social`, `pm`, `review`, `release` and `memo`, and the config of the personal repository | error: a ref that cannot be read, with the subject `<extension>` or `personal`; the repair is in [config](#gitsocial-config) |
| `credentials` | the key pair for the host of each remote whose push URL is an s3 URL | error: a remote of a default `gitsocial push` has no key pair, a host has no key pair and `credentials.json` cannot be read, or an s3 URL is not valid; warning: another such remote has no key pair |
| `push-remote` | the remotes of a default `gitsocial push` | warning: `gitsocial.pushRemote` names no remote, or there is more than one s3 remote and no default |
| `cache` | the location, the size of `cache.db`, the items and the cached repositories | none: a count that cannot be read is 0 |
| `remotes` | the registered forks, the members of the lists and the cached facts of the remotes that did not answer the last fetch | warning: a fork or a member does not answer, or the facts or the lists cannot be read |

A `credentials.json` that other users can read gives no entry, and its one line goes to stderr.

| Status | Mark | Exit code |
|---|---|---|
| `ok` | `✓` | 0 |
| `warning` | `!` | 0 |
| `error` | `✗` | 1 |

With `--json`, the document is `{"checks": [...]}`, with the entries in the order of the lines:

| Key | Value |
|---|---|
| `check` | the name of the check |
| `subject` | the subject of the problem, absent for an entry with none |
| `status` | `ok`, `warning` or `error` |
| `result` | the text of the result |
| `repair` | the repair, absent for an entry with none |

| Rule | Test |
|---|---|
| `client.Doctor` changes no ref, no cache row and no file other than the object of the test signature, which no ref names, and makes no git call of the executor seam with a remote address | `TestDoctor_changesNothing` |
| Each check gives one entry or more, also with no problem, in the order of the table | `TestDoctor_eachCheckHasALine` |
| The signing check writes its test signature only when `commit.gpgsign` is on and `user.email` is set | `TestDoctor_userAndSigning`, `TestDoctor_signingNeedsTheUser` |
| A config ref that cannot be read is an error that names the ref, and a ref that does not exist is `not initialized` and no problem | `TestDoctor_configCheck` |
| A remote with an s3 push URL and no key pair is an error when a default `gitsocial push` reaches it, else a warning; a remote whose push URL is not s3 gives no entry | `TestDoctor_credentialsSeverity`, `TestDoctor_credentialsOnlyOfThePushURL` |
| `credentials.json` that cannot be read is an error only when a host has no key pair of the environment | `TestDoctor_credentialsSeverity`, `TestDoctor_credentialsOfTheEnvironment` |
| `config credentials` reads the host of a remote from its s3 push URL, else from its fetch URL, with one read of the remotes | `TestCredentialHost` |
| The remotes of a default push are named, a stale or ambiguous default is a warning, and a repository with no remote is `no remote` | `TestDoctor_pushRemote` |
| The cache check gives the location, the size and the counts | `TestDoctor_cache` |
| A remote that does not answer is named only while it is a registered fork or a list member, with the command that removes each registration | `TestDoctor_remotesOnlyOfRegistrations` |
| The exit code is 1 with an error and 0 with only `ok` and warnings, also with `--json` | `TestDoctorCmd_exitCode`, `TestPrintDoctor_lines` |

Known limits:

- Before `doctor`, the root hook can write, as before each command that needs a repository: the s3 alias in the git config of a repository with an s3 remote, the cache files at their first open, and the move of an old workspace identity.
- A cache that cannot be opened stops `doctor` before its first check, with the error line of each other command; for a damaged file, delete the cache directory.
- `doctor` of a newer binary makes an older cache new, as each command does, and then shows no remote that does not answer until a fetch learns it again.
- The signing check can take the git timeout, 30 seconds or `fetch.timeout`, and one second more, and a hardware key or a graphical pinentry can ask for an action.
- With a key pair in the environment, `credentials` passes for each host, also when `credentials.json` cannot be read; a wrong key pair passes also, because `doctor` sends no request.
- A list whose refs cannot be read is not in `remotes`, as `social list` also does not show it.

### gitsocial fetch

Fetches followed repositories, registered forks and identity bindings, then reports unread notifications.

```
gitsocial fetch                      # everything
gitsocial fetch <url>                # one repository
gitsocial fetch --list reading       # one list, by its name or its ID
gitsocial fetch --no-wait            # also each repository that did not answer before
```

`--list` of `fetch` and `social fetch` reads the list as `explore` and `social timeline` do: a list that the workspace does not have is exit code 1 with `list '<text>' not found`, or the JSON error with `--json`, and nothing is fetched.

The first fetch in a workspace asks whether to track the default branch only or every upstream branch. `--all-branches`, `--json` or a non-interactive stdin answer without asking. The answer is saved per workspace.

A followed repository whose remote cannot be reached gives the line `  ✗ <identity> (<error>)` on stdout and `Failed: <n> repositories` after the count, and the exit code stays 0. Its items stay in the cache, its last fetch time does not change, and with `--json` the key `Errors` holds its identity and the error. `social fetch` gives the same lines. `fetch <url>` of such a repository prints `error: fetch repository: <error>` on stderr with exit code 1. A `--repo` list of `pm`, `review` or `release` whose remote does not answer prints `gitsocial: <identity> did not answer: the list is from the last fetch` on stderr, also with `--json`, and lists the items of the last fetch with exit code 0.

A followed repository or a registered fork that does not answer is asked less often: each fetch asks it until its failures span 1 hour, so one failure starts no wait; then a fetch asks one time in 24 hours, and after 30 days one time in 7 days. An answer ends the wait, and a fetch in which no remote answers starts none. The repositories that were not asked give one line on stdout after the count, and the exit code stays 0:

```
1 repository does not answer since 2026-01-02 and was not asked: gitsocial fetch --no-wait asks it, gitsocial doctor names it
3 repositories do not answer, the first since 2026-01-02, and were not asked: gitsocial fetch --no-wait asks them, gitsocial doctor names them
```

The date is the UTC date of the oldest first failure, and a followed repository that is also a fork counts one time. With `--json`, the key `Waiting` holds the identity of each followed repository that was not asked, with `since`, `last`, `count` and `error`, and `Forks.Waiting` the same for a fork. `--no-wait` asks each repository. `social fetch` has the same flag, line and keys. `fetch <url>` asks always. `serve`, `import` and `mirror` wait and print no line. In the TUI, the automatic fetch waits and a fetch that you start asks each repository.

A followed repository or a registered fork that is a workspace of the same cache, a clone that ran a sync with this cache, is not fetched: its items come from that clone as of its last sync, with its unpushed commits. It gives the line `  = <identity> (read from the clone at <directory> as of its last sync)` on stdout, the exit code stays 0, and with `--json` the key `Clones` holds the identity and the common git directory of the clone, and `Forks.Clones` the same for a fork. `fetch <url>` of such a repository prints `= <url> (read from the clone at <directory> as of its last sync)` in place of the `✓` line, and `fetch <url>` of the own origin in the workspace fetches nothing and prints the `=` line with the git directory of the workspace. To get its newer commits, run `gitsocial fetch` in that clone. `social fetch` gives the same lines.

A registered fork that cannot be fetched gives the line `error: fork <identity>: <error>` on stderr, with the lines of the git error joined by `; `, and the exit code stays 0. Two or more such forks give one line, `error: cannot fetch <n> forks, the first is <identity>: <error>: remove a deleted fork with gitsocial fork remove <url>`, with the first fork by name (`TestFetch_manyForkErrorsAreOneLine`, `TestPrintForkErrors_firstByName`). With `--json`, the key `Forks` holds the count of the forks, the items and the list of errors of the fork fetch, with each error. `social fetch` with no URL gives the same line and the same key. `serve`, `mirror` and `import` write a warn line of the log for each fork that cannot be fetched.

### gitsocial push

Sends the `gitmsg/*` branches, state refs, tags, the default branch when it is ahead, and the heads of open pull requests to each resolved remote, and no other code branch (`TestPush_noBranchesOptionSendsTheReasonedSet`). A code branch that has the name of a tag is counted and sent by its full ref, also after it moves (`TestPush_branchWithTheNameOfATag`), and a head that is written `heads/<name>`, as git prints such a branch, is sent as written (`TestPushWithProgress_codeBranchNameAsGitPrintsIt`). A push to an s3 remote with `site.publish` then rebuilds the site. Flags and remote resolution are in [S3.md](S3.md#push).

When an artifact ref holds an LFS pointer, the push then sends the LFS objects of the artifact refs and prints `LFS objects: <n>`. Objects that it does not send give one `gitsocial:` line on stderr, and the exit code stays 0. With `--json`, each result has `lfsObjects`, `lfsUnsent` and `lfsError`, the last only with a cause ([RELEASE.md](RELEASE.md#lfs-objects)).

```
gitsocial push [remote...]
gitsocial push --dry-run       # print the plan, send nothing
gitsocial push --site-only     # rebuild the site from the refs in the bucket, send none
```

A pre-push hook of the repository runs in each `git push` of the command. The CLI shows what the hook prints on stderr while it runs, also with `--json`; for the push of the tags it shows only what the hook writes to its stderr (`TestPush_showsThePrePushHook`, `TestExecGitTransferContext_showsTheOutputOfAHook`). A line that the hook prints on stdout changes the count of tags only when it has the form of a ref line of `git push --porcelain` (`TestPushTags_hookLineIsNoTag`). The TUI and the other commands that push show only the stderr of a hook.

With `--json`, a push to one remote prints its result as an object, and a push to more remotes prints an array. A remote that refuses the push has no result, so a failed push to one remote prints `[]`; an s3 remote is the exception, because its site step runs after the failure, and its result has `push` null and the `site` of that step; its error is one `gitsocial: push failed for <remote>: <error>` line on stderr, with exit code 1.

Known limit: with `--all-branches`, a default branch or a head of an open pull request that has the name of a tag is pushed two times, by its full ref and then as `heads/<name>`; the second push sends nothing.

### gitsocial serve

Shows the site of the workspace in a browser. It starts a loopback bucket in the process, pushes the workspace to it and serves the site app from the bucket. The code branches that it sends are the default branch, the checked-out branch and the heads of open pull requests; the home page shows the default branch. A change to a branch, a tag or a state ref pushes again, and so does a checkout of another branch and each fetch, also with no ref change, so the records of a fetch reach the site; a failed push keeps the last build served. Each push asks the forge and the domain sources for the signature records of the site. It fetches on start and then on the `fetch.auto.interval`, the same sequence as `gitsocial fetch`, so a new item from `origin` or a followed repository reaches the site while it runs; a new commit of a code branch of `origin` shows after you pull it into a local branch that `serve` sends. The site has no HTML pages. Ctrl-C stops it.

```
gitsocial serve                      # serving http://127.0.0.1:4747/gitsocial/<repo>/
gitsocial serve --addr 127.0.0.1:8080
gitsocial serve --fetch=false        # push on ref changes only, no fetch
```

| Item | Value |
|---|---|
| bucket root | `~/.cache/gitsocial/serve/<hash>/`, kept between runs |
| remote | `gitsocial-serve`, in the environment of the serve process; no git config is written |
| code branches | the default branch and the checked-out branch, each when its tip is not that of the bucket, and the head of an open pull request when it has a commit that no branch of the bucket has (`TestServe_sendsTheCheckedOutBranch`, `TestServe_noRemote`, `TestServe_branchWithTheNameOfATag`, `TestServeBranches_nameThatStartsWithHeads`) |
| no code branch | a detached head and a checked-out `gitmsg/*` branch (`TestServe_checkedOutExtensionBranchIsNoCodeBranch`) |
| push | forced: a tag, a state ref, a `gitmsg/*` branch, the default branch and the checked-out branch replace those of the bucket, also after an amend, a reset or a fast-forward, and no merge is written to the workspace (`TestServe_RewrittenBranchReplacesBucket`, `TestServe_defaultBranchFollowsAFastForward`) |
| git hooks | not run: `core.hooksPath` is the null device in the environment of the serve process |
| poll | `git for-each-ref refs/heads refs/tags refs/gitmsg`, the count of the fetches and the name of the checked-out branch every 2 s; one push at a time, a fetch that moves a ref can give two pushes, and a detach with no ref change gives none (`TestServe_fetchMovesTheSnapshot`, `TestServe_checkoutSendsTheNewBranch`, `TestServeSnapshot_detachKeepsTheBranch`) |
| fetch | on start and every `fetch.auto.interval` seconds (default 300, at least 60); a failed fetch prints one line, `gitsocial: fetch: <message>: <cause>`, with no user information of a URL (`TestServeFetchLine_withoutUserInformation`), and the loop goes on; no desktop message, the open tab notifies; `--fetch=false` turns it off |
| tracking refs | `refs/remotes/gitsocial-serve/*` and `refs/gitsocial/tracking/gitsocial-serve/*`, deleted on exit and written again from the bucket at the next start |
| pictures | the avatar store of the `origin` URL, which `gitsocial import avatars` fills ([import](#import)) |

The bucket address is `s3://<host>/gitsocial/<name>`, with the name of the directory of the workspace as `<name>`. A name that the address cannot hold, with a `#`, a `?`, a `%` or a control character, stops `serve` before it starts with `error: the directory name "<name>" cannot be a bucket prefix: rename the directory` and exit code 1; a name with a space is served at its escaped address (`TestServe_refusesADirectoryNameThatIsNoPrefix`, `TestServe_directoryNameWithASpace`). The serving line shows the name with no escape.

Known limits:
- A branch that was sent stays in the bucket at its last tip after a checkout of another branch or a local delete. To remove it, delete the bucket root; the next start builds it again (`TestServe_RebuildAfterDelete`).
- When the default branch is not `main` or `master` and `refs/remotes/origin/HEAD` is absent, `serve` does not know the default branch, and the home page shows the first branch that was sent. Run `git remote set-head origin -a`, then delete the bucket root.
- With a detached head, a push stops with an error when the workspace has a `gitmsg/*` branch, and the last build stays served (`TestServe_PushFailureKeepsServing`).
- Two `serve` processes in two work trees of one repository share the tracking refs, so a branch can be sent one time more or one push later.
- The head of an open pull request that is reset to an older commit is not sent while it is not checked out.
- In a repository with more than 4,000 commits, a new commit on a branch that is not the default can write each sealed part of the code index again; the cost is not measured.
- When the bucket holds an old branch `a`, a checked-out branch `a/b` is sent again on each push, with an error line of git, because git cannot keep the tracking refs of the two. Delete the bucket root.
- A directory name that ends with a space gives no site at the served address, because the root of the workspace is read with no space at its end.
- When no credentials are stored for the loopback host, `serve` sets `GITSOCIAL_S3_ACCESS_KEY` and `GITSOCIAL_S3_SECRET_KEY` to local keys in the environment of the process, because they have priority over the file ([credentials](S3.md#credentials)). In a `serve` process, a request to another S3 endpoint, such as the fetch of a followed repository on a bucket, is then signed with the local keys and can be refused.

### gitsocial mirror

Mirrors a forge-hosted project into a bucket: fetch from the forge, import issues, pull requests, releases and discussions, then push data and code, and rebuild the site. Run it again, or from cron, to refresh the mirror; a run that stops before it completes continues at the next run.

```
gitsocial mirror <forge-url> <s3-url> --url <public-url>   # cold start: clone, import, push
gitsocial mirror <s3-url>                                  # in a workspace: attach the bucket, import, push
gitsocial mirror                                           # refresh
gitsocial mirror --dry-run <forge-url> <s3-url>            # the provider checklist and the plan
```

- The forge URL stays `origin`, and the bucket is a second remote. All upstream branches are mirrored, unless you give `--default-branch-only`.
- `--url` sets `site.url` and turns the HTML pages on. `-n` sets the maximum number of items for each type on import. `-y` skips all prompts, and missing credentials then cause an error that names the `gitsocial config credentials set` command.
- Do these steps in the dashboard of the provider: create the bucket, allow public reads and attach a domain.
- Each push asks the forge and the domain sources for the signature records of the site; `--no-check` sends no such request.
- With `--json`, `--dry-run` prints the plan as one document, without the checklist of the provider. A run prints one summary; when the push or the import fails, the summary has the error in `error`, with exit code 1.

### gitsocial clone

`git clone` with `s3://` support: it normalizes provider URLs and writes the helper alias to the local config of the clone, so plain git works in the clone. With `--json`, it prints the directory of the clone in `directory`.

```
gitsocial clone <url> [directory]
```

### gitsocial remote

```
gitsocial remote add [name] <url> [--push <s3-url>] [--default] [--site]    # --push sets a second URL to push to; --default adds it to gitsocial.pushRemote; --site sets site.publish
gitsocial remote default [name...]                        # set the default push remotes, or print the current resolution
gitsocial remote put <key> <file> [--remote <name>]       # upload one file to the bucket root, e.g. an installer
```

`add` normalizes an s3 URL; the accepted forms are in [S3.md](S3.md#push). Any other URL is added as an ordinary git remote. With `--json`, `add` prints one document, with the push URL in `push` for `--push`, the default push remotes in `default` for `--default` and `site` for `--site`.

### gitsocial config

Core configuration in `refs/gitmsg/core/config`, the site keys, and the credential store.

```
gitsocial config get <key> | set <key> <value> | list
gitsocial config site get <key> | set <key> <value> | list [--remote <name>]   # see STATIC-SITE.md
gitsocial config credentials set <host>          # see S3.md
```

`list` and each `<extension> config list` print the keys in sorted order, also with `--json`. `set` refuses a key that holds an object or a list, such as `site`: set the site keys with `config site set`. `site` and the `boards` key of `pm config set` hold an object or a list by their definition, so a text value is refused also when no value is stored; the board config has no command yet.

A config ref is a chain of commits. When the ref file holds no commit hash, git cannot read the tip, or the tip holds no JSON object, each command that writes the config refuses with an error and writes nothing, and each command that only reads it uses the defaults and prints a warn line. The social config holds the branch of the posts, so a post, a comment, a repost, a quote, an edit, a retraction and an import of posts also refuse over a social config that cannot be read. The review config can turn on `require-review`, so `review pr merge` refuses over a review config that cannot be read.

To repair a tip that holds no JSON object, write the last good config as a new commit on top of the tip, then push. A fetch keeps a local config that is ahead of the remote, so the repair stays in this clone and reaches each other clone. A move of the ref back to its parent does not stay: when the remote has the damaged tip, the next fetch takes that tip again.

```bash
ref=refs/gitmsg/<ext>/config
good=$(git log -1 --format=%B "$ref^")    # the last good config; read an older commit when the parent is also damaged
git update-ref "$ref" "$(git commit-tree "$(git hash-object -t tree /dev/null)" -p "$ref" -m "$good")"
gitsocial push
```

When the ref file holds no commit hash, git cannot move or delete the ref: remove the file (`rm "$(git rev-parse --git-path refs/gitmsg/<ext>/config)"`), then `gitsocial fetch` gets the config of the remote again. The same repairs apply to the settings in the personal repository, with `git -C ~/.config/gitsocial/personal` and `gitsocial personal sync`.

### gitsocial settings

User settings, stored in the personal bare repository and synced between machines with `gitsocial personal sync`. Keys are in [SETTINGS.md](SETTINGS.md).

```
gitsocial settings get <key> | set <key> <value> | list
```

`list` prints each key, its value, and the key's description on the line below:

```
fetch.parallel = 4
  Concurrent fetch workers.
fetch.timeout = 30
  Per-repo fetch timeout in seconds.
fetch.workspace_mode = (per-repo)
```

`--json` adds a `description` field, left out for a key the registry does not carry.

### gitsocial personal

The personal bare repository that holds settings and personal-tier memos. See [SETTINGS.md](SETTINGS.md#cross-machine-sync).

```
gitsocial personal init [--remote <url>]
gitsocial personal sync [--push-only | --fetch-only]
gitsocial personal status
```

### gitsocial fork

Registers other repositories as forks of this one. Issues and pull requests of a fork appear here, and when you change one, GitSocial adopts it into this repository. An edit to an item of a different repository stays a proposal until its owner accepts it with [`gitsocial proposal accept`](#gitsocial-proposal).

```
gitsocial fork add <url>
gitsocial fork remove <url>
gitsocial fork list
gitsocial fork create <upstream-url> [directory] [--to <fork-url>]   # fork the upstream on a forge or a bucket, clone it, wire origin and upstream
```

Forks are for two-way collaboration on the same items. Lists (`gitsocial social list`) are for one-way following. A repository can be both.

### gitsocial explore

```
gitsocial explore [--list <name>] [--limit <n>]   # cached repositories, or the repositories of a list by its name or its ID
```

### gitsocial related

```
gitsocial related <repository>         # repositories sharing lists or authors with it
```

### gitsocial log

Activity log of this repository, or of the timeline with `--scope timeline`. `--scope repository:` takes `my`, `workspace` or the URL of this repository. A list or another repository is exit code 1 (use `gitsocial search`), and another scope is exit code 2. The limit counts the entries that pass the filters.

```
gitsocial log [--type post,comment] [--after <date>] [--author <email>] [--limit <n>]
```

`--type` takes a comma-separated list of post, comment, repost, quote, list-create, list-delete, config and metadata. Another type is exit code 2.

### gitsocial search

Search across every extension, with per-type filters and grouping.

```
gitsocial search "query"
gitsocial search --type pr --state open --json
gitsocial search --type issue --labels bug --assignee dev@example.com
gitsocial search --type pr --group-by state --count-only
```

- `--type` takes post, comment, repost, quote, pr, issue, milestone, sprint, release, feedback or memo, in each case, and also pull-request, pullrequest and review. Another value is exit code 2. An inline prefix in the query sets the same filters; the flag has priority.
- `--scope` takes `timeline`, the default, `list:<name>`, with the name or the ID of a list, or `repository:<url>`. Another value is exit code 2, and a list that the workspace does not have is exit code 1 with `list '<name>' not found`. `--sort` takes `score`, the default, or `date`.
- The timeline is the workspace, its registered forks and the members of its lists. A repository and a list replace it, and together they are an intersection: `--scope list:team --repo <url>` finds the items of `<url>` when `<url>` is a member of `team`. Of two filters of one kind, the first of `--tier`, `--repo`, `--scope` and the inline prefix wins, so `search "hello list:team" --scope list:other` searches `other`.
- `my` and `workspace` name this repository in `--repo`, `repository:` and `repo:`, so a repository whose address normalizes to `my` or `workspace` cannot be named by that text. A `--repo` or a `--scope repository:` that names no repository is exit code 2, and an inline `repo:` or `list:` that names no repository or list gives no result.
- `--state` takes open, closed, merged, canceled, planned, active, completed or all.
- `--group-by` takes state, author, type, extension, repo, label, assignee, reviewer, milestone or base. `--top` sets the maximum number of items for each group, and `--count-only` prints only the counts. A group by state puts both spellings of the canceled state in the group `canceled`, and each result keeps the state that it stores.
- `--assignee`, `--milestone` and `--sprint` imply `--type issue`. `--reviewer`, `--draft` and `--base` imply `--type pr`. `--prerelease` and `--tag` imply `--type release`.
- `--tier` needs `--type memo` and takes session, personal, project or inherited; the external tier is in `memo list --tier external`. Its repositories replace the scope, and it does not go with `--repo`.
- With `--json`, a result that is an adopted copy, with an `adopts` field and the reference section of its original, has the keys `adopts`, the reference of the original, and `adopter`, the git author of the copy; the keys are absent for each other result.

Inline prefixes, in the order the parser reads them:

| Prefix | Filters by |
|---|---|
| `author:<email>` | author name or email: the value is the start of a word of the name or the email, with no case, and a Latin letter with one mark matches the letter with none, so `al` finds `alice@forge.example` and `lice` finds nothing; `--author` takes words that each match so |
| `repo:<url>` | repository URL |
| `repository:<url>` | repository URL, the long form of `repo:` |
| `type:<type>` | item type, the values `--type` takes |
| `hash:<prefix>` | commit hash prefix |
| `commit:<prefix>` | commit hash prefix, the long form of `hash:` |
| `list:<name>` | a list of the workspace, by its name or ID |
| `after:<YYYY-MM-DD>` | items from the start of the date, UTC |
| `before:<YYYY-MM-DD>` | items up to the start of the date, UTC |
| `assignee:<email>` | assignee email, or a part of it; implies `type:issue` |
| `reviewer:<email>` | reviewer email, or a part of it; implies `type:pr` |
| `label:<name>` | a label, without case; a comma-separated list matches any |
| `labels:<name>` | the same as `label:`, the name of the flag |

A token with any other prefix is text, not a filter: `state:open` searches for "state:open", and `@ada` for "@ada". A prefix is a filter only in lower case, so `Type:issue` is text. An `after:` or `before:` date that does not parse gives no bound and is not text. Any space character ends a value.

### gitsocial show

```
gitsocial show <ref>          # any item; the extension is detected
```

`show` prints an item as the `show` command of its type does, as text and with `--json`: a milestone as `pm milestone show`, a sprint as `pm sprint show`, with their linked issues (`TestShow_milestoneAndSprintAsTheirType`).

### gitsocial history

```
gitsocial history <ref>       # the edit history of any message
```

`<ref>` names an item as for `show`: a hash, a prefix, `#commit:<hash>` or a reference with a repository ([Refs and keys](ARCHITECTURE.md#refs-and-keys)).

Each version of the item has the number and the label of the TUI history: the first version is 1, and the label is `current`, `original` or `v<n>`. An edit of another repository is a proposal: its line starts with `Proposal`, has no number and shows the reference with its repository. With `--json`, `Number` and `Label` give the number and the label of each row, a proposal has no `Number` and the label `proposal`, `IsProposal` marks a proposal and `RepoURL` names the repository of each row. For a pull request, the numbers are those of `review pr show --versions`, which `review pr diff --from` and `--to` take, and `history` prints no line on stderr ([REVIEW.md](REVIEW.md#versions)).

### gitsocial proposal

```
gitsocial proposal accept <ref>    # write an edit of this repository with the changes of the proposal
gitsocial proposal decline <ref>   # write a decline ref; no item changes
```

`<ref>` is the reference of the proposal with its repository, as the `Proposal` line of `gitsocial history <item>` shows it, such as `https://github.com/alice/fork#commit:def456789abc@gitmsg/pm`. The commands call the accept and the decline of the TUI history ([Schema](ARCHITECTURE.md#schema)). A proposal of a registered fork is in `history` after `gitsocial fetch`; a reference that the cache does not hold gives `ref is not an edit of any canonical` from `accept` and `ref is not a cross-repo proposal` from `decline`.

- A success prints `✓ Proposal accepted: <item>` or `✓ Proposal declined: <item>`, with the reference of the item. With `--json`, it prints the outcome: `Ext`, `CanonicalRef`, and for an accept `MirrorRepoURL`, `MirrorHash` and `MirrorBranch` of the new edit.
- An error is the text of the library. `INVALID_ARGUMENT` is exit code 2, such as `issue subject cannot be empty` for a proposal with an empty subject. Each other code is exit code 1, such as `this proposal has already been accepted`, `ref is not a cross-repo proposal` of `decline` for the reference of an item, and `proposal ref must be <url>#commit:<hash> with 12 or more lowercase hex characters in the hash` for a hash with no repository and for a hash that has under 12 characters or a character that is not lowercase hex.
- A declined proposal can still be accepted. An accepted proposal cannot be declined.
- `history` shows no state of a proposal, so its `Proposal` line is the same after an accept or a decline; a second accept gives `this proposal has already been accepted`.

### gitsocial notifications

```
gitsocial notifications [--all] [--type mention,follow] [--limit <n>]
gitsocial notifications count
gitsocial notifications read <id> | read-all
gitsocial notifications unread <id> | unread-all
gitsocial notifications level [<repository>] [all|default|off]
```

A [level](NOTIFICATIONS.md#levels) of a repository changes the notifications that you get from it.

### gitsocial id

Signature verification and identity resolution. The trust model is in [IDENTITY.md](IDENTITY.md).

```
gitsocial id verify <commit>
gitsocial id resolve <email>
gitsocial id entry
```

`id entry` prints the domain file of the author email with the SSH key of the git config, and the address to publish it at on stderr ([IDENTITY.md](IDENTITY.md#your-own-domain)).

`<commit>` is a hash or another revision name, such as `HEAD` or a branch. A GPG signature from a key that is not in your keyring gets the key block of its key id from the forge of the repository, in the order of the [lookup](IDENTITY.md#sources). When the forge gives no block with the key, the error is `the key <key id> is not in the keyring, and the forge gave no key`. When the command finds the key, it stores it, so the TUI shows the badge of the commit. A commit that the key of a forge signed, such as a merge on the web of GitHub, prints `Signed by github.com`, because the key is the key of the forge and not a key of the author, and sends no request of a binding: no commits API request and no domain file. A commit whose key git read from the keyring, a key of 16 characters, prints `Unverified`.

The domain source is on by default. To turn it off, run `gitsocial settings set identity.dns_verification false`. When it is on and no forge attests the commit, `id verify` asks the domain file of the author email at once, also within 24 hours of the last request, and prints `Verified: signed by <email> with a key from <host>` when the file has the key, with the domain of the email as the host; for a commit that a forge attests, the host is the forge. A host that gives no answer prints `Unverified: no answer from <host>` with exit code 1, unless the pair already has a domain binding. When it is off and no forge attests the commit, `id verify` prints `Unverified` with exit code 0 and, on stderr, that the domain source is off with the command that turns it on. `id resolve` asks the domain file each time, also when the domain source is off.

### gitsocial tui

```
gitsocial tui
```

Keys are in [TUI-KEYS.md](TUI-KEYS.md).

### gitsocial docs

```
gitsocial docs keybindings [--json]
```

`docs keybindings` prints the bindings of each view that the TUI registers, the text of [TUI-KEYS.md](TUI-KEYS.md) (`TestKeyDoc_eachViewOfTheApp`, `TestGeneratedKeysDocIsCurrent`).

## Import

`gitsocial import` copies issues, milestones, releases, pull requests and discussions from a forge into the extensions. The origin remote is the default source. Re-running skips what is already imported.

```
gitsocial import [url]              # everything: pm, release, review, social, in that order
gitsocial import pm [url]           # milestones, issues and their comments
gitsocial import release [url]      # releases and artifact metadata
gitsocial import review [url]       # fork registrations, pull requests and their comments
gitsocial import social [url]       # discussions and their comments
gitsocial import avatars [url]      # author pictures from GitHub into the avatar store and the s3 remote
gitsocial import pm --state open --limit 100 --dry-run
```

- URLs: `https://github.com/org/repo`, `git@github.com:org/repo.git` or `github.com/org/repo`.
- GitHub imports through the `gh` CLI, GitLab through its REST API. Discussions come from GitHub only. Other hosts are detected but not imported.
- `--host` forces the host type, `--api-url` overrides the instance the URL names, and `--token` gives the token of the import. GitHub gets it as `GH_TOKEN` of each `gh` process, in place of the login of `gh`.
- GitLab reads `GITLAB_TOKEN`, then `GITLAB_PRIVATE_TOKEN`, when `--token` is not given.
- `--update` applies the changes on the forge to the items that are already imported. `--labels auto|raw|skip` controls label mapping. `--email-map <file>` maps usernames to emails. `--skip-bots` is on by default.
- A GitHub user with no public email gets `<login>@users.noreply.github.com`. A GitLab user gets the public email, else the commit email, else the email that the API gives, else `<username>@users.noreply.<host>`. `--email-map` has priority over each.
- An imported pull request takes `base-tip` and `head-tip` from the forge's commit ids, and from local branches only when the forge gives none. `--update` records the new tips of a pull request whose ids changed, also when nothing else changed. The `base-tip` of GitHub is the `baseRefOid` of the pull request, and that of GitLab is the `base_sha` of the `diff_refs` of the merge request.
- An imported GitHub sub-issue keeps its parent issue, and GitSocial derives `root` from it.
- An imported release has its checksum asset in `checksums`, its SBOM asset in `sbom`, and each other asset name in `artifacts`.
- A release from GitLab has an `artifact-url` only when each asset link is in one directory and ends in the name of the link; else its asset names have no download link.
- The mapping file `~/.cache/gitsocial/imports/<url-slug>.json` maps platform ids to commit hashes; `--map-file` overrides it. A run drops each entry whose commit is not on its branch in the workspace and imports its item again, with the note `Dropped <n> entries of the mapping whose commit is not in the workspace`, so a new workspace of the same forge repository gets each item.
- `import avatars` writes each picture to the avatar store `~/.cache/gitsocial/imports/<url-slug>.avatars/`, then to the push remote, or to `--remote <name>`, and records each hit and miss in `~/.cache/gitsocial/imports/<url-slug>.avatars.json`. With no s3 remote it fills only the store, and the next push of a workspace whose `origin` is that URL publishes it. An author whose picture is in the store or the bucket is not looked up again. A miss is not looked up again for 30 days; delete the file to retry every miss. A timeout or a server error is not recorded, so the next run tries that author again. At the GitHub rate limit the run stops and prints how many authors remain, and the next run continues. `--set-email <email> --set-file <file>` stores and uploads one local picture; it calls no forge, so the repository can be on any host. The [static site](STATIC-SITE.md#artifacts) shows each picture in the avatar of its author.

## Scripting

```bash
gitsocial pm issue list --labels kind/wontfix --json | jq -r '.[].ID' | xargs -I {} gitsocial pm issue close {}
gitsocial review pr list --json | jq -e 'length > 0' >/dev/null && echo "PRs pending review"
echo "Hello world" | gitsocial social post -          # stdin as the body
cat CHANGELOG.md | gitsocial release create -
gitsocial release artifacts latest --json | jq -e '.Current == .Latest' >/dev/null || gitsocial release artifacts latest --update
```

The first line reads the key `ID` of each issue of `pm issue list --json`, and `pm issue close` takes its value (`TestScriptingExample_readsAKeyOfTheIssueList`).

`release artifacts latest` shows the version in `artifacts/latest.txt` of the s3 push remote and the version of the release records, and `--update` writes the version of the records to the file. After a retraction of the latest release, run `gitsocial release artifacts latest --update` ([RELEASE.md](RELEASE.md#artifacts)).

## Reference Format

References follow [GITMSG.md §1.3](../specs/GITMSG.md#13-reference-sections):

- `#commit:abc123456789@main` - a commit; a bare hash and a hash prefix (`abc123`) also work. With no repository, a hash of 12 characters names the item of the workspace first, then of a registered fork, then of a followed repository; a shorter prefix must name one item in all repositories ([ARCHITECTURE.md](ARCHITECTURE.md#refs-and-keys))
- `#branch:main`, `#tag:v1.0.0`
- `#file:src/auth.go@main`, `#file:src/auth.go@main:L42`, `#file:src/auth.go@main:L42-50`, `#file:src/auth.go@main:v1.0.0`
- `https://github.com/user/repo#commit:abc123456789@main` - a reference in another repository
- `upstream:main` - in `--base` and `--head` of `review pr create` and `review pr edit`, the branch `main` of the git remote `upstream`: the identity of the URL of the remote, or `#branch:main` for `origin`. The identity has no user information for a `scheme://` URL other than `ssh://`, `git+ssh://` and `ssh+git://`, so a token does not get into a commit; a URL of these three schemes and the scp form `alice@host:path` keep the user name, and only the scp form `git@host:path` becomes `https://host/path`, as the identity of a workspace with that origin does. A value with a `#` is a full reference ([REVIEW.md](REVIEW.md#pull-requests)).

## Exit Codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | General error |
| 2 | Invalid arguments |
| 5 | Not a git repository |

A command that needs a repository or the items is exit code 5 in another directory, also when a required flag is missing or the value of a flag is not valid. A command that needs nothing, such as a list or a memo command, checks the values of its flags first, so a value that is not valid is exit code 2 also outside a repository.

An unknown flag, a wrong count of arguments and an unknown command print `Error: <text>` and the usage of the command, with exit code 2. Each other error is one line, `error: <text>` on stderr, or `{"error": "<text>"}` on stdout with `--json`, and no usage. With `--json`, an error of cobra is `{"error": "<text>"}` on stdout, and the usage is on stderr. `--json` with `--help`, `--version`, a command group with no subcommand, or an unknown subcommand of a group prints the help text. A command that takes no argument refuses a word after it with exit code 2.

With `--json`, stdout holds one JSON document. It is `{"error": "<text>"}` only when the command did nothing that stays; else it is the result of the command. An exit code that is not 0 gives its reason: in the `{"error"}` document, in an error key of the result, such as `Errors` of `fetch`, in an entry of `doctor` with the status `error`, or in a `gitsocial:` line on stderr. When a step fails after other steps are done, each done step is one `gitsocial:` line on stderr before the `{"error"}` document, as in `remote add --default --site`. A warning or a hint that the text output prints is a `gitsocial:` line on stderr also with `--json`; a warning that the text output prints on stderr is the same line in both outputs.

The library refuses a value of the call with the code `INVALID_ARGUMENT` when the form of the value alone is wrong, before it reads an item or runs git: a quote in a label of a new memo, an empty comment or quote, a list ID with a character that is not valid, an `expires/` label whose value is no date, a feedback comment with no location, or a `--from` or `--to` of `review pr diff` that is neither a version number nor a hash prefix of 7 or more characters ([REVIEW.md](REVIEW.md#versions)). This is exit code 2 in each extension. A reference with a form that is not valid keeps `INVALID_REF`. A refusal that reads the stored state, the owner or a git remote keeps its own code, such as `MERGE_INCOMPLETE` for `review pr edit` of a merged pull request with no `merge-base`, and `INVALID_VERSION`, exit code 1, for a version number of `review pr diff` above the count of the versions. Each other library error is exit code 1. Known limit: some older `INVALID_ARGUMENT` refusals come after a read, such as a quote in the label of a comment, an address with a `#` in `social list add` and `memo promote` to a tier that is not more durable, so a missing item or list gives its own code first.

A flag with a set of values, such as `--state`, `--strategy` or `--tier`, refuses another value with exit code 2 and `invalid --<flag> "<value>": use <set>`, before the command reads or writes an item. Each state filter takes `all`, and a flag that takes `canceled` also takes `cancelled` and writes or finds `canceled`. An empty value, such as `--state ""`, is the flag not given; only the `--state` of an edit refuses it, because an edit cannot clear a state. A date flag takes `YYYY-MM-DD` and refuses another value with exit code 2 and `invalid --<flag> "<value>": use YYYY-MM-DD`.

| Rule | Test |
|---|---|
| A library `INVALID_ARGUMENT` is exit code 2 with its text in `social`, `pm`, `review`, `memo` and `release`, also for a list ID, an empty comment or quote, an `expires/` label and a feedback field that are not valid, and a library `NOT_FOUND` is exit code 1 | `TestCLI_exitCodeOfARefusal` |
| A `--parent` of `pm issue create` and `pm issue edit` that names no issue or the issue itself, or that makes a cycle in the stored hierarchy, is exit code 1 with its text, or the JSON error with `--json` | `TestCLI_parentThatNamesNoIssue` |
| A `--subject` or a `--title` that is empty or has only space characters in `pm issue edit`, `pm milestone edit`, `pm sprint edit`, `review pr edit` and `memo edit` is exit code 2 with the text of the create of the item, such as `issue subject cannot be empty`, or the JSON error with `--json`, and writes nothing | `TestCLI_editRefusesAnEmptySubject` |
| An error of a list that cannot be read or deleted has its step one time, `enumerate lists: `, `read list: ` or `delete list: `, then the cause | `TestListReads_errorTextHasItsPrefixOnce`, `TestDeleteList_errorTextHasItsPrefixOnce`, `TestCLI_listReadErrorHasItsPrefixOnce` |
| `review pr edit` of a merged pull request whose message has no `merge-base` is exit code 1 with `cannot record state=merged without merge-base` | `TestCLI_prEditOfAMergeWithNoRecord` |
| An error code that a reader decides on is a constant, and each writer and reader names it: `result.InvalidArgument`, `social.CodeRepositoryExists`, `social.CodeRepositoryNotFound` and `pm.CodeInvalidParent`; no compare of a code names a literal, the library has no `INVALID_ARGS`, `INVALID_LIST_ID`, `EMPTY_CONTENT`, `INVALID_LABELS` or `VALIDATION_ERROR`, and the TUI tests no text of an error; a new code for a refused argument passes the gate | `TestLibrary_readCodesAreConstants` |
| A value outside the set of a flag is exit code 2 with one error line that names the flag and the set, or the JSON error with `--json`, writes nothing, and the help of the flag names the same set | `TestCLI_enumFlagValues` |
| Each value of the set of a flag, and `all` of each state filter, passes | `TestCLI_enumFlagGoodValues` |
| Each string flag whose help names a set has a row in the test of the set | `TestCLI_enumFlagRowsCoverEachSetFlag` |
| An empty value of a flag is the flag not given, and an empty `--state` of an edit is exit code 2 | `TestCLI_enumFlagEmptyValue`, `TestCLI_enumFlagValues` |
| `cancelled` is `canceled` in each flag that takes `canceled`: an edit writes `canceled`, and a filter finds what `canceled` finds | `TestCLI_cancelledSpelling` |
| A date flag takes `YYYY-MM-DD`, and another value is exit code 2 with one error line and writes nothing | `TestCLI_dateFlagValues` |
| `fetch --list` and `social fetch --list` read the list by `listOfText`, as `explore` and `social timeline` do: by its ID or its name, and a list that the workspace does not have is exit code 1 with `list '<text>' not found`, or the JSON error with `--json`, and fetches nothing | `TestFetch_unknownList`, `TestListOfText_unknownList` |
| An error of `clone`, `fork create`, `import`, `import avatars`, `mirror` and the remote helper is exit code 1 with one error line and no usage, or the JSON error with `--json` | `TestCLI_runErrorHasNoUsage` |
| An unknown flag, a wrong count of arguments and an unknown command are exit code 2 with the usage, and with `--json` the JSON error on stdout; `--help` is exit code 0 | `TestCLI_errorOfCobra`, `TestJSONArgument`, `TestCLI_inProcessFailure_exitCodes` |
| Each runnable command names the count of its arguments, so a word after a command that takes none is exit code 2 | `TestCommandTree_eachRunnableCommandHasArgs`, `TestCLI_errorOfCobra` |
| Each return of a `RunE` or a `PreRunE` is nil or an exit error, through the functions that it calls | `TestLibrary_runEReturnsAnExitError` |
| A failed library result is one error line with its text, or the JSON error with `--json`, and the exit code of its code, in `social`, `fetch`, `explore`, `related` and `log` also; `failResult` prints it | `TestCLI_failedResultOfEachCommand`, `TestLibrary_oneFailedResultPrinter` |
| An error of the root hook, such as a cache directory that does not open, is exit code 1 with one error line, or the JSON error with `--json` | `TestCLI_rootHookError` |
| With `--json`, each command prints one JSON document on stdout and nothing else. Each runnable command has a success row, with exit code 0 and no `{"error"}`, or a reason in the list of commands with no success row: `tui`, `serve`, `mirror`, the `import` commands, `id resolve`, `id verify`, `remote put`, `release artifacts push`, `release artifacts latest`, `pm issue adopt`, `review pr adopt`, `proposal accept`, `proposal decline` and the hidden commands. Each runnable command also runs with an unknown flag and with filler arguments | `TestCommandTree_oneJSONDocument`, `TestPRMerge_oneJSONDocument` |
| `id verify` is exit code 1 when its result has an error, with `Unverified:` and the error, or the `error` key with `--json`: a commit that git cannot read, a commit with no good signature (`commit <hash> has no good signature`, also for an unsigned commit and a copied signature block), and a signed commit with no author email, and a GPG commit of a repository with a forge adapter whose key is in no keyring and no block of the forge (`commit <hash>: the key <key id> is not in the keyring, and the forge gave no key`). A signed commit with no binding is the result `Unverified` with exit code 0 | `TestIDVerify_errorKeyHasExitCode1`, `TestIDVerify_copiedSignature`, `TestIDVerify_bindingErrorHasExitCode1`, `TestIDVerify_forgeKey` |
| `id verify` of a GPG commit whose key is in no keyring gets the key from the key block of the forge, with no waiting row, then the binding | `TestIDVerify_forgeKey` |
| `id verify` stores the key that it finds on each row of the commit, also on a row with no key, and the commit then has its badge | `TestIDVerify_storesTheSignerKey` |
| `id verify` with the domain source on asks the domain file of the author email when no forge attests the commit: a file with the key is `Verified: signed by <email> with a key from <host>`, and a host with no answer and no domain binding is `Unverified: no answer from <host>` with exit code 1 | `TestIDVerify_domainSource`, `TestVerifyNow_domain` |
| `id verify` with the domain source off sends no domain request, prints `Unverified` with exit code 0, and names the setting on stderr, with `--json` also | `TestIDVerify_domainSourceOff` |
| `id verify` takes a revision name, such as `HEAD`, a branch or a short hash, and reads the commit that it names | `TestIDVerify_revisionName` |
| `id verify` of a commit whose key has a `forge_signed` row prints `Signed by <host>` with exit code 0, and with `--json` `"verified": false` and `"signed_by": "<host>"` with the signer key, its format and the author email; it sends no request of a binding, no commits API request and no domain file, and writes no row of a person | `TestIDVerify_forgeSigned` |
| With `--json`, a failed step gives its reason: a push to a remote that refuses it on stderr, a done step of `remote add` before the error, and the plan of `mirror --dry-run` as one document | `TestPush_failedRemoteReason`, `TestRemoteAdd_doneStepsBeforeTheError`, `TestMirror_dryRunJSON` |
| With `--json`, a warning of the text output is a `gitsocial:` line on stderr: the unpushed head of `pr create` and `--full` of `fork create` | `TestCLI_warningsWithJSON` |
| Each row of `pr list` and each feedback line of `pr show` and `feedback edit` starts with the reference of its item ([REVIEW.md](REVIEW.md#pull-requests)) | `TestPRList_printsTheReference` |

Known limit: an unknown word after a command group, such as `gitsocial pm bogus`, prints the help of the group with exit code 0.

Known limit: the `error` key of the `mirror --json` summary after a failed push or import is not proved by a run, because a test has no forge and no bucket.

Known limit: `serve --json` prints the line `serving <url>` on stdout as text.

Known limit: `notifications --type` and an inline filter have no check of their value, so `notifications --type bogus`, `type:bogus` in a search query and `pm issue list -f state:opne` give an empty list with exit code 0.

Known limit: `pm issue list --filter` has its own grammar (`pm.ParseQuery`), with a minus, label scopes and relative due words; the search has `resolve.ParseSearch`. The assignee filter is `assignees:` in the first and `assignee:` in the second.

## Environment Variables

| Variable | Purpose |
|---|---|
| `XDG_CONFIG_HOME` | config root, default `~/.config`; gitsocial uses `<root>/gitsocial` |
| `GITSOCIAL_PERSONAL_REPO` | path of the personal bare repository, default `~/.config/gitsocial/personal` |
| `GITSOCIAL_EDITOR` | editor for messages; if it is not set, gitsocial uses `$EDITOR`, `$VISUAL`, then `vi` |
| `GM_PAGER` | pager for output; if it is not set, gitsocial uses `$PAGER` |
| `GITSOCIAL_PPROF` | `cpu`, `mem` or `trace`: write a profile to `/tmp/gitsocial-cpu.pprof`, `/tmp/gitsocial-mem.pprof` or `/tmp/gitsocial.trace` on exit |
| `TERM_PROGRAM` | read by the TUI; `Apple_Terminal` widens the layout margin |
| S3 credentials, endpoints and tuning | see [S3.md](S3.md#environment-variables) |
