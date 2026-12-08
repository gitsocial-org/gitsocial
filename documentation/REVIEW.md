# Review Extension

Pull requests and feedback are commits on the `gitmsg/review` branch ([GITREVIEW.md](../specs/GITREVIEW.md)) of the author's repository. Reviewers get them when they follow or fetch that repository.

[Initialize](#initialize) · [Pull requests](#pull-requests) · [Feedback](#feedback) · [Forks](#forks) · [Flows](#flows) · [Reference](#reference)

## Initialize

```
gitsocial review init
gitsocial review config get|set|list
```

`init` is idempotent. It creates `refs/gitmsg/review/config` and the `gitmsg/review` branch.

## Pull requests

```
gitsocial review pr create "Add dark mode" --base '#branch:main' --head '#branch:dark-mode' \
    [--reviewers bob@example.com,carol@example.com] [--closes <issue-ref>] [--draft] [-l area/ui] \
    [--stack | --depends-on <pr-ref>] [--allow-unpublished-head]
gitsocial review pr list [-s open]
gitsocial review pr show <ref>
gitsocial review pr edit <ref> [--title ...] [--body ...] [--reviewers ...] [--closes ...]
gitsocial review pr update <ref>                       # record the current branch tips as a new version
gitsocial review pr diff <ref> [--from <n> --to <m>]   # range-diff between two versions
gitsocial review pr sync <ref> [--strategy rebase|merge]
gitsocial review pr merge <ref> [--strategy ff|squash|rebase|merge]
gitsocial review pr close <ref>
gitsocial review pr adopt <ref>                        # adopt a registered fork's pull request into this repository
gitsocial review pr retract <ref>
gitsocial review pr draft <ref> | ready <ref>
gitsocial review pr stack <ref> | rebase-stack <ref> | sync-stack <ref>
```

- `--base` and `--head` are required. Each takes `#branch:<name>` or `<name>` for this repository, and `<url>#branch:<name>` for another one. `pr create` with no `--base` or no `--head` gives `field base is empty` or `field head is empty` and writes nothing. A `--base` or a `--head` of `pr create` or `pr edit` that names no branch, such as a name with a space, a tab, a line break or a `#`, or an empty `#branch:`, gives `field base names no branch` (or `field head`) and writes nothing; with both wrong, the error is that of `base`.
- `<remote>:<branch>` names a branch of a git remote of the clone. `--base upstream:main` writes the identity of the URL of the remote `upstream`, and `origin:main` writes `#branch:main`. The identity has no user information for a `scheme://` URL other than `ssh://`, so a token does not get into a commit; an `ssh://` URL and the scp form `alice@host:path` keep the user name, and only the scp form `git@host:path` becomes `https://host/path`. A name that is not a git remote, an empty remote or branch, and a branch with a `:` or a space are errors.
- `pr create` prints `For: <repository>`, the repository that the pull request is for. `pr show` prints it when that is not the repository of the pull request.
- `--stack` sets `depends-on` to the pull request whose head is the base of this one; `--depends-on` sets it explicitly.
- `pr list -s` takes `open`, the default, `merged`, `closed` or `all`, or a comma-separated list of them. Another value, and another `--strategy` of `pr merge` or `pr sync`, is exit code 2 and writes nothing.
- Each row of `pr list` starts with the reference of the pull request, and each feedback line of `pr show` and `feedback edit` with the reference of the feedback, as the rows of `pm issue list` do. Give the reference to `pr show`, `pr merge` or `feedback edit`.

## Feedback

```
gitsocial review feedback approve <pr-ref> [-m "LGTM"]
gitsocial review feedback request-changes <pr-ref> -m "Why"
gitsocial review feedback comment "Consider caching this" --pr <pr-ref> --commit <sha12> --file path/to.go \
    --new-line 42 [--new-line-end 50] [--old-line 40] [--old-line-end 48] [--suggest]
gitsocial review feedback edit <feedback-ref> [-m "New text" | -m -] [--state approved|changes-requested]
gitsocial review feedback retract <feedback-ref>
gitsocial review suggestion apply <feedback-ref>       # write the suggested lines to the working tree
```

`<pr-ref>` is a hash, a prefix of a hash or a reference of a pull request. A reference that names no pull request is refused, and nothing is written. The feedback stores the full reference of the pull request.

`feedback edit` changes the text, from `-m` or from stdin with `-m -`, or the verdict with `--state`, and keeps each other field, the pull request and the code location included. `feedback retract` removes the feedback and its verdict from each list and review summary. Only a feedback of this repository is retracted or edited: `feedback retract` of a feedback of another repository, such as a registered fork, is refused with `cannot retract a feedback owned by another repository`, and nothing is written. `feedback edit` of such a feedback is refused with `cannot edit a feedback owned by another repository`, exit code 1, and nothing is written, because a copy in this repository would count the verdict under your email. `<feedback-ref>` is read as `<pr-ref>` is, and a reference that names no feedback, such as a pull request, is refused with `not feedback`, and nothing is written.

Feedback applies to the version that the reviewer saw, and a later version does not dismiss it. See [Versions](#versions).

## Forks

```
gitsocial fork add <fork-url>       # also `gitsocial review fork add|list|remove`
gitsocial fetch
```

`fork add` stores the URL that you type, and each fetch of the fork uses the stored URL. A push sends the stored URL, so its user information is removed, except for an ssh URL, and the command prints `credentials in the URL are not stored: use a git credential helper`. An add of a fork that older code stored with user information stores it again without it. `fork remove` accepts each form of the URL, because GitSocial compares URLs by identity, and reaches the remote on the next `gitsocial push`.

Pull requests from a registered fork whose `base` names this repository show in `pr list` and create a `fork-pr` notification. When you merge or close a pull request of a fork, GitSocial adopts it into this repository and keeps the identity of its author. `pr merge` and `pr close` refuse a pull request of a repository that is not a registered fork with `NOT_A_FORK`.

## Flows

### Same repository

```
    Alice                            Bob
      │                               │
      ●  push dark-mode               │
      ●  pr create, push              │
      │  base=main, head=dark-mode    │
      │                               ●  fetch
      │                               ●  post inline feedback, push
      ●  fetch, push a fix            │
      ●  pr update, push              │
      │                               ●  fetch, approve, push
      ●  fetch, pr merge              │
      ●  the linked issues close      │
```

### Cross-forge

Alice's repository is on GitLab and Bob's is on GitHub. Either can also be a bucket, and two buckets can be on different S3 providers.

The pull request is on Alice's `gitmsg/review` branch, and its `base` URL names Bob's repository. Bob's feedback is on his own branch and references her pull request by URL.

```
    GitLab (alice)                    GitHub (bob)
      │                                 │
      ●  push dark-mode                 │
      ●  pr create, push                │
      │  head=gitlab.com/alice/repo     │
      │  base=github.com/bob/repo       │
      │                                 ●  fork add alice's repository, fetch
      │                                 ●  post feedback, push
      ●  follow bob's repository, fetch │
      ●  push a fix, pr update, push    │
      │                                 ●  approve
      │                                 ●  pr merge: adopts the pull request into
      │                                 │  bob's repository, keeps its author
```

To name a bucket as the base, use its `s3://` URL. A local reference such as `#branch:main` names a branch of the repository of the pull request. A contributor reads a public bucket through its `https://` domain.

### Fork discovery

```
    Maintainer (upstream)                  Contributor (fork)
      │                                         │
      ●  gitsocial fork add <fork-url>          │
      │                                         ●  push feature
      │                                         ●  pr create, base=<upstream-url>#branch:main
      ●  gitsocial fetch                        │
      │  fetches the fork's gitmsg/* branches   │
      │  and the heads of its open pull requests│
      ●  pr list shows the fork's pull request  │
      ●  notification: fork-pr                  │
      ●  review, merge                          │
```

A relative `base` or `head` names a branch of the repository of the pull request, and a pull request is for the repository of its `base`. In a clone from `gitsocial fork create`, the git remote `upstream` is the upstream, and the contributor writes:

```
git fetch upstream
gitsocial review pr create "Fix the bug" --base upstream:main --head feature
```

`git fetch upstream` brings the current `main` of the upstream, so `base-tip` is current. In a clone with no `upstream` remote, write the URL of the upstream: `--base <upstream-url>#branch:main`. When `base` is relative and the clone has an `upstream` remote, `pr create` prints a `gitsocial:` line on stderr with the `pr edit` command that makes the pull request for the upstream.

GitSocial finds a pull request of a fork when its `base` names the workspace by the identity of its origin URL. A fork pull request with a relative `base` is a pull request of the fork for itself. `pr list` in the upstream prints a `gitsocial:` line on stderr with the count of such open pull requests of registered forks, and `pr list --repo <fork-url>` lists them. Their author brings each to the upstream with one edit, which keeps the pull request:

```
gitsocial review pr edit <ref> --base upstream:main
```

The author of a pull request for an upstream closes or retracts it in the own clone.

### Versions

```
    Alice                                Bob
      │                                   │
      ●  pr create, head-tip=bbb          │
      │                                   ●  request changes
      ●  push a fix                       │
      ●  pr update, head-tip=ccc          │
      │                                   ●  fetch; pr show reads
      │                                   │  changes-requested (reviewed original, current is v1, code changed) [stale]
      │                                   ●  pr diff: range-diff of the two versions
      │                                   ●  approve
```

`pr update` records `base-tip` and `head-tip` as a new version, and the edits of the pull request are its version history. An edit of another repository is a proposal: `pr show --versions` labels it `proposal`, and its JSON has `is_proposal`. `pr diff --from` and `--to` take the number of each row of `pr show --versions`, a proposal included.

| Feedback | After a new version |
|---|---|
| approval or change request, same head tip or same patches | current |
| approval or change request, changed code | stale |
| inline comment | keeps its commit and lines |

GitSocial does not dismiss feedback automatically.

The versions of `review pr diff` have numbers from 0 and the labels `original`, `latest` and `proposal` (`review/versions.go`); each other history uses `gitmsg.VersionLabel`.

### Stacks

```
    Alice                                        Bob
      │                                           │
      ●  pr create PR1   main ← middleware        │
      ●  pr create PR2 --stack                    │
      │  middleware ← routes, depends-on=PR1      │
      ●  pr create PR3 --stack                    │
      │  routes ← tests, depends-on=PR2           │
      │                                           ●  pr stack: every member
      │                                           ●  approve PR1
      ●  pr merge PR1: PR2 retargets to main      │
      ●  pr sync PR2: rebases it onto main        │
      ●  pr rebase-stack PR2: rebases PR3         │
      │                                           ●  approve PR2
      ●  pr merge PR2: PR3 retargets              │
```

`rebase-stack` rebases each member above the given one, records the versions, and stops at the first conflict. `sync-stack` records the tips and does not rebase. `pr merge` refuses a member whose dependency is not merged. A stack can include pull requests on different forges. `gitsocial import review` finds the stacks in imported pull requests from their base and head branches.

### Other flows

- **Suggestions.** `feedback comment --suggest` puts a replacement in a `suggestion` fence; the author applies it with `suggestion apply`, commits and pushes. The replacement is the text after the first `` ```suggestion `` line with only spaces after it, up to the next line that starts with three backticks. A body with no such fence is no suggestion: `--suggest` refuses it, `suggestion apply` fails with `PARSE_ERROR`, and the app shows it as text.
- **Several reviewers.** With `--reviewers bob,carol`, one `changes-requested` blocks the pull request, and it is ready when the latest feedback of each reviewer is `approved`.
- **Linked issues.** `--closes <issue-ref>,<issue-ref>` closes the issues when the pull request merges. `--closes` names issues and `--depends-on` names pull requests; a reference that names no item of that type is refused, and nothing is written.
- **Discussion.** General comments are social comments on the pull request (`gitsocial social comment <pr-ref> "..."`), and replies nest with `reply-to`.
- **Lifecycle.** An edit from the owner of the base changes `open` to `merged` or `closed`, the author closes the own pull request in its repository, and the author withdraws a pull request with `retract`. You cannot reopen a pull request; create a new one.
- **Merge strategies.** Set the strategy for each pull request with `pr merge --strategy ff|squash|rebase|merge`; the default is `ff`. GitSocial records `merge-base` and `merge-head` before the merge and pushes the base branch after it. The merge takes the commit of the recorded `head-tip`, a hash of 12 or more lowercase hex characters; `pr merge` refuses another value with `HEAD_NOT_FOUND`. When the head branch moved after the last `pr update`, `pr merge` fails with `HEAD_MOVED` and names the two tips: run `pr update`, then merge again. When the head branch on the remote is behind the recorded `head-tip`, such as after a create with an unpushed commit or in a clone with a stale tracking ref, `HEAD_MOVED` says so: push or fetch the branch, then merge again. In that case `pr update` records the older tip, prints `head-tip moved back from <old> to <new>` on stderr, and the merge then leaves out the newer commits. `pr merge` uses a temporary branch `_gitmsg-merge-tmp` and fails with `MERGE_FAILED` when a branch of that name exists. If the push fails, `pr merge` prints `gitsocial: push the merged base branch: <error>` on stderr with exit code 0, and the merge stays in the local repository.
- **Branch sync.** `pr sync` rebases the head onto the base, or merges the base into it with `--strategy merge`, and then records the new tips as a version. The head must be in this repository; a head in a different repository fails with `INVALID_TARGET`. A base in a different repository comes from the tracking ref of the git remote with its identity; with no such remote, `pr sync` fails with `BASE_UNRESOLVED`.

## Reference

- Versions and review aggregation: [GITREVIEW.md §1.5](../specs/GITREVIEW.md#15-editing-and-retracting) and [§1.8](../specs/GITREVIEW.md#18-review-aggregation).
- Errors when you apply a suggestion with `suggestion apply` or the TUI: `NOT_SUGGESTION`, `INVALID_PATH`, `PARSE_ERROR`, `FILE_ERROR`, `RANGE_ERROR`, `WRITE_ERROR`.
- `review config set require-review true` makes approval a merge condition, so `pr merge` fails with `REVIEW_REQUIRED` until the latest feedback of each reviewer is `approved`.
- With `require-review` on, an approval counts only for the code that it reviewed. When `pr update` records new code after an approval, the approval is `[stale]` in `pr show`, and `pr merge` fails with `REVIEW_STALE` and names each reviewer who must approve again. A stale approval of a declared reviewer always needs a new approval; a stale approval of another reviewer needs one only when no approval is of the present version. The version of a review is the last version at or before its time, and a new version with the same patches, such as a rebase with no change, keeps the approval. A stale change request still blocks the merge until its reviewer gives a new verdict. The summary of `pr show`, `pr list`, the TUI and the site does not change.
- The feedback of a pull request is each feedback whose `pull-request` reference names it in its repository, by a relative reference or by the URL of that repository, or names the fork original that it adopts. A reference to another repository with the same hash does not count, also in `require-review`. The branch after `@` is not read, and `#unknown:<hash>` is a commit reference.
- A review message with no `type` is a pull request, and a pull request with no `state` is open: `pr list -s open` lists it, `pr merge` merges it, `pr create --stack` finds it under the new pull request, its declared reviewers get a review-request notification, the analytics count it as open and the search `state:open` finds it. The app lists it, shows its Reviews and Changes sections and its timeline entry, and the sidebar and the analytics count it. A closed or merged pull request that kept `draft` shows its state, not draft.
- `pr edit`, `pr merge`, `pr close`, `pr draft`, `pr ready`, `pr update`, `pr sync` and `pr retract` refuse the reference of a feedback with `not a pull request`, and write nothing.
- The summary of `pr show` counts the latest verdict of each reviewer, and each declared reviewer with no verdict is pending, one time when `reviewers` names the reviewer more than one time. The `Reviews` lines of `pr show` and the reviews of the TUI detail are in the order of the email of the reviewer, with no case for the ASCII letters. `pr show`, `pr edit` and `show` print who merged or closed the pull request and when, and the JSON of `pr show` and `show` has `MergedBy`, `ClosedBy` and their times.
- An inline feedback is on its new line, else on its old line. The TUI diff shows a feedback on an old line under that old line, not under a new line with the same number; a line that is not a positive number is no line.
- A reviewer is one person by email, with no case of the ASCII letters. The latest feedback is the one with the later time, then the higher hash, and only `approved` and `changes-requested` count. An edit of a feedback changes its verdict and not its time.
- A feedback gives a verdict when it is in the repository of the pull request, or when both repositories are this repository or a [registered fork](CLI.md#gitsocial-fork). A feedback of another repository, such as a followed repository, shows in the feedback list with its own state, and its author counts as `commented` in the summary and in `require-review`. A pull request of a followed repository counts only the verdicts of that repository.
- `pr list` shows the pull requests of this repository, and the pull requests of [registered forks](CLI.md#gitsocial-fork) whose base is this repository. The open pull requests of registered forks for a different repository are counted in one line on stderr, with no limit and with no pull request of the repository of the git remote `upstream`, and `--json` output has no such line. Each line names a base or a head by its branch name, or, when the branch is in a different repository, by the identity of that repository with no scheme, a colon and the branch, such as `forge.example/team/app:main`; the TUI cards and the detail rows use the same label.
- A relative `base` or `head` names a branch of the repository of the pull request. The tips, the branch notifications, `pr show`, the diff and the TUI read a relative `head` of a fork pull request in the fork, and `pr show` prints its `Fork:` line.
- Fork registrations are at `refs/gitmsg/core/forks/<urlHash>` ([ARCHITECTURE.md](ARCHITECTURE.md#refs-and-keys)).
- `gitsocial fetch` brings the head branch of each open fork pull request into the fork repository under the cache, at `refs/fork/<urlHash>/<branch>`, in the same fetch as the fork's `gitmsg/*` branches. A pull request first seen in a fetch gets its head in a second fetch of that fork.
- `pr merge` keeps the merged head at `refs/gitmsg/review/merged/<hash>`, where `<hash>` is the 12-character hash of the pull request. The push sends it with the state refs, so the merged range resolves in every clone after the head branch is deleted.
- The diff of an imported pull request uses its stored tips; if no repository has one of these commits, the diff names the commit and the fetch that gets it.
- Branch tips come from the remote: `refs/remotes/origin/<branch>` for this repository, and `git ls-remote` for a fork with no tracking ref. If a branch is not on its remote, GitSocial creates a `head-deleted` or `base-deleted` notification.
- New fork pull requests, feedback, approvals and change requests create [notifications](NOTIFICATIONS.md#types), and so does a branch tip of an open pull request that moves or is deleted.
- In the TUI, `R` opens pull requests ([TUI-KEYS.md](TUI-KEYS.md#review-extension)). The detail view has files changed (`d`), interdiff, history and feedback, and `[` and `]` move through a stack.
