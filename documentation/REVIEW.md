# Review Extension

Pull requests and feedback are commits on the `gitmsg/review` branch ([GITREVIEW.md](../specs/GITREVIEW.md)) of the author's repository. Reviewers get them when they follow or fetch that repository.

[Initialize](#initialize) · [Pull requests](#pull-requests) · [Feedback](#feedback) · [Forks](#forks) · [Flows](#flows) · [Reference](#reference) · [Rules](#rules)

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
gitsocial review pr diff <ref> [--from <v> --to <v>]   # range-diff between two versions
gitsocial review pr sync <ref> [--strategy rebase|merge]
gitsocial review pr merge <ref> [--strategy ff|squash|rebase|merge]
gitsocial review pr close <ref>
gitsocial review pr adopt <ref>                        # adopt a registered fork's pull request into this repository
gitsocial review pr retract <ref>
gitsocial review pr draft <ref> | ready <ref>
gitsocial review pr stack <ref> | rebase-stack <ref> | sync-stack <ref>
```

- `--base` and `--head` are required. Each takes `#branch:<name>` or `<name>` for this repository, and `<url>#branch:<name>` for another one. `pr create` with no `--base` or no `--head` gives `field base is empty` or `field head is empty` and writes nothing. A `--base` or a `--head` of `pr create` or `pr edit` that names no branch, such as a name with a space, a tab, a line break or a `#`, or an empty `#branch:`, gives `field base names no branch` (or `field head`) and writes nothing; with both wrong, the error is that of `base`.
- `<remote>:<branch>` names a branch of a git remote of the clone. `--base upstream:main` writes the identity of the URL of the remote `upstream`, and `origin:main` writes `#branch:main`. The identity has no user information for a `scheme://` URL other than `ssh://`, `git+ssh://` and `ssh+git://`, so a token does not get into a commit; a URL of these three schemes and the scp form `alice@host:path` keep the user name, and only the scp form `git@host:path` becomes `https://host/path`. A name that is not a git remote, an empty remote or branch, and a branch with a `:` or a space are errors.
- `pr create` and `pr edit --title` refuse a subject that is empty or only space characters with `pull request subject cannot be empty` and exit code 2, and write nothing; the accept of a proposal gets the same refusal. An `--update` of the import keeps the subject when the forge title is empty or only space characters. The edit form of the TUI always sends its subject field and requires one.
- `pr create` prints `For: <repository>`, the repository that the pull request is for. `pr show` prints it when that is not the repository of the pull request.
- `pr show` of an adopted copy prints `Adopted from: <ref>` and then `Adopted by: Name <email>`, the person who adopted it, or `Adopted by: Name ⚿ <email>` when the copy has a signature with a binding to that person ([IDENTITY.md](IDENTITY.md)).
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

Pull requests from a registered fork whose `base` names this repository show in `pr list` and create a `fork-pr` notification. When you merge or close a pull request of a fork, GitSocial adopts it into this repository and keeps the identity of its author: the copy shows and sorts by the author and the time of the original, the person who adopted it gets its notifications of the act, and `--json` names that person in `Adopter`: the git author of the copy, also when the original was imported. A copy whose `adopts` has no section of the original shows that person and has no `Adopter`. `Merged by` and `Closed by` name the actor of the merge or the close edit, so an imported edit shows the handle of an origin email with no name, and its time in UTC. `pr merge` and `pr close` refuse a pull request of a repository that is not a registered fork with `NOT_A_FORK`.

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
      │                                   │  changes-requested (reviewed original, code changed) [stale]
      │                                   ●  pr diff: range-diff of the two versions
      │                                   ●  approve
```

`pr update` records `base-tip` and `head-tip` as a new version, and the edits of the pull request are its version history. `pr show --versions` numbers the versions from 1, as `gitsocial history` and the TUI history do: the newest version is `current`, also when it is the only version, the first is `original` when there are two or more, and each other version is `v<n>`. An edit of another repository is a proposal: `pr show --versions` labels it `proposal` with no number, and its JSON has `is_proposal` and no `number`.

`pr diff` takes `--from` and `--to` together, or neither; one flag alone gives `give --from and --to, or neither` and exit code 2. With no flag, `pr diff` compares the last two versions, also when the newest row is a proposal. With fewer than two versions, such as one version and one proposal, it fails with `need two versions for a range-diff: name a proposal by its hash prefix with --from and --to` and exit code 1. With `--json`, `from` and `to` are the 12-character hash of each row. The interdiff of the TUI steps over the versions with `[` and `]`, and its title shows the number and the label of each, such as `#2 v2 → #3 current`. With fewer than two versions it shows `Need two versions for an interdiff: a proposal is not a step`; `d` in the history shows the diff of a proposal.

| Value of `--from` or `--to` | Result | Exit code |
|---|---|---|
| a decimal from 1 with no leading zero or sign, of fewer than 7 characters | the version of that number | 0 |
| such a number above the count of the versions | `INVALID_VERSION`, `version <n> is out of range 1-<count>` | 1 |
| 7 or more characters of `0-9a-f`, in either case | the row whose commit starts with its first 12 characters, a proposal included | 0 |
| such a hash that names no row, or two rows | `INVALID_VERSION`, `names no row of the pull request` or `names <n> rows of the pull request: give a longer hash prefix` | 1 |
| each other value, such as `0`, `01`, `+1`, `v2`, `current`, a 6-character prefix or an empty value | `INVALID_ARGUMENT`, `give a version number or a hash prefix of 7 or more characters`, before the pull request is read | 2 |

The `Reviews` line of `pr show` names the label of the reviewed row, such as `approved (reviewed original, code changed) [stale]`, and not the current row. Its JSON has `reviewed_version` and `current_version`, the version numbers, with no key for a proposal, and `reviewed_label` and `current_label`.

| Feedback | After a new version |
|---|---|
| approval or change request, same head tip or same patches | current |
| approval or change request, changed code | stale |
| inline comment | keeps its commit and lines |

GitSocial does not dismiss feedback automatically.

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

- **Suggestions.** `feedback comment --suggest` puts a replacement in a `suggestion` fence; the author applies it with `suggestion apply`, commits and pushes. The replacement is the text after the first `` ```suggestion `` line with only spaces after it, up to the next line that starts with three backticks. A body with no such fence is no suggestion: `--suggest` refuses it, `suggestion apply` fails with `could not parse suggestion code from feedback content`, and the app shows it as text.
- **Several reviewers.** With `--reviewers bob,carol`, one `changes-requested` blocks the pull request, and it is ready when the latest feedback of each reviewer is `approved`.
- **Linked issues.** `--closes <issue-ref>,<issue-ref>` closes the issues when the pull request merges. `--closes` names issues and `--depends-on` names pull requests; a reference that names no item of that type is refused, and nothing is written.
- **Discussion.** General comments are social comments on the pull request (`gitsocial social comment <pr-ref> "..."`), and replies nest with `reply-to`.
- **Lifecycle.** An edit from the owner of the base changes `open` to `merged` or `closed`, the author closes the own pull request in its repository, and the author withdraws a pull request with `retract`. You cannot reopen a pull request; create a new one.
- **Merge strategies.** Set the strategy for each pull request with `pr merge --strategy ff|squash|rebase|merge`; the default is `ff`. GitSocial records `merge-base` and `merge-head` before the merge and pushes the base branch after it. The merge takes the commit of the recorded `head-tip`, a hash of 12 or more lowercase hex characters; `pr merge` refuses another value with `head-tip "<value>" is not a commit hash of 12 or more hex characters`. When the head branch moved after the last `pr update`, `pr merge` fails with `head "<branch>" is at <tip>, not at head-tip <tip>`: run `pr update`, then merge again. When the head branch on the remote is behind the recorded `head-tip`, such as after a create with an unpushed commit or in a clone with a stale tracking ref, the error says `behind head-tip <tip>`: push or fetch the branch, then merge again. In that case `pr update` records the older tip, prints `head-tip moved back from <old> to <new>` on stderr, and the merge then leaves out the newer commits. `pr merge` uses a temporary branch `_gitmsg-merge-tmp` and fails with `the branch _gitmsg-merge-tmp exists: rename or delete it, then run pr merge again` when a branch of that name exists. If the push fails, `pr merge` prints `gitsocial: push the merged base branch: <error>` on stderr with exit code 0, and the merge stays in the local repository.
- **Signed merges.** With `commit.gpgsign` on, `pr merge` signs the commit of a squash, each commit of a rebase, the merge commit and the merge record, and `pr sync` and `pr rebase-stack` sign the commits that they write. Before the first change, each of the three writes a test signature with no ref: when the key is locked, the command fails with `the commit was not signed: unlock the key with ssh-add, or run git config commit.gpgsign false`, and nothing moves. A sync with `commit.gpgsign` on needs an unlocked key also when it only fast-forwards the head, because it writes the new tips as a signed version. A rebase writes you as the author of each new commit.
- **Branch sync.** `pr sync` rebases the head onto the base, or merges the base into it with `--strategy merge`, and then records the new tips as a version. The head must be in this repository; a head in a different repository fails with `head branch "<branch>" is in <repository>`. A base in a different repository comes from the tracking ref of the git remote with its identity; with no such remote, `pr sync` fails with `no git remote has the base repository <url>: run git remote add upstream <url>`.

## Reference

- Versions and review aggregation: [GITREVIEW.md §1.5](../specs/GITREVIEW.md#15-editing-and-retracting) and [§1.8](../specs/GITREVIEW.md#18-review-aggregation).
- Errors when you apply a suggestion with `suggestion apply` or the TUI: `feedback is not a suggestion`, `feedback has no file reference`, `feedback has no line reference`, `file path must be relative and within the repository`, `could not parse suggestion code from feedback content`, `read file: <error>`, `start line <n> exceeds file length <n>`, `write file: <error>`.
- `review config set require-review true` makes approval a merge condition, so `pr merge` fails with `require-review is on and the pull request is not approved` until the latest feedback of each reviewer is `approved`.
- With `require-review` on, an approval counts only for the code that it reviewed. When `pr update` records new code after an approval, the approval is `[stale]` in `pr show`, and `pr merge` fails with `the approval of <reviewers> is of an older version of the code: each must approve again`, which names each reviewer who must approve again. A stale approval of a declared reviewer always needs a new approval; a stale approval of another reviewer needs one only when no approval is of the present version. The version of a review is the last version at or before its time, and a new version with the same patches, such as a rebase with no change, keeps the approval. A stale change request still blocks the merge until its reviewer gives a new verdict. The summary of `pr show`, `pr list`, the TUI and the site does not change.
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

## Rules

These are the rules of the code of this area; each row names its test. [ARCHITECTURE.md](ARCHITECTURE.md) has the rules that all areas share.

The latest verdict of each reviewer (GITREVIEW.md 1.8) has one definition, `resolve.LatestVerdicts`, with `resolve.PersonKey` for the email and `resolve.IsVerdict` for the states that are a verdict, and `resolve.ReviewSummary` gives the summary of a pull request from the latest verdicts and the declared reviewers. `review.ComputeReviewSummary`, `review.GetVersionAwareReviews` and `siteVerdicts` of the static pages call them, and the site app calls `latestVerdicts`, `personKey` and `reviewSummary` in `gs-resolve.js`. A caller passes no retracted review. A feedback gives a verdict only when `resolve.CanReview` admits its repository for the repository of the pull request: the two are one repository, or both are in the trusted set (`canReview` in `gs-resolve.js`). Each other feedback stays a feedback of the pull request, and its author is a reviewer in the state `commented`. In the CLI and the TUI, the trusted set is `gitmsg.WorkspaceAndForks`: the workspace and each registered fork. The readers take a `gitmsg.Workspace` value and make the set from its identity and forks, and `MergePR` and `GetVersionAwareReviews` read it from the directory of the value. On the site, it is the own repository and the fork of each pull request in the fork area. Each message of a static page is in the own repository. A feedback that the cache holds under more than one repository URL gives a verdict when one of its rows can. `review.GetPRDetail` gives a pull request with its summary and the author and time of its merge or close; `pr show`, `show` and the TUI detail view read it.

The feedback of a pull request (GITREVIEW.md 1.3) has one definition, `resolve.Feedback`. It is each live feedback whose `pull-request` reference names the pull request in its repository, by a relative reference or by the URL of that repository, or names the fork original that the pull request adopts, in the repository of that original. A reference to another repository with the same hash does not count, the text after `@` is not read, and `#unknown:<hash>` reads as a commit reference (`resolve.PullRequestRef`). The static pages and the site app call it. In the cache, `GetFeedbackForPR` and `GetBatchReviewSummaries` share `pullRequestTargets` and `feedbackCondition`, match the repository and the hash and not the branch, and return one row for each feedback hash, so the copy of a feedback under a mirror URL counts one time.

A relative `base` or `head` names a branch of the repository of the message (GITREVIEW.md 1.2), and a pull request is for the repository of its `base`. `resolve.BranchTarget` reads each side in the repository of the row, a bare name included, and `review.TargetsRepository` is the one test of the target: the list with the registered forks, the `fork-pr` notification, the adoption, the fork area, `pr merge`, `pr close` and the keys of the TUI detail read it. `pr merge` and `pr close` refuse a pull request of a repository that is not the workspace or a registered fork with `NOT_A_FORK`, as the adoption does (`gitmsg.IsWorkspaceOrFork`), and the merge, close and adopt keys of the TUI detail follow the two commands. The cache keeps `head` as the message writes it. The tips, the observations, the branch notifications, the known branches, `pr show`, the diff and the TUI links read a relative side in the repository of the pull request. The app reads the head of a pull request of the fork area in the fork and its base in this repository (`branchTarget` in `gs-resolve.js`, `prSide` in `gs-core.js`). A proposal edit writes the inherited `base`, `head`, `depends-on` and `closes` with the URL of the repository of the item, and `pr sync` of a `base` in another repository rebases on the tracking ref of the git remote with that identity. `pr create` and `pr edit` read `<remote>:<branch>` in `--base` and `--head` as a branch of that git remote (`review.RemoteBranchRef`): the relative form for the origin of the workspace, else the identity of the fetch URL of the remote with the user information removed.

A pull request with no state is open in each reader: `stateCondition` of the list filters and `FindPRByHead`, `LocalKnownBranches` and the review-request notification call `cache.StateIn`, the open counts of `core/cache/analytics.go` call it too, and the state of the search reads open for a pull request with no state. The pull request writers of `review` read the item through `pullRequestItem`, which refuses an item whose type is not `pull-request`.

The prefix `refs/gitmsg/review/merged/` is in `review` and in `core/site`, because `core` imports no extension.

Known limits: a feedback that names a mirror of the repository of the pull request by the URL of the mirror does not count; a feedback of a repository that is not trusted is listed and gives no verdict, so a followed repository cannot approve or block a pull request of the workspace; a user who removes a fork registration loses the verdicts of that fork, until the fork is registered again; the list and the detail of a pull request of a fork that is not registered count the approval of that fork on the own pull request, and the merge gate reads the summary with the workspace as the repository of the pull request; a pull request of a followed repository shows only the verdicts of its own repository, because the reader does not know the forks of that repository; the email of a reviewer is not verified; two emails that differ only in the case of a non-ASCII letter are two reviewers; an edit of a merged or closed pull request that carries no `state` makes the pull request open again, because a field that an edit does not carry has no value and no state reads as open (no GitSocial writer makes such an edit); a feedback of another repository whose relative reference has the hash of a pull request of the workspace is in the feedback of that pull request and gives no feedback notification; an approval by the author of the pull request counts; a fork pull request with a relative `base` is a pull request of the fork for itself, and it is not in the list of the upstream until its author writes `pr edit <ref> --base upstream:<name>` or `--base <url>#branch:<name>`, which keeps the item; a binary older than the short form writes `--base upstream:main` as a branch named `upstream:main` of the own repository; only the CLI reads `<remote>:<branch>`, and the TUI forms and the library take `base` and `head` as written; a pull request is for a workspace only when its `base` names the identity of the origin of that workspace, so a pull request that names the upstream by another address, such as a mirror, another case of the path or an `ssh://` form, is not for the workspace, the same holds for each open fork pull request after the upstream changes its origin, and a workspace with no origin is the target of no fork pull request; the `base-tip` of a pull request for an upstream comes from the tracking ref of its remote, which `gitsocial fetch` does not update, so a stale tip gives a `base-advanced` notification in the upstream until the author runs `git fetch upstream` before the create; a row that an older binary cached with a qualified `head` does not match `--stack` by its short name until the cache is deleted; a `depends-on` shorter than 12 hex characters names no dependent; a pull request of an adopted copy that an older binary made keeps a relative `depends-on`, which the copy reads in the repository of its original, and a relative `closes`, which the TUI detail opens in the workspace; after the workspace merges a fork pull request through its copy, the merge of a pull request that depends on it is still refused with `UNMET_DEPENDENCY`, because the gate reads the original in the fork, which stays open; `pr update` records the tip of the tracking ref, so in a clone with a stale tracking ref it moves `head-tip` back; an imported pull request has the forge commit as its `head-tip`; a review records no version, so with `require-review` on a review in the same second as `pr update` counts as a review of the new version; the app shows no `[stale]` mark on an approval of an older version of the code, which `pr show` and the TUI detail show; the reviewer chips of the app are in the order of the time of the last feedback of each reviewer, then of the key of the email, and the reviews of `pr show` and the TUI detail are in the order of the key; the detail of the app and the page of a pull request have no `Merged by` or `Closed by` row, which `pr show` and the TUI detail have, and the timeline of the app shows the merge or the close with its actor; and the site of a fork shows no diff on the page of its own pull request for an upstream, because the base branch is not in its bucket. A branch name with a `#` or a space is not a base or head, because the grammar of `#branch:` has no such character.

Known limits of a signed merge: a key that locks between the test signature and the write leaves a state that the command does not undo. With the fast-forward strategy, the base moved and the pull request stays open: a second `pr merge` completes it. After a squash, a rebase or a merge commit and a failed write of the merge record, the base moved and the pull request stays open: `pr update` does not repair it, and you set the base back by hand. After `pr sync` or a member of `pr rebase-stack`, the head moved and the tips are old: `pr update <ref>` repairs it. A failed close of an issue after the merge gives a warn line. A key that needs a touch or a confirmation for each signature asks one time for each commit of a rebase, plus one time for the test signature of each command and of each member of `pr rebase-stack`.

Known limit of the push after a merge: `review.PushMergedBase` pushes the base branch by its short name, so git refuses the push of a base branch that has the name of a tag, and the merge stays local; push the branch with `gitsocial push`.

Known limit of an older edit: an edit of only the state that an older binary wrote has a blank line after the first line of its text and no indent of its second line; `feedback edit -m` with the first text writes it again.

| Rule | Test |
|---|---|
| Two emails that differ in the case of an ASCII letter or in outer spaces, tabs, carriage returns or newlines are one reviewer | `TestCorpus/latest_verdicts.json`, `TestCorpus/reviewer_key.json`, `TestCorpus/review_summary.json`, `unit_resolve.js`, `TestGetVersionAwareReviews_emailCase` |
| The version-aware reviews of `pr show`, its JSON and the TUI detail are in the order of `resolve.PersonKey` of the email of the reviewer, in each call | `TestGetVersionAwareReviews_orderOfTheKey` |
| On equal times the review with the higher hash is the latest, for each order of the input | `TestCorpus/latest_verdicts.json`, `TestGetBatchReviewSummaries_tieByHash`, `TestSiteVerdicts_tieEachOrder` |
| A `review-state` other than `approved` and `changes-requested` is no verdict, in the summary, on the page and in the app | `TestCorpus/is_verdict.json`, `TestCorpus/latest_verdicts.json`, `unit_resolve.js`, `TestMergePR_unknownStateKeepsBlock`, `TestParityFeedbackCard` |
| With `require-review` on, an approval under a different case of the email permits the merge | `TestMergePR_requireReviewEmailCase` |
| The verdict of an edited review has the time of its first version | `TestReviewSummary_editedVerdictKeepsTime` |
| The site app gives the same verdicts as the Go function | `TestCorpus/latest_verdicts.json`, `unit_resolve.js` |
| With `require-review` on and one approval, a `changes-requested` whose reference has a different branch blocks the merge | `TestMergePR_feedbackWithOtherBranchBlocks` |
| The list summary and the detail summary are equal for an adopted pull request, for a stale feedback, for the feedback of a registered fork and of a followed repository, where the version-aware reviews agree, and when two copies adopt originals with one hash from two forks; a feedback in a registered fork on the original of an adopted copy, and a feedback of the workspace on a pull request in a registered fork, give a verdict only when the fork is trusted | `TestBatchSummary_equalsDetail`, `TestBatchSummary_trustedForkCases`, `TestBatchSummary_twoOriginalsWithOneHash` |
| A feedback of an adopted original counts for the copy | `TestGetFeedbackForPR_adoptedCountsForTheCopy` |
| A feedback of another person on the fork original of a pull request that the workspace adopts gives one feedback notification; a feedback of the user, and a feedback on an original that no copy of the workspace adopts and that the user did not write, give none | `TestGetFeedbackNotifications_adoptedOriginal` |
| The pull request of a new feedback is a reference from a user that `gitmsg.UserRef` reads as a write: a prefix names its pull request, a hash of no item or of an item that is no pull request is refused with `NOT_FOUND` and no commit, and the feedback stores the reference with no repository for a pull request of the workspace and with its URL for one of a fork; the reference section quotes the subject of the pull request | `TestCreateFeedback_pullRequestOfAUserRef`, `TestCreateFeedback_quotesTheSubjectOfThePullRequest`, `TestCLI_referenceFlagsInTwoForks` |
| A feedback under two repository URLs is returned one time; a feedback of another repository whose relative reference has the hash of the pull request is listed | `TestGetFeedbackForPR_oneRowPerHash`, `TestGetFeedbackForPR_matchesByHash` |
| A pull request and its feedback under a workspace URL and under a mirror URL give the feedback and the summaries of one copy | `TestGetFeedbackForPR_forkMirrorCountsOneCopy` |
| A feedback can review when it is in the repository of the pull request, or when the two repositories are both trusted; the identities compare as they are | `TestCorpus/can_review.json`, `unit_resolve.js` |
| With `require-review` on, an approval of a repository that is not trusted does not permit the merge, and a change request of it does not block | `TestMergePR_untrustedRepositoryHasNoVerdict` |
| With `require-review` on, an approval of a registered fork permits the merge | `TestMergePR_registeredForkApproves` |
| The number and the label of each row of `review.GetPRVersions` are those of `resolve.HistoryLabels`, so `pr show --versions`, its JSON, the review lines, the TUI history and the interdiff number a pull request as `gitsocial history` does; the merge gate reads the order of the rows and not their numbers, and gives the same result as before the fold | `TestGetPRVersions_labelsOfTheOneRule`, `TestMergeGate_equalBeforeTheFold`, `TestPRShow_versionsOfTheOneRule`, `TestHistory_pullRequestNumbersOfPRShow`, `TestLibrary_oneVersionLabel` |
| A value of `pr diff --from` and `--to` follows the table of [Versions](#versions): its form is checked before the read, a number above the count and a hash of no row or of two rows are `INVALID_VERSION`; one flag alone is exit code 2; with no flag the pair is the last two versions, and one version is refused; the TUI interdiff names a proposal as no step | `TestComparePRVersions_namesARow`, `TestComparePRVersions`, `TestCLI_prDiffDefaultPair`, `TestCLI_prDiffRefusesAFormOrOneFlag`, `TestInterdiff_stepsOnTheVersions`, `TestInterdiff_oneVersionAndAProposal` |
| With `require-review` on, an approval counts only when `GetVersionAwareReviews` does not mark it stale: after `pr update` records new code, `pr merge` refuses with `REVIEW_STALE`, names each declared reviewer with a stale approval, or each stale approver when no approval is of the present version, and writes nothing; a new approval permits the merge | `TestMergePR_staleApprovalDoesNotPermit` |
| A stale change request blocks the merge until its reviewer gives a new verdict | `TestMergePR_staleChangeRequestStillBlocks` |
| A pending or declined proposal is not the version of a review or the current version: an approval before it is not stale in `pr merge`, `pr show` and the TUI detail, and a review after it is of the version of the owner before it; an accepted proposal is a version: an approval before it is stale, and a review after it is of the proposal | `TestMergePR_proposalIsNoVersionOfTheGate`, `TestMergePR_reviewAfterAPendingProposalIsOfTheVersionBefore`, `TestMergePR_acceptedProposalIsAVersion` |
| After `pr update`, an approval of the present version permits the merge, of the workspace, of a registered fork and in another case of a declared email, and an approval of a repository that is not trusted does not | `TestMergePR_approvalOfThePresentTipPermits` |
| An approval of a pull request with no `head-tip` counts while no version records one, and is stale when `pr update` records one after it | `TestMergePR_approvalWithNoHeadTip` |
| `pr merge` prints the `REVIEW_STALE` text on stderr, and with `--json` only in the JSON error on stdout | `TestPRMerge_staleApprovalText` |
| `pr merge` refuses a pull request of a fork that is not registered, and with `require-review` on, the summary of the gate does not count the approval of that fork on its own pull request and counts the same feedback commit under the workspace URL | `TestMergePR_unregisteredForkCannotApproveItself` |
| A feedback that names the repository of the pull request by URL is listed from any repository, and gives its verdict when its repository is trusted | `TestGetFeedbackForPR_ownURLCounts` |
| A feedback under a trusted URL and a URL that is not trusted is returned one time with the trusted row, and counts one time with its verdict | `TestGetFeedbackForPR_forkMirrorCountsOneCopy` |
| The app gives a verdict only for a feedback that `canReview` admits, in the card tallies and in the detail; the app trusts the fork of each pull request in the fork area, and a feedback on a pull request of another repository counts as a reply with no verdict; a static page holds only the messages of its own repository, so each feedback of a page can review | `unit_resolve_adapters.js`, `unit_render_detail.js` |
| The feedback of a pull request is the feedback that names it in its repository, by a relative reference or by its URL, or names the fork original that it adopts; `#unknown:<hash>` is a commit reference, and a hash of 7 characters, `original` alone, or a feedback or an issue as the target names none | `TestCorpus/feedback.json`, `TestCorpus/pull_request_ref.json`, `unit_resolve.js`, `TestCacheEqualsResolve_review`, `TestGetFeedbackForPR_ownURLCounts`, `TestBuildSitePageThreads_reviewRules`, `unit_resolve_adapters.js`, `unit_render_detail.js` |
| A feedback of another repository that names a third repository by URL with the same hash is in no feedback list and no summary, and its approval does not pass `require-review` | `TestMergePR_foreignFeedbackDoesNotApprove`, `TestCorpus/feedback.json` |
| A review message with no type is a pull request, in the fetch, in the cache readers, on the page, in the sidebar count, and in the app list, detail, timeline, search and analytics; an edit with no type applies | `TestCorpus/feedback.json`, `unit_resolve.js`, `TestProcessReviewCommit_typelessIsPullRequest`, `TestCacheEqualsResolve_review`, `TestParityItemCounts`, `unit_parity.js`, `unit_resolve_adapters.js`, `unit_render_detail.js` |
| A pull request with no state is open, in the list filters, the counts and the merge gate, in `FindPRByHead`, `LocalKnownBranches` and the review-request notification, in the open counts of the analytics and in the state of the search, also after an edit with a state | `TestCorpus/feedback.json`, `TestProcessReviewCommit_typelessIsPullRequest`, `TestReviewItemToPullRequest_draftOnlyWhenOpen`, `TestCacheEqualsResolve_review`, `TestOpenReaders_pullRequestWithNoState`, `TestReviewAnalytics_pullRequestWithNoStateIsOpen`, `TestSearch_stateOpenMatchesPullRequestWithNoState`, `TestSearch_stateOfTheLatestEdit`, `TestLibrary_oneStateDefault` |
| A pull request writer (`EditPR`, `MergePR`, `ClosePR`, `MarkReady`, `ConvertToDraft`, `UpdatePRTips`, `SyncPRBranch`, `RetractPR`) refuses an item that is not a pull request with `NOT_FOUND` and writes no commit | `TestPRWriters_refuseFeedback`, `TestPRWriters_refuseFeedbackID` |
| A feedback writer (`EditFeedback`, `RetractFeedback`) and the commands `feedback edit` and `feedback retract` refuse an item that is not a feedback with `NOT_FOUND` and write no commit | `TestFeedbackWriters_refusePullRequest`, `TestFeedbackWriters_refusePullRequestRef` |
| `feedback edit` changes the text and keeps the verdict and the pull request, and `pr show` shows the new text; `feedback retract` removes the feedback from `pr show` and its verdict from the summary | `TestFeedbackEdit_changesTheText`, `TestFeedbackRetract_leavesNoVerdict` |
| The text of a feedback is the text of its message: the writer and the reader add no blank line after its first line and keep the indent of its second line, a suggestion whose fence is its first line applies its replacement with its indent and no empty line more, and an edit of only the state writes the text of the version before it; a feedback also gives the first line and the rest of that text, each with no outer space, as `Subject` and `Body` (`protocol.SplitSubjectBody`), so only `Content` keeps an indent and a suggestion fence, and its labels and its origin as `Labels` and `Origin` | `TestFeedback_contentIsTheTextAsWritten`, `TestApplySuggestion_fenceOnTheFirstLine`, `TestEditFeedback_stateOnlyKeepsTheText`, `TestGetFeedback_subjectAndBody`, `TestFeedbackJSON_keys` |
| `EditFeedback` and `feedback edit` refuse a feedback of another repository, a registered fork included, with `INVALID_TARGET` and `cannot edit a feedback owned by another repository`, exit code 1, write no commit and keep its text, because an adopted copy would count the verdict under the email of the owner; a feedback of the workspace is edited; no TUI key edits a feedback | `TestEditFeedback_authorOnly`, `TestFeedbackEdit_feedbackOfAFork` |
| `RetractFeedback` and `feedback retract` refuse a feedback of another repository, a registered fork included, with `INVALID_TARGET` and `cannot retract a feedback owned by another repository`, as `RetractPR` does with the same text for a pull request, and write no commit; the own feedback is retracted | `TestRetractFeedback_authorOnly`, `TestFeedbackRetract_feedbackOfAFork` |
| `MarkReady`, `ConvertToDraft`, `pr ready` and `pr draft` refuse a pull request of another repository, a registered fork included, with `INVALID_TARGET` and a text that names the repository, and write no commit | `TestForkPRReadiness_authorOnly`, `TestAdoptPR_Refusals` |
| `CreatePR` refuses an empty `base` or an empty `head` with `INVALID_ARGUMENT` and a message that names the field, and writes no commit, so `pr create` with no `--base` or `--head`, the TUI form and the library write none; an edit and a close of a pull request that exists with no `base` or `head` do not change | `TestCreatePR_needsBaseAndHead`, `TestPRCreate_needsBaseAndHead` |
| `CreatePR` and `EditPR` refuse a subject that the caller gives and that is empty or only space characters with `INVALID_ARGUMENT` and `pull request subject cannot be empty`, and write no commit; an edit that gives no subject, such as a state or a draft edit, writes also for a pull request of another writer with an empty subject | `TestPRWriters_refuseAnEmptySubject` |
| `CreatePR`, `EditPR` and the import refuse a `base` or a `head` whose branch reference, as the writer stores it, names no branch (a space, a tab, a line break or a `#` in the name, an empty `#branch:`) with `INVALID_ARGUMENT` and a message that names the field, `base` first, before any commit and before the adoption of a fork pull request, so no pull request stores `#branch:` with no name | `TestPRWriters_refuseALineBreakInABranch` |
| The card tallies, the detail and the timeline target of the app agree on the pull request of a feedback; a feedback that names another repository by URL counts under its hash only for a pull request that the review lane does not hold | `unit_resolve_adapters.js` |
| The draft marker applies to an open pull request only, so a closed or merged one that kept `draft` shows its state, also on a card of the TUI search, whose row carries the flag as stored | `TestCorpus/is_draft.json`, `unit_resolve.js`, `TestReviewItemToPullRequest_draftOnlyWhenOpen`, `TestPRShow_detailReader`, `TestBuildSitePageThreads_reviewRules`, `unit_resolve_adapters.js`, `unit_render_cards.js`, `TestPRCard_stateOfAMergedDraft` |
| The summary counts the latest verdicts; a declared reviewer with no latest review is pending, one time for each reviewer key, an empty entry is no reviewer; a summary is blocked by a change request and approved with a verdict, no block and no pending reviewer; each author of a feedback is a reviewer, `commented` with no verdict | `TestCorpus/review_summary.json`, `unit_resolve.js`, `TestCacheEqualsResolve_review`, `unit_resolve_adapters.js` |
| The summary of the detail reader and of the list are equal | `TestCacheEqualsResolve_review`, `TestBatchSummary_equalsDetail`, `TestGetFeedbackForPR_forkMirrorCountsOneCopy` |
| The detail reader gives the summary and the author and time of the merge or the close; `pr show`, `pr edit`, `show` and the TUI detail view show them | `TestGetPRDetail_summaryAndStateChange`, `TestPRShow_detailReader`, `TestPRWriters_refuseFeedbackID`, `TestPRDetail_detailReader` |
| The anchor of a feedback is its new line, else its old line, each with the end of its own side; a line that is not a positive integer is no line; a diff line answers to its new line and its old line, so a feedback on an old line is under that old line | `TestCorpus/anchor.json`, `TestCorpus/diff_line_keys.json`, `unit_resolve.js`, `TestFeedbackLayer_placesBySide`, `TestBuildSitePageThreads_reviewRules`, `unit_resolve_adapters.js` |
| A suggestion is the text of the first `suggestion` fence with only spaces after it on its line, up to the next line that starts with three backticks; a body with no such fence is no suggestion | `TestCorpus/suggestion.json`, `unit_resolve.js`, `TestApplySuggestion_readsTheFence`, `TestCreateFeedback_suggestionNeedsFence`, `unit_render_detail.js` |
| The lines that a suggestion replaces have one definition, `review.SuggestionRange`: the new line, else the old line, to `new-line-end`; an end of 0 or below the line is the one line; the preview of the TUI detail view, `suggestion apply` and the TUI apply read it | `TestSuggestionPreview_endBeforeTheLine`, `TestApplySuggestion_endBeforeTheLine` |
| The stacked chip links the first `depends-on` target only when it is a commit reference of this repository; a reference of `depends-on`, `closes` or a pm link field names its commit by the hash, and the text after `@`, a `+` included, is not read | `TestCorpus/ref_targets.json`, `unit_resolve.js`, `TestSiteItemChips_stackedTarget`, `unit_resolve_adapters.js` |
| A relative `base` or `head` and a bare name name a branch of the repository of the message, a full reference the identity of its repository part; a repository part that normalizes to nothing, another reference type, and a name that is empty or holds a space or a `#` name none | `TestCorpus/branch_target.json`, `unit_resolve.js` |
| A feedback that names no pull request is no root of a page, as `resolve.Feedback` gives it no pull request; the app takes the type, the state and the latest version of an item from `GSR` | `TestBuildSitePageThreads_feedbackWithNoTargetIsNoRoot`, `unit_pm_search.js` |
| The branch pair, the tip links, the file chip of a feedback and the Files changed section of the page and the app read `base` and `head` by `resolve.BranchTarget` and `branchTarget` alone, so a bare name is a branch of this repository | `TestParityItemPageMeta`, `TestParityFeedbackFileRef`, `unit_parity.js` |
| A pull request of a registered fork with a relative `base` is for the fork: it is not in the list of the workspace, gives no `fork-pr` notification, cannot be adopted and is not in the fork area | `TestForkPR_relativeBaseIsForTheFork`, `TestForkPRTargetsWorkspace` |
| The list with the registered forks has each pull request of the workspace and each fork pull request whose `base` `resolve.BranchTarget` reads as the workspace, in each order of arrival; a `base` that spells the workspace differently counts | `TestCacheEqualsResolve_review`, `TestForkPR_baseByAnotherSpelling` |
| A fork pull request with the URL of the workspace in `base` is listed, adopted and merged into the branch of the workspace, and its diff is against that branch, before and after the adoption, also when the `main` of the fork differs | `TestForkPR_urlBaseFullFlow`, `TestForkPR_diffOfAPullRequestThatIsNotAdopted` |
| The first diff of a pull request whose base and head are in two other repositories reads both sides into a new fork repository: the remotes are set one at a time, before the parallel fetches, because git locks the config file for each write | `TestResolveDiffContext_bothSidesInOtherRepositories` |
| `pr edit --base <url>#branch:<name>` of a fork pull request with a relative `base` keeps the item and brings it into the list of the workspace; an edit of `base` or `head` with no tip from the caller writes the tip of the new branch, so `pr show` gives no `updated` marker | `TestForkPR_repairEditKeepsItem`, `TestPRCreate_remoteForm` |
| With `commit.gpgsign` on, the commit of a squash, each commit of a rebase, the merge commit, the merge record, the retarget of a dependent, and the commits of `pr sync` and `pr rebase-stack` have a signature | `TestMergePR_signsItsCommits` |
| With `commit.gpgsign` on and a locked key, `pr merge` with the fast-forward strategy and of a fork pull request, `pr sync` with each strategy, also of a head that only fast-forwards, and `pr rebase-stack` give the error of the signature from the test signature, move no ref and write no item | `TestMergePR_lockedKeyMovesNothing`, `TestSyncPRBranch_lockedKeyMovesNothing`, `TestSyncPRBranch_fastForwardWithALockedKeyMovesNothing`, `TestStackSync_lockedKeyMovesNothing`, `TestStackSync_fastForwardWithALockedKeyMovesNothing` |
| `pr merge` refuses a pull request whose `base` is not of the workspace, and writes nothing | `TestMergePR_refusesOtherTarget`, `TestMergePR_foreignBase` |
| The author closes the own pull request whose `base` is in the upstream; the workspace refuses to close a fork pull request that is not for it | `TestClosePR_authorAndTarget`, `TestMergePR_foreignBase` |
| A relative `head` of a fork pull request is in the fork for `pr update`, the tips, the observations, the branch notifications, the known branches and the `Fork:` line of `pr show` | `TestForkPR_relativeHeadIsInTheFork`, `TestPRShow_forkLine`, `TestUpdatePRTips_headOfAForkRow` |
| The fetch writes the observations again after the fetch of the registered forks, so a pull request that a fork brings for the first time has the observation of its head after that fetch, and gives no branch notification when its head did not move | `TestFetch_observesTheHeadOfANewForkPullRequest` |
| A proposal edit writes the inherited `base` and `head` with the URL of the repository of the item | `TestEditPR_proposalQualifiesBranches` |
| A proposal edit writes the inherited `depends-on` and `closes` with the URL of the repository of the item | `TestEditPR_proposalQualifiesReferences` |
| The copy of an adopted fork pull request and its merge edit write a relative `depends-on` and `closes` of the original with the URL of the fork; the merge adopts the issue of the fork and closes the copy in the workspace; the TUI card and the links of the detail open a relative `closes` in the repository of the pull request, as `depends-on` | `TestAdoptPR_copyQualifiesReferences`, `TestMergePR_closesTheIssueOfTheFork`, `TestPRDetail_closesInTheRepositoryOfThePullRequest` |
| The cache keeps `head` as the message writes it, and a row with a qualified `head` from an older binary reads the same | `TestMessageToReviewItem_headIsTheText`, `TestProcessReviewCommit_crossRepoHeadKeepsText` |
| `pr merge` and `pr close` refuse a pull request for the workspace of a repository that is not the workspace or a registered fork, with `NOT_A_FORK`, and write nothing | `TestMergePR_refusesUnregisteredRepository`, `TestClosePR_authorAndTarget` |
| The merge, close and adopt keys of the TUI detail act as `pr merge`, `pr close` and `pr adopt` do: merge and adopt for a pull request for the workspace of the workspace or a registered fork, close also for the own pull request | `TestPRDetailKeys_targetOfTheWorkspace` |
| `pr sync` of a `base` in another repository rebases on the tracking ref of the git remote with that identity, and fails with `BASE_UNRESOLVED` when no remote has it | `TestSyncPRBranch_baseInAnotherRepository` |
| `pr sync` of a `base` in another repository refuses with `SYNC_FAILED` when a branch `_gitmsg-sync-base` exists, and keeps that branch; the merge commit and a conflict name the base as `<remote>/<branch>` | `TestSyncPRBranch_temporaryBranchAndBaseName` |
| `pr merge` and the TUI merge key merge the commit of the stored `head-tip` with each strategy, from the local branch, a tracking ref or the address of the fork; the `merge-head` of the record is that commit | `TestMergePR_mergesTheRecordedHeadTip` |
| `pr merge` reads the head branch as `pr update` records it; when the branch is not at the stored `head-tip`, the merge refuses with `HEAD_MOVED`, names the two tips and `pr update`, and writes nothing, before the adoption of a fork pull request; a pull request with no `head-tip` merges the tip of the branch | `TestMergePR_refusesAMovedHead`, `TestMergePR_noHeadTipMergesTheBranch` |
| When the commit of the stored `head-tip` is in the object store and the head branch on the remote is its ancestor, the `HEAD_MOVED` text says that the remote head is behind and names a push or a fetch, not `pr update`; `pr update` that moves `head-tip` to an ancestor of the stored one prints `head-tip moved back from <old> to <new>` on stderr, also with `--json` | `TestMergePR_refusesAMovedHead`, `TestPRUpdate_headTipMovedBack` |
| `pr merge` refuses a stored `head-tip` that is not 12 or more lowercase hex characters with `HEAD_NOT_FOUND` and the value, before the adoption and with no fetch, and compares a `head-tip` by its first 12 characters | `TestMergePR_refusesAHeadTipThatIsNoHash` |
| A head that is not on the remote or in the workspace gives `branch "<name>" not found locally`, and a fork that git cannot reach keeps the error of git, with no user information; neither adopts the fork pull request | `TestMergePR_headThatCannotBeRead` |
| `pr merge` refuses with `MERGE_FAILED` when a branch `_gitmsg-merge-tmp` exists, and keeps that branch, before the adoption of a fork pull request | `TestMergePR_temporaryBranchExists` |
| `--base` and `--head` of `pr create` and `pr edit` read a value with no `#` and a `:` as `<remote>:<branch>`: the relative form for the origin, else the identity of the fetch URL of the remote, with no user information for a `scheme://` URL other than `ssh://`, and `base-tip` is the tip of its tracking ref; a name that is no git remote, an empty remote or branch, and a branch with a `:` or a space are errors, and each other value is as before | `TestPRCreate_remoteForm`, `TestPRCreate_fullFormsUnchanged`, `TestRemoteBranchRef_identityOfTheRemote` |
| `pr create` prints `For:` with the repository of the `base` of each new pull request, and `pr show` when that is not the repository of the pull request; for a relative `base` in a clone with a git remote `upstream`, `pr create` prints a hint on stderr, also with `--json`; the `For:` line is not in `--json` output | `TestPRCreate_targetLines` |
| `pr list` prints one line on stderr with the count of all the open pull requests of registered forks that are for another repository, whatever the limit, also with `--json`; the forks with the identity of the git remote `upstream` do not count; not for a count of zero | `TestPRList_notForThisRepository` |
| The list with the registered forks applies its limit after the target filter, and loads more rows while fewer pull requests passed; its count equals the list, and the TUI pages over fork rows that are not for the workspace | `TestGetPullRequestsWithForks_limitAfterTheTarget`, `TestPRList_notForThisRepository`, `TestPRsPaging_overRowsNotForTheWorkspace` |
| The label of a base or a head in `pr list`, `pr stack`, `pr rebase-stack` and the TUI is `review.BranchLabel`, which calls `resolve.BranchLabel`; the page and the app label a branch pair with `resolve.BranchLabel` and `branchLabel` in `gs-resolve.js`, for this repository, and a head of the fork area in the fork. The label is the branch name when `resolve.BranchTarget` reads a branch of the repository of the pull request, the identity of a different repository with no scheme (`protocol.IdentityWithoutScheme`), a colon and the branch for a branch of that repository, so `https://forge.example/team/app#branch:main` is `forge.example/team/app:main` and a `local:` identity or a path stays as it is, and the reference as it is when it names no branch; the `Base`, `Head`, `For` and `Fork` lines of `pr show` keep the reference and the identity, and the TUI edit form starts with the reference, not with the label | `TestCorpus/branch_label.json`, `unit_resolve.js`, `TestBranchLabel`, `TestIdentityWithoutScheme`, `TestPRList_baseInAnotherRepository`, `TestPRToCard_baseInAnotherRepository`, `TestPREditForm_startsWithTheReference`, `TestSitePages_branchPairLinks`, `unit_resolve_adapters.js` |
| `--stack` matches the head of an open pull request of the workspace only, not a relative head of a fork pull request | `TestFindPRByHead_repositoryOfTheWorkspace` |
| A dependent of a pull request in a stack is a pull request whose `depends-on` names it by repository and hash, read by `resolve.RefTargets` in the repository of the row, and for a copy also in the repository of the original it adopts; a pull request of another repository with the same hash in a relative `depends-on` is no dependent | `TestGetStack_dependentNamesTheRepository`, `TestGetDependents_CollapsesAdopted` |
| The TUI edit form sends `base` and `head` only when the user changes them, so the edit that adopts a fork pull request keeps the URL of its `head`; the status line of a new pull request names the repository that it is for | `TestPREditForm_adoptingEditKeepsHead`, `TestPRCreatedText_namesTheTarget` |
| The choices of the `closes` field of the TUI pull request form are the open issues of the workspace on `gitmsg/pm`; an issue of another repository of the cache is no choice | `TestPRForm_closesChoicesOfTheWorkspace` |
| The TUI card, detail rows, stack links, feedback file link and merge, close and adopt gate read the repository of the row; the app names the fork for the head and this repository for the base of a pull request of the fork area, also in the file link and the commit link of a feedback | `TestPRLinks_relativeBranchOfTheRow`, `unit_resolve_adapters.js`, `unit_render_detail.js` |
| A pull request of the workspace has the mark `IsUnpushed` when its commit is on `gitmsg/review` and no branch of the push remote has it: each reader and each writer of a pull request sets it, with one read of git at most for each call, an edit of the import sets none, and the `--json` of `pr list`, `pr show` and `show` prints it; `review.UnpushedHeadsOf` reads the pull requests of a load of posts with no such mark | `TestUnpushed_eachReaderAndWriter`, `TestUnpushed_importWriteReadsNoSet`, `TestCLI_unpushedMarkInJSON`, `TestLibrary_unpushedMarkByTheLibrary`, `TestMarkUnpushedHeads_gitProcessesDoNotGrowWithThePosts` |
| The columns `draft` and `suggestion` of a review row and `branch_exists` of a branch observation hold the integers 0 and 1, and the row and the value give them as booleans; the labels of a pull request and of a feedback are the texts of the `labels` field in the order of the message, and none for a blank field | `TestReviewRows_draftAndSuggestionAreIntegers`, `TestBranchObservation_existsIsAnInteger`, `TestPullRequest_blankLabelsAreNone` |
