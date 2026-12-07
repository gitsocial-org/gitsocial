# Project Management Extension

Issues, milestones and sprints are commits on the `gitmsg/pm` branch ([GITPM.md](../specs/GITPM.md)). A state change is an edit of the original commit, and comments are on the social branch.

[Initialize](#initialize) · [Issues](#issues) · [Milestones and sprints](#milestones-and-sprints) · [Labels](#labels) · [Forks](#forks) · [Board](#board) · [Reference](#reference)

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
- `-s` of `issue list` and `milestone list` takes `open`, `closed`, `canceled` or `all`, and of `sprint list` `planned`, `active`, `completed`, `canceled` or `all`. `--state` of an edit takes the same states with no `all`. Another value, and another `--sort` field or order, is exit code 2, and an edit then writes nothing. A `--sort` with no field, such as `:asc`, sorts by `created`, and one with no order sorts in the order `desc`.
- `pm issue list -s all` and the `F` key of the TUI issue list show the issues in each state, a canceled issue included.
- An issue with no `type` field is an issue. A filter by the state `canceled`, as in `pm milestone list -s canceled` or `-f state:canceled`, and a search in that state match both spellings of the state.
- An issue closes when a pull request whose `--closes` names it is merged.

## Milestones and sprints

```
gitsocial pm milestone create "v1.0" --due 2026-06-30
gitsocial pm milestone list | show <ref> | edit <ref> | close <ref> | reopen <ref> | cancel <ref> | delete <ref>
gitsocial pm sprint create "Sprint 14" --start 2026-05-01 --end 2026-05-14
gitsocial pm sprint list | show <ref> | edit <ref> | start <ref> | complete <ref> | cancel <ref> | delete <ref>
```

`delete` retracts. Only an item of this repository can be retracted: for a milestone or a sprint of another repository, a registered fork included, `delete` fails with `cannot retract: only the author can retract their milestone` (or `sprint`), exit code 1, and writes nothing, and the detail view of the TUI does not offer `X`. An item of this repository by another author is retracted. An issue joins a milestone or sprint with `-m` or `-s` on create or edit. A milestone or sprint lists the member issues of its own repository in each state, and its progress counts the members in state `closed` against all members, so a canceled member counts in the total only.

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

Issues opened on a registered fork appear in `pm issue list` and create notifications. The copy of an issue of this repository on a fork is not listed, also when this repository closed the issue. `pm issue adopt` adopts one into this repository with no change; an edit, a close or an assignment adopts it the same way. The adopted issue has an `adopts` field, and later changes edit it. An edit from a different repository is a proposal until the owner accepts it. A retraction is not a proposal: the detail view does not offer `X` on an issue of another repository, an adopted fork original included.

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
