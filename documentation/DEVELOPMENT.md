# GitSocial Development

This file holds the rules of the work on GitSocial: the branch flow, the gates, the code rules and the directory structure; [ARCHITECTURE.md](ARCHITECTURE.md) holds the packages, the cache, the TUI and the rule tables of each area with no document of its own.

[Development](#development) · [Code Rules](#code-rules) · [Directory Structure](#directory-structure) · [Rules by area](#rules-by-area)

## Development

### Branching and builds

Development is trunk-based. `main` is the integration branch and stays linear; each feature is on a `feature/<name>` branch, rebased on `main` and merged fast-forward.

```bash
git switch main && git pull --ff-only                    # refresh before branching and after any merge
git switch -c feature/<name>
git fetch origin && git rebase main                      # keep current with main
git switch main && git merge --ff-only feature/<name>    # integrate
git branch -d feature/<name>
```

```bash
git worktree add .local/worktrees/<name> -b feature/<name> main   # a parallel branch in its own directory
ln -s documentation/DEVELOPMENT.md .local/worktrees/<name>/CLAUDE.md  # its instruction file
git worktree remove .local/worktrees/<name>                       # after the merge
```

```bash
go build -o bin/gitsocial ./cli/gitsocial     # the CLI
go build -o bin/ ./...                        # compile-check everything; mains land in bin/, never the repo root
bin/gitsocial tui
```

- `gitmsg/*` are content branches, not feature branches.
- A worktree for a parallel branch is at `.local/worktrees/<name>`, the same as a design note is at `.local/design/`.
- A new worktree gets its instruction file from the link `CLAUDE.md`: git ignores `CLAUDE.md`, so a checkout does not make it, and a session in the worktree reads the rules of its own branch.
- Give each parallel build a different output name, so one build does not overwrite the output of another.
- Put a review fix into the branch commit that it corrects; a fix for a change that is already pushed is a separate commit.
- Before the fast-forward, squash the branch to one commit per unit that a reader would revert alone: a change under about 30 lines that extends the previous commit folds into it, and the guide row goes into the commit that adds the behavior.
- If a branch changes the cache schema, run it with its own `--cache-dir`: the first binary that opens the shared `~/.cache/gitsocial/cache.db` reseeds it at the new version and keeps only the notification state, and older binaries then refuse it. To rebuild, delete the cache.

### Test and lint

`scripts/check.sh` is the gate, in two tiers: the quick tier (`--quick`) and the full tier. The pre-push hook runs the quick tier on each push that carries code, one time for the same content; run the full tier before you merge to `main` and at release. [TESTING.md](TESTING.md#tiers) tells what each tier runs.

```bash
scripts/check.sh --quick                    # the push tier
scripts/check.sh                            # the full tier
git config core.hooksPath scripts/hooks     # install the pre-push hook, once per clone
```

[TESTING.md](TESTING.md) has the seven stages and the failures of each, the guarded tests, the coverage ratchet with child processes, the environment variables and the artifact paths. Each baseline is a ratchet: a count can go down but not up, and `--update` accepts a lower count.

### Design notes

A branch that changes `core/objstore`, `core/site`, `core/gitmsg` or `core/cache`, or that changes what readers see during concurrent writes, where data is stored, or what the protocol writes, adds three steps to the [branch flow](#branching-and-builds).

- Before code: an approved design note, half a page in `.local/design/<feature>.md` while the branch is open, with these parts:
  - the invariants, each with the name of its test
  - who writes and reads each artifact, and under what guard
  - the accepted failure modes and their repair
  - what is out of scope
  - the status: the last gate that passed and what is open; the branch keeps it current, so a session that resumes reads one paragraph
- After the agent of the branch ends: one medium review of the branch against the note. Triage each finding by cause before you fix any of them: fix it, accept it and record it in the commit body, or defer it to an issue. No second full review.
- On merge, delete the note; each invariant remains as its test, a row in the reference tables of the owning doc, and a one-line comment where the code enforces it.

A change to the appearance of the site needs no note; it follows the rules in [STATIC-SITE.md](STATIC-SITE.md#design). A change of only an error text that no code or test compares, a log line, a comment or a test file in one of the four packages needs no design note.

Go back to the note, not to another fix, when one of these is true:

- a function is about to be rewritten a second time
- a finding is a consequence of a decision
- three findings share a cause
- a fix needs a concept that the guide does not describe

### Definition of done

A change is done when each of these lines is true; a review checks them in order.

- The prose, help text and comments follow [STYLE.md](STYLE.md); each comment is one line, and the reason for the change is in the commit body.
- The full tier is green on the branch before the fast-forward to `main`; it runs each test of the quick tier, so a session runs no quick tier before it.
- Each client that the feature affects is updated in the same branch, so the CLI, the TUI and the site get a feature at the same time.
- The guide says what the reader types or sees, the reference table carries the values, and a spec change goes into `specs/` first.
- A known limit that the change closes is deleted from its document, and a failure mode that the change accepts gets one sentence there.
- A change that needs a [design note](#design-notes) has its note, its one review and its triage recorded, and the note is deleted at merge.
- Each ratcheted number (a prose count, a lint ceiling, an import edge, a coverage floor) has moved toward its target or has not changed.
- A consolidation is done when the old function is deleted and a source gate refuses a second one; a step that adds the new function without the delete does not merge alone.
- A new source gate is proved by a mutation: the deleted form is put back at each former place, and the gate fails for each.
- A consolidation ends with a read of the code that lists each writer and each reader of its one fact.

### Working in a session

One set of rules for every session.

- Read the files a change touches in full before a note, a review or a fix. Do not work from search hits.
- Before a change, read the part that [Rules by area](#rules-by-area) names for its area, in full.
- One agent at a time, and one reader per file: the brief carries the decisions and the facts from the files the author of the note read, and names the files the agent can skip.
- A gate starts only after the agent of the worktree has ended.
- An agent does not run `scripts/check.sh`, `scripts/site-test.sh` or Chrome. It runs the [stages](TESTING.md#stages) by hand: the build, the vet, the source gates (`go test -count=1 -run 'TestLibrary_' ./library/core/gitmsg/`), the tests of each package that it changes, the lint, the import check and the prose check. The full tier runs all tests after the agent ends and the review.
- An agent and a gate have a home, a config, a cache directory and a git config of their own, and each binary of an agent has its own name and its own `--cache-dir`. No command goes to a real remote, a real bucket, a forge or a network host; the remote of a fixture is a local directory.
- Keep the log of each test run and each gate, and search it for `FAIL`, `panic` and `not ok`. An exit code is not sufficient.
- An agent changes no output and no stored value that the brief does not name. At a place that needs a decision that the brief does not give, it stops, leaves the place compiling in the simplest correct form and reports it.
- An agent stops a process by its id and does not use a bare `git stash`. It ends with a clean tree and no process of its own.
- A commit of an agent has the author of the commits of `main` and no attribution line.
- The report of an agent gives each commit and the tree state, each rule with its test and the log of its first failure, each output or stored value that changes, each place where the agent stopped, and each changed file that it did not read in full. A statement with no command and no full read behind it has the mark "(not checked)".
- A change that needs a [design note](#design-notes) gets the note first, then one medium review, findings triaged by cause.
- Each branch that changes code merges on a green full tier, a mechanical change too, which needs one review and no design note; the tiers are in [Test and lint](#test-and-lint).
- A branch that changes only `specs/` merges on a green prose check, a green `scripts/spec-links.sh` and one review, because no test reads the text of a spec. A change in `documentation/` needs the quick tier, because tests and `scripts/import-graph.sh` read it.
- A finding of a review or a survey is a hypothesis until a test fails for it. Write the test against the old code first; if the test does not fail, the finding is false, and nothing changes for it.
- A fix from a review has the same test first, also when the session writes the fix.
- An equality test reads the result of the real reader, and it has no list of accepted differences.
- A fold of two functions starts with an equality test of the two on the same rows. If the test fails, the two functions stay, and the guide records the inputs.
- Before a suite is deleted, each assertion that it makes on a caller of a rule moves to a test that stays, and a broken line of the caller proves that test.
- A rule that is copied from the cache is checked against the spec before the copy.
- Each commit has a body; [STYLE.md](STYLE.md) has the register and the examples.
- A commit whose net new comment lines outnumber its added code lines fails the push, unless it changes only documentation.
- The branch flow is in [Branching and builds](#branching-and-builds), and the closing list is [Definition of done](#definition-of-done).

## Code Rules

### Layers

```
cli/gitsocial
  library/tui
    library/client, library/import, library/proposals
      library/extensions/*
        library/core/*
          stdlib and the modules in go.mod
```

Each layer imports only the layers below it. `core` imports nothing above itself. Two standing exceptions:

- Extensions import each other: `pm`, `review`, `release` and `memo` import `social` for comments, and `review` imports `pm` for the issues a pull request closes.
- Each extension's `nav.go` imports `tui/tuinav` to register its navigation items. Nothing else in `extensions` imports `tui`.

Inside `core` the packages form a stack, and each imports only what is below it: `log`; `protocol`, `text`, `result`; `resolve`; `cache`, `git`; `storage`, `gitmsg`, `identity`; `settings`, `notifications`; `fetch`; `objstore`, `search`; `site`. `scripts/import-graph.sh --check` reads this sentence and fails on an edge against it. A sub-package sits in its parent's tier, and an edge between a sub-package and its parent is exempt. With no argument the script prints the current edges.

### Do

- Read the relevant spec first: `specs/GITMSG.md`, `specs/GITSOCIAL.md`, `specs/GITPM.md`, `specs/GITRELEASE.md`, `specs/GITREVIEW.md`.
- Follow [STYLE.md](STYLE.md) for prose, help text, comments and commits.
- Start each file with a one-line header comment (`// commits.go - Git commit operations`) and each function with a one-line comment.
- Prefer functions to methods. Methods are for interfaces and for Bubbletea models in `tui`.
- Wrap errors with context: `fmt.Errorf("context: %w", err)`.
- Use `cache.ExecLocked` and `cache.QueryLocked` for every database operation.
- Check for an existing type or function before adding one.

### Never

- Run git from an extension; extensions use `core/git`.
- Create a type for a single use.
- Add package-level mutable state outside the seams below. New state takes a new row and a reason.
- Skip error handling.
- Name a local test repository, or a real tag, hash, email or token, in code or in a commit; use a placeholder.
- Name a path under `.local/` or a scratch path in code, a comment, a commit or a document other than this one.

| Package | Mutable package-level state |
|---|---|
| `core/git` | the executor seam, the command timeout, the s3 helper alias memo |
| `core/gitmsg` | the config memo of each directory and its count of clears, the set of configs that cannot be read whose warn line the process logged |
| `core/cache` | the database singleton and the lock of its pool, the extension schema registry |
| `core/log` | the process logger, which `log.Init` also makes the default logger of `slog` |
| `core/notifications` | the provider registry |
| `core/identity` | the in-flight map, the DNS policy flag, the client of the domain source that `identity.SetDomainClient` sets for a test |
| `core/identity/forge` | the forge registry, the token of `gh auth token` with the time of its read |
| `core/objstore` | the two credential warn-once flags |
| `extensions/review` | the fetched-refs memo |
| `tui/tuicore` | the theme struct, the registries (contexts, views, cards, nav targets, message handlers), the width-margin flag |
| `tui/tuicore/diff` | the background-suppression flag |

### Patterns

```
Core packages (cache, git, protocol)  return error
Extension public API (social.*)       return Result[T], built with result.Ok and result.Err
Internal helpers                      return error
```

- Convert to `Result[T]` at the API boundary. A reader that decides on a code names its constant: the CLI gives exit code 2 for `result.InvalidArgument`, the TUI and `memo` read the codes of `social`, and the import reads the code of `pm`; the CLI and the TUI show the text of the error.
- A reader that finds no row gives `cache.ErrNotFound`, the value of `sql.ErrNoRows`; outside `core/cache`, no file names `sql.ErrNoRows` (`TestLibrary_oneNotFound`).
- A batch operation that continues on failure logs the failure instead of returning it.
- An intentionally ignored error carries a comment.
- A git call with standard input (`execGitWithStdin`), a transfer (`git.ExecGitTransferContext`) and the raw reader of commits (`git.ReadRawCommits`) start a real process and do not go through the executor seam of `core/git`. A tree commit with `git.Signed` and the commit of `git.CommitIndex` start the signing process of `core/git`: a session of its own, no `GPG_TTY`, an askpass program that fails and a wait delay, so a signing program does not wait at a prompt. The message of a tree commit and of a `git commit` goes to git on standard input, so the argument limit of the system does not limit it (`TestCommitTree_equalsTheArgumentForm`); outside the signing process it goes through the executor seam. `core/objstore` and `core/site` start git with their own `exec.Command`.
- One `*cobra.Command` per file under `cli/gitsocial/`, registered in `init()`.
- A CLI command returns its exit code as an error through `RunE`, and `main` exits once. A `RunE` that returns another error wraps it with `failError`, because `main` gives each other error the usage and exit code 2 of an error of cobra. Each runnable command sets `Args`, `cobra.NoArgs` when it takes none.
- A runnable CLI command declares what it needs with `Annotations: needs(...)`: nothing, a repository, or the items of the workspace; the root hook checks it, and for the items it syncs the workspace.
- A CLI flag with a set of values checks its value with `enumFlag`, and a date flag reads its value with `dateFlag`, before the command does its work.
- With `--json`, a CLI command prints its result with `PrintJSON` or its error with `PrintError`, one document on stdout; a warning or a hint goes to stderr.
- A client (the CLI, the TUI and the site scripts) calls a named reader or writer of the library. `TestLibrary_clientsUseTheLibrary` holds the count of each raw git call, program, SQL access, message parse (a read of the header, a section or the trailers of a message) and declared script copy of a file, and a count goes down only; a parse by hand and a copy with no comment pass.
- A TUI view implements the `View` interface (`Update`, `Render`), with examples in `library/tui/tuicore/`.

### The workspace value

A function below a command works on one value, `gitmsg.Workspace`: the directory, the git root, the common git directory, the identity, the fetch and push addresses of the origin, the registered forks, the user email, the value of `commit.gpgsign` and the time of the command. `gitmsg.ReadWorkspace` is the one function that reads it, with three git processes. The common git directory (`ws.CommonDir`) holds the refs of each work tree of a repository; the `rev-parse` of the root gives it in absolute form, so a linked worktree has the directory of its main tree, a bare repository has itself for each spelling, and a directory that is no repository has its absolute clean path.

- The directory level (`core/git`, `core/gitmsg`, `core/cache`, `core/objstore`, `core/storage` and the other `core` packages that know no workspace) takes a directory. The workspace level (the extensions, `core/fetch`, `core/notifications`, `core/search`, `core/site`, `client`, `import` and `proposals`) takes the value as its first parameter, and gives `ws.Dir` to the directory level. A directory that is not the workspace has a name that says which one.
- The root hook of the CLI reads the value into the config of the command. `import` reads it again after its prompt, `mirror` and `serve` read it for each step or loop, and `import.Run` returns the value that it reads at its end, so the fetch after a long import has the time after it.
- Each load or action of the TUI reads the value in its command and sends it with its message, and a view can read it in `Activate`. A view keeps the value of its last load, and a render reads no value.
- A function that changes what the value holds returns the new value: `gitmsg.FetchWorkspaceStateRefs`, `gitmsg.AddWorkspaceForks`, `fetch.FetchAll`, `client.Fetch` and `import.Run`.
- The time of a command and the stamp of a row that a function of the workspace level stores use `ws.Now`. The relative time text of `social.FormatRelativeTime` and of `memo.FormatAge` also uses `ws.Now`.
- A duration, a timeout and a log line use the clock. The stamp of a row of the directory level (`last_fetch`, `fetched_at`, a binding) and the set time of a notification level also use the clock, and so does the relative time text of `tuicore.FormatTime` ([Render](ARCHITECTURE.md#render)).
- `gitmsg.WorkspaceAndForks` and `gitmsg.IsWorkspaceOrFork` are the one definition of the workspace and its forks.

| Rule | Test |
|---|---|
| Only `ReadWorkspace` reads the identity, the forks and the user, and only a command calls it | `TestLibrary_oneWorkspacePerCommand`, with an empty list |
| One `notifications` call reads the user email and the forks one time, with the providers of each extension | `TestGetAll_opensNoWorkspace` |
| In the TUI, a fork that is registered after the start is in the next load of the pull request list | `TestPRsLoad_seesANewFork` |
| In the TUI, one load of the posts of a list reads the value one time for its page and its count | `TestListPosts_loadReadsTheWorkspaceOnce` |
| A change of the origin is in the next command of the same process | `TestReadWorkspace_readsTheOriginEachTime` |
| The address of an origin with user information keeps it, the identity has none, and the push goes by the remote name | `TestReadWorkspace_addressKeepsUserInformation` |
| A hook after a fetch gets the workspace and the storage directory as two typed parameters | `TestPostFetchHook_getsTheWorkspace` |
| `ws.Sign` is the last `commit.gpgsign` of the one config read, as git reads a boolean: a key with no value, `true`, `yes`, `on` and an integer that is not 0, with an optional `k`, `m` or `g`, in any case; each other text is false. `gitmsg.SigningOf` gives `Unsigned` for an import, else `Signed` when `ws.Sign` | `TestReadWorkspace_sign`, `TestSigningOf_importIsUnsigned` |
| The address and the email are those of `git ls-remote --get-url` and `git config user.email`, with `insteadOf` and its ties, an empty `url`, an include and the global config | `TestReadWorkspace_addressAndEmailEqualThePresentReaders`, `TestReadWorkspace_addressEqualsGit`, `TestReadWorkspace_emailOfEachConfigScope` |
| The root is that of `git rev-parse --show-toplevel`, else the directory | `TestReadWorkspace_rootOfTheWorkTree` |
| The common git directory is that of `git rev-parse --path-format=absolute --git-common-dir`, one for a work tree, a subdirectory, a linked worktree, the `.git` directory and each spelling of a bare repository; a directory that is no repository gives its absolute clean path | `TestReadWorkspace_commonGitDir` |
| A repository is the workspace or a fork by its identity, or by the `NormalizeURL` of its address | `TestIsWorkspaceOrFork_equalsEachFormOfItsCallers` |
| An import returns the value with the forks that it registers, read at its end | `TestRun_returnsTheValueAfterTheForks`, `TestRun_returnsTheValueReadAtItsEnd` |
| A `core/git` call works in its directory: each git process that it starts has none of `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES` and `GIT_NAMESPACE` of the environment, and the root hook of the CLI removes them from the process for each command but the remote helper | `TestGitEnv_removesTheRedirectVariables`, `TestCLI_personalSettingWithARelativeGitDir`, `TestCLI_personalSettingWithAnAbsoluteGitDir`, `TestS3Helper_readsThePersonalSettings`, `TestCLI_siteGitUsesTheDirectoryWithAnAbsoluteGitDir` |
| Outside `core/git`, `core/objstore` and `core/site`, no file sets or removes a redirect variable, or has a literal that starts with one and `=`; `git.UnsetRedirectEnv` removes them | `TestLibrary_redirectEnvOnlyInGit` |

## Directory Structure

```
gitsocial/                     # module github.com/gitsocial-org/gitsocial
├── cli/gitsocial/             # the CLI; builds the binary
├── cli/gitsocial-notifier/    # the executable of GitSocial.app; cgo on darwin only
├── library/
│   ├── core/
│   │   ├── git/               # git operations
│   │   ├── protocol/          # GitMsg parsing and refs
│   │   ├── resolve/           # the read rules of a set of messages, as pure functions
│   │   ├── gitmsg/            # protocol-level storage (config refs, lists, forks, push)
│   │   ├── cache/             # SQLite
│   │   ├── storage/           # bare repo management
│   │   ├── objstore/          # S3 client and the s3:// remote helper
│   │   ├── site/              # the static site: its assets, artifacts and pages
│   │   ├── fetch/             # fetch orchestration and processing
│   │   ├── identity/          # identity verification; forge/ holds the forge adapters
│   │   ├── notifications/     # notification aggregation
│   │   ├── search/            # cross-extension search
│   │   ├── settings/          # user settings and config paths
│   │   ├── log/, text/, result/
│   ├── extensions/            # social, pm, release, review, memo
│   ├── proposals/             # cross-repo proposals: accept and decline
│   ├── import/                # forge import; github/ and gitlab/ adapters
│   ├── client/                # the fetch and push sequences the thin clients run
│   ├── tui/                   # TUI
│   └── internal/testutil/     # shared test fixtures
├── documentation/
├── scripts/                   # check.sh, prose-check.sh, import-graph.sh, test.sh, coverage.sh, release.sh, bundle-darwin.sh, install.sh, site-test.sh, site-shots.sh, site-coverage.sh
└── specs/
```

Outside the tree:

```
~/.config/gitsocial/           # honors XDG_CONFIG_HOME
├── credentials.json           # S3 credentials per endpoint host
└── personal/                  # the personal bare repo: settings and personal memos (GITSOCIAL_PERSONAL_REPO overrides)

~/.cache/gitsocial/            # --cache-dir overrides
├── cache.db                   # SQLite
├── cache.lock                 # shared by each open pool, exclusive during a reseed
├── open.lock                  # serializes the version probe of each open
├── repositories/              # bare clones of followed repositories
├── forks/                     # bare clones of registered forks
├── imports/                   # per repository URL: the import mapping, the avatar memo and the avatar store
├── click/                     # <pid>-<start>.sock of each running TUI on macOS and Linux, the target of a click on its desktop message
└── memo/session/              # session memo repos
```

## Rules by area

The rules of each area are in one part of ARCHITECTURE.md or in the document of the area. Before a change in an area, an agent or a person reads the named part in full, with its known limits. Each rule row names its test, so a change that breaks a rule fails at the gate.

| Before you change | Read in full |
|---|---|
| A function below a command, the workspace value, the time of a command | [The workspace value](#the-workspace-value) |
| An import between packages | [Layers](#layers) |
| A comparison of two emails, the key of a person | [The key of a person](ARCHITECTURE.md#the-key-of-a-person), with its known limits |
| The cache schema, the lists of a workspace, a reseed, a stale row | [Cache](ARCHITECTURE.md#cache) and [Schema](ARCHITECTURE.md#schema) |
| An edit, a version, a proposal, the accept, an adoption | [Schema](ARCHITECTURE.md#schema), with the known limits of the accept |
| The timeline action of a commit, a resolved view | [Resolved views](ARCHITECTURE.md#resolved-views) and [SOCIAL.md](SOCIAL.md#timeline-actions) |
| A reference, an identity, an address, user information, a state ref | [Refs and keys](ARCHITECTURE.md#refs-and-keys), with its known limits |
| The fetch of a followed repository or a fork | [Fetch rules](ARCHITECTURE.md#fetch-rules), with its known limits |
| The workspace sync, the home branch, the author time of an edit, the order and the pages of a list, the source of a search | [Workspace home branch](ARCHITECTURE.md#workspace-home-branch), with its known limits |
| The tables and the imports of an extension, an extension config, a site key, the field values of a writer | [Extension rules](ARCHITECTURE.md#extension-rules) to the end of [Config and field values](ARCHITECTURE.md#config-and-field-values), with their known limits |
| A thread, a comment, the counts of an item | [Rules of SOCIAL.md](SOCIAL.md#rules) |
| An issue, a milestone, a sprint, a board, a pm link | [PM.md](PM.md), with its Rules and their known limits |
| A pull request, a feedback, the review summary, a merge | [REVIEW.md](REVIEW.md), with its Rules and their known limits |
| A release, an artifact, an LFS object, a memo, a tag, the search grammar | [Tags and search](ARCHITECTURE.md#tags-and-search), with its known limits, [RELEASE.md](RELEASE.md) and [MEMO.md](MEMO.md), each with its Rules and its known limits |
| The import from a forge | [Import](ARCHITECTURE.md#import), with its known limits |
| A notification | [NOTIFICATIONS.md](NOTIFICATIONS.md), with its known limits |
| A TUI view, a form, the refresh after a data change | [TUI](ARCHITECTURE.md#tui) with [Refresh](ARCHITECTURE.md#refresh) and its known limits, [TUI-KEYS.md](TUI-KEYS.md) and [TUI-TESTS.md](TUI-TESTS.md) |
| A CLI command or its help | [CLI.md](CLI.md) and the document of its extension |
| The static site and its app | [STATIC-SITE.md](STATIC-SITE.md), with its [Invariants](STATIC-SITE.md#invariants) |
| The S3 remote, a bucket | [S3.md](S3.md), with its known limits |
| A test, a gate, a baseline | [TESTING.md](TESTING.md) |
| Prose, help text, a comment, a commit | [STYLE.md](STYLE.md) |
