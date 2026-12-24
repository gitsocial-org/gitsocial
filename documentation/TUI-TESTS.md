# TUI Test Suite

Headless integration tests drive the real TUI model over a seeded git repository and assert on the rendered output, with no terminal.

[Running](#running) · [Layout](#layout) · [Harness](#harness) · [Fixture](#fixture) · [Inventory](#inventory) · [Notes](#notes)

## Running

```bash
go test ./library/tui/test/                              # the quick tier
GITSOCIAL_TEST_FULL=1 go test ./library/tui/test/        # the full tier: adds TestSmoke, TestSequence, TestFlows, TestGolden/LayoutProperties, TestViews_secondLocationEqualsAFirst, TestViews_returnAfterADataChangeEqualsAFirst, TestResults_eachViewShowsTheLastLocation, TestListCursor_pastTheFirstPage
go test ./library/tui/test/ -run Golden -update          # regenerate the golden files
go test ./library/tui/test/ -run TestGenerateFixture -generate   # regenerate the fixture tarballs
scripts/test.sh -run Smoke ./library/tui/test/           # any of the above with streamed per-test progress
```

The tests create temporary directories and need no external services. Run times with a warm build cache:

| Run | Time |
|---|---|
| quick tier | 13 s |
| full tier | 160 s |
| `TestFlows` | 65 s |
| `TestSmoke` | 40 s |
| `TestGolden/LayoutProperties` | 20 s |

## Layout

```
library/tui/test/
├── harness.go            # the headless model driver
├── fixture.go            # repository setup and data seeding
├── assert.go             # render assertions: ANSI stripping, pattern matching
├── main_test.go          # the shared fixture, via TestMain
├── generate_test.go      # fixture tarball generation, behind -generate
├── smoke_test.go         # every key on every view
├── display_test.go       # seeded content renders
├── golden_test.go        # golden files and layout properties
├── navigation_test.go    # view transitions
├── sequence_test.go      # multi-step interactions
├── flows_test.go         # the key sequences of one view at a time
├── form_test.go          # form submits
├── diff_test.go          # diff view keys
├── cursor_test.go        # list cursor stability
├── history_diff_test.go  # history-diff footers
├── stack_test.go         # stacked pull requests
├── proposal_test.go      # cross-repo proposals
├── anchors_test.go       # detail card anchors against its links
├── click_test.go         # a click on a desktop message
├── refresh_test.go       # the state of a view after a fetch result
├── location_test.go      # the state of a view at its next location
├── result_test.go        # a late result of a location that the view left
├── render_test.go        # a render and an activation that start no git process and no cache query
└── testdata/             # fixture-repo.tar.gz, fixture-fork.tar.gz, fixture.json, *.golden
```

## Harness

`Harness` wraps `tui.NewModel`, sends `tea.KeyMsg` and `tea.WindowSizeMsg` directly, and reads the rendered output.

```go
func New(t *testing.T, workdir, cacheDir string) *Harness    // 120x40, Init() run, startup commands drained

func (h *Harness) SendKey(key string)
func (h *Harness) SendKeys(keys ...string)
func (h *Harness) Navigate(path string)
func (h *Harness) NavigateTo(loc tuicore.Location)
func (h *Harness) SetSize(w, h int)
func (h *Harness) SetNavigationSync(v bool)
func (h *Harness) DrainCmds()

func (h *Harness) Rendered() string
func (h *Harness) CurrentPath() string
func (h *Harness) CurrentContext() tuicore.Context
func (h *Harness) CurrentView() tuicore.View
func (h *Harness) BindingsForContext(ctx tuicore.Context) []tuicore.Binding
```

Every `SendKey` and `Navigate` drains the commands it produces. Key names: `enter`, `esc`, `tab`, `shift+tab`, the arrows, `ctrl+c`, `ctrl+d`, `ctrl+u`, `space`, `backspace`, `home`, `end`, `pgup`, `pgdown`; every other string is sent as runes.

The harness starts with the local sync after a navigation off, because with it each navigation of a test runs a workspace read and a sync. A test that needs the sync calls `SetNavigationSync(true)`; then the sync runs after each navigation, with no time limit.

Assertions: `stripANSI`, `rendered(h)`, `assertContains(t, output, substr)`, `assertRendersItem(t, h, loc, want...)`, `assertNotEmpty`, `assertMaxWidth(t, output, maxCols)`, `assertFitsTerminal(t, h)`, `assertFrameFits(t, frame, cols, lines)`, and `navColumn(frame)` for the item rows of the navigation panel.

Prefer `assertRendersItem`. It navigates, requires every named fragment of seeded content, and fails on an empty expectation. `assertNotEmpty` passes when a view shows only its frame (borders, title and footer), so use it only for a view with no seeded data.

## Fixture

`TestMain` extracts two repositories once per run, and the tests share them read-only:

- `testdata/fixture-repo.tar.gz`: the workspace, with origin `https://github.com/user/repo`
- `testdata/fixture-fork.tar.gz`: a fork, with origin `https://github.com/bob/repo`, that has one cross-repo edit of the workspace issue

Entity ids are in `testdata/fixture.json`.

```go
func getFixture(t *testing.T) *Fixture      // the shared fixture, for read-only tests
func SetupFixture(t *testing.T) *Fixture    // a fresh copy, for tests that mutate the repository
```

`SetupFixture` closes the shared cache first and opens it again on cleanup; `cache.Open` is a no-op while a cache is open.

The extension APIs seed this data, taken from the protocol specs:

- Social: 2 posts, 1 comment, 1 repost, 1 quote, 1 edit
- PM: 3 issues (open, closed, canceled), 1 milestone, 1 sprint
- Release: 2 releases, one a prerelease with artifacts
- Review: 2 pull requests (one open with feedback, one merged), 1 approval; `stack_test.go` adds a dependent pull request to its own copy
- Memo: the project tier, 2 memos (one edited, one labeled), 1 inherited source
- Forks: 1 registered fork; its cross-repo edit closes the workspace issue and stays a proposal

The cache is filled with `client.SyncWorkspace`, workspace first and fork second. A cross-repo edit resolves only after its canonical version is in the cache. Commit timestamps are rewritten one second apart, with the last one `fixtureCommitAge` before the run, so each row shows the same relative time for the full run and the order is deterministic. Fixture generation sets `HOME`, `XDG_CONFIG_HOME` and `GITSOCIAL_PERSONAL_REPO` to a temporary directory.

`seedMemoTiersPanic` builds the memo tiers that are outside the workspace repository: the personal bare repository, the session `tui-fixture`, and the repository behind the inherits ref. Each has one memo, written through the memo API. `TestMain` sets `MEMO_SESSION_ID` to that session, and the repositories are under the isolated `HOME`. They stay after a fixture ends, so setup keeps an existing repository and only re-indexes it. Their commit dates are `fixtureCommitAge` before the run. The session picker reads the session age from the repository, not from the cache.

## Inventory

| File | Tests | Covers |
|---|---|---|
| `smoke_test.go` | `TestSmoke/AllKeysAllViews`, `GlobalShortcuts`, `UnregisteredKeysIgnored` | each view with the keys of its context and one key that nothing binds, then each global shortcut once, on the first view that binds it (86 subtests), with no panic; full tier only |
| `display_test.go` | `TestDisplay/*`: Timeline, Search, MyRepository, Board, IssuesList, Milestones, Sprints, PRList, ReleasesList, Notifications, Memos, ProjectMemos, MemoDetail, MemoHistory, MemoInherits, Forks, Settings, Site, Cache, Help | seeded content appears on each view |
| `display_test.go` | `TestDisplay_carriageReturnOfAnAuthor` | an author name with a carriage return shows in the timeline frame with no carriage return, on an isolated fixture |
| `golden_test.go` | `TestGolden/{timeline,board,issues,milestones,sprints,pr_list,releases,settings,help,memo_personal,memo_session,memo_session_items,memo_inherited,memo_inherits}_120x40` | ANSI-stripped renders against `testdata/*.golden`, each frame also 120 columns wide and 40 lines; the memo goldens have one memo per tier and the inherited source |
| `golden_test.go` | `TestGolden/LayoutProperties` | each route fits the width and the height at 120x40, 80x24 and 200x60; full tier only |
| `golden_test.go` | `TestGoldenWidth_rejectsNavOneColumnTooWide` | a navigation row one column too wide fails the check |
| `golden_test.go` | `TestGoldenTime_labelHoldsForALongRun` | the fixture keeps one relative-time label for the full run |
| `navigation_test.go` | `TestNavigation/GlobalKeys` (`S`, `P`, `R`, `V`, `M`), `Back`, `SiteEditToggle`, `MultiLevelBack`, `Detail`, `Search`, `Help`, `Notifications` | the global jump keys open their routes; `esc` goes back, and `/`, `?` and `@` open search, help and notifications |
| `navigation_test.go` | `TestNavigation_localSyncShowsACommitOfAnotherProcess`, `TestNavigation_harnessStartsNoLocalSync` | on an isolated fixture, a post that git writes after the start shows in the timeline after the next navigation with the navigation sync on, and does not show with the default of the harness |
| `sequence_test.go` | `TestSequence/*`: AllExtensions, BrowseAndReturn, IssuesFlow, SettingsAndBack, QuickJumpOverridesHistory, the `*OpensForm` and `*Navigates` flows per item type, PostRetractShowsConfirm, SearchFlow, PRDiffNavigates, MultipleViewRenders, PushConfirmNamesRemote | multi-step flows; full tier only |
| `flows_test.go` | `TestFlows/*`: `PRDetail{OpenAndMerged,CommitsAndSuggestion,StackActions,MergeCloseRetract}`, `ReviewDiffKeys`, `Post{ThreadKeys,TitlesAndSources,RetractAccept}`, `ListPickerCreateAndDelete`, `ListReposAddAndRemove`, `IssueDetail{CardRows,CloseAndRetract,AdoptForkIssue}`, `Board{Moves,FiltersAndScroll}`, `Forks{RemoveAndAdd,SortSearchAndRemove}`, `Cache{ConfirmsDismissed,DeleteAndClear}`, `NavPanel{WalkAndCommit,JumpsAndFold}`, `NotificationOpensEditedIssue`, `ReleaseArtifactExportFails`, `DiffFullscreenHidesNav`, `RefLinksResolve`, `FetchModeChoiceAndBusyKeys`, `PushRemotePicker` | the key sequences of one view: its panes, modes, searches, sorts, filters, forms and confirms, with the result each key leaves on the screen; a flow that writes runs on an isolated copy, and one that adds a repository uses a `file://` URL so that nothing goes to the network; full tier only |
| `form_test.go` | `TestMilestoneFormCreates`, `TestSprintFormCreates`, `TestPMFormDates_fieldMessage`, `TestPostEditForm_failedReadGoesBack`, `TestCommentForm_targetShowsTheNewCount` | a submitted create form opens the detail view of the new item, on an isolated fixture; a date that is not valid keeps the form open with its message; the edit form of a post that cannot be read shows the error and goes back; a comment and a reply show the new count of each target in the post view and the timeline |
| `diff_test.go` | `TestDiffTabMovesToNextFile`, `TestDiff_wrapStaysForTheRun`, `TestDiff_wrapAndLayoutAreSharedByTheDiffViews`, `TestDiff_fullscreenDoesNotStay` | `tab` in a diff moves the cursor to the next file and leaves the panel focus alone, on an isolated fixture with a two-file commit; the wrap and the split layout stay at the next open of each diff view, and fullscreen does not stay |
| `cursor_test.go` | `TestTimelineCursorSurvivesFetch`, `TestTimelineCursorSurvivesBackNav`, `TestListCursor_pastTheFirstPage/{timelineBack,timelineFetch,timelineAfterTheFetchOfAnAddedRepository,listPostsBack}` | the timeline selection stays after a fetch and after a return from a detail view; on an isolated fixture with 130 more posts, a selection on the second page stays on its item with the loaded rows after a return to the timeline and to the posts of a list, a fetch, and the end of the fetch of an added repository; the second page is full tier only, 18 s |
| `history_diff_test.go` | `TestHistoryDiffFooter`, `PostHistoryDiffRenders` | every history-diff context registers its footer entries without duplicates, and the view renders |
| `stack_test.go` | `TestStackDisplay/BadgeOnPRList`, `TestStackBindings`, `TestStackNavigationBackend` | the stack badge, the stack keys, and `GetStack` and `getDependents` behind them |
| `proposal_test.go` | `TestProposalDisplay/{IssueListMarker,IssueDetailBanner,HistoryRow,HistoryFooterOffersAcceptAndDecline,AcceptedHistoryRow}`, `TestProposalAccept`, `TestProposalDecline` | the ✎ marker, the banner, the history row of a pending, accepted and declined proposal, and `A` and `X` that accept or decline a proposal, on an isolated fixture |
| `anchors_test.go` | `Test{Issue,PR,Milestone,Sprint,Release,Memo,Post}Detail_anchorsMatchLinks` | the n-th anchor a detail card marks has the location of the n-th entry of its `Links()`, on each detail view with a body that holds a ref, a url and a mention; the issue carries an assignee, a label and a citing commit, the pull request a foreign head with a tip, a dependency, a reviewer, a label and a closed issue |
| `click_test.go` | `TestClick_{sameTargetAsFeed,movedBranch,guardKeepsView,duringFetch,expiredIsDropped,refFallback}` | a `tuicore.ClickMsg` through `Update`: the view that Enter on the feed row opens, also for a ref on another branch, with the row and the count read; no change with an input or a choice dialog open or after 2 s; a change during a fetch; `LocRef` for a ref with no notification and the feed for an empty ref |
| `refresh_test.go` | `TestViews_dataChangeKeepsTheState/*`, `TestForms_fetchKeepsTheText` | for each view with a row, keys that change the body, a write through the library and a fetch result: the new data, which the view did not show before, shows and the changed lines stay; each other route is in a list with its reason; a typed text in a form stays after a fetch result; on an isolated fixture, 24 s |
| `refresh_test.go` | `TestViews_returnAfterADataChangeEqualsAFirst/*`, `TestWithoutSelection_ageOfASessionAndItsPadding`, `TestSearch_refreshKeepsTheTypedQuery/*`, `TestForms_secondOpenIsEmpty` | for each view with a `Refresh`: open the location, leave it, write through the library, return, and compare the title and the body with a new model at that location, less the selection mark, the position of the selected row, the memory line of the cache and the age of a session with the padding that its width gives; each other route with a `Refresh` is in a list with its reason; a typed query of the search stays after a fetch result, also during its load; a form opened again is empty; on an isolated fixture, 59 s and 4 s |
| `location_test.go` | `TestViews_backKeepsTheSelection/*`, `TestViews_backAfterRightSelectsTheShownItem/*`, `TestViews_openFromAListStartsTheDetail`, `TestViews_rightAfterAPushedViewMovesInTheList/*`, `TestViews_rightAfterANestedListMovesInTheFirstList`, `TestViews_pushWithNoSourceHasNoLeftOrRight` | a return to a location and a second navigation to it give the frame of the state that the keys made; after `right` in a detail, the return selects the next row; a detail that the list opens again starts from zero; after the diff or the comment form of a detail and a return, and after a list and its detail that the detail opened and two returns, `right` shows the next item of the timeline; a detail that a push with no source opens does not move on `right` |
| `location_test.go` | `TestViews_secondLocationEqualsAFirst/*` | for each route with a parameter, location A with keys that change the body, then location B of the same view: the title and the body equal those of B as the first location in a new model; the nav panel and the status line are not compared, because they show the history and the messages of the session; each other route is in a list with its reason; on an isolated fixture, 46 s |
| `result_test.go` | `TestResults_lateResultOfThePostBefore`, `TestResults_lateResultOfTheIssueBefore`, `TestResults_eachViewShowsTheLastLocation/*`, `TestResults_loadOfAViewUnderAForm`, `TestResults_navigationOfAViewThatLeftItsLocation`, `TestResults_navigationOfAResultOfAViewThatIsNotActive/*` | the harness holds the command of a navigation or a key (`hold`) and gives its results later: the load of location A after or before that of B leaves the frame of B; the load of a view under a form reaches that view; a navigation that a key started still acts after the view left its location; a navigation that a view asks for after a result under another view is dropped; on an isolated fixture, 8 s, and the table of each view 18 s in the full tier only |
| `render_test.go` | `TestViews_renderStartsNoGit/*`, `TestViews_renderOfLinksAndFiles/*`, `TestViews_activateReadsInItsCommand/*`, `TestPRDetail_pushWithAnErrorRemovesTheUnpushedMark` | the git executor seam counts the git processes, and a pool with no idle connection counts each cache query as one closed connection; each route after its load renders two times with no git process and no query, and so do an issue with a link, its version and a feedback on a line of a file; the branches, the tags, explore, the cache, the forks, the repositories of a list, the inherits and the sessions start no read before their command runs, and show their data after it; a push result with an error after the tracking ref of the head moved removes the mark of a head that is not pushed |

## Notes

- `hold` sends a message and returns its command with no run, so a test gives a late result with `processCmds`.
- Commands run synchronously to a depth of 50, and the harness runs each command in a `tea.BatchMsg` and, in order, each command of a `tea.Sequence`. A command that would block is skipped by function name before execution: `BlinkCmd`, `startFetch`, `tea.Tick` (message timeouts, the auto-fetch heartbeat). These messages are dropped after execution: `tea.QuitMsg`, `setWindowTitleMsg`, `execMsg` (editor and process launches, counted in `SkippedExecN`), `cursor.BlinkMsg`. `SetHeadless(true)` skips the terminal-dependent commands in `Init()`.
- `tui.Model.Update` returns either `tui.Model` or `*tui.Model`; `toModel` handles both.
- The suite finds these problems:
  - panics on empty data and render crashes
  - keys that stop working after a refactor, and context mismatches
  - missing `Activate` calls, navigation dead ends and registration-order bugs
  - content regressions, broken box drawing and height overflow
- `assertFrameFits` finds horizontal overflow on each route in `TestGolden/LayoutProperties`, at 120x40, 80x24 and 200x60, and `assertFitsTerminal` finds it on each `TestDisplay` view. Both measure printable cells with `tuicore.AnsiWidth`, so a border past the terminal edge fails on its own line, not as a golden diff.
- The suite does not find these problems: a terminal under 80 columns, a view that a key opens and no route opens (a form, a diff, a confirmation) on a view that `TestFlows` does not drive, and content that the frame cut to fit. A clipped line fits the frame, so no test reports the content that it lost.
