# Testing

GitSocial tests run through the gate, `scripts/check.sh`, in two tiers, and through the release and coverage scripts in `scripts/`.

[Tiers](#tiers) · [Stages](#stages) · [Corpus](#corpus) · [Guarded tests](#guarded-tests) · [Coverage](#coverage) · [Beyond the gate](#beyond-the-gate) · [Platforms](#platforms) · [Environment](#environment) · [Artifacts](#artifacts)

## Tiers

`scripts/check.sh` is the gate, in two tiers. `--quick` runs every test except the guarded ones; the pre-push hook runs it on every push that carries code, and skips a push of `gitmsg/*` data alone. Without `--quick`, the gate sets `GITSOCIAL_TEST_FULL=1` so the guarded tests also run, then writes the coverage profile and checks the floors. Run the full tier before merging to `main` and at release.

| Tier | Command | Runs |
|---|---|---|
| quick, the push tier | `scripts/check.sh --quick` | stages 0 to 5, every test except the guarded ones |
| full | `scripts/check.sh` | the same stages with the guarded tests, then the coverage floors |

```bash
scripts/check.sh --quick                    # the push tier
scripts/check.sh                            # the full tier
scripts/check.sh --skip-lint                # allow a missing golangci-lint; not a gate run
scripts/check.sh -short ./...               # extra args go to the test stage; a smoke run, not a gate run
git config core.hooksPath scripts/hooks     # install the pre-push hook, once per clone
GITSOCIAL_SKIP_GATE=1 git push              # skip the gate once
```

A missing `golangci-lint` fails unless `--skip-lint` is passed. A missing `node` fails stage 5, and no flag permits it. Install golangci-lint v2 or newer; a v1 binary refuses `.golangci.yml`, which is `version: "2"`.

```bash
brew install golangci-lint
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
```

`-short` skips the real-git subtests. Every script under `scripts/` prints its usage for `-h`.

## Stages

The full tier runs seven stages, the quick tier the first six.

| Stage | Command | Fails on |
|---|---|---|
| 0 | `scripts/prose-check.sh` | a [STYLE.md](STYLE.md) rule count above `scripts/prose-baseline.txt`, a commit subject over 72 characters, or a section link in `specs/` with no heading (`scripts/spec-links.sh`) |
| 1 | `scripts/import-graph.sh --check` | an upward import edge missing from `scripts/import-baseline.txt`, a package over 15,000 non-test lines, or a `core` package importing one at or above its tier |
| 2 | `go vet -tags bench ./...` | a vet finding |
| 3 | `golangci-lint run --build-tags bench ./...` | a lint finding |
| 4 | `scripts/test.sh ./...` | a failing test; the full tier adds `-coverpkg=./...` and writes the profile |
| 5 | `scripts/site-test.sh --unit` | a failing `unit_*` suite of the site app, or no `node` on the PATH; the suites need no fixture, no server and no Chrome |
| 6 | `scripts/coverage.sh --check` | a package more than 2.0 points under `scripts/coverage-baseline.txt`; the full tier only |

Stage 1 reads the core stack sentence from [DEVELOPMENT.md](DEVELOPMENT.md#layers), and fails when that sentence names a `core` package that does not exist or misses one that does.

Each baseline takes `--update`, which accepts the current numbers; use it for a count that fell. `funlen` and `gocognit` in `.golangci.yml` hold the current largest function length and highest complexity, and a threshold only moves down.

```bash
scripts/prose-check.sh --list <rule>        # the offending lines of one rule
scripts/prose-check.sh --update             # accept the lowered counts
scripts/import-graph.sh                     # the per-package size, fan-in, fan-out and churn report
scripts/import-graph.sh --update            # accept the current upward edges
```

The report marks an edge against the core stack with `!`.

## Corpus

The corpus is the set of cases of the read rules in `core/resolve` and of the message parser in `core/protocol` (`ParseMessage`, `ExtractCleanContent`, `UnquoteContent`, `ExtractTrailers`), at `library/core/resolve/testdata/corpus/`, one JSON file for each function. A case has `name`, `fn`, `in` and `want`: a person writes `name`, `fn` and `in`, and the Go test writes `want`. The Go function is the reference, and the `gs-resolve.js` function of the same name (`Items` is `items`) must give the same `want`. The corpus holds six families of rules: the message parser, the rules of one message, social, pm, review, and the family of releases, memos, state refs and search. An equality test holds the cache readers of a family to `resolve`, and the caller of a rule that builds a shape or reads data, an adapter, has its test in its own package or suite.

A change to a read rule goes in this order: the corpus case, the Go function, the JavaScript function, the cache call or the equality test, then each client. A new reader of a rule calls the function.

```bash
go test ./library/core/resolve -update             # write the want of each case from the Go function
go test ./library/core/resolve -run TestCorpus     # the Go runner
node library/core/site/sitetest/unit_resolve.js    # the JavaScript runner
```

| Test | Stage | Fails on |
|---|---|---|
| `TestCorpus` | 4 | a Go result that differs from `want`, or a case with no `want` |
| `TestCorpus_coversEachFunction` | 4 | an exported name of `core/resolve`, or a function of the message parser of `core/protocol` (`ParseMessage`, `ExtractCleanContent`, `UnquoteContent`, `ExtractTrailers`), with no adapter or no case |
| `TestCacheEqualsResolve_core` | 4 | a cache state of an `Items` case, in each order of `testutil.ArrivalOrders` (each commit alone in the given and the reverse order, and one fetch batch for each branch, the newest first), that differs from `resolve.Items` |
| `unit_resolve.js` | 5 | a `gs-resolve.js` result that differs from `want`, or an `fn` with no function in `gs-resolve.js` |
| `unit_parse_linear.js` | 5 | a parse of `GSR.parseMessage`, `GSR.extractCleanContent` or the adapters of `gs-core.js` that takes 50 ms or more on a long run of spaces or key characters, a trim that differs from Go's `strings.TrimSpace`, or a `GSR.messageHeader` that differs from the header of `GSR.parseMessage` |
| `TestTimeline_equalsTheDefinition` | 4 | a `resolve.Timeline` that differs from `mergeHidesClose` over each merge on a generated set of merges and closes, or a `timeline.json` that does not hold the first six sets |
| `TestTimeline_candidatesOfAClose`, `unit_timeline_merges.js` | 4, 5 | a close of the timeline that tests a merge of another person, or one outside the 60 seconds before the close, in Go or in `gs-resolve.js` |
| `unit_resolve_pure.js` | 5 | a `gs-resolve.js` whose source names `fetch`, `document`, `window`, `localStorage`, `setTimeout`, `Math.random`, `Date.now` or `new Date()` outside a comment, or that does not load and give each `want` in a context with no global |
| `TestResolve_pureImports` | 4 | a `core/resolve` import that is not `protocol`, `text` or a pure standard package, a call of `Now`, `Since` or `Until` on the `time` import under any name, or a package variable other than `FixedFields` |
| `TestLibrary_oneWorkspacePerCommand` | 4 | in the non-test source of `library/` and `cli/`, a package that is in no level or in two levels, or a new violation of one of eight rules: a read of the identity, the forks or the user outside `gitmsg.ReadWorkspace`, or of the git root in the workspace level, a second `gitmsg.ReadWorkspace` in one function or one outside the CLI, the TUI and a `gitmsg` function that returns the value, a workspace parameter or field of the workspace level named as a piece of the value in any case, a `gitmsg.Workspace` in a `core` package below the line, a directory argument of a git call that is not a `Dir` field or a named other directory, a clock read that is not a duration, a timeout or a log line, a dot import of `time`, `git` or `gitmsg`, or a `gitmsg.Workspace` composite literal outside `gitmsg`, or a line in `testdata/workspace-todo.txt`, which stays empty |
| `TestLibrary_typedKeys` | 4 | in the non-test source of `library/` and `cli/`, outside the packages of git objects, of forge commits and of the site, a new violation of one of three rules: a parameter or a named result of a function that is not on the allowed list with its reason, named as a hash (a string whose name holds `hash`, or `sha` as a name part, in any case, or a role name such as `editHash`), or, with a repository name in the same list, a string named `prefix`, `id`, `h` or `commit`; a place that makes a `cache.RowKey` (a literal, a `var` with no value, `new`, a conversion, a named result or a struct field) outside the listed makers and fields; or a struct type with a repository field and a hash field that is not on the frozen list; an entry of an allowed or frozen list that is not in the code; and a list of the violations of today that is not sorted or has a duplicate line |
| `TestLibrary_repoIDKeys` | 4 | in the non-test source of `library/` and `cli/`, a new violation of one of four rules: a parameter, a named result or a struct field of type `string`, `*string`, `[]string`, `...string` or a map with a `string` key, outside the excluded packages and the listed names, whose name holds `url` in any case or has `repo`, `repos`, `repository`, `repositories`, `identity`, `identities`, `fork` or `forks` as a name part, and whose last name part is not `dir`, `path`, `root`, `name` or `expr`; a conversion to `protocol.RepoID` outside the listed readers; a `protocol.NormalizeURL` of a `string(...)` conversion outside `protocol.IdentityOf`; or a `string(...)` of a call of `protocol.NormalizeURL` or `protocol.IdentityOf`; an entry of an allowed list that is not in the code; and a line in `testdata/repo-id-todo.txt`, which stays empty |
| `TestLibrary_siteReadsThroughResolve` | 4 | in the non-test source of `library/core/site`, with an empty list: a call of `time.Parse`, `protocol.ParseRef` or `protocol.StripRepoFromRef`, a regexp, also one joined by `+`, that captures the hash of a reference or the name of a branch, a strings call with an argument, a literal or a text joined by `+`, whose whole text is `#commit:`, `commit:`, `#branch:`, `branch:` or `cancel`, a compare of the `Ref` of a section in either order, a compare of a state with `canceled` or `cancelled`, a read of the `Metadata` of a reference outside `protocol.UnquoteContent`, or a read of a `type` field outside `resolve.ItemType`; `TestLibrary_siteReadsThroughResolve_samples` holds that each rule refuses its sample and accepts the read through the owner |
| `unit_one_reader.js` | 5 | in each `.js`, `.mjs` and `.html` file of `assets/` and its directories other than `gs-resolve.js`, outside one listed line of `gs-upgrade.js`: a regexp that captures the hash of a reference or the name of a branch, `Date.parse`, a `.ref` compared in either order, a header type read outside `GSR.itemType` (`h.type`, `header.type`, `header?.type`, `header["type"]` or `{ type } = x.header`), `#commit:` or `#branch:` as the argument of `indexOf`, `lastIndexOf`, `split`, `startsWith`, `endsWith` or `includes` or by its length, the text `cancelled`, `startsWith("cancel")`, two git trailer keys of `protocol.ExtractTrailers` joined by `|`, or the open default of a value whose last name is `state` outside `GSR.itemState` (`x || "open"`, `x ?? "open"`, `x && x !== "open"` in each order, `!x || x === "open"`, `x ? x : "open"`, `x === undefined ? "open" : x` or `{ state = "open" } =`), so the default of a filter, a flag or a class passes, and so do a default under another name, on the next line or through a constant, and `!x || GSR.isOpen(...)`; a label of a version of a history outside `GSR.historyLabels`: a line with two of the strings `"original"`, `"current"` and `"latest"`, or a line with one of them and a first or last index (`=== 0`, `x - 1`) or the `v<n>` form (`"v" +`, `` `v${` ``) on that line or the line before, so one of the strings of another fact passes, such as a release chip `"latest"`, a class `"current"` or the header field `"original"`, and so do the words as two constants on two lines and an index two lines before the word; a listed line that is not in the assets, a skipped file that is not there or has no hand reader, or a script asset of the app that it does not read; its self-test holds that each rule refuses its sample, the body of the deleted `versionLabel` of `gs-render.js` included, and accepts the read through `GSR`, five defaults of a filter, a flag or a class and eight lines of another fact with one of the label strings; it runs with the other `unit_*` suites of `scripts/site-test.sh --unit`, and `runner.js` fails when a `unit_*` or `verify_*` file is not in its list |
| `TestLibrary_effectiveColumns` | 4 | in the non-test source of `library/` and `cli/`, outside `core/cache/db.go` and `core/cache/commits.go`, a string that names `origin_author_name`, `origin_author_email`, `origin_time`, `display_author_name`, `display_author_email` or `display_time`: a query reads the `effective_*` columns for the shown author and the `actor_*` columns for the actor |
| `TestLibrary_actQueriesReadTheActor` | 4 | in a string of the non-test source of a `provider` file of `library/extensions` and `library/core/notifications`, and of `notification.go` and `activity.go` of `social`, a shown column: `v.author_name`, `v.author_email` or `v.timestamp` of a resolved view, or `effective_author_name`, `effective_author_email` or `effective_timestamp`, other than `LOWER(<alias>.effective_author_email) = ?`, the compare of the author of the target item with the user: a notification reads the actor columns. The gate matches that compare by its text and not by its place, so the same text in a select list or inside `NOT (...)` passes. A shown column of a view under another alias than `v`, a query in another file, and the git columns `author_name`, `author_email` and `timestamp` of `core_commits` under another alias than `v` pass |
| `TestLibrary_oneShownAuthor` | 4 | in the non-test source of `library/` and `cli/`, outside `core/protocol`, `core/resolve` and `core/cache`, a call of `protocol.OriginDisplayAuthor`, `protocol.EffectiveAuthor`, `protocol.EffectiveTime` or `resolve.Adopted`, a call of `tuicore.FormatOriginAuthorDisplay` outside `util_origin.go`, a read of `AuthorName`, `AuthorEmail` or `Time` of an origin (a field `Origin`, a call of `protocol.ExtractOrigin`, a literal of `protocol.Origin`, or a local name of that type or assigned from one of them), a read of the deleted fields `OriginalAuthor` and `OriginalTime`, or the text `origin-author-name`, `origin-author-email` or `origin-time` as the key of an index, outside the listed places; and a listed place that is not in the code; `TestLibrary_oneShownAuthor_samples` holds that each rule refuses its sample |
| `TestCacheEqualsResolve_shownAuthorAndTime`, `TestCacheEqualsResolve_actor` | 4 | a shown column of a row of `display_author.json`, `display_time.json`, `actor.json`, a virtual row or an origin name with no email that differs from `resolve.DisplayAuthor` and `resolve.DisplayTime`, or an actor column that differs from `resolve.Actor` |
| `TestLibrary_headerTextInProtocol` | 4 | in the non-test source of `library/` and `cli/`, outside `core/protocol` and the fixtures of `internal/testutil`, a string with `GitMsg:` or with `GitMsg-` and a letter: `protocol.FormatMessage` builds each message, and `protocol.ParseMessage` and `protocol.HeaderLineStart` read it |
| `TestLibrary_sectionTimeByRefTime` | 4 | in the non-test source of `library/` and `cli/`, outside `core/protocol`, a `Time` of a `protocol.Ref` literal that is not a call of `protocol.RefTime` |
| `TestLibrary_retractionByProtocol` | 4 | in the non-test source of `library/` and `cli/`, outside `core/protocol`, a map literal key `"retracted"` with a string value, or an assignment to an index `"retracted"`: `protocol.RetractionMessage` writes each retraction |
| `TestLibrary_referenceTextByCreateRef` | 4 | in the non-test source of `library/import`, `library/tui`, `library/extensions/social` and `cli/`, a `"#commit:"` or `"#branch:"` literal that is an operand of `+` or an argument of `fmt.Sprintf`, outside three listed functions: a display link of the TUI, the list member and a display line of the CLI; and a listed function that is not in the code |
| `TestLibrary_personKey` | 4 | in the non-test source of `library/` and `cli/`, outside `core/resolve`, a new violation of one of three rules: a `strings.EqualFold`, `strings.ToLower`, `strings.ToUpper`, `slices.Contains` or `slices.Index` of, an `==` or `!=` with, or a map index by a name whose last part is `email`, `emails`, `assignee`, `assignees`, `reviewer` or `reviewers` in any case, or by a local assigned from such a name, other than with `""` or `nil`, and an `==` or `!=` with a call around such a name that is not of `core/resolve`; a call of `text.InCSV`; or an SQL text that compares, groups or counts a column whose name ends in `email` with no `LOWER(` around it, or compares it with `COLLATE NOCASE`, other than an assignment; an entry of the allowed list that is not in the code; and a line in `testdata/person-key-todo.txt`, which stays empty |
| `TestLibrary_sectionReadThroughResolve` | 4 | in the non-test source of `library/` and `cli/`, outside `core/protocol` and `core/resolve`, a compare, an assignment or a switch of the `Ref` of a reference section (a name of type `protocol.Ref` or the value of a range over a `[]protocol.Ref` parameter or `References`), its `Ref` as an argument of a call that is not of `core/resolve`, or a `time.Parse` of its `Time`, outside one listed function; and a listed function that is not in the code |
| `TestLibrary_defaultTypeOfResolve` | 4 | in the non-test source of `library/` and `cli/`, outside `core/resolve`, a call of `resolve.DefaultType`, or `post`, `issue`, `pull-request`, `release` or `memo` (a literal, a constant with that value or a type conversion of one) in a `:=` to a name that a later `=` gives a value that is not a literal, assigned or returned in the body of an `if x == ""`, as the last argument of `cmp.Or` or in a case of an extension name, outside the listed functions; and a listed function that is not in the code |
| `TestLibrary_oneStateDefault`, `TestLibrary_oneStateDefault_samples` | 4 | in the non-test source of `library/` and `cli/`, outside `core/resolve`, for a value whose text has the word `state` and neither `filter` nor `flag`: a `cmp.Or` whose last argument is `open` (a literal, a constant with that value or a conversion of one), an `if x == ""` or `if len(x) == 0` that assigns or returns it, an `if x != ""` that returns `x` before a return of it, or a test `x != "" && x != open` or `x == "" || x == open` in either order; an SQL text, also one joined by `+`, that gives `'open'` for an absent `state` column: `COALESCE` or `IFNULL` of the column, also inside a call, with `'open'`, `THEN 'open' END`, `WHEN state IS NULL THEN 'open'` or `= ''`, a `CASE` on the column with `ELSE 'open'`, an `iif` of the column with `'open'`, or `state = 'open'` or `IN` with `'open'` and `OR state IS NULL` in either order; or a function with the text `open` and an SQL `IS NULL` of the column `state` or of a column that the text joins; outside the listed functions; and a listed function that is not in the code. A default of a filter or a flag passes only under a name with `filter` or `flag`, and is refused under the name `state`. A `switch` with `case ""`, a map of defaults, a comma-ok read, a default in an `else`, `x == "" || resolve.IsOpen(...)`, `slices.Contains` of `""` and `open`, a helper that returns `open`, `COALESCE(state, '') IN ('', 'open')`, `COALESCE(state, ?)` with the argument `open`, an SQL text of `fmt.Sprintf`, `IN (?, '')` with no `IS NULL` and the column `DEFAULT 'open'` of `pm_items` pass |
| `TestLibrary_oneSprintOpenSet`, `TestLibrary_oneSprintOpenSet_samples` | 4 | in the non-test source of `library/` and `cli/`, outside `extensions/pm` and `core/resolve`, a `[]string` literal with `planned` and `active` (a literal, a constant with that value or a conversion of one) and no other value than `open`: `pm.SprintListStates` gives the states of a list of open sprints. A list with a value that is no literal and no constant passes |
| `TestLibrary_oneVersionLabel`, `TestHistoryLabels_equalTheOldRule` | 4 | in the non-test source of `library/` and `cli/`, outside `core/resolve`, a function with the text `original` and the text `current` or `latest`: `resolve.HistoryLabels` gives the number and the label of each row of a history; the gate reads one function at a time, so the words as constants or a map of the package, the two words in two functions and a copy with no `original` pass; or a result of `resolve.HistoryLabels` that differs from the deleted `gitmsg.VersionLabel` on a proposal mask of 1 to 6 rows with either flag |
| `TestLibrary_oneDefaultBranch` | 4 | in the non-test source of `library/` and `cli/`, the literal `master` outside `git.KnownDefaultBranch`, or a literal with `origin/HEAD` outside `git.DefaultBranch`; and in each Go file of `library/` and `cli/`, a test included, the name `GetDefaultBranch`. The read of `origin/HEAD` in a gate string of the workspace sync joins a constant and passes |
| `TestLibrary_oneGitDirReader`, `TestAbsoluteGitDir_equalsTheLFSRead` | 4 | in the non-test source of `library/` and `cli/`, the literal `--absolute-git-dir` outside `git.AbsoluteGitDir`, `--git-dir` outside `git.IsRepository`, or `--git-common-dir` outside the common directory reader of the LFS store in `core/git` and `gitmsg.readRoot`, which reads `ws.CommonDir`; or a result of `git.AbsoluteGitDir` that differs from `git rev-parse --path-format=absolute --git-dir` in a work tree, a subdirectory, a linked worktree, the `.git` directory, a bare repository, a work tree through a symlink and a directory that is no repository. The gate compares a whole string literal, so a flag in a joined text passes |
| `TestLibrary_oneAncestorCheck`, `TestHeadTipBehind_behindEqualAndMissing` | 4 | in the non-test source of `library/` and `cli/`, the literal `--is-ancestor` outside `git.IsAncestor` and the git process of `core/objstore/helper_push.go`; or a `review.HeadTipBehind` that is not true for a branch tip that is an ancestor of the head-tip, and false for an equal tip, a tip ahead, a diverged tip, a head-tip that the object store does not have and an empty value. `TestMergeBranches_fastForwardShape` and `TestMergeBranches_fastForward_updateRefError` hold the order of the arguments of `git.MergeBranchesNamed`, and `TestFetchStateRefs_appliesByRule` holds that of the state ref apply |
| `TestLibrary_oneRemoteReader`, `TestRemoteURL_equalsGit` | 4 | in the non-test source of `library/` and `cli/`, the literal `get-url` or `-v`, `.url` outside `git.ParseRemotes`, the serve remote of the CLI and the upstream write of `core/objstore`, `remote.origin.url` anywhere, `remote.upstream.url` outside `storage.FitFilter` and the upstream write of `clone`, the text of `git.RemoteKeysPattern` outside its constant, or the name `RemoteKeysPattern` or `ParseRemotes` outside `git.ListRemotes` and `gitmsg.readRemotesAndEmail`; or a result of `git.RemoteURL` or `git.ListRemotes` that differs from `git ls-remote --get-url` on a remote of the local config, an include, the environment and the global config. The gate compares a whole string literal, so a key that `fmt.Sprintf` joins passes |
| `TestLibrary_onePMItemsInsert` | 4 | in the non-test source of `library/` and `cli/`, an SQL text, also one joined by `+`, that inserts or replaces a row of `pm_items` outside `pm.InsertPMItems`, or a count of such texts in `pm.InsertPMItems` that is not one |
| `TestLibrary_listTableWriters` | 4 | in the non-test source of `library/` and `cli/`, an SQL text, also one joined by `+`, that inserts, replaces, deletes or updates a row of `core_lists` or `core_list_repositories` outside the four listed writers of `core/cache`; and a listed writer that is not in the code |
| `TestLibrary_localItemRefBySocial` | 4 | in the non-test source of `library/` and `cli/`, in a function that calls `protocol.CreateRef` or has a text with `#commit:`, an `if` that compares a name or a field `RepoURL` in any case with a name or a field that holds `repo`, by `==` with `""` assigned in its body, or by `!=` with a `RepoURL` assigned in its body, outside `social.LocalItemRef` and one listed copy; and a listed function that is not in the code |
| `TestLibrary_joinLabelsBySocial` | 4 | in the non-test source of `library/` and `cli/`, a function that sorts a `[]string` (`sort.Strings`, or `slices.Sort`, `SortFunc` or `SortStableFunc` of a name declared as a `[]string`) and joins a list by `strings.Join` or `+=` with `","` or a constant of `","`, outside `social.JoinLabels` and two listed functions; and a listed function that is not in the code |
| `TestLibrary_readCodesAreConstants`, `TestLibrary_readCodesAreConstants_samples` | 4 | in the non-test source of `library/` and `cli/`, an `==`, a `!=` or a `case` that compares a `Code` with a string literal; the literal `INVALID_ARGUMENT`, `REPOSITORY_EXISTS`, `REPOSITORY_NOT_FOUND` or `INVALID_PARENT` outside the file of its constant (`result.InvalidArgument`, `social.CodeRepositoryExists`, `social.CodeRepositoryNotFound`, `pm.CodeInvalidParent`); the literal `INVALID_ARGS`, `INVALID_LIST_ID`, `EMPTY_CONTENT`, `INVALID_LABELS` or `VALIDATION_ERROR`; or, in `library/tui` and its packages, a `strings.HasPrefix` or `strings.Contains` of the `Error()` text of an error. A new code for a refused argument, a text in a variable before its test and a code word inside a longer text pass |
| `TestLibrary_oneNotFound`, `TestLibrary_oneNotFound_samples`, `TestErrNotFound_isNoRows` | 4 | in the non-test source of `library/` and `cli/`, outside `core/cache`, the name `ErrNoRows` of `database/sql`, also under another import name, or a dot import of `database/sql`: a reader returns and compares `cache.ErrNotFound`; or a `cache.ErrNotFound` that `errors.Is` does not match with `sql.ErrNoRows` in each direction, or whose text is not that of `sql.ErrNoRows`. Each other name of `database/sql` passes |
| `TestLibrary_oneFailedResultPrinter` | 4 | in the non-test source of `cli/gitsocial`, a call of `ExitCode` outside `failResult`: `failResult` prints each failed library result and gives its exit code. A print of the text of a result with `exit(ExitError)`, such as that of `social status`, passes, and so do `ExitCode` through a function value, a hand compare of the code with `result.InvalidArgument` and `failError` with the message of the result |
| `TestLibrary_clientsUseTheLibrary`, `TestLibrary_clientsUseTheLibrary_samples` | 4 | in the non-test Go source of `cli/` and `library/tui` other than the fixture of `library/tui/test`, and in the scripts of `library/core/site/assets` other than the vendored files, a count of one of five kinds that is above or below the line of its file in `clientCeilings`, or a count with no line: raw git (`git.ExecGit`, `git.ExecGitContext`, `git.ExecGitTransferContext`, `git.DefaultExec`, or `exec.Command` of a program whose base name is `git`); a program in a variable (`exec.Command` of a program that is no literal, an `exec.Cmd` literal, `os.StartProcess`); SQL (a name of `database/sql`, a method of a name of type `*sql.DB` or `*sql.Tx`, or a function of `core/cache` that gives, takes or builds SQL); a message parse, a function of `core/protocol` that reads the header, a section or the trailers of a message (`ParseMessage`, `ExtractCleanContent`, `HeaderLineStart`, `ParseHeader`, `ParseRefSection`, `ExtractTrailers`, `UnquoteContent`); or a script comment that says its line is a copy of a rule (`mirror`, `mirrors`, `mirroring`, `copy of`, `must match`, `same as` or `in sync`, in any case). It also fails on a dot import of `core/git`, `core/cache`, `core/protocol`, `os/exec` or `database/sql` in a client, and on a skipped file that a non-test file imports. The JS kind counts the copies that a comment declares, not each copy. `protocol.SplitSubjectBody`, which splits a text at its first line, a parse by hand, `sh -c` with a git command, a copy with no comment, a handle from `:=` and a second call of a helper of the file pass |
| `TestLibrary_oneFetchClose`, `TestLibrary_oneFetchClose_samples` | 4 | in the non-test source of `library/client`, a function that calls a `fetch.Fetch*` or `fetch.SyncWorkspace*` function and not `closeFetch`, or a call of `cache.ReconcileVersions` or `social.RecountAllInteractions`, outside the listed calls: the two of `closeFetch`, the reconcile and the fork fetch of `FetchForks`, the recount of `RemoveRepository` and the quick pass; and a listed call that is not in the code. A fetch through a function value or through another package, such as `social.Fetch`, and a close before the fetch or in a branch that does not run pass |
| `TestCacheEqualsResolve_social` | 4 | a count after the incremental recount in the given order, or, after the reconcile and the full recount of the close of a fetch in each order of `testutil.ArrivalOrders`, a member or a shown parent of `GetComments` or of the thread reader, a count or a timeline entry of the cache, for a social case, that differs from `resolve` |
| `TestCacheEqualsResolve_pm` | 4 | an item or state of `GetPMItems`, a child of `GetChildIssues`, a link of an issue, a member of `GetMilestoneIssues` or `GetSprintIssues`, the progress of a milestone or a sprint in its detail or its list, or a column of `GetBoardViewByID`, for a pm case in each order of `testutil.ArrivalOrders`, that differs from `resolve` |
| `TestCacheEqualsResolve_review` | 4 | a pull request, its state or its draft flag of `GetPullRequests`, its open filter, a feedback of `GetFeedbackForPR`, a summary of `GetPRDetail` or `GetBatchReviewSummaries`, or a target of `depends-on` or `closes`, for a feedback case in each order of `testutil.ArrivalOrders`, that differs from `resolve`, or a pull request of `GetPullRequestsWithForks` for the `base` of a case of `branch_target.json` that differs from `resolve.BranchTarget` |
| `TestCacheEqualsResolve_release` | 4 | a release of `GetReleases`, its tag, version or prerelease flag, or the count of `CountReleases`, for a release case in each order of `testutil.ArrivalOrders`, that differs from `resolve` |
| `TestCacheEqualsResolve_memo` | 4 | a memo of `GetMemos`, or a memo that its expiry filter keeps or drops on a given date, for a memo case in each order of `testutil.ArrivalOrders`, that differs from `resolve` |
| `TestStateReaders_equalResolve`, `TestEnumerateLists_ownExtension`, `TestStateReaders_unreadableTip` | 4 | a list, a member or a fork of `EnumerateLists`, `ReadList` or `ReadWorkspace` over a test repository that differs from `resolve.Lists` and `resolve.Forks`, a list of another extension, or an empty result with no error for a tip that cannot be read |
| `TestMatchWords_equalsTheIndex` | 4 | a result of `core_fts` with `ftsQuery`, in the plain form and in the `author:(...)` form, or a word of its `fts5vocab` table, that differs from `resolve.MatchWords` or `resolve.SearchWords` on a case of `match_words.json` or `search_words.json` or on a sweep of ASCII words and signs; for a case with an `index` field in its `in`, which holds the result of the index where it differs from the function by decision, a result that differs from the field, or a field that equals the function |
| `TestParseSearchQuery_resolveGrammar` | 4 | a filter, a bound or a term of the search parser of `core/search` that does not come from `resolve.ParseSearch` |
| `unit_resolve_adapters.js` | 5 | an item of `resolveItems`, a verdict of `reviewSummary`, a thread of `groupThread`, a tally of `interactionTallies`, the lanes of `countsFromLanes` or an entry of `timelineFeed` that does not take its fields from the `GSR` result as the views need them; a member of `groupPM` with no type or in state canceled that is not a member; a retracted child of `buildIssueHierarchy`; a `blocks`, `blocked-by` or `related` inverse of `pmLinkHeaders` that is absent or that does not come from `GSR.linkFields`, or one from a retracted issue (`pmSet` carries the retracted flag); a column of `buildBoard`; a lane of `swimlaneOrder` that does not sort or does not read the origin author; an overdue chip of `itemChips` that does not read the state; an expired chip of `itemChips` that does not come from `GSR.expired` or that marks an item that is no memo; a glyph of `typeGlyph`, a class of `chipStateClass` or a head chip of `headChips` that does not read the state through `GSR`; a feedback of `prFeedback` or `feedbackPullRequest` that does not come from `GSR.feedback`, read in the repository of a fork pull request, or a file split of `prFeedback`; a summary of `reviewSummary` that does not pass the declared reviewers or does not name each chip; a tally of a pull request in `interactionTallies`; a verdict of `reviewSummary` or `interactionTallies` that `GSR.canReview` does not admit for the repositories of `reviewTrusted`; a key of `anchorFeedback`, a label of `feedbackAnchorLabel` or a key of `hunkLineKeys` that does not come from `GSR.anchor` and `GSR.diffLineKeys`; a draft chip of `headChips` that does not read `GSR.isDraft`; a stacked chip of `itemChips` that does not link the target of `GSR.refTarget`; a branch or tip chip of `itemChips` for a pull request of the fork area that does not read its head in the fork and its base in this repository through `GSR.branchTarget`; a card tally, a detail or a timeline target that differ on the pull request of a feedback that names a third repository by URL; a review message with no type that `laneType`, the timeline, the analytics or the search does not read as a pull request; a release with no type that `laneType` or the analytics do not read as a release; a lane type that does not come from `GSR.itemType`, or a memo message of another type in the analytics; a label of `latestReleaseLabel` that does not name the release of `GSR.latestRelease`, read the prerelease field or name a release with no version by its tag; an asset link of `releaseAssets` that does not come from `GSR.assetURL`; an order of `listTags` or `orderTags` that does not come from `GSR.compareTags` and `GSR.tagOrder` with the date of each tag; a list of `loadListsSummary` or `loadListDetail` or a fork of `loadForks` that does not come from `GSR.lists` and `GSR.forks`; a filter, a hash prefix or a bound of `searchFilters` that does not come from `GSR.parseSearch` |
| `unit_render_cards.js`, `unit_render_detail.js` (review part) | 5 | a pull request card that shows draft for a closed or merged pull request, a suggestion whose code does not come from `GSR.suggestion` or whose label has no end of its range, a reviewer chip of a feedback that names its pull request in `original` alone, a file chip of a feedback that does not open its line, a Reviews section with no pending declared reviewer, a pull request with no type with no Reviews or Changes section, or a tally or a Reviews section of a pull request of the fork area that does not count its verdict with the forks of `reviewTrusted`, or a merge tip row of a pull request of the fork area that does not link the base branch of this repository |
| `unit_render_cards.js`, `unit_render_detail.js` (pm part) | 5 | an issue card or an issue detail that does not show the inverse links of `pmLinkHeaders`, or a state filter of the milestone or the sprint list that does not count through `GSR.isCanceled` and `GSR.isOpen` |
| `TestSitePageAdoptedBit_refKey`, `unit_parity.js` (adopted part) | 4, 5 | an adopted bit that names a repository not of `RefKey` |
| `unit_render_cards.js` (trailer part) | 5 | a trailer chip of `renderCommitBody` that does not come from `GSR.splitTrailers`, also for a CRLF message, or a text of `GSR.splitTrailers` that loses a footer line that is no trailer or keeps a trailer line |
| `TestSiteItemChips_refKey`, `TestBuildSiteQuote_refSection`, `unit_render_cards.js` (reference part), `unit_notify_filter.js` | 4, 5 | a reference chip, a quote box, a reply context or a notification that names a target not by `RefKey` and `RefSection`, a quoted text not of `UnquoteContent`, or a quote time not of `ParseTime` |
| `TestBuildSitePageThreads_threadsAndCounts` | 4 | a page thread or a count that does not take its members, parents, order and counts from `resolve` |
| `TestSiteEntryTallies_countsFromTheIndex` | 4 | a sub-issue count or a member count of a page row that does not come from `resolve.Hierarchy` and `resolve.Members` |
| `TestBuildSitePageThreads_pmLinksAndDue` | 4 | a link chip of a page that does not show the inverse links of `resolve.Links` through `resolve.LinkFields`, or a due chip that does not take the overdue mark of `resolve.Overdue` |
| `TestBoardView_lanes` | 4 | a lane of the TUI board that does not come from `resolve.LaneValue` and `resolve.LaneOrder` |
| `TestMemberProgress_repositoryOfTheMilestone` | 4 | a progress count or a member of a milestone that comes from another repository with the same hashes |
| `TestCanceledState_pmReaders`, `TestSearch_stateCanceledMatchesBothSpellings`, `TestPrintLines_canceledIcon` | 4 | a filter query, a state-change notification, a search or a CLI list icon that matches one spelling of the canceled state only |
| `TestPMShow_listsCanceledMember`, `TestDetailViews_listCanceledMember` | 4 | a `milestone show`, a `sprint show` or a TUI milestone or sprint detail that does not list a canceled member, or an issue detail that does not show the canceled state |
| `TestBuildSitePageThreads_reviewRules`, `TestSiteItemChips_stackedTarget`, `TestSiteVerdicts_tieEachOrder` | 4 | a page reply of a pull request that does not come from `resolve.Feedback`, a verdict count that does not come from `resolve.ReviewSummary` or that counts a retracted review, a draft chip that does not read `resolve.IsDraft`, an anchor chip that does not come from `resolve.Anchor`, or a stacked chip that does not link the target of `resolve.RefTarget` |
| `TestGetFeedbackForPR_forkMirrorCountsOneCopy`, `TestGetFeedbackForPR_ownURLCounts`, `TestMergePR_foreignFeedbackDoesNotApprove`, `TestMergePR_untrustedRepositoryHasNoVerdict`, `TestMergePR_registeredForkApproves`, `TestMergePR_unregisteredForkCannotApproveItself` | 4 | a feedback or a summary that counts a mirror copy two times, that misses a feedback that names the repository of the pull request by URL, that counts a feedback of another repository with the same hash, or that counts the verdict of a repository that is not trusted or misses one of a registered fork, also in the merge gate, where the workspace is the repository of the pull request |
| `TestPRLinks_relativeBranchOfTheRow`, `TestPRShow_forkLine`, `TestPRDetailKeys_targetOfTheWorkspace` | 4 | a TUI link, a TUI merge, close or adopt gate, or a `Fork:` line of `pr show` that does not read a relative `base` or `head` in the repository of the pull request, or a merge, close or adopt key that does not act as `pr merge`, `pr close` and `pr adopt` |
| `TestPRCreate_targetLines`, `TestPRList_notForThisRepository`, `TestPRCreatedText_namesTheTarget` | 4 | a `For:` line, an `upstream` hint, a `pr list` line or a TUI status line that does not read the repository of a `base` by `resolve.BranchTarget` and `review.TargetsRepository` |
| `TestGetPullRequestsWithForks_limitAfterTheTarget`, `TestPRsPaging_overRowsNotForTheWorkspace` | 4 | a list of `GetPullRequestsWithForks`, or a page of the TUI list, that applies its limit before `review.TargetsRepository` and thus loses a pull request that is for the workspace |
| `TestUpdatePRTips_headOfAForkRow`, `TestForkPR_diffOfAPullRequestThatIsNotAdopted` | 4 | a tip of `UpdatePRTips`, or a diff of `ResolvePRDiff`, that reads a relative `head` or a `base` with a URL in the workspace and not in the repository that `resolve.BranchTarget` gives |
| `TestRemoteBranchRef_identityOfTheRemote`, `TestPRCreate_fullFormsUnchanged` | 4 | a `<remote>:<branch>` value of `review.RemoteBranchRef` whose repository is not the identity of the remote, that keeps the user information of a URL that is not `ssh`, or that changes a value with `#` |
| `TestPRWriters_refuseFeedback`, `TestPRWriters_refuseFeedbackID` | 4 | a pull request writer, `pr close` or `pr draft` that accepts the reference of a feedback, writes a commit for it, or loses its verdict |
| `TestOpenReaders_pullRequestWithNoState`, `TestReviewAnalytics_pullRequestWithNoStateIsOpen`, `TestSearch_stateOpenMatchesPullRequestWithNoState`, `TestSearch_stateOfTheLatestEdit` | 4 | a stack lookup by head, a known branch, a review-request notification, an open count of the analytics or a search `state:open` that does not read a pull request with no state as open, also when an older edit has a state |
| `TestBatchSummary_twoOriginalsWithOneHash` | 4 | a list summary that gives a feedback to a copy whose original has the same hash in another fork |
| `TestPRDetail_detailReader` | 4 | a TUI pull request detail with no review summary or no merge author, which only `review.GetPRDetail` fills |
| `TestProcessReviewCommit_typelessIsPullRequest`, `TestReviewItemToPullRequest_draftOnlyWhenOpen` | 4 | a review message with no type that is no pull request, a pull request with no state that is not open in a list, a count or the pull request that the merge gate reads, or a closed or merged pull request that shows draft |
| `TestGetPRDetail_summaryAndStateChange`, `TestPRShow_detailReader` | 4 | a detail reader, `pr show` or `show` with no summary or no author of the merge or the close |
| `TestApplySuggestion_readsTheFence`, `TestFeedbackLayer_placesBySide` | 4 | a suggestion that `ApplySuggestion` does not read through `resolve.Suggestion`, or a TUI diff that puts a feedback on an old line under a new line with the same number |
| `TestListTags`, `TestOrderSiteTags_namesAndTimes` | 4 | an order of `git.ListTags` or of the tags artifact that does not come from `resolve.TagOrder` with the date of each tag; `TestListTags` has two tags of one version base whose date order is not their name order |
| `TestAdvancesLatest`, `TestCreateRelease_tagOfAnotherRepository`, `TestProcessReleaseCommit_typeRule`, `TestCacheReleaseFromCommit_typeRule`, `TestArtifactDownloads_assetRule` | 4 | a `latest.txt` advance that does not come from `resolve.LatestRelease`, a create refused for the tag of another repository, a release message of another type in the cache from the fetch or the local write, or a download link of `artifacts export` or the SBOM fetch that does not come from `resolve.AssetURL` |
| `TestPushArtifacts_recordOfAnotherRepository`, `TestResolveRefLocation` | 4 | an artifact push, `artifacts list` or `artifacts export` that reads the release record of a followed repository, or a TUI `#tag:` link that opens a release of another repository |
| `TestCacheMemoFromCommit_typeRule` | 4 | a memo message of another type in the cache from the local write |
| `TestListManagement/CreateList_caseOfAnotherList` | 4 | a `social list create` that replaces a list whose ID differs only in case on a file system that ignores case |
| `TestBuildSitePageThreads_releaseAndMemoTypes`, `TestBuildSiteReleaseAssets_assetURL` | 4 | a page or a sidebar count that does not read a release or a memo by `resolve.ItemType`, or an asset link of a page that does not come from `resolve.AssetURL` |
| `TestListMemos_filtersExpired`, `TestMemoToCard_expiredBadge` | 4 | an expiry filter of `memo list` that keeps a memo of a past date or drops one of a later date, or a TUI badge that marks a memo expired before the day after the date it is given |
| `unit_render_detail.js` (release part), `unit_state_tombstones.js` | 5 | an analytics page whose `latest` chip does not name the latest release, a tag chip, a releases tab or a memos tab that does not read the type through `laneType`, or a lists page, a list page or a fork section that shows a tombstone or a list with no `_meta` ref |
| `TestBuildSitePageThreads_retractedTakesNoInverseLinks`, `TestBuildSiteListHeadPage_openCountsSprints`, `TestIssueFields_assignees` | 4 | a retracted page item that takes an inverse link, an overdue chip of a closed item, a pm list head that does not count planned and active sprints as open, or an issue whose fields for the lane rules have no assignees |

A source gate reads the tokens of the non-test Go files of the packages that it names, so it refuses the deleted form at each of its former places, and not each possible second rule; the equality tests hold the result. A fold with no token rule of at most 5 exceptions has a test at each caller that fails when that caller is reverted. No list names each gap.

`cache.InsertList` writes one list for a test; no command calls it, and each command writes the lists with `cache.ReplaceLists`.

## Guarded tests

A guarded test calls `fullTierOnly` and runs only under `GITSOCIAL_TEST_FULL=1`.

| Test | Package |
|---|---|
| `TestSmoke`, `TestSequence`, `TestGolden/LayoutProperties`, `TestViews_secondLocationEqualsAFirst`, `TestViews_returnAfterADataChangeEqualsAFirst`, `TestResults_eachViewShowsTheLastLocation` | `library/tui/test`, the matrices in [TUI-TESTS.md](TUI-TESTS.md) |
| `TestCommandTree_oneJSONDocument` | `cli/gitsocial`, the `--json` walk |
| `TestS3Helper_*` | `cli/gitsocial`, the child-process helper suite |
| `TestSiteFixtureBuild` | `library/core/site`, the showcase fixture build |

A test that runs the real `git-lfs` calls `requireGitLFS`. Where `git-lfs` is on PATH, it runs in both tiers. Where it is not, the test skips with one line, and under `GITSOCIAL_TEST_FULL=1` it fails.

| Test | Package |
|---|---|
| `TestPush_sendsTheLFSObjectsOfAnArtifact`, `TestPush_sendsAnArtifactWithANameThatGitQuotes`, `TestPush_linkedWorktreeSendsTheLFSObjects`, `TestPush_worktreeObjectOfOlderCodeNeedsANewRecord` | `library/client`, a push to a bare remote in the temp directory of the test |

The fixture build needs neither node nor Chrome. It reruns when the site assets, the site generators, `sitetest/fixture.sh` or `sitetest/fixture-lib.sh` change.

## Coverage

`scripts/coverage.sh` measures statement-weighted coverage under `-coverpkg=./...`, so a package with no test files of its own still counts. The integration tests of one package also add coverage to the code that they run in other packages. The full tier writes the profile that the floors read; a bare run, one with no arguments, writes the full report.

The CLI tests build their binary with `go build -cover` when `GITSOCIAL_COVERDIR` names a directory, and every child process inherits `GOCOVERDIR`. The coverage of the push verbs, the `TestS3Helper_*` suite and the thin-bucket tests then includes the code that their child processes run, including the s3 remote helper that git starts. `scripts/coverage.sh --merge` converts that data with `go tool covdata textfmt` and appends it to the profile, before the table and the floors are computed from it. The converted `children.out` is kept: a run whose test results come from the test cache uses it again, and a block that the profile does not carry is dropped.

```bash
scripts/coverage.sh                            # run the suite and write the report
scripts/coverage.sh <outdir>                   # the same, written somewhere else
scripts/coverage.sh --check [profile]          # the gate's floors
scripts/coverage.sh --update [profile]         # accept the current per-package coverage as the floor
scripts/coverage.sh --merge [profile]          # fold the child-process data into a profile
GS_COVER_PROFILE=old.out scripts/coverage.sh   # re-report an existing profile, running no tests
```

A bare run sets `GITSOCIAL_TEST_FULL=1` itself, so its figures include the guarded tests. The browser suites are JavaScript and the figures do not include them, so `site_pages*.go` shows as untested although the browser suites test it.

## Beyond the gate

| Run | Command |
|---|---|
| the race detector, the browser suite and the vulnerability scan, at release | `scripts/release.sh vX.Y.Z` |
| the vulnerability scan alone, which needs the network and downloads the module | `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` |
| the full site battery, the unit suites and the browser suites | `scripts/site-test.sh`, or `go test -tags sitetest -timeout 30m ./library/core/site/` |
| the reader assets' per-file function coverage | `scripts/site-coverage.sh` |
| the 100k-row thread benchmark | `go test -tags bench -run '^$' -bench . ./library/extensions/social/` |
| one package with streamed per-test progress | `scripts/test.sh -run TestSmoke ./library/tui/test/` |

`scripts/site-coverage.sh` runs the browser suite under `NODE_V8_COVERAGE` and prints one row per asset in `library/core/site/assets/`: covered functions, total functions and the percentage. `--list <file>` prints the line and name of each uncovered function. `GS_JSCOV=<dir>` reports an existing profile directory and runs nothing; a run writes `.test-artifacts/jscov/`.

```bash
scripts/site-coverage.sh                                   # the per-file table
scripts/site-coverage.sh --list gs-render.js               # the uncovered functions of one asset
GS_JSCOV=.test-artifacts/jscov scripts/site-coverage.sh    # re-report the last run
```

Before a release, `scripts/release.sh` runs `GITSOCIAL_TEST_FULL=1 go test -race ./...`, the browser suite and `govulncheck ./...`, each into its own log. The scan is the only release check that needs the network, and both tiers run offline. The browser suite needs node and its style suite needs Chrome; the harness and the fixtures are in [STATIC-SITE.md](STATIC-SITE.md#testing). `scripts/test.sh` pipes `go test -json` through `scripts/testfmt` and defaults to `./...`. `scripts/test.sh` and a bare `scripts/coverage.sh` give `go test` a limit of 20 minutes for each package, and a `-timeout` that the caller gives to `scripts/test.sh` wins.

## Platforms

`.goreleaser.yaml` builds five targets, `scripts/install.sh` covers the four it can, and both tiers run on the maintainer's machine.

| Target | Released | `scripts/install.sh` | Tests run on it |
|---|---|---|---|
| darwin/arm64 | yes | yes | yes |
| darwin/amd64 | yes | yes | no |
| linux/amd64 | yes | yes | no |
| linux/arm64 | yes | yes | no |
| windows/amd64 | yes | no | no |

Windows installs through the Scoop bucket the [README](../README.md#windows) names. The two files of the cache open lock in `core/cache` carry the only platform build tags, and `runtime.GOOS` is read in one place.

## Environment

| Variable | Set by | Effect |
|---|---|---|
| `GITSOCIAL_TEST_FULL` | the full tier, `scripts/coverage.sh`, `scripts/release.sh` | runs the guarded tests, and fails a test of `git-lfs` where the program is not on PATH |
| `GITSOCIAL_TEST_CACHE_CHILD` | `TestOpen_concurrentReseedOnce`, `TestOpen_reseedRefusedWhileOpen` | the cache directory a child process opens or holds; the children only |
| `GITSOCIAL_COVERDIR` | the full tier, `scripts/coverage.sh` | the directory the child processes write coverage data into, and the switch for the `-cover` build |
| `GITSOCIAL_PUSH_RANGES` | `scripts/hooks/pre-push` | the pushed code commits, without `gitmsg/*` data, that the subject and `comment-heavy` checks read; without it, the checks read `@{upstream}..HEAD`, and with no upstream neither check runs |
| `GITSOCIAL_SKIP_GATE` | the user | skips the pre-push gate once |
| `GS_COVER_PROFILE` | the user | re-reports that profile instead of running the suite |
| `DAYS` | the user | the churn window of the import report, in days; 90 by default |
| `CHROME` | the user | the Chrome binary the style suite drives |
| `GS_JSCOV` | the user | the V8 coverage directory that `scripts/site-coverage.sh` reports instead of running the browser suite |

## Artifacts

Every run writes under `.test-artifacts/`, which git ignores.

| Path | Holds |
|---|---|
| `coverage/coverage.out` | the profile the full tier writes and the floors read |
| `coverage/coverage.html` | `go tool cover -html`, for line-level browsing |
| `coverage/summary.txt` | the statement-weighted total, the ranked package table and the blind spots |
| `coverage/functions.txt` | per-function coverage, from `go tool cover -func` |
| `coverage/zero-functions.txt` | every function at 0.0% |
| `coverage/children/` | the child processes' raw coverage data, and the `children.out` converted from it |
| `coverage/packages.txt`, `coverage/agg.txt` | the package list and the per-package totals the report is built from |
| `coverage/test.log` | the suite output of a bare `scripts/coverage.sh` run |
| `jscov/` | the V8 coverage of one `scripts/site-coverage.sh` run, and the browser suite log beside it |
| `release-race.log` | `go test -race ./...` at release |
| `release-site.log` | the browser suite at release |
| `release-vuln.log` | the vulnerability scan at release |
