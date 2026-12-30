# Project Management Extension

Issues, milestones and sprints are commits on the `gitmsg/pm` branch ([GITPM.md](../specs/GITPM.md)). A state change is an edit of the original commit, and comments are on the social branch.

[Initialize](#initialize) · [Issues](#issues) · [Milestones and sprints](#milestones-and-sprints) · [Labels](#labels) · [Forks](#forks) · [Board](#board) · [Reference](#reference) · [Rules](#rules)

## Initialize

```
gitsocial pm init
gitsocial pm config get|set|list
```

`init` is idempotent. It creates `refs/gitmsg/pm/config` and the `gitmsg/pm` branch. A second `init` keeps the config, and `--framework` then changes only the framework.

## Issues

```
gitsocial pm issue create "Login page returns 500" -l kind/bug,priority/high -a alice@example.com -d 2026-06-01
gitsocial pm issue create "Add OAuth" -m <milestone> -s <sprint> --parent <issue> --blocks <issue> --blocked-by <issue> --related <issue>
gitsocial pm issue list [-s open] [-l kind/bug] [--sort <field>] [-n 50]
gitsocial pm issue list -f 'state:open priority:high assignees:alice@example.com due:overdue'
gitsocial pm issue show <ref>
gitsocial pm issue edit <ref> [--subject ...] [--body ...] [--state ...] [-l ...] [-a ...]
gitsocial pm issue close <ref>
gitsocial pm issue reopen <ref>
gitsocial pm issue adopt <ref>                 # adopt a registered fork's issue into this repository
gitsocial pm issue comment <ref> "Repro steps below"
gitsocial pm issue comments <ref>
```

- `-f` takes the field terms `state:`, `assignees:`, `milestone:`, `parent:`, `root:` and `due:`, a leading `-` to exclude, and quoted free text for full-text search. Each other `<scope>:<value>` term matches the label `<scope>/<value>`, so `priority:high` finds `priority/high`. `assignees:<email>` finds each issue that has that person as one of its assignees, with no case for the ASCII letters ([the key of a person](ARCHITECTURE.md#the-key-of-a-person)), and `-assignees:<email>` finds each other issue. `assignees:<email>,<email>` finds each issue that has each of the persons as an assignee.
- `due:` takes `today`, `overdue`, `week` or `<n>d`.
- `--sort` takes `created`, `due` or `priority`, each with `:asc` or `:desc`. `updated` is also accepted and sorts the same as `created`. `priority` gives an issue the rank 1 to 4 for the complete label `priority/critical`, `priority/high`, `priority/medium` or `priority/low`, with no case, and else the rank 5; `priority:asc` lists rank 1 first.
- A sub-issue names its `--parent`, and GitSocial derives `root` from it. An issue with `root` and no `parent` is a sub-issue of its root.
- `-m` names a milestone, `-s` a sprint, and `--parent`, `--blocks`, `--blocked-by` and `--related` an issue. A reference that names no item of that type is refused, and nothing is written. A reference with the URL of another repository is written as you type it, except `--parent`, which must name an issue that GitSocial has read. An edit can give a reference that the issue already has, such as from the TUI form, and it is kept as it is.
- `--blocks`, `--blocked-by` and `--related` link issues. The other issue shows the inverse link: `blocked-by` for `blocks`, `blocks` for `blocked-by`, and `related` for `related`. A link names the other issue by its repository and hash; the branch after `@` is not read.
- `-s` of `issue list` and `milestone list` takes `open`, `closed`, `canceled` or `all`, and of `sprint list` `planned`, `active`, `completed`, `canceled` or `all`. `--state` of an edit takes the same states with no `all`. Another value, and another `--sort` field or order, is exit code 2, and an edit then writes nothing. With no `-s`, `sprint list` shows the open sprints: `planned`, `active` and a sprint with no state; `all` lists each sprint, as "show all" of the TUI does. A `--sort` with no field, such as `:asc`, sorts by `created`, and one with no order sorts in the order `desc`.
- A sprint with no state, which only another writer makes, reads as `open`: `--json` gives the state `open`, its glyph is `◷`, the glyph of each sprint state that has none of its own, such as `planned`, and `pm sprint list -s planned` does not list it.
- `pm issue list -s all` and the `F` key of the TUI issue list show the issues in each state, a canceled issue included.
- An issue with no `type` field is an issue. A filter by the state `canceled`, as in `pm milestone list -s canceled` or `-f state:canceled`, and a search in that state match both spellings of the state.
- An issue closes when a pull request whose `--closes` names it is merged.
- `pm issue show` of an adopted copy prints `Adopted from: <ref>` and then `Adopted by: Name <email>`, the person who adopted it, or `Adopted by: Name ⚿ <email>` when the copy has a signature with a binding to that person ([IDENTITY.md](IDENTITY.md)).
- A subject of an issue, or a title of a milestone or a sprint, that is empty or only space characters is refused with `issue subject cannot be empty` (or `milestone title`, `sprint title`) and exit code 2 by `create` and `edit`, and with the same text by the accept of a proposal. An `--update` of the import keeps the subject when the forge title is empty or only space characters. The TUI forms refuse an empty field, and a field of only space characters with the same text. Nothing is written. A close or a state edit of an item of another writer with an empty subject works from the CLI, and in the TUI from the close key of a detail view and a move on the board; the edit form of the TUI always sends its subject field and requires one, so it does not save that item.

## Milestones and sprints

```
gitsocial pm milestone create "v1.0" --due 2026-06-30
gitsocial pm milestone list | show <ref> | edit <ref> | close <ref> | reopen <ref> | cancel <ref> | delete <ref>
gitsocial pm sprint create "Sprint 14" --start 2026-05-01 --end 2026-05-14
gitsocial pm sprint list | show <ref> | edit <ref> | start <ref> | complete <ref> | cancel <ref> | delete <ref>
```

`delete` retracts. Only an item of this repository can be retracted: for a milestone or a sprint of another repository, a registered fork included, `delete` fails with `cannot retract a milestone owned by another repository` (or `a sprint`), exit code 1, and writes nothing, and the detail view of the TUI does not offer `X`. An item of this repository by another author is retracted. An issue joins a milestone or sprint with `-m` or `-s` on create or edit. A milestone or sprint lists the member issues of its own repository in each state, and its progress counts the members in state `closed` against all members, so a canceled member counts in the total only.

A date is `YYYY-MM-DD`. A new sprint needs a start date and an end date, and you cannot clear the due date of a milestone or a date of a sprint. The CLI refuses a date that is not valid, a new sprint with no start or end, and `--due ""` in each milestone edit, also for a milestone with no due date. The TUI forms refuse a date that is not valid, a new sprint with no start or end, and an empty date field in an edit of a milestone or a sprint that has that date; in an edit of an item with no such date, they accept the empty field. A refusal writes nothing.

## Labels

Labels are the core `<scope>/<value>` field ([GITMSG.md §1.7](../specs/GITMSG.md#17-labels)).

The `framework` config declares the values for each scope. `minimal` declares none.

| Scope | `kanban` | `scrum` |
|---|---|---|
| `kind/` | `bug`, `feature`, `task`, `chore` | `story`, `bug`, `task`, `spike` |
| `priority/` | `critical`, `high`, `medium`, `low` | `critical`, `high`, `medium`, `low` |
| `status/` | `in-progress`, `review`, `done` | `sprint-backlog`, `in-progress`, `review` |
| `points/` | | `1`, `2`, `3`, `5`, `8`, `13` |

`area/`, `team/`, `needs/` and `release/` are free.

## Forks

```
gitsocial fork add <fork-url>
gitsocial fetch
```

Issues opened on a registered fork appear in `pm issue list` and create notifications. The copy of an issue of this repository on a fork is not listed, also when this repository closed the issue. `pm issue adopt` adopts one into this repository with no change; an edit, a close or an assignment adopts it the same way. The adopted issue has an `adopts` field, and later changes edit it. It shows and sorts by the author and the time of the original in each list, detail and board lane, and `--json` names the person who adopted it in `Adopter`: the git author of the copy, also when the original was imported. A copy whose `adopts` has no section of the original shows that person and has no `Adopter`. An imported issue with no origin author shows the person who imported it. An edit from a different repository is a proposal until the owner accepts it. A retraction is not a proposal: the detail view does not offer `X` on an issue of another repository, an adopted fork original included.

## Board

```
gitsocial pm board          # a summary; the board is in the TUI
```

Columns come from a custom `boards` list or, if there is none, from the `framework` config (`minimal`, `kanban`, `scrum`) ([GITPM.md §2](../specs/GITPM.md#2-configuration)). The board of a framework is named `<framework> Board`; with no custom board and no known framework, the board is `Board` with the columns of `minimal`.

- An issue is in the first column whose filter names one of its labels, else in the first column whose `state:` filter matches its state, else in the first column. A closed issue with `status/review` is in the Review column.
- The lanes of `priority` and `kind` show the known values in their order, then other values in sort order, then the lane `(none)`. The lanes of `assignees` and `author` are in sort order, and an author lane names the display author.

## Reference

- Links and hierarchy: [GITPM.md §1.6](../specs/GITPM.md#16-issue-links) and [§1.7](../specs/GITPM.md#17-hierarchy-references).
- `issue list` excludes retracted items ([GITMSG.md §1.5](../specs/GITMSG.md#15-versioning)) and stale commits ([ARCHITECTURE.md](ARCHITECTURE.md#cache)), and shows the latest version of each issue.
- Links are stored in `pm_links`, assignees in `pm_assignees` ([ARCHITECTURE.md](ARCHITECTURE.md#schema)).
- Mentions, assignments and link changes create [notifications](NOTIFICATIONS.md#types).
- In the TUI, `P` opens the board ([TUI-KEYS.md](TUI-KEYS.md#pm-extension)).

## Rules

These are the rules of the code of this area; each row names its test. [ARCHITECTURE.md](ARCHITECTURE.md) has the rules that all areas share.

The rules of pm items (GITPM.md) have one definition each in `core/resolve`. The static pages and the TUI board call them, the site app calls the functions of the same names in `gs-resolve.js`, and the pm readers of the cache are SQL that `TestCacheEqualsResolve_pm` holds to them. `pm.IssueFields` gives an issue to the board and lane rules.

| Rule | Test |
|---|---|
| A pm message with no type is an issue, in the fetch, in the cache readers, on the page and in the app; an edit with no type applies in the cache and takes the type of its original | `TestCorpus/default_type.json`, `TestCorpus/hierarchy.json`, `TestCorpus/members.json`, `unit_resolve.js`, `TestProcessPMCommit_typelessIsIssue`, `TestCacheEqualsResolve_pm`, `unit_resolve_adapters.js` |
| A state that starts with `cancel` is the canceled state, in both spellings, on each client: in a state filter and a filter query of the cache, a search and its group by state, a state-change notification, the list icons of the CLI, the state of a TUI card, the state chip of the page, and the glyph, the chip and the state filter of the app | `TestCorpus/is_canceled.json`, `unit_resolve.js`, `TestGetMilestones_canceledMatchesBothSpellings`, `TestCanceledState_pmReaders`, `TestSearch_stateCanceledMatchesBothSpellings`, `TestSearch_groupOfTheCanceledState`, `TestPrintLines_canceledIcon`, `unit_resolve_adapters.js`, `unit_render_cards.js` |
| An absent state is open (`resolve.ItemState`, `GSR.itemState`), also after an edit with a state; outside the four places on the list of `TestLibrary_oneStateDefault` (the state of a new issue and of a new milestone, `cache.StateIn` and the search, which read a pull request with no state as open), no function states the default in a form that the gate reads; an issue and a milestone are open in the state `open`, and a sprint in `planned`, `active` or `open` | `TestCorpus/item_state.json`, `TestCorpus/is_open.json`, `TestCorpus/items.json`, `unit_resolve.js`, `TestLibrary_oneStateDefault`, `unit_one_reader.js`, `TestParityItemCounts`, `unit_parity.js`, `TestBuildSiteListHeadPage_openCountsSprints`, `unit_render_cards.js` |
| The parent of an issue is the item its `parent` names, else the item its `root` names when `parent` is empty or a reference whose value does not parse, so a first-level child that carries only `root` is a child; a `parent` value that is no reference names an absent parent, an absent parent is none, a cycle stays, and a retracted issue is no sub-issue | `TestCorpus/hierarchy.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `TestSiteEntryTallies_countsFromTheIndex`, `unit_resolve_adapters.js` |
| `blocks` and `blocked-by` are inverses and `related` goes both ways, in the CLI, the TUI, the page and the app; a link names its target by repository and hash, and the text after `@` is not read; each target is listed once, a retracted source gives no inverse, and the page of a retracted item shows no inverse; the page and the app append an inverse link that a field does not name to that field as a reference of `gitmsg/pm` (`resolve.LinkFields`, `GSR.linkFields`) | `TestCorpus/links.json`, `TestCorpus/link_fields.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `TestBuildSitePageThreads_pmLinksAndDue`, `TestBuildSitePageThreads_retractedTakesNoInverseLinks`, `unit_resolve_adapters.js`, `unit_render_cards.js`, `unit_render_detail.js` |
| `pm sprint list` and the TUI sprint list show the sprints that `resolve.IsOpen` reads as open, a sprint with no state included, the sprint field of the TUI issue form offers the same sprints, and `--state all` and "show all" have no state filter (`pm.SprintListStates`, the one set of the open sprint states outside `core/resolve`) | `TestPMSprintList_sprintWithNoState`, `TestSprintsView_listsASprintWithNoState`, `TestIssueForm_offersASprintWithNoState`, `TestLibrary_oneSprintOpenSet` |
| In the TUI lists, a closed or canceled milestone and a completed or canceled sprint are dimmed, as a closed or canceled issue is | `TestDimmed_milestoneAndSprintRowsOfTheLists` |
| The issue list of the CLI with `--state all` and the TUI issue list in its "show all" mode have no state filter, so each lists a canceled issue | `TestLoadIssues_showAllListsACanceledIssue` |
| A member of a milestone or a sprint is an issue of its repository in any state that names it by repository and hash; the progress counts the live members, and only the state `closed` counts as closed, so a canceled member counts in the total and not in closed; the list of the members and the progress read one SQL condition, so the list has each member that the progress counts | `TestMemberIssues_olderThanTheNewestThousand`, `TestCorpus/members.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `TestMemberProgress_repositoryOfTheMilestone`, `TestPMShow_listsCanceledMember`, `TestDetailViews_listCanceledMember`, `TestSiteEntryTallies_countsFromTheIndex`, `unit_resolve_adapters.js` |
| An issue is in the first column whose filter matches and does not start with `state:`, else the first column whose filter matches, else the first column | `TestCorpus/board_column.json`, `unit_resolve.js`, `TestCacheEqualsResolve_pm`, `unit_resolve_adapters.js` |
| The lanes of `priority` and `kind` are the known values that are present in their order, then each other value in the order of its code points, and the lane none last; an author lane is the display author; an assignee lane is the key of the first assignee, and it shows the first assignee of its first issue as it is written | `TestCorpus/lane_value.json`, `TestCorpus/lane_order.json`, `unit_resolve.js`, `TestBoardView_lanes`, `TestIssueFields_assignees`, `unit_resolve_adapters.js`, `unit_pm_search.js` |
| The lanes of `assignees` sort by the key of the person, so `amy@example.com` comes before `Zed@example.com` | `TestCorpus/lane_order.json`, `unit_resolve.js` |
| The presets `minimal`, `kanban` and `scrum` and the lane fields have one definition; the board of a framework is named `<framework> Board`, and with no custom board and no known framework the board is `Board` with the columns of `minimal` | `TestCorpus/frameworks.json`, `TestCorpus/resolve_board.json`, `TestCorpus/swimlane_fields.json`, `unit_resolve.js`, `TestResolveSiteBoard` |
| A due date is a date of the calendar as `YYYY-MM-DD`; an open item is overdue when its due date is before the UTC date of today | `TestCorpus/due_date.json`, `TestCorpus/overdue.json`, `unit_resolve.js`, `TestBuildSitePageThreads_pmLinksAndDue`, `TestBuildSitePageThreads_retractedTakesNoInverseLinks`, `unit_resolve_adapters.js` |
| The milestone form and the sprint form of the TUI refuse a date that `resolve.DueDate` does not accept, a new sprint with no start or end, and an empty date field in the edit of a milestone or a sprint that has that date, as the CLI does; each keeps the form open with the message of the field validator and writes nothing; the edit of a sprint with no dates writes its other fields | `TestMilestoneForm_dates`, `TestSprintForm_dates`, `TestPMFormDates_fieldMessage` |
| `CreateIssue`, `EditIssue`, `CreateMilestone`, `EditMilestone`, `CreateSprint` and `EditSprint` refuse a subject or a title that the caller gives and that is empty or only space characters with `INVALID_ARGUMENT` and the text of the CLI check, and write no commit; the issue, milestone and sprint forms of the TUI show that text for a field of only space characters; an edit that gives no subject, such as a close, a state edit or an adopt, writes also for an item of another writer with an empty subject | `TestPMWriters_refuseAnEmptySubject`, `TestPMForms_spaceSubjectGetsTheLibraryRefusal` |
| `RetractIssue`, `RetractMilestone`, `RetractSprint`, `pm milestone delete` and `pm sprint delete` refuse an item of another repository, a registered fork and an adopted fork original included, with `INVALID_TARGET` and `cannot retract <an item> owned by another repository`, as `RetractPR`, `RetractFeedback` and `RetractRelease` do, and write no commit; an item of the workspace repository is retracted, also when another author wrote it. The TUI detail views offer `X` and its prompt only for an item of the repository of the workspace of their load | `TestRetract_refusesAnItemOfAnotherRepository`, `TestRetractIssue_adoptedForkOriginalIsRefused`, `TestRetract_itemOfAnotherRepositoryOrAuthor`, `TestDetailViews_retractOnlyOwnItems`, `TestFlows/IssueDetailAdoptForkIssue` |
| An issue writer (`EditIssue`, `CloseIssue`, `ReopenIssue`, `RetractIssue`, `AdoptIssue`), a milestone writer and a sprint writer refuse an item of another type with `NOT_FOUND` and write no commit; a message with no type is an issue; the merge of a pull request whose `closes` names a sprint or a milestone does not change it | `TestPMWriters_refuseAnotherType`, `TestMergeOperations/MergePR_closesASprint` |
| A reference field of a writer names an item of its type: `milestone` a milestone, `sprint` a sprint, `parent`, `root`, `blocks`, `blocked-by`, `related` and the `closes` of a pull request an issue, and `depends-on` a pull request. A bare hash, a relative reference or a reference with the URL of the workspace that names no such item is refused with `NOT_FOUND` and a message that names the field and the type, and nothing is written. A reference with the URL of another repository is written as given, with no lookup, except a `parent` with no `root`, which is looked up in each repository and refused with `INVALID_PARENT` when it names no issue. In an edit, a reference that names the commit of a value that the item stores in that field, each read by `resolve.RefKey`, keeps the stored text with no lookup, so the TUI forms and the accept of a proposal can give the stored references again | `TestPMWriters_refuseReferenceOfAnotherType`, `TestPRWriters_refuseReferenceOfAnotherType`, `TestCLI_referenceOfAnotherType`, `TestEditIssue_carriesAStoredReferenceOfAnotherType`, `TestEditPR_carriesAStoredReferenceOfAnotherType`, `TestAccept_carriesAStoredLinkToARetractedIssue` |
| An edit of an issue that gives a root, with or without a parent, checks each new parent and root of the workspace as an edit that gives only the parent does: the issue is not its own parent or root, and the readers find no cycle through the parent, else the root; a refusal is `INVALID_PARENT` with no commit. A parent or a root that the issue stores is carried with no check | `TestEditIssue_cycleWithAGivenRoot`, `TestEditIssue_cycleWithARootAlone` |
| The issue list of the workspace and its registered forks does not list a fork row of a hash that the workspace has a live row of, whatever the state filter and the other filters of the query; a stale or retracted row of the workspace does not count. An adopted original and a second fork row of one hash are not listed, and the list loads again with a larger limit while fewer issues passed, so the limit counts the listed issues. A sort by the time puts the rows of one timestamp in the order of their hashes, the higher hash first, or last for an ascending sort; the order of the rows with one key of each other sort does not change; the count equals the list, and the TUI pages over the fork rows and over the issues of one timestamp | `TestGetWorkspaceIssues_limitAfterTheForkFilter`, `TestGetWorkspaceIssues_workspaceRowAtEachLimit`, `TestGetWorkspaceIssues_workspaceRowWinsOverTheState`, `TestGetWorkspaceIssues_staleOrRetractedWorkspaceRow`, `TestGetWorkspaceIssues_limitAfterTheDropsOfTheQuery`, `TestPMLists_tieOrder`, `TestIssuesPaging_overForkRows`, `TestGetIssuesWithForks_CollapsesAdopted`, `TestGetIssuesWithForks_pagesOfOneTimestamp`, `TestIssuesPaging_oneTimestamp` |
| The sprint list is by the start date, the latest first, then the higher hash, and a sprint with no start date is last; the next page of the TUI starts after the start date and the hash of the last row (`pm.SprintCursor`), so each sprint is on one page; the Sprints list of the site app has the same order (`compareSprintStart` in `gs-render.js`) | `TestGetSprints_pagesByTheStartDate`, `TestSprintsPaging_oneStartDate`, `unit_render_cards.js` |
| An issue of a registered fork gives a `fork-issue` notification only when the workspace has no live row of its hash, the condition of the issue list; a stale or retracted row of the workspace does not count, and an adopted original still gives one | `TestForkIssueNotifications_workspaceRowWins`, `TestForkIssueNotifications_staleOrRetractedWorkspaceRow` |
| The words `today`, `overdue`, `week` and `<N>d` of a `due:` filter of a pm query take the UTC date of the workspace value, not the local date | `TestParseQuery_dueUsesTheDateOfTheWorkspace` |
| A `<scope>:<value>` term of a pm filter matches a complete label of the item, with no case for the ASCII letters, so `priority:high` does not find `priority/highest` or `xpriority/high`; `due:overdue` finds an open item only, as `resolve.Overdue`; a term with a leading `-` finds each item that the term does not find, also an item with no value in the field, such as an open item with no due date for `-due:overdue`; the count of a pm query takes the conditions of its list, so it equals the length of the list for each term | `TestPMFilter_labelTermIsTheWholeLabel`, `TestPMFilter_overdueIsOpen`, `TestPMFilter_negatedTermIsTheRest`, `TestGetPMItemsCount_equalsTheList` |
| The `Parent:` line of `pm issue show` and `show`, and a link row of the TUI issue detail, give the subject of `pm.PMItemToIssue` and the short reference, also for a message whose clean content starts with a line `GitMsg: ` | `TestPMSubject_clientEqualsTheLibrary` |
| The pm analytics give the average age of the open issues at the time of the workspace value, and the name of a milestone is the subject of its message | `TestPMAnalytics_ageAndMilestoneName` |
| The priority sort reads each complete label of an item, with no case for the ASCII letters: `priority/critical`, `high`, `medium` and `low` are the ranks 1 to 4, an item has the lowest rank of its labels, and each other label and no label are rank 5, so `priority/highest` and `xpriority/high` are rank 5 | `TestPrioritySort_wholeLabel` |
| An issue, a milestone and a sprint of the workspace have the mark `IsUnpushed` when their commit is on `gitmsg/pm` and no branch of the push remote has it (`gitmsg.UnpushedItems`): each reader and each writer of `pm` sets it, an edit of the import sets none, an item of another repository has none, and one call reads git one time at most; the `--json` of each list and each `show` prints it, and the TUI shows it | `TestUnpushed_eachReaderAndWriter`, `TestUnpushed_importWriteReadsNoSet`, `TestUnpushed_otherRepositoryReadsNoSet`, `TestUnpushedItems_commitsThatOriginDoesNotHave`, `TestCLI_unpushedMarkInJSON`, `TestLibrary_unpushedMarkByTheLibrary` |
| A milestone and a sprint give the first line of their message as `Subject` and the rest as `Body`, as each other item does; the `--json` of a milestone and of a sprint has the key `Subject` | `TestMilestoneJSON_keys`, `TestSprintJSON_keys` |
| The labels of an issue are the texts of its `labels` field in the order of the message, each as `scope/value` or a text with no scope, in the value, in the options of a writer and in the `--json`; `pm.LabelScope` gives the scope and the value of one label, split at its first slash when the slash is not its first character, and no type holds a label as two parts | `TestGetIssue_labelsAreTexts`, `TestLabelScope_firstSlash`, `TestLibrary_labelIsAText` |

Known limits: a retraction compares the identity of the item with that of the workspace, so a repository with no origin, which has the identity `local:<git root>` for each work tree, cannot retract from a linked worktree an item that its main tree wrote, and after a change of the origin URL an own item that a reference with the old identity names is refused with the text of another author until the next sync stores it under the new identity. No writer changes the `root` of the descendants of an issue that gets a new `parent`, so a descendant keeps its old `root` and a `root:` filter finds it under that root; the readers group by `parent`, so the tree stays correct. A sprint whose start date is not `YYYY-MM-DD`, which no GitSocial writer stores, gives the cursor of a sprint with no start date when it is the last row of a TUI page, so the next page shows only the sprints with no start date. The `-l` flag of `pm issue list` matches a part of the label text, where a label term of `-f` matches the complete label, so `-l kind/bug` also finds `kind/bugfix`. The site shows no issue of a registered fork, which `pm issue list` and the TUI list show, because the [fork area](STATIC-SITE.md#fork-pull-requests) of a bucket holds pull requests only. The issue list of the app has one order, the newest first, and no sort by priority, by due date or by update time, which `pm issue list --sort` has. The analytics of the app show no average age of the open issues, which the analytics of the TUI show.

`resolve.IsCanceled` is the rule of the canceled state. `protocol.TypeGlyph` and the SQL of the pm notifications and of the state filters state the prefix `cancel` again, because `protocol` is below `resolve` and SQL calls no Go.
