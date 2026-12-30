# Memo Extension

Memos are notes stored as commits on the `gitmsg/memo` branch, with the core protocol only ([GITMSG.md](../specs/GITMSG.md)); each memo is at one of five tiers and has labels.

[Tiers](#tiers) · [Initialize](#initialize) · [Write and promote](#write-and-promote) · [Sessions](#sessions) · [Inherit](#inherit) · [Labels](#labels) · [Workflows](#workflows) · [Reference](#reference) · [Rules](#rules)

## Tiers

| Order | Tier | Repository | Remote | In `memo list` by default |
|---|---|---|---|---|
| 1 | session | `memo/session/<id>/` of the cache directory, default `~/.cache/gitsocial/memo/session/<id>/` | its own remote, when one is set | the current session only |
| 2 | personal | `~/.config/gitsocial/personal/`, shared with settings | the personal remote | yes |
| 3 | project | the workspace, `refs/gitmsg/memo` | the project remote | yes |
| 4 | inherited | followed repositories declared with `memo inherit add` | none | yes |
| 5 | external | other followed repositories with a memo branch | none | no; `--include-external` or `--tier external` |

`memo list` reads the tiers in this order, the most local tier first. When two memos contradict, the `priority/` labels decide which memo has priority, not the tier.

## Initialize

```
gitsocial memo project init
gitsocial memo personal init
gitsocial personal init --remote <url>     # once per machine, so personal memos and settings sync
gitsocial personal sync [--push-only | --fetch-only]
```

GitSocial creates a session at its first memo. When two machines write memos between two syncs, the push or the fetch merges them automatically, and the merge commit is not a memo.

## Write and promote

```
gitsocial memo create "Cache writes use ExecLocked" --labels kind/policy,priority/high,topic/cache [--body ...] [--scope session|personal|project]
gitsocial memo edit <ref> [--subject ...] [--body ...] [--labels ...]
gitsocial memo retract <ref>
gitsocial memo promote <ref> --to project|personal
gitsocial memo list | show <ref>
```

- `create` and `edit --subject` refuse a subject that is empty or only space characters with `memo subject cannot be empty` and exit code 2, and write nothing.
- The default tier is the session. Another `--scope`, `--to` or `--tier` is exit code 2 and writes nothing.
- `edit` and `retract` write to the repository of the memo: a session memo is changed in its own session, from any session, and no new session is created.
- `promote` writes a copy of the memo to the tier that `--to` names, as a new commit with no reference to the source. The source stays until you retract it or `gc` deletes its session.
- Project memos travel with `gitsocial push` and `gitsocial fetch`.
- With `commit.gpgsign` on, a project memo, each edit and retraction of it, and a promote to the project tier have a signature, as each other item of the workspace has ([IDENTITY.md](IDENTITY.md#reference)). A session memo and a personal memo have no signature, because they are in a repository of the machine.

## Sessions

```
gitsocial memo session init [<id>]            # create or resume; prints the id
gitsocial memo session list
gitsocial memo session sync <id> [--push-only | --fetch-only]
gitsocial memo session gc <id> | --older-than 30d
gitsocial memo list --include-sessions all|<id>
```

- The id comes from `MEMO_SESSION_ID`. When it is not set, the id is `<YYYYMMDD>-<8 hex>`: the UTC date and a hash of the identity of the workspace, so each command of one workspace on one UTC day writes to one session. An id is one directory name, such as `daily` or `task-auth-bug`: `memo create` and `session init` refuse an id with a `/` with `invalid session id` and exit code 2, and write nothing; the sessions view of the TUI shows the same error. For a branch name, change each `/` to `-`.
- A session stays until `gc` deletes its repository and all its memos that are not promoted.
- The sessions directory is `MEMO_SESSION_DIR`, else `memo/session` of the cache directory of the command (`--cache-dir`, then `GITSOCIAL_CACHE_DIR`), else `~/.cache/gitsocial/memo/session`.
- Known limit: a push of a session whose `gitmsg/memo` ref file is damaged sends nothing and reports success, because git reports a damaged ref as an absent one.
- Known limit: a session that older code made with a `/` in its id is not in `session list`, and `gc --older-than` does not delete it; `memo session gc <id>` deletes it.
- Known limit: the sessions that a command with `--cache-dir` wrote before this rule are in the default directory, and GitSocial does not move them.
- Known limit: a session that older code made with no `MEMO_SESSION_ID` has a random id, so `memo list` reads it only with `--include-sessions all` or its id.
- Known limit: a session that older code made for a workspace whose origin has user information keeps the identity with that user information in `memo.workspace-url` of its repository, so `session list` and `--include-sessions all` in that workspace do not read it.

## Inherit

```
gitsocial memo inherit add <url>
gitsocial memo inherit list
gitsocial memo inherit remove <url>
gitsocial memo list --tier inherited | --tier external | --include-external
```

`inherit add` refuses an address with a `#`, such as `<url>#branch:main`: give the repository address alone, because an inherit follows all branches. `inherit add` records the repository at `refs/gitmsg/memo/inherits/<urlHash>`, the hash of its identity, with the address as typed in the message, with no user information, and adds it, with all branches, to the social list `memo-inherits`, which GitSocial manages. Each fetch then gets its memo branch. `inherit remove` reverses both steps. A push sends the stored URL, so its user information is removed, except for an ssh URL, and the command prints `credentials in the URL are not stored: use a git credential helper`. An add of an inherit that older code stored with user information stores it and its list member again without it, and an add of a live inherit makes its list member live again.

## Labels

Labels are the core `<scope>/<value>` field ([GITMSG.md §1.7](../specs/GITMSG.md#17-labels)).

| Scope | Values |
|---|---|
| `kind/` | `policy`, `guideline`, `fact`, `reference`, `context`, `decision` |
| `priority/` | `low`, `normal`, `high`, `critical` |
| `expires/` | `YYYY-MM-DD`, or full ISO 8601 |
| `topic/`, `area/`, `workflow/`, `compliance/`, `audience/` | free |
| `vocab/<name>` | declares a taxonomy whose terms follow as `<name>/<term>` |

## Workflows

- **Solo.** Write to the session as you work; at the end of the day, run `memo list` and `promote --to project` the memos to keep.
- **Team.** Run `memo create --scope project --labels priority/critical,kind/policy`, then `gitsocial push`. Teammates run `fetch` and `memo list --tier project`. Comment on a memo only when it is on its final tier: a promotion does not move the comments to the new commit.
- **Organization.** Run `memo inherit add https://github.com/org/policies`, `fetch` and `memo list --tier inherited`. An inherited `priority/critical` policy has priority over a local `priority/low` memo.
- **Several machines.** On each machine, run `gitsocial personal init --remote <url>`. Write with `memo create --scope personal`, then run `gitsocial personal sync` on both machines.
- **Agents.** Sessions with different ids are in different repositories.
  1. Set `MEMO_SESSION_ID=task-auth-bug`; a run with the same id continues the session.
  2. Write memos with `memo create`.
  3. Examine them with `memo list --include-sessions task-auth-bug --json`.
  4. Promote the memos to keep.
  5. Run `memo session gc task-auth-bug`, or `gc --older-than 30d` from cron.

## Reference

- Versions follow [GITMSG.md §1.5](../specs/GITMSG.md#15-versioning) and labels [§1.7](../specs/GITMSG.md#17-labels).
- A memo message with no `type` is a memo, and a message of another type on the memo branch is not listed.
- A memo is expired from the day after the date of its `expires/` label, by the UTC date. The first ten characters after the prefix are the date, the prefix is in lower case, and a value that is no date never expires. The TUI and the site mark an expired memo with the same rule.
- `memo list` sorts by tier, then by `priority/` rank, then newest first. It excludes these memos:

  | Excluded | Show them with |
  |---|---|
  | retracted memos | |
  | expired memos | `--include-expired`, or `--expired` for only these |
  | memos of other sessions | `--include-sessions` |
  | memos on the external tier | `--include-external` |
  | stale commits ([ARCHITECTURE.md](ARCHITECTURE.md#cache)) | |

- A comment on a memo you authored, and a `priority/critical` memo on an inherited repository, create [notifications](NOTIFICATIONS.md).
- [`gitsocial search`](CLI.md#gitsocial-search) `--type memo` reads the timeline, so it finds the memos of the project and of followed repositories. A session or a personal memo needs `--tier session`, which reads each session of the workspace, or `--tier personal`. A search also finds expired memos.
- `GITSOCIAL_PERSONAL_REPO` overrides the personal repository, `MEMO_SESSION_DIR` the sessions directory and `MEMO_SESSION_ID` the session, all from the environment only ([SETTINGS.md](SETTINGS.md#environment)).
- In the TUI, `M` opens memos, grouped by tier ([TUI-KEYS.md](TUI-KEYS.md#memo-extension)).

## Rules

These are the rules of the code of this area; each row names its test. [ARCHITECTURE.md](ARCHITECTURE.md) has the rules that all areas share.

| Rule | Test |
|---|---|
| A memo is expired from the day after the date of its `expires/` label: the first ten characters after the prefix, which is in lower case, are a date of the calendar before the UTC date of today; a value that is no date never expires; the CLI and the TUI read the UTC date one time and give it to the SQL filter of `getMemos` and to the TUI badge, and the site gives it the `expired` chip on the UTC date of the build or of the browser | `TestCorpus/expired.json`, `unit_resolve.js`, `TestCacheEqualsResolve_memo`, `TestListMemos_filtersExpired`, `TestMemoToCard_expiredBadge`, `TestParityItemPageMeta`, `unit_parity.js`, `unit_resolve_adapters.js` |
| `CreateMemo` and `EditMemo` refuse a subject that the caller gives and that is empty or only space characters with `INVALID_ARGUMENT` and `memo subject cannot be empty`, and write no commit; an edit that gives no subject writes also for a memo of another writer with an empty subject | `TestMemoWriters_refuseAnEmptySubject` |
| `memo edit` and `memo retract` of a session memo write to the session repository of the memo, from another session and with no session ID, and create no session repository | `TestEditMemo_sessionOfAnotherSession` |
| With no `MEMO_SESSION_ID`, the session ID is the UTC date of the command and a hash of the identity of the workspace, so two `memo create` of one workspace on one UTC day write to one session and `memo list` shows both; another workspace or the next UTC day has another session | `TestResolveSessionID_oneForEachWorkspaceAndDay`, `TestListMemos_twoCreatesInOneSession`, `TestMemoList_twoCreatesInTheSessionOfTheDay` |
| A session id that is no single directory name, such as `feature/y` or `..`, is refused with `INVALID_ARGUMENT` by `memo create` and `session init`, and no file is written | `TestSessionID_refusesAPath`, `TestSessionsView_showsARefusedID` |
| A sync of the personal or a session repository fetches the gitmsg branches that `origin` has and merges them, so a machine with no memo gets the memos of the remote; an empty remote and nothing to push are no error, and a branch that both sides deleted does not come back | `TestPersonalSync_emptyRemote`, `TestPersonalSync_secondMachine`, `TestSessionSync_emptyRemote`, `TestFetchAndMergeBranches_eachSide`, `TestFetchAndMergeBranches_deletedBranch` |
| A project memo, its edit, its retraction and its promote to the project tier have the signature that `gitmsg.SigningOf` gives; a session memo and a personal memo have none, also with `commit.gpgsign` on; a promoted memo with an origin is a write of the user | `TestItems_signedByTheConfig`, `TestItems_neverSigned`, `TestItems_originIsNoImport` |
| The labels of a memo are in the order of its message; the memo writer sorts and removes the duplicates of the labels that it writes, so only a memo of another writer shows an order that is not sorted | `TestMemo_labelsInTheOrderOfTheMessage` |
