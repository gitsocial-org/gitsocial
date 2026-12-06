# GitSocial Architecture

GitSocial is one Go library that implements [GITMSG.md](../specs/GITMSG.md), with thin clients on top. The [CLI](CLI.md) and the TUI call it directly, and the [static site](STATIC-SITE.md) reads the bucket that it publishes to over the [S3 remote](S3.md).

[Development](#development) · [Code Rules](#code-rules) · [Directory Structure](#directory-structure) · [Package Reference](#package-reference) · [Cache](#cache) · [TUI](#tui)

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
git worktree remove .local/worktrees/<name>                       # after the merge
```

```bash
go build -o bin/gitsocial ./cli/gitsocial     # the CLI
go build -o bin/ ./...                        # compile-check everything; mains land in bin/, never the repo root
bin/gitsocial tui
```

- `gitmsg/*` are content branches, not feature branches.
- A worktree for a parallel branch is at `.local/worktrees/<name>`, the same as a design note is at `.local/design/`.
- Give each parallel build a different output name, so one build does not overwrite the output of another.
- Put a review fix into the branch commit that it corrects; a fix for a change that is already pushed is a separate commit.
- Before the fast-forward, squash the branch to one commit per unit that a reader would revert alone: a change under about 30 lines that extends the previous commit folds into it, and the guide row goes into the commit that adds the behavior.
- If a branch changes the cache schema, run it with its own `--cache-dir`: the first binary that opens the shared `~/.cache/gitsocial/cache.db` reseeds it at the new version and keeps only the notification state, and older binaries then refuse it. To rebuild, delete the cache.

### Test and lint

`scripts/check.sh` is the gate, in two tiers: the quick tier (`--quick`) and the full tier. The pre-push hook runs the quick tier on each push that carries code; run the full tier before you merge to `main` and at release. [TESTING.md](TESTING.md#tiers) tells what each tier runs.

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
- After the quick tier passes: one medium review of the branch against the note. Triage each finding by cause before you fix any of them: fix it, accept it and record it in the commit body, or defer it to an issue. No second full review.
- On merge, delete the note; each invariant remains as its test, a row in the reference tables of the owning doc, and a one-line comment where the code enforces it.

A change to the appearance of the site needs no note; it follows the rules in [STATIC-SITE.md](STATIC-SITE.md#design).

Go back to the note, not to another fix, when one of these is true:

- a function is about to be rewritten a second time
- a finding is a consequence of a decision
- three findings share a cause
- a fix needs a concept that the guide does not describe

### Definition of done

A change is done when each of these lines is true; a review checks them in order.

- The prose, help text and comments follow [STYLE.md](STYLE.md); each comment is one line, and the reason for the change is in the commit body.
- The quick tier is green on the branch and the full tier before the fast-forward to `main`.
- Each client that the feature affects is updated in the same branch, so the CLI, the TUI and the site get a feature at the same time.
- The guide says what the reader types or sees, the reference table carries the values, and a spec change goes into `specs/` first.
- A change that needs a [design note](#design-notes) has its note, its one review and its triage recorded, and the note is deleted at merge.
- Each ratcheted number (a prose count, a lint ceiling, an import edge, a coverage floor) has moved toward its target or has not changed.

### Working in a session

One set of rules for every session.

- Read the files a change touches in full before a note, a review or a fix. Do not work from search hits.
- One agent at a time, and one reader per file: the brief carries the decisions and the facts from the files the author of the note read, and names the files the agent can skip.
- A change that needs a [design note](#design-notes) gets the note first, then one medium review, findings triaged by cause.
- A mechanical change merges on a green quick tier and one review; the tiers are in [Test and lint](#test-and-lint).
- A finding of a review or a survey is a hypothesis until a test fails for it. Write the test against the old code first.
- An equality test reads the result of the real reader, and it has no list of accepted differences.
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

| Package | Mutable package-level state |
|---|---|
| `core/git` | the executor seam, the command timeout, the s3 helper alias memo |
| `core/gitmsg` | the config memo of each directory and its count of clears, the set of configs that cannot be read whose warn line the process logged |
| `core/cache` | the database singleton and the lock of its pool, the extension schema registry |
| `core/log` | the process logger, which `log.Init` also makes the default logger of `slog` |
| `core/notifications` | the provider registry |
| `core/identity` | the in-flight map, the DNS policy flag |
| `core/identity/forge` | the forge registry |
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

- Convert to `Result[T]` at the API boundary, where the CLI and the TUI read user-facing error codes.
- A batch operation that continues on failure logs the failure instead of returning it.
- An intentionally ignored error carries a comment.
- One `*cobra.Command` per file under `cli/gitsocial/`, registered in `init()`.
- A CLI command returns its exit code as an error through `RunE`, and `main` exits once.
- A TUI view implements the `View` interface (`Update`, `Render`), with examples in `library/tui/tuicore/`.

### The workspace value

A function below a command works on one value, `gitmsg.Workspace`: the directory, the git root, the common git directory, the identity, the address of the origin, the registered forks, the user email and the time of the command. `gitmsg.ReadWorkspace` is the one function that reads it, with three git processes. The common git directory (`ws.CommonDir`) holds the refs of each work tree of a repository; the `rev-parse` of the root gives it in absolute form, so a linked worktree has the directory of its main tree, a bare repository has itself for each spelling, and a directory that is no repository has its absolute clean path.

- The directory level (`core/git`, `core/gitmsg`, `core/cache`, `core/objstore`, `core/storage` and the other `core` packages that know no workspace) takes a directory. The workspace level (the extensions, `core/fetch`, `core/notifications`, `core/search`, `core/site`, `client`, `import` and `proposals`) takes the value as its first parameter, and gives `ws.Dir` to the directory level. A directory that is not the workspace has a name that says which one.
- The root hook of the CLI reads the value into the config of the command. `import` reads it again after its prompt, `mirror` and `serve` read it for each step or loop, and `import.Run` returns the value that it reads at its end, so the fetch after a long import has the time after it.
- Each load or action of the TUI reads the value in its command and sends it with its message, and a view can read it in `Activate`. A view keeps the value of its last load, and a render reads no value.
- A function that changes what the value holds returns the new value: `gitmsg.FetchWorkspaceStateRefs`, `gitmsg.AddWorkspaceForks`, `fetch.FetchAll`, `client.Fetch` and `import.Run`.
- The time of a command, the stamp of a stored row and a relative time text use `ws.Now`. A duration, a timeout and a log line use the clock.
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
| The address and the email are those of `git ls-remote --get-url` and `git config user.email`, with `insteadOf` and its ties, an empty `url`, an include and the global config | `TestReadWorkspace_addressAndEmailEqualThePresentReaders`, `TestReadWorkspace_addressEqualsGit`, `TestReadWorkspace_emailOfEachConfigScope` |
| The root is that of `git rev-parse --show-toplevel`, else the directory | `TestReadWorkspace_rootOfTheWorkTree` |
| The common git directory is that of `git rev-parse --path-format=absolute --git-common-dir`, one for a work tree, a subdirectory, a linked worktree, the `.git` directory and each spelling of a bare repository; a directory that is no repository gives its absolute clean path | `TestReadWorkspace_commonGitDir` |
| A repository is the workspace or a fork by its identity, or by the `NormalizeURL` of its address | `TestIsWorkspaceOrFork_equalsEachFormOfItsCallers` |
| An import returns the value with the forks that it registers, read at its end | `TestRun_returnsTheValueAfterTheForks`, `TestRun_returnsTheValueReadAtItsEnd` |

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
├── scripts/                   # check.sh, prose-check.sh, import-graph.sh, test.sh, coverage.sh, release.sh, bundle-darwin.sh, install.sh, site-test.sh, site-coverage.sh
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

## Package Reference

| Package | Key Types | Key Exports |
|---------|-------|---------|
| `core/git`<br>Git operations | `Commit`, `FileDiff`, `Hunk`, `DiffLine`, `DiffStats` | `GetCommits`, `CreateCommit`, `ReadRef`, `WriteRef`, `GetDiff`, `WorkingStatus`, `GetWorkingFileDiff`, `StageFiles`, `UnstageFiles`, `CommitIndex`, `GetFileContent`, `ListTree`, `ObjectType`, `ListTags`, `CountCommits`, `GetDiffStats`, `MergeBranches`, `SquashMerge`, `RebaseMerge`, `ForceMerge`, `RebaseBranch`, `RangeDiff`, `PatchesEqual`, `GetBehindCount`, `GetMergeBase`, `MergeBranchesNamed`, `GetUserName`, `GetGitConfig`, `GetCommitSignerKey`, `FetchRefspecFrom`, `ListRemoteBranchesAt` |
| `core/protocol`<br>Message parsing | `Header`, `Message`, `Origin`, `Trailer`, `RefSpan`, `MentionSpan`, `CommitKey`, `ResolvedRef`, `Address`, `RepoID` | `ParseMessage`, `ParseHeader`, `CreateHeader`, `FormatMessage`, `ParseRef`, `CreateRef`, `FormatShortRef`, `QuoteContent`, `ApplyOrigin`, `ExtractTrailers`, `Trailer`, `FindRefs`, `FindMentions`, `TypeGlyph`, `AddressOfIdentity`, `NormalizeURL`, `IdentityOf` |
| `core/resolve`<br>Read rules | `Entry`, `Item`, `Author`, `Verdict`, `Member`, `Counts`, `ThreadNode`, `Placed`, `TimelineEntry`, `HierarchyNode`, `LinkSet`, `Membership`, `Framework`, `FrameworkBoard`, `LabelConfig`, `Board`, `Column`, `ReviewerState`, `Summary`, `FeedbackAnchor`, `ReleaseVersion`, `StateTip`, `StateRefName`, `List`, `SearchToken`, `SearchQuery` | `Items`, `RefTarget`, `RefKey`, `BranchTarget`, `BranchLabel`, `Fields`, `FixedFields`, `LaterVersion`, `Action`, `Actions`, `DisplayAuthor`, `DisplayTime`, `ParseTime`, `Adopted`, `Editor`, `DefaultType`, `Labels`, `LatestVerdicts`, `PersonKey`, `SamePerson`, `HasPerson`, `Threads`, `InteractionCounts`, `OrderThread`, `ThreadMaxDepth`, `Timeline`, `IsCanceled`, `ItemState`, `IsOpen`, `Hierarchy`, `Links`, `Members`, `LabelValue`, `DueDate`, `Overdue`, `Frameworks`, `ResolveBoard`, `BoardColumn`, `SwimlaneFields`, `LaneValue`, `LaneOrder`, `RefTargets`, `IsVerdict`, `CanReview`, `ReviewSummary`, `IsDraft`, `PullRequestRef`, `Feedback`, `Anchor`, `DiffLineKeys`, `Suggestion`, `ItemType`, `VersionOf`, `VersionLabel`, `LatestRelease`, `AssetURL`, `TagBase`, `CompareTags`, `TagOrder`, `Expired`, `StateRef`, `StateLive`, `Lists`, `Forks`, `ParseSearch` |
| `core/cache`<br>SQLite operations | `Repository`, `Commit`, `RowKey`, `TrailerRef` | `Open`, `DB`, `ExecLocked`, `QueryLocked`, `InsertCommits`, `FilterUnfetchedCommitsByRepo`, `MarkCommitsStaleByRepo`, `MarkCommitsStaleByHome`, `LiveRow`, `ResetRepositoryData`, `ToNullString`, `ToNullInt64`, `GetTrailerRefsTo`, `TrailerRef`, `GetRepositoryBranches`, `ItemCandidates` |
| `core/gitmsg`<br>Protocol-level storage | `Workspace` | `ReadWorkspace`, `WorkspaceAndForks`, `IsWorkspaceOrFork`, `RepositoryOfText`, `FetchWorkspaceStateRefs`, `AddWorkspaceForks`, `Push`, `ReadExtConfig`, `WriteList`, `GetHistory`, `GetExtBranch`, `IsBranchConfigurable`, `IsExtInitialized`, `EnumerateLists`, `ReadList`, `ReadStateRef`, `AddFork`, `AddForks`, `RemoveFork`, `UserRef`, `UserRefGroups` |
| `core/storage`<br>Bare repo management | | `EnsureRepository`, `GetStorageDir`, `FetchRepository`, `FitFilter` |
| `core/objstore`<br>S3 remote | `Client`, `Config`, `HelperEnv`, `Progress`, `LocalCommitSource`, `PushOutcome`, `PostPushHook`, `SiteOverride` | `NewClient`, `ClientForRemote`, `ParseS3URL`, `RunHelper`, `ReadSiteOverride`, `HelperEnvFromOS`, `ListRemoteRefs`, `ReadRemoteRefs`, `RebuildRefManifest`, `LogDumbTransportInfo`, `RefsHeadDigest`, `ReadPackedObject`, `ThinUpstreamURL`, `CompressJSON`, `ReadCompressedJSON`, `PutCompressed`, `UploadConcurrency`, `RunParallel`, `PushArtifactObjects`, `ReadArtifactsLatest`, `WriteArtifactsLatest`, `PutObjectToRemote` |
| `core/site`<br>Static site | `SiteCustomization`, `ForkPull`, `ForkPullSource`, `ForkPullArea` | `Rebuild`, `PostPushMaintenance`, `SetRemoteHead`, `WriteSiteStats`, `ReadWorkspaceSiteCustomization`, `EffectiveSiteCustomization`, `SiteKeys`, `SiteValue`, `SetWorkspaceSiteValue`, `SetRemoteSiteOverride`, `NormalizeSiteURL`, `NormalizeSiteImage`, `NormalizeSiteGlobs`, `ValidSiteAccent` |
| `core/fetch`<br>Fetch orchestration | | `FetchAll`, `FetchRepository`, `FetchForks`, `FetchForkBranches`, `CommitProcessor`, `PostFetchHook`, `DefaultBranch` |
| `core/settings`<br>User settings | | `Get`, `Set`, `ListAll` |
| `core/search`<br>Cross-extension search | | `Search`, `Params`, `Result`, `Item`, `Group`, `GroupedItem`, `FormatResult`, `IsValidGroupBy` |
| `core/result`<br>Result type | `Result[T]`, `Error` | `Ok`, `Err`, `ErrWithDetails` |
| `core/notifications`<br>Notification aggregation | `Notification`, `Provider`, `Filter` | `RegisterProvider`, `GetAll`, `GetUnreadCount`, `Claim`, `MarkAsRead`, `MarkAsUnread`, `MarkAllAsRead`, `MarkAllAsUnread`, `MentionProcessor`, `ExtractMentions`, `TrailerProcessor`, `DesktopMessages`, `MessageText` |
| `core/notifications/click`<br>Click socket of a TUI | | `SocketPath`, `Listen`, `Send` |
| `core/identity`<br>Identity verification | `Identity`, `ResolvedIdentity`, `DNSIdentity`, `Binding`, `Source`, `VerifyCandidate` | `VerifyBinding`, `IsVerified`, `IsVerifiedCommit`, `LookupBinding`, `VerifyCandidates`, `NormalizeSignerKey`, `NormalizeEmail`, `ResolveIdentity` |
| `core/identity/forge`<br>Forge adapters | `Forge`, `GPGKey`, `CommitVerification` | `Forge`, `Register`, `Lookup`, `LookupForRepo`, `ParseRepoURL`, `NewGitHub`, `GPGKey`, `CommitVerification` |
| `extensions/social`<br>Posts, lists, timeline | `Post`, `SocialItem` | `GetPosts`, `CreatePost`, `CreateComment`, `GetComments`, `Fetch`, `RepositoryAddress`, `MemberAddress` |
| `extensions/pm`<br>Issues, milestones, sprints | `Issue`, `Milestone`, `Sprint`, `PMNotification`, `PMConfig`, `Framework`, `BoardView` | `GetIssues`, `CreateIssue`, `GetMilestones`, `GetSprints`, `MessageToPMItem`, `Processors`, `GetPMConfig`, `ResolveBoardConfig`, `SetBoardConfig`, `GetBoardView`, `GetFramework`, `IssueFields` |
| `extensions/release`<br>Releases | `Release`, `ReleaseItem`, `ReleaseNotification`, `LatestResult` | `CreateRelease`, `EditRelease`, `GetReleases`, `GetSingleRelease`, `GetReleaseItemByTagOrVersion`, `GetArtifactURL`, `MessageToReleaseItem`, `Processors`, `ReadLatest`, `UpdateLatest`, `LatestStableVersion`, `LatestNotice`, `IsSpecVersion` |
| `extensions/review`<br>Pull requests, feedback | `PullRequest`, `Feedback`, `ReviewSummary`, `StackEntry`, `ReviewNotification` | `CreatePR`, `GetPR`, `GetPRDetail`, `UpdatePR`, `MergePR`, `ClosePR`, `RetractPR`, `MarkReady`, `ConvertToDraft`, `UpdatePRTips`, `SyncPRBranch`, `GetPRVersions`, `ComparePRVersions`, `GetVersionAwareReviews`, `CreateFeedback`, `GetFeedbackForPR`, `GetReviewSummary`, `ComputeReviewSummary`, `GetBatchReviewSummaries`, `ApplySuggestion`, `MessageToReviewItem`, `GetPullRequests`, `GetPullRequestsWithForks`, `CountPRsWithForks`, `CountForkPRsForOtherRepositories`, `TargetsRepository`, `RemoteBranchRef`, `FindPRByHead`, `OpenForkPulls`, `OpenForkHeads`, `FetchMissingForkHeads`, `ResolvePRDiff`, `GetStack`, `RebaseStack`, `Processors` |
| `extensions/memo`<br>Memos across tiers | `Memo`, `MemoItem`, `Tier`, `SessionInfo` | `CreateMemo`, `EditMemo`, `RetractMemo`, `PromoteMemo`, `ListMemos`, `GetSingleMemo`, `InitProject`, `InitPersonal`, `InitSession`, `ListSessions`, `GCSession`, `PushPersonal`, `FetchPersonal`, `PushSession`, `FetchSession`, `SyncAllTierReposToCache`, `AddInherit`, `RemoveInherit`, `ListInherits`, `IsInherited` |
| `client`<br>Fetch and push sequences | `FetchOptions`, `Options`, `Result`, `SiteOutcome` | `Fetch`, `Deliver`, `SyncWorkspace`, `ResolveRemotes`, `Preview`, `Push`, `PushAll`, `PublishSite`, `DeleteTrackingRefs` |
| `proposals`<br>Cross-repo proposals | `Outcome` | `Accept`, `Decline` |
| `import`<br>Forge import | `SourceAdapter`, `Stats`, `MappingFile` | `Run`, `SourceAdapter`, `ReadMapping`, `WriteMapping`, `MappingKey`, `ResolveHost`, `MapLabels` |
| `import/github`<br>GitHub adapter | | `New`, `CheckGH`, `Adapter.FetchPM`, `Adapter.FetchReleases`, `Adapter.FetchReview`, `Adapter.FetchSocial` |

| Term | Context | Meaning |
|------|---------|---------|
| `original` | GITSOCIAL field | the post being commented on, reposted or quoted |
| `canonical` | versioning | the first version of a message |
| `raw` | versioning | the commit's own message, before any edit applies |
| `edits` | GITMSG field | the reference to the canonical version an edit replaces |
| `publish` | the site | the site step of a push, guarded by the `site.publish` config key |
| `rebuild` | the site | the verb of the site step: it uploads the shell and the artifacts, and sends no refs |

A push is the sequence: the data push, then the site step after it.

Each term of the data has one identity. The third column is what looks like the identity in the code and is not.

| Term | Identity | Not the identity |
|------|----------|------------------|
| Repository | a `protocol.RepoID`: `protocol.NormalizeURL` of an address ([Refs and keys](#refs-and-keys)) | the address as typed |
| Commit | the repository and the hash | the branch: in the cache it is the [home](#workspace-home-branch), a value that the refs give, and in a reference it is a hint (GITMSG.md §1.3) |
| Message | a commit with a `GitMsg:` trailer; on a social branch, a commit with none is a `post` | |
| Item | the repository and the hash of its first version, the original of GITMSG.md §1.5; the first version has a type of its extension, or no type | the hash alone: a fork and its upstream can hold the same hash |
| Version | the repository and the hash of an edit that names an item of its own repository; it belongs to one item | the order of arrival |
| Proposal | an edit that names an item of a different repository; it is never a version, and the accepting edit of the owner is one | |
| Adopted copy | a new item with `adopts=<original>` in its own repository | the original, which stays an item of its repository |
| Reference | the repository and the hash that it names; a relative reference names the repository of its message, with one exception in the known limits of the review rules | the text after `@` |
| State element | a ref name under `refs/gitmsg/` in a repository; it is live by the message of its tip | the existence of the ref |

### The key of a person

An email names a person. Two emails name one person when their keys are equal and not empty. `resolve.PersonKey` gives the key: it removes the outer spaces, tabs, carriage returns and newlines, and puts the letters `A` to `Z` in lower case; each other character stays. `resolve.SamePerson` compares two emails, `resolve.HasPerson` finds an email in a list, and `personKey`, `samePerson` and `hasPerson` in `gs-resolve.js` are the same functions. `identity.NormalizeEmail` and the avatar key (`site.AvatarKey`, `avatarKey` in `gs-core.js`) use the key. In SQL, a condition is `LOWER(column) = ?` with the key as the argument, or `LOWER(a) = LOWER(b)` for two columns, because SQLite `LOWER()` changes only the ASCII letters; a group of persons is `GROUP BY LOWER(column)`. The SQL form removes no outer space, so a stored author email with an outer space or tab does not match in SQL; the git CLI does not write one, and a commit object made by hand can. The email columns of `core_mentions`, `core_verified_bindings` and `core_identity_dns` hold the key, which the one writer of each stores, and a condition compares them with `column = ?`. An empty email names no person for `SamePerson` and `HasPerson`. Two empty emails are equal, as before the key, in `Editor`, in `mergeHidesClose`, in their twins in `gs-resolve.js`, in the maps of `LatestVerdicts` and `ReviewSummary`, and in an SQL condition of two columns. The stored email does not change, and each display shows the email as it is written. A search for a part of an email, with no case, is a text search and not a comparison of persons. `TestLibrary_personKey` holds the code outside `core/resolve` to the key.

| Rule | Test |
|---|---|
| The key of a person is the email with no outer spaces and the ASCII letters in lower case; Go and the site app give the same key, also for `İ`, a final sigma, `ſ` and a full-width letter | `TestCorpus/person_key.json`, `TestCorpus/same_person.json`, `unit_resolve.js` |
| A member of a list of emails is found by the key | `TestCorpus/has_person.json`, `unit_resolve.js` |
| The editor of an item, an assign, a review request and the merge that hides a close compare the emails by the key; a non-ASCII letter in another case is another person | `TestCorpus/editor.json`, `TestCorpus/action.json`, `TestCorpus/timeline.json`, `unit_resolve.js`, `TestTimeline_mergeHidesIssueClose`, `TestCacheEqualsResolve_social` |
| A mention, an edit and a trailer notify the user for each case of the email of the user and of the stored email, and an own mention, edit or trailer in another case is no notification | `TestOwnActions_emailCase`, `TestEditNotification_emailCase`, `TestTrailerNotification_emailCase`, `TestTrailerNotification_ownTrailerEachCase` |
| A mention row, a binding and a DNS identity store the key of the person, and each reader finds them for each case of the email | `TestMentionProcessor_storesTheKey`, `TestBindings_emailCase`, `TestResolveIdentity_storesTheKey` |
| An assignee whose email differs in case from the `assignees` field gets `issue-assigned` and the state change of the issue, and a change by the assignee in another case is no notification; an issue of the user or of a fork by the user, in another case, is none; a part of an entry is no assignee | `TestIssueAssigned_emailCase`, `TestPMNotifications_personKey` |
| A reviewer whose email differs in case from the `reviewers` entry gets `review-requested`, and the summary counts the approval one time; the own review in another case is no notification; the branch notifications come for each case of the email of the author or a reviewer | `TestReviewRequested_emailCase`, `TestOwnActions_emailCase`, `TestBranchNotifications_emailCase`, `TestReviewNotifications_personKey` |
| A comment of another person on the own post or memo is a notification for each case of the email of the author, and the own comment, activity or inherited memo in another case is none; an own comment in another case puts the user in its thread | `TestOwnActions_emailCase`, `TestMemoCommentNotifications_emailCase`, `TestInheritedPolicyNotifications_ownEachCase`, `TestLevel_allSkipsOwnItemsEachCase`, `TestUserThreads_ownCommentEachCase` |
| The signer key of the user is found on a commit whose author email differs in case, and a binding and a forge email compare by the key | `TestFindUserSignerKey_emailCase`, `TestUIDEmail` |
| `pm issue list --filter assignees:<email>` finds each issue that has that assignee in any case, also with two assignees and after an edit, and `-assignees:<email>` finds each other issue; with a comma text, each entry must be an assignee, in each order | `TestAssigneesFilter_memberByKey`, `TestAssigneesFilter_commaText` |
| Two spellings of one email are one contributor, with the email of the latest commit, one contributor of the analytics, with the lowest stored spelling, one search group of an author, an assignee or a reviewer, with the first email as it is written, and one shared author of a related repository | `TestContributors_oneForEachKey`, `TestSearchGroup_personByKey`, `TestRelatedRepos`, `TestRelatedRepos_sharedAuthorByKey` |
| The "mine" keys and the "me" marks of the TUI, the reviews of a pull request detail and the name of an assignee in the issue detail compare emails by the key | `TestListViews_mineKeyUsesTheValueOfTheLoad`, `TestListViews_personKey`, `TestPRViews_personKey`, `TestAuthorStyle_personKey`, `TestMemoToCard_meByKey`, `TestReleaseToCard_meByKey`, `TestPostToCard_meByKey`, `TestIssueDetail_assigneeNameByKey`, `TestIssueCard_assigneeNameByKey`, `TestContributorNames_repositoryFirstByKey` |
| The notification tab of the site, the avatar hue, the avatar key of an import and the top authors of the analytics compare emails by the key; a non-ASCII letter in another case is another person | `unit_notify_filter.js`, `unit_parity.js`, `unit_lists_config_analytics.cjs` |
| No comparison, group or map key of two emails is outside the key: the list of the gate is empty, and each allowed entry is a text search, a display, the stored form of a mention, a key that `resolve.PersonKey` made, a column that holds the key, or the change test of an import | `TestLibrary_personKey` |

Known limits: a non-ASCII letter compares as it is, so two spellings of an email that differ in the case of such a letter are two persons. The avatar key of an email with a non-ASCII capital letter, or with an outer Unicode space (U+00A0, U+0085, U+2028, U+3000 or a vertical tab), changed with this rule, so the next import fetches that picture again. A row that an older binary stored in `core_mentions`, `core_verified_bindings` or `core_identity_dns` for an email with a non-ASCII capital letter does not match. The link tables keep the form that they have, and each condition reads them through `LOWER()`. A condition through `LOWER()` uses no index of its email column, so the contributors of a repository group through a temporary B-tree in place of the author index.

## Cache

You can delete the storage under `repositories/` at any time; GitSocial uses `cache.db`, not the storage, to decide what to fetch. The cache is append-only. A commit that leaves its source branch (rebase, force-push) is stale: `cache.MarkCommitsStale` or `MarkCommitsStaleByRepo` sets its `stale_since`. In the workspace, a row is stale when its branch is not the [home](#workspace-home-branch) of its commit, and `MarkCommitsStaleByHome` sets the value. Timeline and list queries exclude stale commits, and thread and detail views show them dimmed.

| SQLite setting | Value |
|---|---|
| Journal | WAL, truncated to 64 MiB after a checkpoint |
| Connections | 16 |
| Page cache | 4 MiB per connection, 64 MiB for the pool |
| Temp store | memory |
| mmap | 256 MiB |

Each open pool holds `cache.lock` shared for its life, and a reseed holds it exclusive; `open.lock` serializes the version probe of each open.

| Rule | Test |
|---|---|
| Two processes that open an older cache together reseed it once | `TestOpen_concurrentReseedOnce` |
| A reseed is refused while another process holds the cache open | `TestOpen_reseedRefusedWhileOpen` |
| A leftover `cache.lock` is not an error | `TestOpen_staleLockFile` |
| A child process of a command uses the cache directory of its parent: `--cache-dir`, then `GITSOCIAL_CACHE_DIR`, which the command sets for each git process that it starts, then the default; the remote helper opens the cache only for the fork pull request area of a site step, so no other push makes the default cache directory | `TestResolveCacheDir`, `TestS3Helper_childUsesTheCacheOfItsParent` |
| The memo sessions are in `MEMO_SESSION_DIR`, else in `memo/session` of the cache directory of the command, else in the default; a command with `--cache-dir` writes no session in the default directory | `TestSessionDir_cacheDirOfTheCommand`, `TestMemoSession_underTheCacheDir` |
| A reseed keeps the notification state; a read marker of version 7 becomes a row that is sent and read | `TestOpen_reseedKeepsNotificationState` |
| A list of the cache has the key of the common git directory of its workspace and its ID; two workspaces with one list ID, `memo-inherits` included, do not change the lists, the timelines, the counts, the followed repositories, the `new-release` notifications or the analytics of each other | `TestLists_twoWorkspacesOneID` |
| Each reader of a list reads the lists of the common git directory of its workspace: the lists, the followed repositories, the posts and the count of a list, the timeline, the thread, follow and `new-release` notifications, the analytics, and the `list:` filter, the `list:` scope and the timeline of the search | `TestListReaders_workspaceOfTheList` |
| The list count of `status` and `social status` is the count of the social items of the members of the lists of the workspace, and the workspace count is that of the identity of the workspace | `TestStatusAndRepositories/Status_countsWorkspaceAndListItems` |
| An SQL text outside `core/cache/lists.go` that names both list tables, a copy of the fragment `cache.WorkspaceListRepositories`, fails the test, and so does an SQL text outside `core/cache` that reads the members of a list with no `git_dir`; the test reads the source, and `TestListReaders_workspaceOfTheList` holds what each reader gives | `TestWorkspaceListRepositories_oneDefinition` |
| The fragment joins a member to its list by the git directory and the ID, so a member counts only when its own git directory has the list | `TestWorkspaceListRepositories_joinsByTheKey` |
| A write of a list, an add and a remove of a member change the rows of their own git directory only, also for one member in one list ID of two git directories | `TestListWriters_onlyTheirKey`, `TestAddRepositoryToList_cacheKeyOfTheWorkspace` |
| The `list:` filter of the search finds a list by its name among the lists of the workspace only | `TestListReaders_listNameOfTwoKeys` |
| Each sync of the lists replaces the set of its git directory in one transaction, so after `social list delete` or `social list remove` and the next `fetch` or workspace sync no reader shows the old members; the delete and the remove change only the refs, and the add also adds the member to the cache at once | `TestLists_deletedListLeavesTheCache` |
| The schema version is 12; a change of it is a change of this test | `TestSchemaVersion_number` |
| A linked worktree reads the lists that a sync of its main tree wrote, with no sync of its own: the posts of a list, the search by a list, the timeline and the notifications | `TestLists_linkedWorktreeSharesTheLists` |
| Each spelling of a bare repository (an absolute path, a relative path, a trailing slash, the current directory) reads and writes the lists of one key | `TestLists_bareRepositoryEachSpelling` |

### Schema

Every extension table is keyed by `(repo_url, hash, branch)` into `core_commits` and carries the extension's prefix. Column lists are in `core/cache/db.go` and each extension's `schema.go`.

- `core_commits(repo_url, hash, branch, author_name, author_email, message, timestamp, edits, is_virtual, origin_author_name, origin_author_email, action, ...)` plus the generated `effective_*` columns
- `core_commits_version(edit_repo_url, edit_hash, edit_branch, canonical_repo_url, canonical_hash, canonical_branch, is_retracted)`: edit to canonical, authoritative for versioning
- `core_repositories`, `core_repository_meta`, `core_sync_tips`: followed and workspace repositories, their metadata, and the tips of the last workspace fetch
- `core_lists(git_dir, id, ...)`, `core_list_repositories(git_dir, list_id, repo_url, branch, ...)`: the lists of a workspace and their members, keyed by the common git directory of the workspace (`ws.CommonDir`) and the list ID, so two clones have two keys and a linked worktree has the key of its main tree. After a reseed, the lists of a workspace are in the cache again at its first `fetch` or its first command that syncs the workspace: `social timeline`, `history`, `mirror`, `search` with a memo tier, the TUI, and the `pm`, `review`, `release` and `memo` commands that read items; until then `notifications`, `search`, `social list show` and `status` show no list
- `core_fetch_ranges`: fetched time windows per repository
- `core_notification_state(repo_url, hash, sent_at, read_at)`: one row per notification event that was sent or read; the state of a commit holds for its hash, with no branch and in each repository ([NOTIFICATIONS.md](NOTIFICATIONS.md#types))
- `core_mentions`, `core_labels`, `core_trailer_refs`: `@` mentions, labels, and `Closes:`/`Refs:` trailers per commit
- `core_identity_dns` (24 h TTL), `core_verified_bindings`: identity caches ([IDENTITY.md](IDENTITY.md))
- `core_edit_acceptances`, `core_edit_declines`: outcomes of cross-repo proposals
- `social_items`, `social_interactions` (recounted on every write from the items that are not retracted), `social_followers`, `social_repo_lists`, `social_repo_list_repositories`
- `pm_items`, `pm_assignees`, `pm_links` (blocks, blocked-by, related)
- `review_items`, `review_reviewers`, `review_branch_observations` (current tips of every branch an open pull request points at, refreshed after fetch)
- `release_items`, `release_sbom_cache`
- `memo_items`

An edit is a complete replacement (GITMSG.md §1.5): the cache, the static pages and the site app take each field of an edited item from its latest edit, and the fixed fields from its first version. `core_commits.edits` stores the raw header value; `core_commits_version` is authoritative by repository and hash. Use `cache.ResolveToCanonical` and `cache.GetLatestVersion`. The latest edit is the one with the later author time, then the higher hash: `resolve.LaterVersion` is the one definition, `resolve.FixedFields` is the list of the fixed fields, and `resolve.Items` gives the versions and the fields of each item. The cache, the static pages and `gitmsg.GetHistory` call them, and the site app has the same functions in `gs-resolve.js`. `core_commits.timestamp` is the author time of the commit. An edit whose original is absent is not an item.

A read rule is a pure function in `core/resolve`, and `gs-resolve.js` has the same function under the same name on `GSR`. The [corpus](TESTING.md#corpus) in `core/resolve/testdata/corpus/` holds the two equal. `TestCacheEqualsResolve_core` holds the cache to `resolve.Items`, `TestCacheEqualsResolve_social` holds the members and parents of the two thread readers, the counts and the timeline of the cache to `resolve.Threads`, `resolve.InteractionCounts` and `resolve.Timeline`, `TestCacheEqualsResolve_pm` holds the items, the children, the links, the members, the progress and the board of the pm readers to `resolve.Hierarchy`, `resolve.Links`, `resolve.Members` and `resolve.BoardColumn`, `TestCacheEqualsResolve_review` holds the pull requests, the feedback, the summaries, `depends-on` and `closes` of the review readers to `resolve.Feedback`, `resolve.ReviewSummary`, `resolve.IsDraft` and `resolve.RefTargets`, `TestCacheEqualsResolve_release` holds the releases of `GetReleases`, with their tag, version and prerelease flag, and the count of `CountReleases` to `resolve.ItemType` and `resolve.Items`, and `TestCacheEqualsResolve_memo` holds the memos and the expiry filter of `GetMemos` to `resolve.ItemType` and `resolve.Expired`. The state refs and the search query are not in the cache: `TestStateReaders_equalResolve` holds the list and fork readers of `gitmsg` to `resolve.Lists` and `resolve.Forks`, and `TestParseSearchQuery_resolveGrammar` holds the search parser of `core/search` to `resolve.ParseSearch`. Each caller of a rule that builds a shape or reads data, an adapter, has a test in its own package, and [TESTING.md](TESTING.md#corpus) lists them.

Edit resolution applies only to same-repository edits (GITMSG.md §1.5), so a cross-repository edit is a proposal that has no effect until the owner accepts it. `proposals.Accept` writes an accepting edit: a same-repository edit of the owner that carries `accepts=<proposal>`. The accepting edit has priority in resolution, and its processing writes the `core_edit_acceptances` row. `proposals.Decline` publishes a marker at `refs/gitmsg/core/declines/*`. Both clear the marker of the proposer, and accept has priority over decline.

The accepting edit is a merge of three versions: the baseline, the proposal and the current version. The baseline is the latest version of the owner with an author time before that of the proposal, else the first version; an accepting edit of an older proposal is a version of the owner. The accept applies each field that the proposal changed against the baseline, a cleared field included, and keeps each other field of the current version. A reference, or an element of a list of references, with the text of the baseline is no change; each other field compares by what it names: a reference by `resolve.RefKey` in the repository of its message, a `base` or `head` by `resolve.BranchTarget`, a list as a set and an assignee or a reviewer by `resolve.PersonKey`. When the owner changed the same field in another way after the baseline, the accept refuses with `CONFLICT` and names the field; the history view of the TUI shows that message. When both made the same change, the accepting edit changes no field and records the acceptance. A field that the accept must write and cannot apply gives `UNSUPPORTED_FIELD` with its name: the `state`, `draft`, `merge-base` and `merge-head` of a pull request, a retraction, a field that the extension does not define, a date that does not parse, and an empty `start` or `end` of a sprint. A refusal writes nothing.

| Rule | Test |
|---|---|
| The baseline of an accept is the latest version of the owner with an author time before that of the proposal, else the first version | `TestAccept_baselineAtTheTimeOfTheProposal` |
| An edit of the owner after the proposal stays in each field that the proposal did not change | `TestAccept_keepsALaterEditOfTheOwner` |
| A reference or an element of a list of references with the text of the baseline is no change, so an inherited relative `closes`, `depends-on`, `base` or `head` keeps the repository of the owner; each other field of the item stays after an accept of one field | `TestAccept_inheritedReferences`, `TestAccept_eachField` |
| A field that the current version has with the proposed value is no refusal | `TestAccept_writesOnlyWhatIsLeft` |
| When the owner and the proposal changed one field in two ways after the baseline, the accept refuses with `CONFLICT`, names the field and writes nothing; the same change is no conflict | `TestAccept_conflictOnOneField` |
| The accept applies each field of an issue, a milestone, a sprint, a release and a pull request, a cleared field included; a field that it cannot apply gives `UNSUPPORTED_FIELD` with its name and no write | `TestAccept_eachField`, `TestAccept_clearedField` |
| A new reference of a proposal with the URL of the workspace that names no item of its type is refused by the writer, with no write, and the proposal stays pending; a relative reference names the repository of the proposer and is written with no lookup | `TestAccept_newReferenceThatNamesNoItem` |

Known limits of the accept:

- A version of the owner in the same second as the proposal is not in the baseline, so when the proposer saw it and the owner changed that field again later, the accept refuses with `CONFLICT`. A writer of GitSocial waits for the second after the latest version in its cache, so this occurs only for a proposal of a writer that does not wait, such as an older binary or another implementation, or of a clone that did not have the version of the owner in its cache.
- The baseline is found by the author time, so a proposer who did not fetch the latest edit of the owner puts back the older value of each field that this edit changed, with no `CONFLICT`.
- A relative reference that the proposal adds or changes names the repository of the fork, and the accept writes it with no check that the item exists.
- A sprint proposal of another implementation with no `state` field sets the sprint to open, because a field that an edit does not carry has no value.

A change to an item of a registered fork adopts the item and does not make a proposal (GITMSG.md §1.5). The first change writes a copy on the branch of this repository, and the copy carries `adopts=<original>` and a `GitMsg-Ref:` reference section with the author of the original. Each later change edits the copy.

### Resolved views

`core_commits` has the generated columns `effective_message`, `effective_author_name`, `effective_author_email` and `effective_timestamp`, which use the content of the latest edit and the origin fields in place of the raw values. Each extension has a `<ext>_items_resolved` view that joins its table onto `core_commits` and projects those columns under the display names:

```sql
CREATE VIEW {ext}_items_resolved AS
SELECT c.effective_message AS resolved_message, c.effective_author_name AS author_name, c.effective_timestamp AS timestamp, ...,
       COALESCE(e.type, 'default') AS type, e.field1, ...
FROM core_commits c
LEFT JOIN {ext}_items e ON c.repo_url = e.repo_url AND c.hash = e.hash AND c.branch = e.branch;
```

The denormalized columns `resolved_message`, `has_edits` and `is_retracted` are written only by `applyEditToCanonical` in `core/cache/versions.go`.

`core_commits.action` is the [timeline action](SOCIAL.md#timeline-actions) of a commit, NULL for none. The commit insert writes it for a first version, and `applyEditToCanonical` writes it for each edit of a canonical on each pass, so the value does not depend on the order of arrival. Only the timeline admits an edit row, through `cache.TimelineItemFilter`.

| Rule | Test |
|---|---|
| The action of an edit is the same for each order of arrival | `TestAction_orderOfArrival` |
| A text or label edit has no action | `TestAction_textEditHasNone` |
| An edit that adds an assignee is `assigned`, and one that adds a reviewer is `review-requested` | `TestAction_assigned`, `TestAction_reviewRequested` |
| A state change in the same edit wins over an assign | `TestAction_stateChangeWinsOverAssign` |
| A removal only, and a first version with assignees, have no action | `TestAction_unassignAndFirstVersionHaveNone` |
| The timeline has an assign at its own time | `TestTimeline_assignEntry` |
| An assign gives no new notification | `TestGetNotifications_assignActionAddsNothing` |
| An assign and a review request have their verb in the TUI and on the site | `TestActionLine_assignAndReviewRequest`, `unit_render_cards.js` |
| A proposal and a retraction have no action | `TestAction_proposalAndRetractionHaveNone` |
| A merge, a ready mark and a review have their action | `TestAction_pullRequestAndReview` |
| The timeline has the item at its creation time and each action at its own time | `TestTimeline_actionEntries` |
| A stale row of an action is in no timeline | `TestTimeline_excludesStaleAction` |
| A merge that closes an issue gives one entry: it hides the `closed` entry of each item that its `closes` names, with the same key of the display email, 0 to 60 seconds after the merge | `TestTimeline_mergeHidesIssueClose`, `TestCorpus/timeline.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `unit_resolve_adapters.js` |
| The actions of a retracted item are in no timeline | `TestTimeline_excludesActionOfRetractedItem`, `TestCorpus/timeline.json`, `unit_resolve.js` |
| No list other than the timeline shows an edit row | `TestGetPMItems_excludesActionRows` |
| The site app derives the same action as the cache | `TestCorpus/actions.json`, `unit_resolve.js`, `TestCacheEqualsResolve_core`, `unit_resolve_adapters.js` |

Use the view when the WHERE clause is on `core_commits` columns. Join `core_commits` to the extension table directly when the WHERE clause is selective on extension columns (`pm_items.state = 'open'`) or the query is a recursive CTE over extension relationships; otherwise, the planner scans `core_commits`. `social.GetComments`, and the thread and notification readers inside `social`, are the examples.

### Refs and keys

References are `[repo_url]#<type>:<value>`: `https://github.com/user/repo#commit:abc123def456` or, workspace-relative, `#commit:abc123def456`. Types: `commit`, `branch`, `tag`, `file`, `list`.

A reference of a message becomes a commit key and a hint in one function, `resolve.RefKey` (`refKey` in `gs-resolve.js`). Each store of a reference calls it, and keeps the hint in the branch column of the reference, or the branch of the message when the reference has none.

| Rule | Test |
|---|---|
| A commit reference names the hash of `resolve.RefTarget`, the repository of the message when it is relative and the identity of its repository part when it is full; a repository part that normalizes to nothing names none, and the text after `@` is the hint | `TestCorpus/ref_key.json`, `unit_resolve.js` |
| A reference with a hint that `protocol.ParseRef` refuses, such as `@feature+x`, keeps its target in the stores of `edits`, `accepts`, a decline subject, a trailer, the pm fields and links, `pull-request`, `original`, `reply-to` and the import, and in the readers of the `adopts` of an issue or a pull request | `TestVersionStores_refKey`, `TestSyncForkDeclines_refKey`, `TestTrailerProcessor_refKey`, `TestPMStores_refKey`, `TestCacheReleaseFromCommit_refKey`, `TestMessageToReviewItem_refKey`, `TestSocialStores_refKey`, `TestParseRefComponents_refKey`, `TestAdoptedOriginals_hintThatParseRefRefuses`, `TestAdoptedPRReaders_hintThatParseRefRefuses` |
| A pm reference field that is no commit reference keeps the value of the parser before `RefKey`, which the read rules keep as written | `TestCacheEqualsResolve_pm` |
| An `original` or a `reply-to` that `RefKey` reads as no commit, such as `#branch:x` or `#tag:v1`, names no item: the fetch and the local write store no repository and no hash for it, as `resolve.Threads` reads it | `TestSocialStores_noCommitReference` |
| An edit of an issue, a feedback or a pull request carries each stored reference as the store has it, with its hint and with no lookup | `TestCLI_issueEditKeepsStoredHints`, `TestUpdateFeedback_keepsTheStoredHint`, `TestUpdatePR_carriesStoredReferences` |

A reference from a user, the `<ref>` of a command, a reference flag of a write or a link of the TUI, becomes a commit key in one function, `gitmsg.UserRef`. A reference with a repository names that repository alone. A bare hash, a prefix and `#commit:<hash>` with no repository read the same, in the order of the groups: the workspace, the registered forks in their order, the followed repositories of the lists of the workspace, then each other repository of the cache. A hash of 12 characters names the item of the first group that holds it. A prefix shorter than 12 characters first selects the item hashes that start with it in all groups: two or more are an error that names each hash that matched, and one is read as that hash of 12 characters, so a prefix of an item that a fork shares names the item of the workspace. For each length, an item with a live or a virtual row counts before an item with only stale rows, and the hash of an edit names its item. When two repositories of one group hold the hash, a read uses the first, and a write stops with an error that lists the full references. `show`, `history` and the show commands of pm, review and release then print a `gitsocial:` hint on stderr with the other references, and no hint with `--json`. The memo commands use the groups the sessions, the personal repository, the project and the inherited repositories.

| Rule | Test |
|---|---|
| The workspace wins over a fork, a fork over a followed repository, a followed repository over another; a reference with a URL names that repository; two repositories of one group give the first and the others to a read and stop a write; a short prefix of two items is an error, and a short prefix of one item follows the order of the groups; the hash of an edit gives its item; for each length a live item counts before an item with only stale rows; a hash of more than 12 characters is cut to 12 | `TestUserReference_order` |
| The followed group is the same from a subdirectory of the workspace as from its root, sorted by identity | `TestUserRefGroups_subdirectory` |
| A candidate of a reader is read by its item: the type filter and the retraction apply to the item, an item with a live or a virtual row is live, and more candidates than the cap are an error, not a cut | `TestItemCandidates_liveAndStale`, `TestItemCandidates_manyRepositories` |
| The issue reader counts an edit by the type of its item, and the ambiguity error names the hash that matched beside its item | `TestGetIssue_prefixReadsTheItemType` |
| `show`, `pm issue show`, `pm milestone show`, `review pr show` and `release show` give the item of the workspace for a bare hash and for a short prefix that a fork also holds, and the item of the fork for a reference with its URL | `TestCLI_userRefOrder` |
| A read of a hash that two forks hold prints one `gitsocial:` hint on stderr, and none with `--json` | `TestCLI_userRefHint` |
| `history` reads its reference by `gitmsg.UserRef` as `show` does: a prefix of 7 characters, a hash of 40 characters and a bare hash of an item that only forks hold give the history, with the hint on stderr and none with `--json` | `TestHistory_userRef`, `TestHistory_relativeRefOfTheWorkspace` |
| Each write of an item and each reference flag of a write, as a bare hash and as `#commit:` with no repository, stops when two forks hold the hash, and writes no commit; a reference with a repository is written as given | `TestCLI_referenceFlagsInTwoForks`, `TestSocialWriters_hashInTwoForks`, `TestMemoItemByRef_groups` |
| `show` gives a feedback, a memo and a commit with no extension row by the social reader | `TestCLI_showEachKind` |
| A location of the TUI carries the full reference of its item | `TestResolveRefLocation`, `TestTagsEnterOpensReleaseOrCommit` |
| A `local:` identity stays as it is: in a work tree with no remote in a directory `x.git`, and for a personal memo repository `p.git`, the reference that a list prints names its item, and the cache holds one identity | `TestNormalizeURL_localIdentity`, `TestCorpus/ref_key.json`, `unit_resolve.js`, `TestLocalIdentity_gitSuffixDirectory`, `TestLocalIdentity_personalRepoGitSuffix` |
| A trailing slash, a doubled slash, a `./` part or a relative form of the directory of a workspace with no remote gives the identity of its plain absolute git root; the first three give one identity of a memo tier repository | `TestReadWorkspace_noRemoteOneSpellingOfTheRoot`, `TestLocalRepoURL_oneSpelling`, `TestLocalIdentity_trailingSlashOfTheRoot` |

Known limits: a hash is compared by its first 12 characters, so a longer text with the same first 12 characters names the same item; the read commands other than `show`, `history` and the show commands of pm, review and release print no hint for a hash in two repositories of one group.

A repository has two names:

- The identity is `protocol.NormalizeURL` of an address: the key of each cache row, ref path and comparison. It has no user information for a `scheme://` URL other than `ssh://`, `git+ssh://` and `ssh+git://`, so a token of an address is in no key; one of these three keeps its user. The last `@` before the first `/`, `?` or `#` ends the user information, and a URL with nothing after it has no identity. An output or a log line that prints an address prints it through `protocol.WithoutUserInformation`: the debug line and the error text of each git command print each argument so, `PrintError`, `PrintSuccess` and the error of a command that RunE returns print each URL of their text through `protocol.TextWithoutUserInformation`, and `log` prints the address of a state ref so (`TestDefaultExec_noUserInformationInTheLog`). What git itself prints is not changed. A workspace with no remote has the identity `local:<git root>`, from each of its directories.
- The address is the URL as the user typed it, stored in the list member, fork or memo inherit ref and given to git. A writer of one of these refs removes the user information of a `scheme://` URL other than `ssh://` by `protocol.StripUserInformation`, because a push sends the ref, and the CLI and the TUI then show `credentials in the URL are not stored: use a git credential helper`; the origin of the workspace keeps its user information in the git config.

Known limits of the user information rule: `https://git@host/o/r` loses `git@`, so a git credential helper that selects by the user name gets no name. A URL that is not valid, with a `/`, `?` or `#` in its token, keeps the part of the token after that character. A session memo keeps the old identity of the workspace ([MEMO.md](MEMO.md#sessions)).

An address has the type `protocol.Address`, and each function of the library that takes a URL for git takes one. `social.RepositoryAddress` gives the stored address of an identity, in this order: the origin of the value (`Workspace.Address`), a registered fork (`Workspace.ForkAddresses`), a git remote of the workspace, a list member. A text becomes an address only where it enters (a user argument, a git remote, the message of a state ref, a list member), `TestLibrary_addressAtTheGitBoundary` holds the list of those places, and no identity becomes an address. A repository that has no stored address, such as one that only a message or a TUI location names, gets its identity as its address from one function, `protocol.AddressOfIdentity`. The CLI commands `clone`, `remote add`, `fork create`, `personal` and the mirror targets give git the argument as the user typed it, and `objstore` gives git the upstream URL of the bucket document.

An identity has the type `protocol.RepoID`: each cache key, commit key, ref path, comparison and repository field of a row, an item or a view holds one. `protocol.NormalizeURL` is the one function that makes an identity from a text, and `protocol.IdentityOf` gives the identity of an address. A text becomes an identity by `protocol.NormalizeURL` where it enters (a user argument, each element of a scope, a filter of a query, the repository part of a reference), and a function that takes an identity does not normalize it again. A conversion `protocol.RepoID(...)` is only in five kinds of functions: the maker `protocol.NormalizeURL`; the `local:` identity of `gitmsg.ReadWorkspace` and of a memo tier repository; a reader of a store that holds identities by its writer (a cache column that a scan cannot read into the type, a key of a settings map, the route of a TUI location (`Location.RepoParam`), the git config of a session memo); the old identity rule of the one-time move of the settings; and the JSON copy of a memo with its tilde text. `TestLibrary_repoIDKeys` holds the list of these readers and of the URL names that are not identities, such as a web link, an s3 URL or a typed text, and its list of violations is empty. The identity of a workspace with no remote is `local:` and the absolute clean path of its git root, with no symlink resolved, so `-C x/`, `-C x` and a subdirectory give one identity; a memo tier repository has `local:` and its clean path. `protocol.NormalizeURL` removes only the outer spaces of a text that starts with `local:`, because a path names one directory, and `x.git` and `x` are two. Known limit: a cache that older code made for a work tree whose directory name ends in `.git` holds its rows under a second identity and shows no older item until the cache is deleted.

The owner of an address sets the remote that git fetches from: the fetch of a list member, a memo inherit included, sets the remote of an existing storage clone, and the fetch of a registered fork sets its fork remote. A read of one repository (`fetch <url>`, `--repo`, a TUI location) gives its address only when it creates the clone.

A repository has an identity, and a person has a verified binding; do not use the word "identity" for a third concept.

A virtual commit is a commit that a `GitMsg-Ref` trailer references and that is not fetched yet. It is stored with `is_virtual = 1` and full metadata, and a fetch of the commit changes the value to `0`.

State refs under `refs/gitmsg/`:

- `refs/gitmsg/<ext>/config`: per-extension JSON config
- `refs/gitmsg/core/forks/<urlHash>`: one ref per registered fork
- `refs/gitmsg/core/declines/<hash>`: one ref per declined proposal, keyed by the repository and the hash of the proposal, subject is the proposal ref; a ref that an older binary wrote under its old name can be a second ref of one proposal, and a reader counts the proposal one time
- `refs/gitmsg/review/merged/<hash>`: the merge head of a merged pull request, keyed by the 12-character hash of the pull request; `pr merge` writes it
- `refs/gitmsg/<ext>/lists/<name>/_meta` and `.../items/<refHash>`: list metadata and one ref per member

Each element has its own ref, so adds of different elements from several clones do not collide. Metadata is at `_meta`. Git refuses a child ref under a parent ref that has the same name.

A list member, a fork and a memo inherit are live when the tip of the ref has a message (`resolve.StateLive`), and a list is live when the tip of its `_meta` ref is a JSON object, so a list with no `_meta` ref is no list (`resolve.Lists`). `resolve.StateRef` tells what a ref name names, and no reader uses the ref name alone. `gitmsg.ReadStateRef` reads one ref, `EnumerateLists`, `ReadList`, `gitmsg.ReadWorkspace` for the forks and `memo.ListInherits` read the tips of a namespace with one `for-each-ref` (`gitmsg.ReadStateTips`), and the site app calls the same functions in `gs-resolve.js`. A fork and a memo inherit are found by the identity of the address in the message of their ref, not by the ref name, so a ref that an older identity rule keyed is found too. A removal adds a commit with an empty message, a tombstone, and the ref stays (GITMSG.md §2). `gitmsg.FetchStateRefs` fetches the state refs of a remote into `refs/gitsocial/tracking/<remote>/gitmsg/*`, the remote as last seen, and applies them to `refs/gitmsg/*`; the workspace fetch and `personal sync` call it for `origin`.

| Rule | Test |
|---|---|
| An identity has no user information for a `scheme://` URL other than `ssh://`, `git+ssh://` and `ssh+git://`, which keep their user, the last `@` before the first `/`, `?` or `#` ends it, a URL with nothing after it has no identity, and the site app gives the same identity | `TestNormalizeURL_noUserInformation`, `TestCorpus/ref_key.json`, `TestCorpus/branch_target.json`, `TestCorpus/forks.json`, `unit_resolve.js` |
| `my` and `workspace` name the workspace in `search --repo`, `search --scope repository:` and the inline `repo:` filter (`gitmsg.RepositoryOfText`), and each other text names its `protocol.NormalizeURL`, so a repository whose address normalizes to `my` or `workspace` cannot be named by that text; a `--repo` or a `--scope repository:` that names no repository is exit code 2 | `TestRepositoryOfText_workspaceWords`, `TestSearchScope_unknownText` |
| A fork, a list member and an inherit are stored with no user information, the writer gives the fact, and the CLI prints one line on stderr, none with `--json` | `TestAddFork_removesUserInformation`, `TestAddListMember_removesUserInformation`, `TestAddInherit_removesUserInformation`, `TestCLI_credentialsNotStoredLine` |
| A thin push writes the upstream URL of its bucket with no user information, and keeps the pins of a stored URL that differs only by user information; each reader of the object gives the URL with none, and `status` prints one line on stderr, none with `--json`, while the bucket has a token ([S3.md](S3.md#thin-fork-buckets)) | `TestPublishThinUpstream_keepsThePinsOverAnOldURL`, `TestThinUpstream_readersGiveNoUserInformation`, `TestThinBucket_statusWarnsOfCredentialsInTheUpstreamURL` |
| A removed member, fork or inherit stays removed after a push and a fetch, and reaches a second clone | `TestRemoveListMember_survivesPushAndFetch`, `TestRemoveListMember_reachesSecondClone`, `TestRemoveFork_survivesPushAndFetch`, `TestRemoveInherit_survivesPushAndFetch` |
| In a workspace whose origin has a token, no output of a command that reads or lists items, adds or removes a fork, a list member or an inherit, or fails on a typed reference, plain or `--json`, no debug line, no cache row, no message or state ref that it writes and no personal setting holds the token. Over old data, a cache, settings, a fork, a list member and an inherit that older code wrote with tokens, no output, cache row, live state ref or present setting holds one; the history of the settings ref and of an old state ref, the storage clone of an old member and the git config of the workspace keep theirs | `TestCLI_noTokenOfTheOrigin`, `TestReadWorkspace_addressKeepsUserInformation`, `TestTextWithoutUserInformation` |
| A reference that the user types with user information in its repository part is written with the identity of that part, by `protocol.LocalizeRef`, in each reference field of pm, review and social | `TestUserRef_noUserInformationInTheMessage` |
| Over a cache that older code built for an origin with a token, the first command deletes each row of the old identity of the workspace (`cache.DeleteOldIdentity`) and moves the read state of notifications, which is found by the hash, to the identity; the sync builds the rows under the identity with no user information, and the timeline and the lists of issues, milestones, pull requests, releases and memos show each item one time. A workspace whose address has no user information makes no query and starts no git process for it | `TestWorkspaceSync_identityRuleChange` |
| A second removal adds no commit | `TestRemoveListMember_idempotent` |
| A fork, a list member and an inherit that the code before the user information rule stored with a token are listed one time by the identity, fetched at the stored address and removed by each spelling; an add of each spelling writes the stored address again with no user information (a fork and an inherit at the key of the identity, a list member on its own branch), tombstones the old ref and prints the line, and an add of an element that is stored with no user information writes nothing and prints no line | `TestForks_oldIdentityRule`, `TestListMembers_oldIdentityRule`, `TestInherits_oldIdentityRule`, `TestListInherits_oneTimeForEachIdentity`, `TestAddFork_storedWithNoUserInformation`, `TestAddInherit_removesUserInformation` |
| A list add of an address with a `#` is refused with `INVALID_ARGUMENT` and a message that names `--branch` and `--all-branches`, and writes no member ref and no cache row | `TestAddListMember_refusesAnAddressWithAHash`, `TestSocialListAdd_refusesAnAddressWithAHash` |
| `memo inherit add` of an address with a `#` is refused with `INVALID_ARGUMENT`, and writes no inherit ref and no list member | `TestAddInherit_refusesAnAddressWithAHash`, `TestMemoInheritAdd_refusesAnAddressWithAHash` |
| A list add that finds a member stored with user information before a clean member of the same repository removes the old member, adds nothing and answers with a success that names the clean member | `TestAddListMember_onlyRemovesAnOldMember` |
| An add of a live inherit makes its member of the `memo-inherits` list live again | `TestAddInherit_repairsTheListMember` |
| An add after a removal puts the element back, with the tombstone as parent | `TestAddListMember_afterRemoval`, `TestAddFork_afterRemoval`, `TestAddInherit_afterRemoval` |
| An import does not add a removed fork again, nor a fork that is live under the key of an older identity rule: a remove of such a fork also writes a tombstone at the key of the identity. A tombstone that older code wrote under an older key has no address, so it is not found and an import adds that fork again | `TestAddForks_keepsRemoval`, `TestRemoveFork_oldKeyStaysRemovedForTheImport`, `TestAddForks_keepsALiveOldKey` |
| A deleted list is in no list result, and its ID can be used again | `TestDeleteList_survivesPushAndFetch`, `TestCreateList_afterDelete` |
| The push preview counts a removal as one ref | `TestGetPushPreview_countsRemoval` |
| A fetch creates a missing state ref, fast-forwards one that is behind, and keeps one that is ahead | `TestFetchStateRefs_appliesByRule`, `TestSyncWorkspaceOrigin_keepsLocalAheadStateRef` |
| A diverged state ref takes the remote tip, and the log names the dropped tip | `TestSyncWorkspaceOrigin_divergedStateRefTakesRemote` |
| The fetch does not overwrite a state ref that changed after its read | `TestApplyStateRefs_skipsConcurrentWrite`, `TestWriteRefFrom_staleOldValue` |
| A config that the fetch brings is read in the same process, with no new start | `TestFetchStateRefs_clearsTheConfigMemo` |
| A workspace sync whose walked refs changed, a new cache included, and each fetch of the origin record the proposal of each decline ref of the workspace, so a proposal that the owner declined is not pending again after a cache delete or in a second clone of the owner | `TestDecline_workspaceSyncReadsTheDeclineRef`, `TestDecline_fetchOfASecondCloneReadsTheDeclineRef` |
| `personal sync` pushes an unpushed settings change | `TestPersonalSync_localAheadConfig` |
| The site app shows and counts only live lists, members and forks | `unit_state_tombstones.js`, `unit_resolve_adapters.js` |
| A list is live when the tip of its `_meta` ref is a JSON object; a list with no `_meta` ref, a tombstone there or other text is no list, and its members are not listed, in `gitmsg` and in the app | `TestCorpus/lists.json`, `TestCorpus/state_ref.json`, `unit_resolve.js`, `TestStateReaders_equalResolve`, `unit_state_tombstones.js`, `unit_resolve_adapters.js` |
| A member and a fork are live when the tip has a message; the address of a fork is the first line of its message, and of two addresses with one identity the first stays | `TestCorpus/state_live.json`, `TestCorpus/forks.json`, `unit_resolve.js`, `TestStateReaders_equalResolve`, `unit_state_tombstones.js`, `unit_resolve_adapters.js` |
| `EnumerateLists` reads only the lists of its extension | `TestEnumerateLists_ownExtension` |
| A tip of a namespace that cannot be read is an error of `EnumerateLists` and `ReadList`, not an empty result; the fork read of `ReadWorkspace` in a work tree and `ListInherits` log it at warn level and give none | `TestStateReaders_unreadableTip` |
| `social list create` refuses a list ID that differs only in case from a live list on a file system that ignores case, and the first list keeps its name and members; on a file system that compares case it is a second list | `TestListManagement/CreateList_caseOfAnotherList` |

Fork refs sit outside `refs/gitmsg/`, keyed by `fetch.URLHash` of the fork identity:

- `refs/forks/<hash>/gitmsg/*`: the protocol branches a registered fork publishes, written by `core/fetch`
- `refs/fork/<hash>/<branch>`: the code branches that a cross-fork diff uses, written by `extensions/review`

### Fetch rules

| Repository | Cache | Storage |
|---|---|---|
| Workspace | full history, local branches and `origin` | the workspace directory |
| Followed with `#branch:*` | full history, all branches | persistent |
| Followed on one branch | full history, incremental | persistent |
| Not followed | a 30-day window | may be deleted at any time |

All-branch following stores each commit under its real refname; a commit that a `gitmsg/*` branch reaches is stored under the first such branch by name, also when a code branch reaches it. Deduplication, stale marking and the count of the live rows of a followed repository work per repository through `FilterUnfetchedCommitsByRepo`, `MarkCommitsStaleByRepo` and `CountLiveCommitsByRepo`.

A store has the partial clone filter `blob:none` only when its remote can apply it: a local path, `file`, `ssh` and `git` keep it, an `http` or `https` remote keeps it when its protocol v2 capabilities name `filter` for `fetch`, and a dumb http server or an `s3` remote gets a plain fetch.

| Rule | Test |
|---|---|
| A fetch of a followed repository keeps a complete store complete, and a second fetch marks no older commit stale | `TestFetchRepository_secondFetchKeepsTheHistory` |
| The first fetch of a followed repository with no fetched row brings the full history, also from a shallow store; a virtual row is not a fetched row | `TestFetchRepository_followAfterAVirtualRow`, `TestFetchRepository_followAfterAWindowWithNoRow` |
| A failed unshallow is followed by a plain fetch: the new commits arrive, the store stays shallow and no row is marked stale; when the plain fetch fails too, the fetch fails | `TestFetchRepository_shallowStoreOverDumbHTTP`, `TestFetchAllBranches_shallowStoreMarksNoRowStale` |
| `--unshallow` goes only to a shallow store | `TestHistoryArgs_unshallowOnlyForAShallowStore` |
| A dumb http or `s3` remote, and a smart one with no `filter` capability, give a store with no filter; a fetch over dumb http starts a small fixed count of git processes | `TestFitFilter_dumbHTTPRemoteHasNoFilter`, `TestFitFilter_smartHTTPRemote`, `TestFitFilter_smartHTTPRemoteThatCannotFilter`, `TestFitFilter_remoteHelperHasNoFilter`, `TestFitFilter_smartByFormRunsNoGit`, `TestFetchRepository_dumbHTTPRemote` |
| A followed repository with a shallow store gets its full history again, and its stale rows become live | `TestFetchRepository_repairsAShallowStore`, `TestFetchRepository_windowOfARepositoryThatIsNotFollowed` |
| The window fetch of a repository that is not followed makes a shallow store and marks no row stale | `TestFetchRepository_windowOfARepositoryThatIsNotFollowed` |
| A failed fetch keeps the last fetch time of the repository | `TestFetchRepository_failedFetchKeepsTheLastFetchTime` |
| A commit that a force push removes is stale; the stale mark does not read a shallow store | `TestFetchRepository_forcePushStalesTheDroppedCommit`, `TestFetchRepository_repairsAShallowStore` |
| A fetch range has the UTC date of the command, of the oldest commit or of the start time, and the months of a window fetch of the TUI are those of the UTC date | `TestFetchRange_utcDate`, `TestMonthRanges_utcDate` |
| A window fetch from the date `since` to the date `before` stores and reads each commit whose committer time is from 00:00:00 UTC of `since` to 23:59:59 UTC of `before`, in each zone and at each clock time of the machine: git gets a full UTC time for each end | `TestGetCommits_windowOfUTCDays`, `TestFetchRepository_windowKeepsTheFirstUTCDay` |
| The walk of a followed repository reads the branches and no ref under `refs/gitmsg/`, so a commit of a state ref is no row of the cache and is not in the count of the fetch; the `timeline` scope of the social log reads the state refs (`StateRefs`) | `TestGetCommits_allLeavesOutStateRefs`, `TestFetchRepository_storesNoStateRefCommit`, `TestGetLogs_entryTypes` |
| `fetch` and `social fetch` print one stderr line for each registered fork that cannot be fetched, none with `--json`, and the key `Forks` of the JSON holds the errors; the exit code stays 0 | `TestFetch_forkErrors`, `TestSocialFetch_forkErrors` |
| A new commit that a `gitmsg/*` branch and a code branch both reach is stored under the `gitmsg/*` branch, for each name of the code branch and also when a newer commit of the code branch reaches it first; a commit that only a code branch reaches stays under that branch | `TestFetchAllBranches_codeBranchFromTheContentBranch` |
| After a fetch of a complete store of a followed repository, the cache has a fetched row for each commit that a walked ref reaches: a commit with an older committer time that arrives later, a new branch of old commits, and each branch of a repository that a fork fetch or a one-branch follow fetched before | `TestFetchRepository_oldCommitThatArrivesLate`, `TestFetchRepository_followedLaterOnAllBranches`, `TestFetchRepository_followedAfterAForkFetch`, `TestFetchRepository_missingSetOfManyChunks` |
| A commit that this rule reads has the branch of the walk, a `gitmsg/*` branch first, as a commit that the time read gives | `TestFetchRepository_lateCommitOfAContentBranch` |
| A fetch of a complete store reads the commits after the newest author time in the cache less one minute; after the stale mark it compares the count of the live rows with the commits of the walk, and only a lower count reads the commits with no row by their hash. A fetch with nothing new starts no other git process, also for a source with a merge commit; the list of the commits of the walk holds no merge commit, no commit that only a tag reaches and no state ref commit | `TestFetchRepository_noNewCommitCostsOneQuery`, `TestGetAllCommitHashes_commitsOfTheWalk`, `TestMissingHashes_equalCountReadsNoHash` |
| A shallow store reads no commit by this rule | `TestFetchAllBranches_shallowStoreSkipsTheMissingSet` |
| A commit whose message holds the byte 0x1E or 0x1F is read with its message and its branch, in a walk and in the commit range of a pull request | `TestGetCommits_separatorBytesInTheMessage`, `TestGetCommitRange_separatorBytesInTheMessage`, `TestFetchRepository_commitWithASeparatorByte` |
| A fetch that cannot read a commit with no row logs one warn line with the repository, the count and the first five hashes | `TestFetchRepository_unreadableCommitLogsOneWarnLine` |
| The first fetch of many registered forks into a new fork repository stores the rows of each fork with no error: the remotes are set one at a time, before the parallel fetches, because git locks the config file for each write; two forks with the same commits each get their rows | `TestFetchForks_eachForkOfOneFirstFetch`, `TestFetchForks_eachForkOfEqualCommits` |

Known limits:

- A commit that the reader cannot read, such as one whose message holds the byte 0x1E, then 12 or more lowercase hex characters and the byte 0x1F, gets no row. Each fetch of its repository then reads the missing commits again.
- The store does not prune, so a branch that a source deletes stays in the store and its commits are not marked stale.
- The fetch of a repository that is not followed marks no row stale.
- A window fetch of a followed repository in the TUI makes its store shallow until the next fetch of its list.
- A store whose http remote passed the filter check keeps the filter when that remote later serves only the dumb transport.
- A row that an older binary stored for a commit of a state ref stays live until the next fetch of a complete store marks it stale.
- A row that an older binary stored under a code branch for a commit of a `gitmsg/*` branch stays under the code branch, and its extension does not read it, until the cache is deleted.

### Workspace home branch

The workspace sync stores each commit under one branch, its home, and the home is a function of the current refs. A cache built from empty has the same live rows as a cache that followed each change. `core/fetch/home.go` computes the home, and `SyncWorkspaceOrigin` and each `SyncWorkspace*` function ingest through it, with the workspace sync function of each extension and the mention and trailer processors.

| Rule | Value | Test |
|---|---|---|
| Walked refs | `refs/heads/*` and `refs/remotes/origin/*`; no other remote, no tag, no state ref | `TestWorkspaceSync_otherRemoteAddsNothing`, `TestWorkspaceSync_skipsStateRefs` |
| Logical branch | the ref name without `refs/heads/` or `refs/remotes/origin/` | `TestWorkspaceSync_contentBranchHome` |
| Default branch | the `HEAD` of `origin`, then `main`, then `master`, then the first code branch by name | `TestDefaultBranch_ignoresCheckout` |
| Home | the first branch that reaches the commit: the default branch, then each `gitmsg/*` branch by name, then each other branch | `TestHomeBranch_precedence` |
| Order of the other branches | a branch whose tips another branch reaches comes first; unrelated branches sort by name | `TestHomeBranch_stackAncestorFirst` |
| Live row | the row whose branch is the home; each other row of the hash is stale | `TestWorkspaceSync_mergeMovesHome`, `TestWorkspaceSync_selfHeals` |
| Read state | found by the hash, so it holds on each row of the commit | `TestReadState_branchFree` |
| Gate | the names, tips and symrefs of the walked refs, in `core_sync_tips` | `TestWorkspaceSync_gateEqualsWalkSet` |
| Stable branches | the default branch and the `gitmsg/*` branches; the sync reads only the commits after their last tips | `TestWorkspaceSync_rewindTakesTheFullPath` |
| Full comparison | on a first build, a tip from older code, a stable branch that lost a commit, or a new set of stable branches; it reads each row | `TestWorkspaceSync_rewindTakesTheFullPath`, `TestSyncTip_oldFormatTriggersSync` |
| Tip | advances only when each commit has its home row | `TestWorkspaceSync_tipNeedsFullState` |
| Finalize | the stale marks and the tip are written only if no walked ref moved during the sync | `TestWorkspaceSync_refChangeDuringSyncSkipsFinalize` |
| Origin sync | ingests with the sync functions in `Options.WorkspaceSyncs`; with none, the gate stays open for the caller | `TestSyncWorkspaceOrigin_runsTheWorkspaceSyncs` |
| Rebuild | the live rows equal those of a cache built from empty | `TestWorkspaceSync_rebuildEqualsIncremental` |
| Message of a local write | the message as git gives it, the form that the sync stores | `TestLocalWrite_messageOfTheSync` |
| Lookup of a commit | by repository and hash, the live row first | `TestGetCommit_prefersLive` |
| Item reader | an item, a commit, the links and the counts of an item are read by repository and hash, the live row first, then a virtual row, then a stale row; the text after `@` of a reference is not read, also in the cycle check of a parent | `TestItemReaders_referenceWithAnotherBranch`, `TestGetLinks_byCommitKey`, `TestRefreshInteractionCounts_byCommitKey`, `TestDeriveHierarchy_cycleThroughAnotherBranchText` |
| Retraction check | `pm issue close` reads the retraction of an issue by repository and hash, so a reference with another branch text or with none to a retracted issue gives `RETRACTED`; the cycle check of a parent compares commit keys | `TestCloseIssue_retractedByAnotherBranchText`, `TestDeriveHierarchy_cycleThroughAnotherBranchText` |
| Canonical of a commit | `cache.ResolveToCanonical` and `cache.GetLatestVersion` give a commit key and no branch of the caller; a caller that needs a row, the links of an issue, the edit of a post, a mirror of an accepted proposal and a TUI target of an edit, reads the live row | `TestResolveToCanonical_noBranchFromTheCaller`, `TestGetLinks_byCommitKey` |
| Proposal marker | an acceptance and a decline are read and written by the repository and the hash of the proposal, one row each under the branch of the live row of the edit, and one decline ref; a reference with another branch text or with none is accepted and declined; a reader of a decline ref takes the proposal from its subject | `TestAccept_referenceWithAnotherBranch`, `TestDecline_referenceWithAnotherBranch`, `TestAddDecline_oneRefForEachProposal`, `TestSyncForkDeclines_refOfAnOlderBinary` |
| Children and reply chain | the children of an issue match its `parent` or `root` reference, and each step of the reply chain of a comment its `reply-to` or `original`, by repository and hash, to the live row; the text after `@` is not read | `TestCorpus/hierarchy.json`, `TestCacheEqualsResolve_pm`, `TestGetParentChain_anotherBranchText` |
| Reference target | matched by repository and hash, the live row first; the stored reference keeps its branch | `TestGetComments_movedCommit`, `TestRecount_movedTarget`, `TestGetTrailerRefsTo_branchlessTrailer`, `TestResolveRefLocation` |
| Milestone, sprint, original and pull request of a stored reference | matched by repository and hash in the analytics, the search, the memo comment notification and the feedback notification; the hint is not read | `TestGetAnalytics_milestoneCountsByRepositoryAndHash`, `TestSearch_milestoneAndSprintByRepositoryAndHash`, `TestMemoCommentNotifications_originalByRepositoryAndHash`, `TestGetFeedbackNotifications_pullRequestByRepositoryAndHash` |
| Edit resolution | the canonical is matched by repository and hash, and its resolved state is on each row of the hash | `TestApplyEdit_everyRowOfTheHash`, `TestInsertCommits_editAppliesAcrossBranch`, `TestSyncWorkspace_editSurvivesMerge` |
| Fields of an edited item | the fields and the content of the latest edit, and a field that it does not carry has no value; `type`, `adopts`, the origin fields, `original`, `reply-to` and `pull-request` are those of the first version | `TestApplyEdit_labelsFromLatestEdit`, `TestUpdateIssue_clearsLabels`, `TestApplyEdit_feedbackColumns`, `TestReviewSummary_editedVerdict`, `TestSitePages_editAbsentFieldHasNoValue`, `TestCorpus/items.json`, `TestCorpus/fields.json`, `unit_resolve.js` |
| Latest edit | the later author time, then the higher hash, for each order of arrival | `TestCorpus/later_version.json`, `TestCorpus/items.json`, `unit_resolve.js`, `TestApplyEdit_sameSecondTakesHigherHash`, `TestApplyEdit_earlierTimeArrivesLater`, `TestSitePages_currentVersionOrder` |
| Author time of an edit | before its commit, each writer of an edit or a retraction reads the latest version of its item in the cache and, when the real clock is not in a later second than that version, waits until it is, at most 2 seconds; the commit then has the time of git, so each author time is the real time. A caller that gives an author time, only the import, does not wait (`cache.WaitForSecondAfterLatestVersion`) | `TestWaitForSecondAfter_waitsOnlyInTheSecondOfTheLatestVersion`, `TestLatestVersionTime_sameRepositoryVersions`, `TestPMEdits_lastWriteIsLatest`, `TestPMEdits_noWaitAfterAnEarlierSecond`, `TestPMEdits_waitIsBounded`, `TestReviewEdits_lastWriteIsLatest`, `TestReleaseEdits_lastWriteIsLatest`, `TestMemoEdits_lastWriteIsLatest`, `TestSocialEdits_lastWriteIsLatest`, `TestMergePR_approvalAfterTwoFastUpdates`, `TestTimeline_fastEditThenMergeHidesTheClose`, `TestAccept_versionInTheSecondOfTheProposal` |
| Time of a commit | the author time | `TestGetCommits_authorTime` |
| History | the versions from the latest to the original, each with the fixed fields of the original | `TestGetHistory_orderAndFixedFields` |
| Orphan edit | an edit whose original is absent is in no list | `TestGetPMItems_excludesOrphanEdit`, `TestSitePages_dropsOrphanEdit`, `TestCorpus/items.json`, `unit_resolve.js` |
| Edit reference with a URL | an `edits` reference with the full URL of its own repository applies in the cache; the hash names the original, the branch after `@` is not read, and a repository part that normalizes to nothing does not count | `TestApplyEdit_fullURLOwnRepo`, `TestCorpus/ref_target.json`, `TestCacheEqualsResolve_core` |
| Edit writer | carries each field of the current version; `social edit` with no labels carries the labels | `TestEditPost_carriesLabels` |
| Stale source | no mention notification, no trailer notification and no trailer reference | `TestMentionProvider_excludesStaleCommit`, `TestGetTrailerRefsTo_excludesStaleSource` |
| Stale row | in no list, count or notification; a lookup by hash takes the live row first | `TestGetPMItems_excludesStaleCommit`, `TestGetPMItemByRef_liveFirst`, `TestNotifications_excludesStaleComment` |
| Write of an item that left its branch | an edit, a close, a reopen, a merge, a draft mark and a sync, and each writer that writes through them such as an adopt and an accept, refuse an item of a repository and hash with no live row and no virtual row with `NOT_FOUND` and a message that says that the item left its branch, and write nothing (`cache.CheckOnBranch`); a retraction is written, and an item with a live row beside a stale row is written | `TestWriters_refuseAnItemThatLeftItsBranch` (`pm`, `review`), `TestEditRelease_itemThatLeftItsBranch`, `TestEditMemo_itemThatLeftItsBranch`, `TestEditPost_itemThatLeftItsBranch` |
| Order and page of a list | the issues, the milestones, the releases, the pull requests, the timeline and the posts of a repository or a list are newest first, then the higher hash; the next page of the TUI starts after the timestamp and the hash of the last row (`cache.PageCursor`, `cache.AfterCursor`), so each item of one timestamp is on one page; with the registered forks, the rows of one hash are together and the rows after the listed one are the rows that the list drops | `TestPMLists_pagesOfOneTimestamp`, `TestGetReleases_pagesOfOneTimestamp`, `TestGetPullRequests_pagesOfOneTimestamp`, `TestGetPosts_pagesOfOneTimestamp`, `TestGetIssuesWithForks_pagesOfOneTimestamp`, `TestGetPullRequestsWithForks_pagesOfOneTimestamp`, `TestIssuesPaging_oneTimestamp` |
| Order of a list of the site app | the posts, the issues, the milestones, the pull requests with the fork pull requests, the releases, the memos and the timeline are in the order of the cache: the display time descending, then the 12-character hash descending; an action entry of the timeline has the hash of its edit, and the search results of one relevance have the same order | `unit_resolve_adapters.js`, `unit_timeline_hydration.js`, `unit_render_detail.js`, `unit_pm_search.js` |
| Order of the search of the CLI and the TUI | the results of one score, and each result with `--sort date`, by the time descending, then the 12-character hash descending, also at the limit of the query and in each group | `TestSearch_tieByHash` |
| Source of a search | the repositories of `--tier`, else `--repo`, else `--scope repository:`, else an inline `repo:`, and the list of `--scope list:`, else an inline `list:`, by its ID or its name; an inline `repo:` that names no repository gives no row; a repository and a list are an intersection, and with neither the source is the timeline: the workspace, its registered forks and the members of its lists. A `repo:` or `list:` filter finds its items when the workspace has a registered fork | `TestSearch_filterWithARegisteredFork`, `TestSearch_cliFilterWithARegisteredFork`, `TestSearchScope_readsEachForm`, `TestSearchScope_filterOfTheSameKind`, `TestSearchScope_tier`, `TestSearch_timelineHasTheForksOfTheValue` |
| Scope of `search` | `--scope` takes `timeline`, `list:<name or ID>` and `repository:<url>`; another text, a scope with no value and `repos:` are exit code 2 | `TestSearchScope_unknownText`, `TestSearchScope_readsEachForm` |

Known limit of the pages: the timeline shows one commit of two followed repositories two times, and when the first of the two rows is the last row of a page, the second row is on no page. The sprint list sorts by the start date and its page starts after the timestamp alone.

Known limits of the author time: two clones or two processes that do not see the edit of the other in their cache can write two edits of one item in one second, which the higher hash orders. When the latest version is still not in an earlier second after the wait of 2 seconds, such as a version of a clone with a clock that is ahead, the edit has the real time, logs a warn line with the two times, and can lose to that version.

A different repository, a mirror or the upstream of a fork, is not workspace content when it is only a git remote. It gets into the cache through a list or a fork registration, under its own URL.

### Extension rules

- Tables carry the `<ext>_` prefix and key into `core_commits` by `(repo_url, hash, branch)`.
- Content is on `gitmsg/<ext>`, named by one constant per extension. Only `social` writes a configured branch, which its `init` records under the `branch` key and `gitmsg.GetExtBranch` reads back. Every config carries `version`, the key `IsExtInitialized` reads. `gitmsg.SetExtConfigValue` stores `true` and `false` as JSON booleans and each other value as a string, and an `init` of an initialized extension writes no config. A pm, review, release or memo processor skips a commit from any other branch.
- An extension joins the fetch in `library/client`, which lists every extension's `Processors`, `SyncWorkspaceBatch` and `BackfillSpec`. The `--repo` form of a list command of `pm`, `review` and `release` fetches through `client.FetchRepository`, with the processors of each extension, on the branch of its extension.
- Each extension imports `cache`, `fetch`, `git`, `gitmsg`, `log`, `notifications`, `protocol`, `resolve` (the read rules), `result` and `tui/tuinav` (for its navigation items), and each extension other than `social` imports `social` for comments. The other imports are in the table below. An extension registers a notification provider with `notifications.RegisterProvider`.

  | Import | Extensions |
  |---|---|
  | `text` | `memo`, `pm`, `release`, `review`, `social` |
  | `settings` | `memo`, `social` |
  | `site` | `release`, `review` (the fork pull request seam) |
  | `storage` | `review`, `social` |
  | `objstore` | `release` |
  | `identity` | `social` |
  | `pm` | `review` |
- `core/search` names the table of each extension itself, in `query.go` and `group.go`, and `core/cache` names them in `analytics.go`, `clear.go`, `commits.go`, `stats.go` and `versions.go`. `notifications` uses a registration in place of names. A sixth extension must edit both packages; do not change this asymmetry before a sixth extension exists.
- Core tables are read-only for extensions; use the cache APIs.
- Known limits: a stored site value that fails validation, such as a hand edit, is not in `config site list` and is not published; set it again with `config site set`. `storage.GetStorageDir` hashes only the URL, so one URL on two branches has one storage directory. Check `meta.HasCommits` before you read timestamps.

| Rule | Test |
|---|---|
| `config set` with `true` or `false` stores a JSON boolean | `TestSetExtConfigValue_boolean` |
| `config list` of each extension, as text and as JSON, and the Config view of the TUI list the keys in sorted order (`gitmsg.ListExtConfig`) | `TestConfigList_sortedKeys` |
| The site keys are the fields of `site.SiteCustomization` less `avatarManifest`, in one list (`site.SiteKeys`), and the help of `config site` and `config site set` names each key and no other | `TestSiteKeys_oneDefinition` |
| `config site set`, the Site view of the TUI, `mirror` and `remote add --site` store the value of one key by the rule that the push applies, and the push publishes that value (`site.SetWorkspaceSiteValue`); a value that the rule refuses and an unknown key write nothing; an empty value removes its key, and the removal of the last key removes the site object | `TestSetWorkspaceSiteValue_eachKey`, `TestSetWorkspaceSiteValue_emptyRemovesTheKey`, `TestConfigSiteSet_emptyLastKeyRemovesTheObject`, `TestSiteView_editKeepsAnUnknownKey` |
| A set of one site key keeps each other key of the site object as it is stored: a key that is no site key, a value over its limit, a JSON boolean and a value that fails validation; and each other key of the core config | `TestSetWorkspaceSiteValue_keepsOtherKeys`, `TestSiteWriters_keepAnUnknownKey`, `TestSiteView_editKeepsAnUnknownKey` |
| The rows of the Site view of the TUI are the site keys in their order | `TestSiteView_keysAreTheSiteKeys` |
| `config site get` and `config site list`, also with `--remote`, give the values that a push to that remote publishes (`site.EffectiveSiteCustomization`): no stored value that fails validation, no override that fails validation, and with `--json` the site keys as text; a JSON boolean that an older binary stored for `publish` reads as `true` | `TestConfigSite_effectiveEqualsThePush`, `TestConfigSite_invalidStoredValueIsNotShown`, `TestConfigSiteList_jsonHasTheFields`, `TestReadWorkspaceSiteCustomization_booleanPublish` |
| The override of a remote has one reader, `objstore.ReadSiteOverride`, for the remote helper, the site step of a push, `release artifacts push` and `config site get` and `list`, and one writer, `site.SetRemoteSiteOverride`, which `config site set --remote` calls with the rule of the shared key; other code names its git config keys only in the environment that `serve` gives to its own remote | `TestSiteOverride_oneReader`, `TestConfigSiteSet_remoteOverride` |
| `config set` of a key that holds a JSON object or list is refused, and the error names the command of the site keys for `site`; `site` of the core config and `boards` of the pm config are refused also with no stored value; the Config view of the TUI lists no such key for an edit, so the object is equal after | `TestSetExtConfigValue_refusesObject`, `TestSetExtConfigValue_refusesObjectKeyWithNoValue`, `TestConfigSet_refusesTheSiteObject`, `TestConfigView_keepsTheSiteObject` |
| The `--repo` list of one extension lists the items of the repository after the `--repo` list of another extension on the same cache, in each order | `TestCLI_repoListOfEachExtensionOnOneCache` |
| After `review config set require-review true`, a merge with no approving review is refused | `TestMergePR_requireReviewFromConfigSet` |
| A review config with the string `"true"` turns the gate on | `TestGetReviewConfig_stringTrue` |
| A second `init` keeps the config; `pm init --framework` changes only the framework | `TestReviewInit_keepsConfig`, `TestPMInit_keepsConfig` |
| A second `social init` keeps the configured branch; `social init --branch` changes only the branch | `TestSocialInit_keepsConfig` |
| `social init`, `pm init`, `review init`, `release init` and `memo project init` over their config that cannot be read give the error of the read, with the place of the repair, and write nothing; the CLI prints one error line and no warn line | `TestInit_refusesAnUnreadableConfig`, `TestInitProject_refusesAnUnreadableConfig`, `TestReviewInit_refusesABrokenConfigRef` |
| A post, a comment, a repost, a quote, an edit and a retraction over a social config that cannot be read give `CONFIG_ERROR` with the error of the read and write no commit, so no write goes to the default branch in place of a configured one (`social.WriteBranch`); an import writes no post and no comment and gives an import error | `TestSocialWriters_refuseAnUnreadableConfig`, `TestCreatePost_refusesABrokenConfigRef`, `TestRun_refusesAnUnreadableSocialConfig` |
| `pr merge` over a review config that cannot be read refuses with `CONFIG_ERROR` and the error of the read before any write, so a `require-review` that the read cannot see does not let a merge through | `TestMergePR_refusesAnUnreadableReviewConfig` |
| A site step over a core config that cannot be read publishes no site, prints `no site step:` with the error of the read and logs one warn line; `release artifacts push` uses only the site URL of the remote, the click target of a desktop message uses no site URL, and both log a warn line | `TestRebuild_unreadableConfigNamesTheCause` |
| The framework picker of the TUI and a board write keep each pm config key that they do not own | `TestConfigView_frameworkKeepsKeys`, `TestSetBoardConfig_keepsOtherKeys` |
| A config ref that does not exist is no config; a ref file that holds no commit hash, a tip that git cannot read, or a tip whose message is no JSON object, is an error that names the ref and the place of the repair; the memo keeps no failed read, so the next read after a repair gives the config | `TestReadExtConfig_missingRefIsNoConfig`, `TestReadExtConfig_unreadableIsAnError`, `TestReadExtConfig_brokenRefIsAnError`, `TestReadExtConfig_failedReadIsNotStored` |
| A repair that moves the config ref back to its parent is undone by the next fetch when the remote has the damaged tip; a new commit of the last good config on top of the damaged tip, pushed, stays after a fetch and reaches a second clone | `TestConfigRepair_holdsAfterAFetch` |
| A write over a config that cannot be read gives the error of the read and writes nothing: `config set`, `config site set`, a personal setting, a fetch mode, a notification level, the move of old settings keys, a site customization, the pm config, a board and the framework picker of the TUI | `TestSetExtConfigValue_refusesAnUnreadableConfig`, `TestConfigSet_refusesAnUnreadableConfig`, `TestSettingsSet_refusesAnUnreadableConfig`, `TestWriteSiteCustomization_refusesAnUnreadableConfig`, `TestSavePMConfig_refusesAnUnreadableConfig` |
| A reader of a config that cannot be read gives its default, and the first read of that config in a process logs one warn line that names the ref: a config value, `config list`, the content branch, the init test of `status`, a personal setting and the pm, review, release and memo config (`gitmsg.ReadExtConfigOrNone`), and `config site get` and `config site list`, which show no value; a read that works again clears the mark, so a second damage logs a second line; `gitmsg.ReadExtConfig` and `site.ReadWorkspaceSiteCustomization` give the error to their caller | `TestConfigReaders_defaultOverAnUnreadableConfig`, `TestConfigReaders_warnAgainAfterARepair`, `TestSettingsGet_defaultOverAnUnreadableConfig`, `TestConfigReaders_warnOverAnUnreadableConfig`, `TestConfigSiteList_warnOverAnUnreadableConfig`, `TestSavePMConfig_refusesAnUnreadableConfig` |
| Each field that a writer gives to `protocol.FormatMessage`, in the header and in a reference section, parses back from the message; a field value with a `"`, a line feed or a carriage return is refused with `INVALID_ARGUMENT` and the name of the field, in each writer of each extension, the CLI and the TUI forms, before the wait for the next second and before any commit | `TestFormatMessage_roundTrip`, `TestWriters_refuseAQuoteInAValue`, `TestCLI_quoteInALabel`, `TestIssueForm_quoteInALabel` |
| A text that a writer gives to `protocol.FormatMessage`, and the text of a post with no header field, has no line that a reader takes as the header: a line of the text, with the outer spaces of the text removed, that starts with `GitMsg: ` is refused with `INVALID_ARGUMENT` and the number of the line (`protocol.CheckText`), in each writer of each extension and the CLI, before the wait for the next second and before any commit. Another case, a line with a space before it, `GitMsg:` with no space and a `GitMsg-Ref: ` line stay in the text; an import leaves out an item with such a line and gives an import error for it | `TestFormatMessage_roundTrip`, `TestWriters_refuseAHeaderLine`, `TestCLI_headerLineInTheBody`, `TestImport_headerLineInAForgeBody` |
| A reader takes a reference section only after the header line, and a message with no valid header has none: a `GitMsg-Ref: ` line and its quoted lines in the text stay text, and `protocol.ParseMessage` and `parseRefs` in `gs-core.js` give no reference, no parent quote and no adopted author for them | `TestCorpus/adopted.json`, `unit_resolve.js`, `unit_parity.js` |
| A value that a writer copies from a commit or a forge has each `"` as `'` and each line break as a space (`protocol.SafeValue`): the author, the email and the other fields of a reference section, the origin fields and a forge label; the commit keeps its true author. An import leaves out an item with another field that it cannot write, such as a branch or a tag with a `"`, and gives an import error for it | `TestCreateRefSection_authorWithAQuote`, `TestApplyOrigin_authorWithAQuote`, `TestCreateComment_authorWithAQuote`, `TestMapLabel_quoteGetsTheSafeForm`, `TestImport_quoteInAForgeValue` |

Known limits of the field values: a message of an older binary or of another writer with a `"` in a field value stays cut at the `"`. An email with a `"` that a writer copies into a reference section or an origin field gets a `'` in its place, and is then not the person of that email. An item of another writer with a stored field value that holds a carriage return, or with a stored text that has a line that starts with `GitMsg: `, cannot be edited, closed, adopted or accepted: each of these writers carries the value and refuses it with `INVALID_ARGUMENT`; a retraction carries no such value.

Known limits of the config: a reader of a config that cannot be read shows the defaults, and the cause is only in the warn line; `social status` over a social config that cannot be read says `NOT_INITIALIZED`. The warn line of the personal config has the format of the default logger, because the settings are read before `log.Init`. The memo keeps no failed read, so each read of a config that cannot be read starts one git process, and two for a ref file that holds no commit hash. A site step over a core config that cannot be read publishes no site, also with a `publish` override of the remote, and the push prints `no site step:` with the cause. `review init`, `release init` and `memo project init` write a new config over a config with no `version` key, and drop each other key of it; each GitSocial writer stores `version`, so only a config of another writer can lose a key.

The thread and the counts of an item (GITSOCIAL.md 1.3) have one definition each, `resolve.Threads` and `resolve.InteractionCounts`, and `resolve.RefTarget` reads each reference. The static pages call them, and the site app calls `threads`, `interactionCounts` and `refTarget` in `gs-resolve.js`. `social.GetComments` and the counters of `social_interactions` are SQL.

| Rule | Test |
|---|---|
| The members of a thread are the social items of type `comment` whose `original` names its root; a repost and a quote are root items that are counted, and a message of another extension is neither | `TestCorpus/threads.json`, `TestCorpus/interaction_counts.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `TestBuildSitePageThreads_threadsAndCounts`, `unit_resolve_adapters.js` |
| A reference names its target by a hash of 12 or more lowercase hex characters, cut to 12; the text after `@` is not read, also in the `reply-to` chain of the counts and of the thread reader | `TestCorpus/ref_target.json`, `TestCorpus/threads.json`, `TestCorpus/interaction_counts.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social` |
| A reply whose parent is absent, a member of another thread or in a `reply-to` cycle with it, has the root as its parent; a retracted parent stays its parent, and the readers of the cache, which leave a retracted row out, show the reply under the root | `TestCorpus/threads.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `TestSortThreadTree_absentParent`, `TestSortThreadTree_cycle`, `TestGetComments_retractedParentKeepsReply`, `TestBuildSitePageThreads_threadsAndCounts` |
| The reply chain of the thread view of a comment is the root, then each parent of `resolve.Threads`, a retracted one included, and above the root the chain of the root; an absent parent, a member of another thread and a `reply-to` cycle give the root | `TestCacheEqualsResolve_social`, `TestGetParentChain_absentParent`, `TestGetParentChain_cycle`, `TestGetParentChain_memberOfAnotherThread`, `TestGetParentChain_anotherBranchText` |
| The thread reader of the TUI post view lists the root and its comments, and no repost, quote or other item with `original` | `TestCacheEqualsResolve_social`, `TestFlows/PostThreadKeys` |
| After the retraction of a comment of its thread, the TUI post view loads the thread again, so the comment is not shown and the next `X` acts on the row that is then selected | `TestFlows/PostKeysActOnTheSelectedRow` |
| A page shows the thread of a feedback on the page of its pull request, one level under the feedback, and the reply chip of the pull request counts each live feedback and the comments of its thread | `TestBuildSitePageThreads_feedbackThread` |
| A new comment writes the page of its root again, a new repost or quote also the page of the item it names, and a new edit the page of its item | `TestAffectedSitePageRoots_commentRepostEdit` |
| A retracted item counts for nothing; a live comment counts for its original and for each item up its `reply-to` chain, a retracted one included | `TestCorpus/interaction_counts.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `TestBuildSitePageThreads_threadsAndCounts`, `unit_resolve_adapters.js` |
| On the site, a reply follows the reply it answers, and siblings are oldest first, then by hash, at a depth of at most `resolve.ThreadMaxDepth` | `TestCorpus/order_thread.json`, `TestCorpus/thread_max_depth.json`, `unit_resolve.js`, `TestBuildSitePageThreads_threadsAndCounts`, `unit_resolve_adapters.js` |

The rules of pm items (GITPM.md) have one definition each in `core/resolve`. The static pages and the TUI board call them, the site app calls the functions of the same names in `gs-resolve.js`, and the pm readers of the cache are SQL that `TestCacheEqualsResolve_pm` holds to them. `pm.IssueFields` gives an issue to the board and lane rules.

| Rule | Test |
|---|---|
| A pm message with no type is an issue, in the fetch, in the cache readers, on the page and in the app; an edit with no type applies in the cache and takes the type of its original | `TestCorpus/default_type.json`, `TestCorpus/hierarchy.json`, `TestCorpus/members.json`, `unit_resolve.js`, `TestProcessPMCommit_typelessIsIssue`, `TestCacheEqualsResolve_pm`, `unit_resolve_adapters.js` |
| A state that starts with `cancel` is the canceled state, in both spellings, on each client: in a state filter and a filter query of the cache, a search, a state-change notification, the list icons of the CLI, the state of a TUI card, the state chip of the page, and the glyph, the chip and the state filter of the app | `TestCorpus/is_canceled.json`, `unit_resolve.js`, `TestGetMilestones_canceledMatchesBothSpellings`, `TestCanceledState_pmReaders`, `TestSearch_stateCanceledMatchesBothSpellings`, `TestPrintLines_canceledIcon`, `unit_resolve_adapters.js`, `unit_render_cards.js` |
| An absent state is open; an issue and a milestone are open in the state `open`, and a sprint in `planned`, `active` or `open` | `TestCorpus/item_state.json`, `TestCorpus/is_open.json`, `unit_resolve.js`, `TestParityItemCounts`, `unit_parity.js`, `TestBuildSiteListHeadPage_openCountsSprints`, `unit_render_cards.js` |
| The parent of an issue is the item its `parent` names, else the item its `root` names when `parent` is empty or a reference whose value does not parse, so a first-level child that carries only `root` is a child; a `parent` value that is no reference names an absent parent, an absent parent is none, a cycle stays, and a retracted issue is no sub-issue | `TestCorpus/hierarchy.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `TestSiteEntryTallies_countsFromTheIndex`, `unit_resolve_adapters.js` |
| `blocks` and `blocked-by` are inverses and `related` goes both ways, in the CLI, the TUI, the page and the app; a link names its target by repository and hash, and the text after `@` is not read; each target is listed once, a retracted source gives no inverse, and the page of a retracted item shows no inverse | `TestCorpus/links.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `TestBuildSitePageThreads_pmLinksAndDue`, `TestBuildSitePageThreads_retractedTakesNoInverseLinks`, `unit_resolve_adapters.js`, `unit_render_cards.js`, `unit_render_detail.js` |
| The issue list of the CLI with `--state all` and the TUI issue list in its "show all" mode have no state filter, so each lists a canceled issue | `TestLoadIssues_showAllListsACanceledIssue` |
| A member of a milestone or a sprint is an issue of its repository in any state that names it by repository and hash; the progress counts the live members, and only the state `closed` counts as closed, so a canceled member counts in the total and not in closed | `TestCorpus/members.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `TestMemberProgress_repositoryOfTheMilestone`, `TestPMShow_listsCanceledMember`, `TestDetailViews_listCanceledMember`, `TestSiteEntryTallies_countsFromTheIndex`, `unit_resolve_adapters.js` |
| An issue is in the first column whose filter matches and does not start with `state:`, else the first column whose filter matches, else the first column | `TestCorpus/board_column.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `unit_resolve_adapters.js` |
| The lanes of `priority` and `kind` are the known values that are present in their order, then each other value in the order of its code points, and the lane none last; an author lane is the display author; an assignee lane is the key of the first assignee, and it shows the first assignee of its first issue as it is written | `TestCorpus/lane_value.json`, `TestCorpus/lane_order.json`, `unit_resolve.js`, `TestBoardView_lanes`, `TestIssueFields_assignees`, `unit_resolve_adapters.js`, `unit_pm_search.js` |
| The lanes of `assignees` sort by the key of the person, so `amy@example.com` comes before `Zed@example.com` | `TestCorpus/lane_order.json`, `unit_resolve.js` |
| The presets `minimal`, `kanban` and `scrum` and the lane fields have one definition; the board of a framework is named `<framework> Board`, and with no custom board and no known framework the board is `Board` with the columns of `minimal` | `TestCorpus/frameworks.json`, `TestCorpus/resolve_board.json`, `TestCorpus/swimlane_fields.json`, `unit_resolve.js`, `TestResolveSiteBoard` |
| A due date is a date of the calendar as `YYYY-MM-DD`; an open item is overdue when its due date is before the UTC date of today | `TestCorpus/due_date.json`, `TestCorpus/overdue.json`, `unit_resolve.js`, `TestBuildSitePageThreads_pmLinksAndDue`, `TestBuildSitePageThreads_retractedTakesNoInverseLinks`, `unit_resolve_adapters.js` |
| The milestone form and the sprint form of the TUI refuse a date that `resolve.DueDate` does not accept, a new sprint with no start or end, and an empty date field in the edit of a milestone or a sprint that has that date, as the CLI does; each keeps the form open with the message of the field validator and writes nothing; the edit of a sprint with no dates writes its other fields | `TestMilestoneForm_dates`, `TestSprintForm_dates`, `TestPMFormDates_fieldMessage` |
| An issue writer (`UpdateIssue`, `CloseIssue`, `ReopenIssue`, `RetractIssue`, `AdoptIssue`), a milestone writer and a sprint writer refuse an item of another type with `NOT_FOUND` and write no commit; a message with no type is an issue; the merge of a pull request whose `closes` names a sprint or a milestone does not change it | `TestPMWriters_refuseAnotherType`, `TestMergeOperations/MergePR_closesASprint` |
| A reference field of a writer names an item of its type: `milestone` a milestone, `sprint` a sprint, `parent`, `root`, `blocks`, `blocked-by`, `related` and the `closes` of a pull request an issue, and `depends-on` a pull request. A bare hash, a relative reference or a reference with the URL of the workspace that names no such item is refused with `NOT_FOUND` and a message that names the field and the type, and nothing is written. A reference with the URL of another repository is written as given, with no lookup, except a `parent` with no `root`, which is looked up in each repository and refused with `INVALID_PARENT` when it names no issue. In an edit, a reference that names the commit of a value that the item stores in that field, each read by `resolve.RefKey`, keeps the stored text with no lookup, so the TUI forms and the accept of a proposal can give the stored references again | `TestPMWriters_refuseReferenceOfAnotherType`, `TestPRWriters_refuseReferenceOfAnotherType`, `TestCLI_referenceOfAnotherType`, `TestUpdateIssue_carriesAStoredReferenceOfAnotherType`, `TestUpdatePR_carriesAStoredReferenceOfAnotherType`, `TestAccept_carriesAStoredLinkToARetractedIssue` |
| An edit of an issue that gives a root, with or without a parent, checks each new parent and root of the workspace as an edit that gives only the parent does: the issue is not its own parent or root, and the readers find no cycle through the parent, else the root; a refusal is `INVALID_PARENT` with no commit. A parent or a root that the issue stores is carried with no check | `TestUpdateIssue_cycleWithAGivenRoot`, `TestUpdateIssue_cycleWithARootAlone` |
| The issue list of the workspace and its registered forks does not list a fork row of a hash that the workspace has a live row of, whatever the state filter and the other filters of the query; a stale or retracted row of the workspace does not count. An adopted original and a second fork row of one hash are not listed, and the list loads again with a larger limit while fewer issues passed, so the limit counts the listed issues. A sort by the time puts the rows of one timestamp in the order of their hashes, the higher hash first, or last for an ascending sort; the order of the rows with one key of each other sort does not change; the count equals the list, and the TUI pages over the fork rows and over the issues of one timestamp | `TestGetWorkspaceIssues_limitAfterTheForkFilter`, `TestGetWorkspaceIssues_workspaceRowAtEachLimit`, `TestGetWorkspaceIssues_workspaceRowWinsOverTheState`, `TestGetWorkspaceIssues_staleOrRetractedWorkspaceRow`, `TestGetWorkspaceIssues_limitAfterTheDropsOfTheQuery`, `TestPMLists_tieOrder`, `TestIssuesPaging_overForkRows`, `TestGetIssuesWithForks_CollapsesAdopted`, `TestGetIssuesWithForks_pagesOfOneTimestamp`, `TestIssuesPaging_oneTimestamp` |
| The sprint list is by the start date, the latest first, then the higher hash, and a sprint with no start date is last; the next page of the TUI starts after the start date and the hash of the last row (`pm.SprintCursor`), so each sprint is on one page; the Sprints list of the site app has the same order (`compareSprintStart` in `gs-render.js`) | `TestGetSprints_pagesByTheStartDate`, `TestSprintsPaging_oneStartDate`, `unit_render_cards.js` |
| An issue of a registered fork gives a `fork-issue` notification only when the workspace has no live row of its hash, the condition of the issue list; a stale or retracted row of the workspace does not count, and an adopted original still gives one | `TestForkIssueNotifications_workspaceRowWins`, `TestForkIssueNotifications_staleOrRetractedWorkspaceRow` |
| The words `today`, `overdue`, `week` and `<N>d` of a `due:` filter of a pm query take the UTC date of the workspace value, not the local date | `TestParseQuery_dueUsesTheDateOfTheWorkspace` |
| The pm analytics give the average age of the open issues at the time of the workspace value, and the name of a milestone is the subject of its message | `TestPMAnalytics_ageAndMilestoneName` |
| The priority sort reads each complete label of an item, with no case for the ASCII letters: `priority/critical`, `high`, `medium` and `low` are the ranks 1 to 4, an item has the lowest rank of its labels, and each other label and no label are rank 5, so `priority/highest` and `xpriority/high` are rank 5 | `TestPrioritySort_wholeLabel` |

Known limits: no writer changes the `root` of the descendants of an issue that gets a new `parent`, so a descendant keeps its old `root` and a `root:` filter finds it under that root; the readers group by `parent`, so the tree stays correct. A sprint whose start date is not `YYYY-MM-DD`, which no GitSocial writer stores, gives the cursor of a sprint with no start date when it is the last row of a TUI page, so the next page shows only the sprints with no start date.

The latest verdict of each reviewer (GITREVIEW.md 1.8) has one definition, `resolve.LatestVerdicts`, with `resolve.PersonKey` for the email and `resolve.IsVerdict` for the states that are a verdict, and `resolve.ReviewSummary` gives the summary of a pull request from the latest verdicts and the declared reviewers. `review.ComputeReviewSummary`, `review.GetVersionAwareReviews` and `siteVerdicts` of the static pages call them, and the site app calls `latestVerdicts`, `personKey` and `reviewSummary` in `gs-resolve.js`. A caller passes no retracted review. A feedback gives a verdict only when `resolve.CanReview` admits its repository for the repository of the pull request: the two are one repository, or both are in the trusted set (`canReview` in `gs-resolve.js`). Each other feedback stays a feedback of the pull request, and its author is a reviewer in the state `commented`. In the CLI and the TUI, the trusted set is `gitmsg.WorkspaceAndForks`: the workspace and each registered fork. The readers take a `gitmsg.Workspace` value and make the set from its identity and forks, and `MergePR` and `GetVersionAwareReviews` read it from the directory of the value. On the site, it is the own repository and the fork of each pull request in the fork area. Each message of a static page is in the own repository. A feedback that the cache holds under more than one repository URL gives a verdict when one of its rows can. `review.GetPRDetail` gives a pull request with its summary and the author and time of its merge or close; `pr show`, `show` and the TUI detail view read it.

The feedback of a pull request (GITREVIEW.md 1.3) has one definition, `resolve.Feedback`. It is each live feedback whose `pull-request` reference names the pull request in its repository, by a relative reference or by the URL of that repository, or names the fork original that the pull request adopts, in the repository of that original. A reference to another repository with the same hash does not count, the text after `@` is not read, and `#unknown:<hash>` reads as a commit reference (`resolve.PullRequestRef`). The static pages and the site app call it. In the cache, `GetFeedbackForPR` and `GetBatchReviewSummaries` share `pullRequestTargets` and `feedbackCondition`, match the repository and the hash and not the branch, and return one row for each feedback hash, so the copy of a feedback under a mirror URL counts one time.

A relative `base` or `head` names a branch of the repository of the message (GITREVIEW.md 1.2), and a pull request is for the repository of its `base`. `resolve.BranchTarget` reads each side in the repository of the row, a bare name included, and `review.TargetsRepository` is the one test of the target: the list with the registered forks, the `fork-pr` notification, the adoption, the fork area, `pr merge`, `pr close` and the keys of the TUI detail read it. `pr merge` and `pr close` refuse a pull request of a repository that is not the workspace or a registered fork with `NOT_A_FORK`, as the adoption does (`gitmsg.IsWorkspaceOrFork`), and the merge, close and adopt keys of the TUI detail follow the two commands. The cache keeps `head` as the message writes it. The tips, the observations, the branch notifications, the known branches, `pr show`, the diff and the TUI links read a relative side in the repository of the pull request. The app reads the head of a pull request of the fork area in the fork and its base in this repository (`branchTarget` in `gs-resolve.js`, `prSide` in `gs-core.js`). A proposal edit writes the inherited `base`, `head`, `depends-on` and `closes` with the URL of the repository of the item, and `pr sync` of a `base` in another repository rebases on the tracking ref of the git remote with that identity. `pr create` and `pr edit` read `<remote>:<branch>` in `--base` and `--head` as a branch of that git remote (`review.RemoteBranchRef`): the relative form for the origin of the workspace, else the identity of the fetch URL of the remote with the user information removed.

A pull request with no state is open in each reader: `stateCondition` of the list filters and `FindPRByHead`, `LocalKnownBranches` and the review-request notification call `cache.StateIn`, the open counts of `core/cache/analytics.go` call it too, and the state of the search reads open for a pull request with no state. The pull request writers of `review` read the item through `pullRequestItem`, which refuses an item whose type is not `pull-request`.

Known limits: a feedback that names a mirror of the repository of the pull request by the URL of the mirror does not count; a feedback of a repository that is not trusted is listed and gives no verdict, so a followed repository cannot approve or block a pull request of the workspace; a user who removes a fork registration loses the verdicts of that fork, until the fork is registered again; the list and the detail of a pull request of a fork that is not registered count the approval of that fork on the own pull request, and the merge gate reads the summary with the workspace as the repository of the pull request; a pull request of a followed repository shows only the verdicts of its own repository, because the reader does not know the forks of that repository; the email of a reviewer is not verified; two emails that differ only in the case of a non-ASCII letter are two reviewers; an edit of a merged or closed pull request that carries no `state` makes the pull request open again, because a field that an edit does not carry has no value and no state reads as open (no GitSocial writer makes such an edit); a feedback of another repository whose relative reference has the hash of a pull request of the workspace is in the feedback of that pull request and gives no feedback notification; an approval by the author of the pull request counts; a fork pull request with a relative `base` is a pull request of the fork for itself, and it is not in the list of the upstream until its author writes `pr edit <ref> --base upstream:<name>` or `--base <url>#branch:<name>`, which keeps the item; a binary older than the short form writes `--base upstream:main` as a branch named `upstream:main` of the own repository; only the CLI reads `<remote>:<branch>`, and the TUI forms and the library take `base` and `head` as written; a pull request is for a workspace only when its `base` names the identity of the origin of that workspace, so a pull request that names the upstream by another address, such as a mirror, another case of the path or an `ssh://` form, is not for the workspace, the same holds for each open fork pull request after the upstream changes its origin, and a workspace with no origin is the target of no fork pull request; the `base-tip` of a pull request for an upstream comes from the tracking ref of its remote, which `gitsocial fetch` does not update, so a stale tip gives a `base-advanced` notification in the upstream until the author runs `git fetch upstream` before the create; a row that an older binary cached with a qualified `head` does not match `--stack` by its short name until the cache is deleted; a `depends-on` shorter than 12 hex characters names no dependent; a pull request of an adopted copy that an older binary made keeps a relative `depends-on`, which the copy reads in the repository of its original; `pr update` records the tip of the tracking ref, so in a clone with a stale tracking ref it moves `head-tip` back; an imported pull request has the forge commit as its `head-tip`; a review records no version, so with `require-review` on a review in the same second as `pr update` counts as a review of the new version; and the site of a fork shows no diff on the page of its own pull request for an upstream, because the base branch is not in its bucket.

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
| With `require-review` on, an approval counts only when `GetVersionAwareReviews` does not mark it stale: after `pr update` records new code, `pr merge` refuses with `REVIEW_STALE`, names each declared reviewer with a stale approval, or each stale approver when no approval is of the present version, and writes nothing; a new approval permits the merge | `TestMergePR_staleApprovalDoesNotPermit` |
| A stale change request blocks the merge until its reviewer gives a new verdict | `TestMergePR_staleChangeRequestStillBlocks` |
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
| A pull request with no state is open, in the list filters, the counts and the merge gate, in `FindPRByHead`, `LocalKnownBranches` and the review-request notification, in the open counts of the analytics and in the state of the search | `TestCorpus/feedback.json`, `TestProcessReviewCommit_typelessIsPullRequest`, `TestReviewItemToPullRequest_draftOnlyWhenOpen`, `TestCacheEqualsResolve_review`, `TestOpenReaders_pullRequestWithNoState`, `TestReviewAnalytics_pullRequestWithNoStateIsOpen`, `TestSearch_stateOpenMatchesPullRequestWithNoState` |
| A pull request writer (`UpdatePR`, `MergePR`, `ClosePR`, `MarkReady`, `ConvertToDraft`, `UpdatePRTips`, `SyncPRBranch`, `RetractPR`) refuses an item that is not a pull request with `NOT_FOUND` and writes no commit | `TestPRWriters_refuseFeedback`, `TestPRWriters_refuseFeedbackID` |
| A feedback writer (`UpdateFeedback`, `RetractFeedback`) and the commands `feedback edit` and `feedback retract` refuse an item that is not a feedback with `NOT_FOUND` and write no commit | `TestFeedbackWriters_refusePullRequest`, `TestFeedbackWriters_refusePullRequestRef` |
| `feedback edit` changes the text and keeps the verdict and the pull request, and `pr show` shows the new text; `feedback retract` removes the feedback from `pr show` and its verdict from the summary | `TestFeedbackEdit_changesTheText`, `TestFeedbackRetract_leavesNoVerdict` |
| `RetractFeedback` and `feedback retract` refuse a feedback of another repository, a registered fork included, with `NOT_AUTHOR`, as `RetractPR` does, and write no commit; the own feedback is retracted | `TestRetractFeedback_authorOnly`, `TestFeedbackRetract_feedbackOfAFork` |
| `CreatePR` refuses an empty `base` or an empty `head` with `INVALID_ARGUMENT` and a message that names the field, and writes no commit, so `pr create` with no `--base` or `--head`, the TUI form and the library write none; an edit and a close of a pull request that exists with no `base` or `head` do not change | `TestCreatePR_needsBaseAndHead`, `TestPRCreate_needsBaseAndHead` |
| The card tallies, the detail and the timeline target of the app agree on the pull request of a feedback; a feedback that names another repository by URL counts under its hash only for a pull request that the review lane does not hold | `unit_resolve_adapters.js` |
| The draft marker applies to an open pull request only, so a closed or merged one that kept `draft` shows its state | `TestCorpus/is_draft.json`, `unit_resolve.js`, `TestReviewItemToPullRequest_draftOnlyWhenOpen`, `TestPRShow_detailReader`, `TestBuildSitePageThreads_reviewRules`, `unit_resolve_adapters.js`, `unit_render_cards.js` |
| The summary counts the latest verdicts; a declared reviewer with no latest review is pending, one time for each reviewer key, an empty entry is no reviewer; a summary is blocked by a change request and approved with a verdict, no block and no pending reviewer; each author of a feedback is a reviewer, `commented` with no verdict | `TestCorpus/review_summary.json`, `unit_resolve.js`, `TestCacheEqualsResolve_review`, `unit_resolve_adapters.js` |
| The summary of the detail reader and of the list are equal | `TestCacheEqualsResolve_review`, `TestBatchSummary_equalsDetail`, `TestGetFeedbackForPR_forkMirrorCountsOneCopy` |
| The detail reader gives the summary and the author and time of the merge or the close; `pr show`, `pr edit`, `show` and the TUI detail view show them | `TestGetPRDetail_summaryAndStateChange`, `TestPRShow_detailReader`, `TestPRWriters_refuseFeedbackID`, `TestPRDetail_detailReader` |
| The anchor of a feedback is its new line, else its old line, each with the end of its own side; a line that is not a positive integer is no line; a diff line answers to its new line and its old line, so a feedback on an old line is under that old line | `TestCorpus/anchor.json`, `TestCorpus/diff_line_keys.json`, `unit_resolve.js`, `TestFeedbackLayer_placesBySide`, `TestBuildSitePageThreads_reviewRules`, `unit_resolve_adapters.js` |
| A suggestion is the text of the first `suggestion` fence with only spaces after it on its line, up to the next line that starts with three backticks; a body with no such fence is no suggestion | `TestCorpus/suggestion.json`, `unit_resolve.js`, `TestApplySuggestion_readsTheFence`, `TestCreateFeedback_suggestionNeedsFence`, `unit_render_detail.js` |
| The stacked chip links the first `depends-on` target only when it is a commit reference of this repository; a reference of `depends-on`, `closes` or a pm link field names its commit by the hash, and the text after `@`, a `+` included, is not read | `TestCorpus/ref_targets.json`, `unit_resolve.js`, `TestSiteItemChips_stackedTarget`, `unit_resolve_adapters.js` |
| A relative `base` or `head` and a bare name name a branch of the repository of the message, a full reference the identity of its repository part; a repository part that normalizes to nothing, another reference type, and a name that is empty or holds a space or a `#` name none | `TestCorpus/branch_target.json`, `unit_resolve.js` |
| A pull request of a registered fork with a relative `base` is for the fork: it is not in the list of the workspace, gives no `fork-pr` notification, cannot be adopted and is not in the fork area | `TestForkPR_relativeBaseIsForTheFork`, `TestForkPRTargetsWorkspace` |
| The list with the registered forks has each pull request of the workspace and each fork pull request whose `base` `resolve.BranchTarget` reads as the workspace, in each order of arrival; a `base` that spells the workspace differently counts | `TestCacheEqualsResolve_review`, `TestForkPR_baseByAnotherSpelling` |
| A fork pull request with the URL of the workspace in `base` is listed, adopted and merged into the branch of the workspace, and its diff is against that branch, before and after the adoption, also when the `main` of the fork differs | `TestForkPR_urlBaseFullFlow`, `TestForkPR_diffOfAPullRequestThatIsNotAdopted` |
| The first diff of a pull request whose base and head are in two other repositories reads both sides into a new fork repository: the remotes are set one at a time, before the parallel fetches, because git locks the config file for each write | `TestResolveDiffContext_bothSidesInOtherRepositories` |
| `pr edit --base <url>#branch:<name>` of a fork pull request with a relative `base` keeps the item and brings it into the list of the workspace; an edit of `base` or `head` with no tip from the caller writes the tip of the new branch, so `pr show` gives no `updated` marker | `TestForkPR_repairEditKeepsItem`, `TestPRCreate_remoteForm` |
| `pr merge` refuses a pull request whose `base` is not of the workspace, and writes nothing | `TestMergePR_refusesOtherTarget`, `TestMergePR_foreignBase` |
| The author closes the own pull request whose `base` is in the upstream; the workspace refuses to close a fork pull request that is not for it | `TestClosePR_authorAndTarget`, `TestMergePR_foreignBase` |
| A relative `head` of a fork pull request is in the fork for `pr update`, the tips, the observations, the branch notifications, the known branches and the `Fork:` line of `pr show` | `TestForkPR_relativeHeadIsInTheFork`, `TestPRShow_forkLine`, `TestUpdatePRTips_headOfAForkRow` |
| The fetch writes the observations again after the fetch of the registered forks, so a pull request that a fork brings for the first time has the observation of its head after that fetch, and gives no branch notification when its head did not move | `TestFetch_observesTheHeadOfANewForkPullRequest` |
| A proposal edit writes the inherited `base` and `head` with the URL of the repository of the item | `TestUpdatePR_proposalQualifiesBranches` |
| A proposal edit writes the inherited `depends-on` and `closes` with the URL of the repository of the item | `TestUpdatePR_proposalQualifiesReferences` |
| The cache keeps `head` as the message writes it, and a row with a qualified `head` from an older binary reads the same | `TestMessageToReviewItem_headIsTheText`, `TestProcessReviewCommit_crossRepoHeadKeepsText` |
| `pr merge` and `pr close` refuse a pull request for the workspace of a repository that is not the workspace or a registered fork, with `NOT_A_FORK`, and write nothing | `TestMergePR_refusesUnregisteredRepository`, `TestClosePR_authorAndTarget` |
| The merge, close and adopt keys of the TUI detail act as `pr merge`, `pr close` and `pr adopt` do: merge and adopt for a pull request for the workspace of the workspace or a registered fork, close also for the own pull request | `TestPRDetailKeys_targetOfTheWorkspace` |
| `pr sync` of a `base` in another repository rebases on the tracking ref of the git remote with that identity, and fails with `BASE_UNRESOLVED` when no remote has it | `TestSyncPRBranch_baseInAnotherRepository` |
| `pr sync` of a `base` in another repository refuses with `SYNC_FAILED` when a branch `_gitmsg-sync-base` exists, and keeps that branch; the merge commit and a conflict name the base as `<remote>/<branch>` | `TestSyncPRBranch_temporaryBranchAndBaseName` |
| `pr merge` and the TUI merge key merge the commit of the stored `head-tip` with each strategy, from the local branch, a tracking ref or the address of the fork; the `merge-head` of the record is that commit | `TestMergePR_mergesTheRecordedHeadTip` |
| `pr merge` reads the head branch as `pr update` records it; when the branch is not at the stored `head-tip`, the merge refuses with `HEAD_MOVED`, names the two tips and `pr update`, and writes nothing, before the adoption of a fork pull request; a pull request with no `head-tip` merges the tip of the branch | `TestMergePR_refusesAMovedHead`, `TestMergePR_noHeadTipMergesTheBranch` |
| When the commit of the stored `head-tip` is in the object store and the head branch on the remote is its ancestor, the `HEAD_MOVED` text says that the remote head is behind and names a push or a fetch, not `pr update`; `pr update` that moves `head-tip` to an ancestor of the stored one prints `head-tip moved back from <old> to <new>` on stderr, not with `--json` | `TestMergePR_refusesAMovedHead`, `TestPRUpdate_headTipMovedBack` |
| `pr merge` refuses a stored `head-tip` that is not 12 or more lowercase hex characters with `HEAD_NOT_FOUND` and the value, before the adoption and with no fetch, and compares a `head-tip` by its first 12 characters | `TestMergePR_refusesAHeadTipThatIsNoHash` |
| A head that is not on the remote or in the workspace gives `branch "<name>" not found locally`, and a fork that git cannot reach keeps the error of git, with no user information; neither adopts the fork pull request | `TestMergePR_headThatCannotBeRead` |
| `pr merge` refuses with `MERGE_FAILED` when a branch `_gitmsg-merge-tmp` exists, and keeps that branch, before the adoption of a fork pull request | `TestMergePR_temporaryBranchExists` |
| `--base` and `--head` of `pr create` and `pr edit` read a value with no `#` and a `:` as `<remote>:<branch>`: the relative form for the origin, else the identity of the fetch URL of the remote, with no user information for a `scheme://` URL other than `ssh://`, and `base-tip` is the tip of its tracking ref; a name that is no git remote, an empty remote or branch, and a branch with a `:` or a space are errors, and each other value is as before | `TestPRCreate_remoteForm`, `TestPRCreate_fullFormsUnchanged`, `TestRemoteBranchRef_identityOfTheRemote` |
| `pr create` prints `For:` with the repository of the `base` of each new pull request, and `pr show` when that is not the repository of the pull request; for a relative `base` in a clone with a git remote `upstream`, `pr create` prints a hint on stderr; neither line is in `--json` output | `TestPRCreate_targetLines` |
| `pr list` prints one line on stderr with the count of all the open pull requests of registered forks that are for another repository, whatever the limit; the forks with the identity of the git remote `upstream` do not count; not for a count of zero and not with `--json` | `TestPRList_notForThisRepository` |
| The list with the registered forks applies its limit after the target filter, and loads more rows while fewer pull requests passed; its count equals the list, and the TUI pages over fork rows that are not for the workspace | `TestGetPullRequestsWithForks_limitAfterTheTarget`, `TestPRList_notForThisRepository`, `TestPRsPaging_overRowsNotForTheWorkspace` |
| The label of a base or a head in `pr list`, `pr stack`, `pr rebase-stack` and the TUI is `review.BranchLabel`, which calls `resolve.BranchLabel`; the page and the app label a branch pair with `resolve.BranchLabel` and `branchLabel` in `gs-resolve.js`, for this repository, and a head of the fork area in the fork. The label is the branch name when `resolve.BranchTarget` reads a branch of the repository of the pull request, the identity of a different repository with no scheme (`protocol.IdentityWithoutScheme`), a colon and the branch for a branch of that repository, so `https://forge.example/team/app#branch:main` is `forge.example/team/app:main` and a `local:` identity or a path stays as it is, and the reference as it is when it names no branch; the `Base`, `Head`, `For` and `Fork` lines of `pr show` keep the reference and the identity, and the TUI edit form starts with the reference, not with the label | `TestCorpus/branch_label.json`, `unit_resolve.js`, `TestBranchLabel`, `TestIdentityWithoutScheme`, `TestPRList_baseInAnotherRepository`, `TestPRToCard_baseInAnotherRepository`, `TestPREditForm_startsWithTheReference`, `TestSitePages_branchPairLinks`, `unit_resolve_adapters.js` |
| `--stack` matches the head of an open pull request of the workspace only, not a relative head of a fork pull request | `TestFindPRByHead_repositoryOfTheWorkspace` |
| A dependent of a pull request in a stack is a pull request whose `depends-on` names it by repository and hash, read by `resolve.RefTargets` in the repository of the row, and for a copy also in the repository of the original it adopts; a pull request of another repository with the same hash in a relative `depends-on` is no dependent | `TestGetStack_dependentNamesTheRepository`, `TestGetDependents_CollapsesAdopted` |
| The TUI edit form sends `base` and `head` only when the user changes them, so the edit that adopts a fork pull request keeps the URL of its `head`; the status line of a new pull request names the repository that it is for | `TestPREditForm_adoptingEditKeepsHead`, `TestPRCreatedText_namesTheTarget` |
| The choices of the `closes` field of the TUI pull request form are the open issues of the workspace on `gitmsg/pm`; an issue of another repository of the cache is no choice | `TestPRForm_closesChoicesOfTheWorkspace` |
| The TUI card, detail rows, stack links, feedback file link and merge, close and adopt gate read the repository of the row; the app names the fork for the head and this repository for the base of a pull request of the fork area, also in the file link and the commit link of a feedback | `TestPRLinks_relativeBranchOfTheRow`, `unit_resolve_adapters.js`, `unit_render_detail.js` |

The rules of releases, memos, tags and search queries have one definition each in `core/resolve`. The static pages, the CLI and the TUI call them, the site app calls the functions of the same names in `gs-resolve.js`, and the SQL of the release and memo readers is held to them by `TestCacheEqualsResolve_release` and `TestCacheEqualsResolve_memo`.

Known limits: the site shows a memo whose `expires/` date is past (a static page has no clock, and the app does not filter it); `latest.txt` changes only when `release artifacts push` or `release artifacts latest --update` runs, so after the retraction of the latest release, after an edit that makes it a prerelease, or for a release with no artifact push, `latest.txt` and the `latest` chip of the app name different releases until `release artifacts latest --update` runs, and `scripts/install.sh` installs the release that `latest.txt` names; the repair reads the records of the local cache, so a retraction that another clone made is seen only after a fetch, and `--update` refuses with no write when `latest.txt` names a version that has objects and no release record in the cache, live or retracted, and names the next action: `gitsocial fetch`, or the creation of the record; the notice of `release retract` and `release edit` reads only the records, so it can stay silent when a newer release has a record and no artifacts yet; `ReleaseTags` has no order for two releases of one tag; two `type:` filters in one query differ between the cache and the app, and so do the type aliases of the search; the tag order is an order of numbers and names, not a semver order, so two prereleases of one version sort by name. A release message that exists keeps its `version` field as it was written, and each reader reads it through `resolve.VersionOf`. An artifact ref under `v` and the version or under the tag stays after an `artifacts record` of the release, and each reader reads it only when the ref of the version is absent. The rows of the SBOM cache under an older version text are not read again, and the next `sbom` builds them. After a push of a release whose `artifact-url` named the key of its tag, such as `artifacts/2/`, the record names the key of the version and the objects under the older key stay. Bucket objects that a call by hand put under a `v` form are not found; `artifacts push` never wrote that form. The lookup by a text takes a tag as typed before a version, so a tag that equals the version of a different release names the release of the tag. The TUI link of a relative `#tag:` reference reads the releases of each repository in the cache. Two forge tags `v1.0.0` and `1.0.0` give two imported releases with one version. The writers refuse a version with build metadata, such as `1.0.0+build`, because the form of the spec has no `+`. An update of an imported release keeps the version that the release has, also when the rule now gives another version. The page, the app and the link of the TUI detail make a link from a stored name of an older writer as it is: only a name with a `..` segment, also as `%2e%2e` or after a `\`, gives a link outside the path of the `artifact-url`, on the same host, and a name with a `/` and no such segment stays under that path.

| Rule | Test |
|---|---|
| A release or a memo message with no type is a release or a memo, and an edit with no type applies; a first version of another type is not one, in the fetch, the local write, the cache readers, on the page, in the sidebar count and in the app, where each lane reads the type through `itemType` | `TestCorpus/item_type.json`, `TestCorpus/items.json`, `unit_resolve.js`, `TestProcessReleaseCommit_typeRule`, `TestCacheReleaseFromCommit_typeRule`, `TestCacheMemoFromCommit_typeRule`, `TestCacheEqualsResolve_release`, `TestCacheEqualsResolve_memo`, `TestBuildSitePageThreads_releaseAndMemoTypes`, `unit_resolve_adapters.js`, `unit_render_detail.js`, `unit_parity.js` |
| The version of a release is its `version` field with the outer spaces and one lower-case `v` before a digit removed, else its tag with the same removal when the result starts with a digit, else none (`resolve.VersionOf`); a display adds one `v` to a version that starts with a digit, and never a second one (`resolve.VersionLabel`) | `TestCorpus/version_of.json`, `TestCorpus/version_label.json`, `unit_resolve.js` |
| A release head with no tag, the version chip of a head and the phrase of a release notification label the version with one `v` (`resolve.VersionLabel` of `resolve.VersionOf`), on the page and in the app | `TestSiteHeadSubject_versionWithV`, `unit_render_cards.js`, `TestNotificationText_fields` |
| The latest release is the highest stable version, `major.minor.patch` by number with no leading zero and the build metadata after `+` not compared; a prerelease, by its mark or by a `-` suffix, and a retracted release are never the latest; of two equal versions the later version wins; with no stable version, it is the latest release with no version | `TestCorpus/latest_release.json`, `unit_resolve.js`, `TestCacheEqualsResolve_release` |
| `latest.txt` names the release of `resolve.LatestRelease` over the version in the file and the pushed version, and the `latest` chip of the app the release of `latestRelease` over the releases that the app reads | `TestAdvancesLatest`, `unit_resolve_adapters.js`, `unit_render_detail.js` |
| The tag order has one definition, `resolve.TagOrder`: the higher dotted version first, a plain version before one with a suffix, names with no version after the versions from the highest by code point, and the tags that differ only by a hash suffix newest first; `git.ListTags`, the tags artifact and the Tags page of the app read it | `TestCorpus/compare_tags.json`, `TestCorpus/tag_base.json`, `TestCorpus/tag_order.json`, `unit_resolve.js`, `TestListTags`, `TestOrderSiteTags_namesAndTimes`, `TestSiteTags_CountSincePrev`, `unit_resolve_adapters.js` |
| The download link of an asset is the `artifact-url` with no trailing slash, a slash and the file name; only an `http://` or `https://` link, in any case, or a root path with no `/` or `\` after its first `/` is a link, on the page, in the app, in `artifacts export` and in the SBOM fetch | `TestCorpus/asset_url.json`, `unit_resolve.js`, `TestGetArtifactURL_assetRule`, `TestBuildSiteReleaseAssets_assetURL`, `TestParityReleaseAssets`, `unit_resolve_adapters.js`, `unit_parity.js` |
| `release sbom --raw` and the SBOM summary read the SBOM with one function: the artifact ref, else the download link of the `artifact-url` | `TestReleaseSBOM_rawOverTheArtifactURL` |
| A memo is expired from the day after the date of its `expires/` label: the first ten characters after the prefix, which is in lower case, are a date of the calendar before the UTC date of today; a value that is no date never expires; the CLI and the TUI read the UTC date one time and give it to the SQL filter of `GetMemos` and to the TUI badge | `TestCorpus/expired.json`, `unit_resolve.js`, `TestCacheEqualsResolve_memo`, `TestListMemos_filtersExpired`, `TestMemoToCard_expiredBadge` |
| `memo edit` and `memo retract` of a session memo write to the session repository of the memo, from another session and with no session ID, and create no session repository | `TestEditMemo_sessionOfAnotherSession` |
| With no `MEMO_SESSION_ID`, the session ID is the UTC date of the command and a hash of the identity of the workspace, so two `memo create` of one workspace on one UTC day write to one session and `memo list` shows both; another workspace or the next UTC day has another session | `TestResolveSessionID_oneForEachWorkspaceAndDay`, `TestListMemos_twoCreatesInOneSession`, `TestMemoList_twoCreatesInTheSessionOfTheDay` |
| `release create` refuses a second live release with the same tag only in its own repository | `TestCreateRelease_tagOfAnotherRepository` |
| `release create` and `edit` store `--version v1.0.0` as `1.0.0`, and refuse with no write a version that is not `major.minor.patch` with an optional `-suffix`; an edit keeps a version that it does not change | `TestCreateRelease_versionForm`, `TestEditRelease_versionForm` |
| `release create` and `release edit` refuse an `artifacts`, `checksums` or `sbom` name that is no plain filename (`release.PlainFilename`: not empty, not `.` or `..`, with no outer space and no `/`, `\`, `%`, `?`, `#`, comma or control character) and an `artifact-url` that `resolve.AssetURL` makes no link of, with `INVALID_ARGUMENT` and no write; an edit keeps a stored value that it does not change | `TestCreateRelease_artifactNames`, `TestEditRelease_artifactNames` |
| An import and an `--update` leave out a forge asset name that is no plain filename, with a warn line, and write the release | `TestImportRelease_assetNameThatIsNoFilename`, `TestImportUpdate_assetNameThatIsNoFilename` |
| `release artifacts export`, the export of the TUI and `release sbom` refuse a stored name that is no plain filename, with the name in the error: they write no file and read no URL for it; the SBOM line of `release show` gives the name with no summary and no error | `TestExportArtifacts_nameOutsideTheDirectory` |
| `release create` refuses a second live release of the repository with the same tag or the same version by `resolve.VersionOf`, and `--allow-duplicate` permits both; `release edit` and the accept of a proposal refuse the same when they change the tag or the version, with no write | `TestCreateRelease_versionOfAnotherRelease`, `TestEditRelease_tagOfAnotherRelease`, `TestApplyRelease_tagOfAnotherRelease` |
| `release artifacts latest --update` writes to `latest.txt` the version of `resolve.LatestRelease` over the live releases of the workspace repository that have one object or more under `artifacts/<version>/`; the version of a release is the first that has objects of its version by `resolve.VersionOf` and the version of its tag, under which older code pushed | `TestUpdateLatest_afterRetraction`, `TestUpdateLatest_noChange`, `TestUpdateLatest_versionOrTag` |
| `--update` refuses, with no write and no delete, when `latest.txt` names a version that has objects and no release record of the workspace repository in the cache, live or retracted | `TestUpdateLatest_refusesUnknownRelease` |
| `release artifacts latest` stops with no bucket read when the workspace sync fails, and prints the two values, the write, the delete, the correct file, the refusal and JSON | `TestReleaseArtifactsLatest_command` |
| The repair names no prerelease, no retracted release, no release of another repository and no version with no object in the bucket | `TestUpdateLatest_skipsNotInstallable` |
| With no installable release the repair deletes `latest.txt`, and with a correct file it writes nothing | `TestUpdateLatest_noneDeletesTheFile`, `TestUpdateLatest_noChange` |
| `release retract`, `release edit` and the TUI give one notice that names the repair when the write changes the latest stable release of the repository by its records, and none when it does not or when the repository had no stable release before | `TestReleaseWrites_latestNotice`, `TestResultMessage_latestNotice` |
| The record lookup of `release artifacts push`, `list` and `export` is by repository: a record of a followed repository under the same tag gives no prerelease mark, gets no `artifact-url` and gives no artifact name | `TestPushArtifacts_recordOfAnotherRepository` |
| The TUI link of a `#tag:` reference with a repository opens a release of that repository only | `TestResolveRefLocation` |
| The TUI Tags view and the Tags page of the app link a git tag to its release by the tag, else by the version of the tag (`resolve.VersionOf`), so `vault` links only by its name | `TestTagsView_releaseOfATag`, `TestReleaseTags`, `TestReleaseTags_tagWinsInEachOrder`, `unit_render_detail.js` |
| `release edit` and `retract` take a reference, or the tag or the version of a release of the workspace repository, through the one lookup of `show`: the tag as typed, then the version by `resolve.VersionOf` | `TestReleaseEdit_byTagOrVersion` |
| `release edit`, `retract`, `artifacts record` and `artifacts push` by a text that names two or more live releases of the workspace stop with `AMBIGUOUS`, list the reference of each and write nothing; `show` takes the first | `TestReleaseWrites_textOfTwoReleases` |
| The version of an imported release is the version of its tag by `resolve.VersionOf`: `vault` gives none, `1.0.0` gives `1.0.0` and `v1.0.0` gives `1.0.0`; the import writes the `version` field only in the form of the spec (`release.IsSpecVersion`), so a tag `v1.0` gives no field; an update of an imported release keeps the version that the release has | `TestImportRelease_versionOfTheTag`, `TestImportRelease_versionOfTheSpecForm`, `TestImportRelease_updateKeepsTheVersion` |
| `artifacts push` writes the key of the version of the release, also for a release whose tag is not its version, and the record names that key in place of another key under `artifacts/` of the same site; an `artifact-url` of another place stays | `TestPushArtifacts_keyOfTheVersion` |
| `artifacts record`, `list`, `export`, `push`, `sbom` and the TUI detail use one ref and one bucket key for `v1.0.0` and `1.0.0`: the version of the release that the text names by its tag, else by its version, and with no release the text by `resolve.VersionOf`; `release sbom`, the SBOM line of `release show`, the TUI SBOM view and the SBOM summary and artifact sizes of the TUI detail read the version by `resolve.VersionOf`, also for a stored `v1.0.0` and for a tag with no version | `TestArtifacts_oneRefForEachForm`, `TestPushArtifacts_keyOfTheVersion`, `TestReleaseSBOM_versionByTheRule`, `TestReleaseDetail_versionByTheRule` |
| `artifacts record` writes the complete set of its version: a second `record` of one version makes a tip with only the files of that call, and `SHA256SUMS` names only those files | `TestArtifacts_recordReplacesTheSet` |
| A linked worktree stores an LFS object of an artifact in the LFS store of the common git directory, where `git-lfs` reads it, and reads an object that older code stored in the git directory of the worktree | `TestStoreLFSObject_linkedWorktreeUsesTheCommonDir`, `TestReadLFSObject_oldPlaceOfALinkedWorktree` |
| A push sends the LFS objects of the artifact refs that hold a pointer to the remote of the push, not to `origin`, in one `git lfs push` that names only those refs, also from a linked worktree and for a file name that git quotes; an object that older code stored in the git directory of a linked worktree is reported missing until a new record | `TestPush_sendsTheLFSObjectsOfAnArtifact`, `TestPushLFS_remoteOfThePush`, `TestPushLFS_onlyArtifactRefs`, `TestPush_linkedWorktreeSendsTheLFSObjects`, `TestPush_sendsAnArtifactWithANameThatGitQuotes`, `TestArtifactLFSRefs_nameThatGitQuotes`, `TestPush_worktreeObjectOfOlderCodeNeedsANewRecord` |
| The read of the artifact refs that hold a pointer starts two git processes for any count of refs, and one push to several remotes reads them one time | `TestArtifactLFSRefs_processesDoNotGrowWithTheRefs`, `TestPushAll_scansTheArtifactRefsOneTime` |
| With no `git-lfs`, a failed upload or an upload past 15 minutes, the push sends the refs and gives the count of the objects not sent with the cause, one line on stderr, in `--json` with no stderr line and in the TUI toast, and the exit code stays 0; the library logs no line for it | `TestPush_withoutGitLFSKeepsTheDataPush`, `TestPushLFSObjects_failureTextOfGitLFS`, `TestPushLFS_deadlineGivesTheTimeout`, `TestLFSErrorText_timeout`, `TestPush_lfsNotSentGivesOneStderrLine`, `TestPush_lfsLines`, `TestFormatPushCompletion_lfsNotSentIsWarning` |
| An s3 remote, a dry run, a site-only push and a workspace with no pointer start no `git-lfs` and give no LFS outcome; the step shows `LFS objects: sending <n>` in the progress before the upload | `TestPush_s3RemoteStartsNoGitLFS`, `TestPush_dryRunAndSiteOnlyStartNoGitLFS`, `TestPush_noPointerStartsNoGitLFS`, `TestPush_lfsProgressStep`, `TestPushStep_stepWithNoCount` |
| `L` of the release views sends the LFS objects to the push remotes less the s3 remotes, and its toast names the objects not sent | `TestLFSRemotes_lessS3`, `TestLFSPushToast` |
| `record` writes the ref of the version, and a ref that older code wrote stays; each reader reads the ref of the version, then the ref of `v` and the version only when the version starts with a digit, then the ref of the tag of a release record, so `ault` reads no ref of the release `vault` | `TestArtifacts_oldRefForm`, `TestArtifacts_refOfTheTag`, `TestArtifacts_noLookOfAnotherRelease` |
| The latest stable release of the Go records and the `latest` chip of the app read each release through `resolve.VersionOf`: a version with a `v` or outer spaces, a tag with no version, a tag with no `v` | `TestLatestStableVersion_versionOf`, `unit_resolve_adapters.js` |
| The grammar of a search query has one parser, `resolve.ParseSearch`: a token `<prefix>:<value>` with a known prefix in lower case and a value is a filter, `@<name>` is a filter, each space character ends a token, and `after:` and `before:` with a date are the start of their UTC day; each stack applies the filters that it has, and reads each other token as text | `TestCorpus/parse_search.json`, `unit_resolve.js`, `TestParseSearchQuery_resolveGrammar`, `TestParseSearchQuery_unknownKeyStaysInText`, `unit_resolve_adapters.js`, `unit_pm_search.js` |

An import writes the first versions of new items with one git fast-import for each kind: the milestones, the issues, the comments of the issues, the releases, the pull requests, the comments of the pull requests, the posts, and the comments of the posts for each level of replies. It writes each edit through the writer of its extension: `pm.UpdateMilestone`, `pm.UpdateIssue`, `review.UpdatePR`, `release.EditRelease` and `social.EditPost`. An edit carries only the fields that the forge changed, and the writer carries each other field of the current version.

The git author time of an imported commit is the forge time of its event: the creation for a first version, the close or the merge for a state edit, and the time of the run when the forge gives none or a later time. Each other edit has the time of the run. An edit of the import is at least one second after the latest version of its item, so it is the latest version also when a run starts in the second of the run before it. This is the rule of the import, which gives its own author times and does not wait; the other writers wait for the next second. The cache time is the author time, so a reader of the raw cache time shows the forge time, and a cache that is built again from the commits has the same rows. The `origin-time` field holds the forge time that a list shows.

Known limits of the import:
- A hand edit in the same second as an edit of the import, in another process that does not see that edit in its cache, has the same author time, and the higher hash decides which one is the latest version.
- A run that stops after the first versions and before the edits leaves a closed item open until an `--update`.
- A local edit of a field that the forge owns, such as the title, the labels or the links of a kind, is replaced at the next forge change of that field.
- A link that the forge removes stays when the forge then gives no link of that kind, because the mapping does not tell a link of the forge from a local one.
- An item whose forge tag, base or head branch, or assignee or reviewer value has a `"`, or whose forge text has a line that starts with `GitMsg: `, is left out with an import error, and each later run gives that error again.
- A release that an older binary imported with its checksum or SBOM name also in `artifacts` keeps that name there after an `--update`, when an earlier `--update` stored the forge time of the release and the forge has not changed the release since; a release with no stored forge time gets one edit with the shorter `artifacts`.
- A GitLab release that an older binary imported keeps its `artifact-url` of the release page after an `--update` in the same case; a release with no stored forge time gets one edit with the new `artifact-url`, or with none.
- The merge record of an imported pull request has the merge commit of the forge as `merge-head` and its first parent as `merge-base`, or the stored `base-tip` when the first parent cannot be read, not the head tip and the common ancestor; the import writes no `refs/gitmsg/review/merged/<hash>` ref. The diff of the two is the diff of the pull request for a merge commit and for a squash merge.

| Rule | Test |
|---|---|
| One run writes at most one edit of an item: the close, the links, the parent and the stack parent of a new item are one edit, and an `--update` with no forge change writes none | `TestImport_oneEditForEachItem` |
| An `--update` edit carries each field that the forge did not change: the links, the parent, the milestone, the labels, the assignees, the reviewers, the stack, and a local due date, sprint and `closes`; it compares the draft flag with the forge | `TestImportUpdate_carriesEachField` |
| The cache time of each imported commit is its git author time, and the readers show the time of the forge | `TestImport_cacheTimeIsTheAuthorTime` |
| After an `--update` of closed issues and pull requests, the cache lists, `gitmsg.GetHistory` and a cache built again from the commits show the edit | `TestImportUpdate_closedItemShowsTheUpdate` |
| The author time of an imported first version is the forge creation time, of a close or merge edit the forge time of that event, and the time of the run when the forge gives none | `TestImport_authorTimeIsTheForgeTime`, `TestRun_fixedTimeOfTheValue` |
| No imported commit has an author time after the time of the run, and an edit at most one second after the latest version of its item | `TestImport_noAuthorTimeInTheFuture`, `TestRun_fixedTimeOfTheValue` |
| A merged pull request with no merge record is tried again at the next `--update` | `TestImportUpdate_mergedWithNoRecordIsTriedAgain` |
| A dry run of an `--update` starts no git command that writes, and fetches no merge commit | `TestImportUpdate_dryRunWritesNothing` |
| An `--update` clears a due date of a milestone that the forge removed, and takes the checksums, the signer and the SBOM of a release | `TestImportUpdate_takesTheRemovedAndTheNewFields` |
| A forge item with no update time stores none | `TestImport_noUpdatedAtForAZeroTime` |
| A parent that the writer refuses is left out, and the other fields of the edit are written | `TestImportUpdate_refusedParentKeepsTheClose` |
| A merge commit that only the source repository has is fetched before the merge record is read | `TestEnsureCommitPresent_fetchesAnAbsentCommit` |
| The GitHub and the GitLab import put the last checksum asset in `checksums`, the last SBOM asset in `sbom` and each other asset name, a second checksum or SBOM asset included, in `artifacts` (`importpkg.SplitAssets`) | `TestFetchReleases_assetFieldsOutOfArtifacts` (`import/github`, `import/gitlab`) |
| The GitLab import writes an `artifact-url` only when the release has one asset link or more and each link URL is one directory, a slash and the name of the link, as `resolve.AssetURL` gives it back; two directories, another name, a percent-encoded name and no links give none | `TestFetchReleases_artifactURLOfOneDirectory` |
| The import of a fixed fixture of 2000 issues, 20 milestones and 300 pull requests takes 1.5 times the first import of `main` and 1.9 times its `--update` | the measurement in the body of the commit that added the writers |

## TUI

Two panels on Bubbletea: navigation on the left, content on the right. Keys are in [TUI-KEYS.md](TUI-KEYS.md), layouts in [TUI-DIAGRAMS.md](TUI-DIAGRAMS.md), the headless test suite in [TUI-TESTS.md](TUI-TESTS.md).

```
library/tui/
├── app.go, host.go      # the tea.Model, view dispatch, shared state
├── tuicore/             # infrastructure: utils, components, registries, the message bus
├── tuiviews/            # the core routable views
├── tuinav/              # navigation items and the registry extensions register into
├── tuisocial/, tuipm/, tuirelease/, tuireview/, tuimemo/, tuiproposal/
├── tuikeydoc/           # keybinding documentation generator
└── test/                # headless integration tests
```

| Prefix | Purpose | Example |
|--------|---------|---------|
| `view_` | a routable view, in `tuiviews/` or an extension's `tui<ext>/` | `view_timeline.go` |
| `component_` | a reusable stateful component | `component_nav_panel.go` |
| `registry_` | a global registry | `registry_nav_target.go` |
| `form_` | a modal form | `form_issue.go` |
| `version_item_` | a history-picker version item | `version_item_issue.go` |
| `util_` | helpers, and the shared app state they take: `State`, `Router`, `theme` | `util_render.go` |

The table governs `library/tui/*/`, not `test/` and not the `tuicore/diff/` sub-package. A `component_` renders and takes keys; shared app state stays in a `util_` file.

A new extension gets a `tui/tui<ext>/` directory with its `view_*.go` files and a `util_register.go` exposing `Register(host)`, called from `app.go`.

### Refresh

A fetch, a push, an import, the retraction of a post and the local sync after a navigation and at the start call `Host.RefreshView`. It calls the `Refresh` of the current view, or nothing when the view has none; it never calls `Activate`. A `Refresh` reads the data again and keeps the cursor, the scroll, the folds, the search, the filters and an open form or prompt; a load that succeeds removes the error of a load before it. A selection keeps its item where the view knows the item:

| View | The selection keeps |
|---|---|
| a section list (the details of an issue, a milestone, a sprint, a release, a memo and a pull request) | the item by its `Key` in `SectionList.ReplaceSections`, else the index, clamped to the new size |
| the post thread | the post by its ID, else the index, clamped |
| a history | the version by its ID, with its detail open; a gone version gives the list |
| the pull request diff | the row by its anchor, a feedback row by its feedback and its line, else the code line; the diff reads only its feedback again |
| each other view | the index, clamped |

| Rule | Test |
|---|---|
| `RefreshView` calls `Refresh` or nothing, never `Activate` | `TestRefreshView_neverActivates` |
| The details of an issue, a milestone, a sprint, a release, a memo and a pull request, the post thread, the pull request diff, the analytics, a history in its list and in the detail of a version, the board, the forks with the add form open, the branches, the tags, the lists with the create form open, the repositories of a list with the add form open, explore, the lists of a repository, the cache, the inherits and the sessions with their form open show the new data after a fetch and keep their state; the commit diff keeps its state | `TestViews_dataChangeKeepsTheState` |
| A new item above the selected item keeps the selection on the item, and a gone item gives the clamped index | `TestReplaceSections_keepsTheSelectedItem`, `TestViews_dataChangeKeepsTheState` |
| A reload of a history in the detail of a version shows that version, and the keys act on it | `TestVersionPicker_setItemsKeepsTheDetail` |
| The cursor on a feedback row stays on that row after a new feedback of the same line | `TestFindRowByAnchor_feedbackRow`, `TestViews_dataChangeKeepsTheState` |
| A load of the tags after a failed load shows the tags and no error | `TestTagsLoadAfterAFailure` |
| A form keeps the typed text after a fetch | `TestForms_fetchKeepsTheText` |
| After a retraction in the post thread, the next key acts on the row that is then selected | `TestFlows/PostKeysActOnTheSelectedRow` |

These have no `Refresh`, so a data change leaves them as they are until the next navigation:

| View | Reason |
|---|---|
| each form | it holds the text that the user types |
| the commit diff, the history diff, Changes, the interdiff, the SBOM and the code view | the content of a fixed commit or file |
| search, search help and help | the result of a query, or static text |
| the error log | it holds the log of the process |
| Config, Settings, Site, Identity and the pm config | the user edits the values |

Known limits:

- An edit form keeps the fields that it loaded when a fetch brings a newer version of its item.
- A form reads its choices and its item at the navigation, before the local sync that follows the navigation ends. So an item that another process wrote just before, such as a milestone that the CLI made, is not a choice, and an edit form shows the version of the cache at that time, until the form is opened again.
- A config that a fetch brings shows in Config, Settings, Site and Identity at the next navigation.
- A view with no `Refresh`, such as search, stays as it is until the next navigation.
- A plain list (the board, the branches, explore, the list views, the forks, the inherits and the sessions) keeps its cursor by its index, so a new row above the cursor moves the cursor to another item.
- A load result carries no identity of its item in most views, so a late result of the item that the user left can show in the view of the next item.
