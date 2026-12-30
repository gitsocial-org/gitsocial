# Style Guide

All text in this repository uses one register, the register of `README.md` and `specs/`: short sentences that say what, not why.

[Where things go](#where-things-go) · [Prose rules](#prose-rules) · [Help text](#help-text) · [Errors](#errors) · [Documentation](#documentation) · [Comments](#comments) · [Commits](#commits) · [Tests](#tests) · [Checks](#checks)

## Where things go

| Kind of text | Home | Not here |
|---|---|---|
| What a command does | `Short`, `Long`, flag help | design reasons, history |
| How to do a task | a guide doc (`SOCIAL.md`, `PM.md`, `REVIEW.md`) | mechanism, rationale |
| Exact values: keys, layouts, env vars, artifacts | a reference table | prose |
| Why something is the way it is | the commit body of the change; a constraint the next editor must respect gets one line at the point of constraint | longer comments, help text, subjects, a separate decisions file |
| What changed and when | the commit body | code comments, changelogs in code |
| A rule an implementation must follow | `specs/` | documentation |

## Prose rules

Apply to help, errors, TUI hints, site strings, log lines, guides, comments and commit messages.

- Follow [ASD-STE100](https://www.asd-ste100.org/) where this guide does not say otherwise. Take technical words from `specs/`, RFC 2119, git and established software terms (idempotent, cache, rebase), and use each word with one meaning.
- One idea per sentence. Aim for 25 words or fewer; a longer sentence is fine when it holds one idea, such as a list of steps or a condition and its result. A semicolon can join two short, closely related clauses.
- Do not start sentence after sentence with the same subject. Join the sentences, or use a list.
- Avoid ambiguous connectors: "once" for "after", "since" or "as" for "because", "while" for "although", "via", "e.g.", "i.e.", "etc.". "so" is fine for a result.
- Imperative for instructions, present tense for behavior.
- No em-dashes. Use a comma, a colon, or a new sentence.
- Parentheses hold a literal or a short aside, never a second sentence.
- No intensifiers or narration: exactly, deliberately, silently, loudly, forever, by construction, honest, genuinely, precisely, the whole.
- "never" and "always" only in a rule, not in a description.
- Name a file, function or flag when the reader has to go there. Otherwise say it in words.
- Say where a thing is with "is on" (a branch), "is at" (a ref or path) or "is in" (a file or config), not "lives".
- Counts and sizes go in tables; defaults go in flag help; prose carries neither.
- No "we", no "note that", no rhetorical questions.

## Help text

| Field | Rule | Limit |
|---|---|---|
| `Short` | verb first, no period, no parenthetical | 50 characters |
| flag help | what the flag does; cobra prints the default | 60 characters, no parenthetical |
| `Long` | one paragraph of what, then the reference the terminal needs (values, inline syntax, scopes, what a command publishes, key tables), then examples; rationale goes to the commit body and guide sentences to the guide | 12 lines of prose; tables and examples are not counted |
| error | see [Errors](#errors) | one line |
| stderr hint | same as error, prefixed `gitsocial:` | one line |

Examples, before and after.

`Short`:

- `List memos (session + personal + project + inherited by default; external hidden)`
- `List memos across tiers`

Flag help:

- `Also fetch registered forks, followed repos and identity bindings (local viewing state; nothing mirror publishes depends on it)`
- `Also fetch forks, followed repos and identity bindings`

Hint (the original has an em-dash where `[em-dash]` stands):

- `gitsocial: multiple s3 remotes; pushing to "backup" [em-dash] set git config gitsocial.pushRemote <name> to choose`
- `gitsocial: several s3 remotes, pushing to "backup". Choose one with: gitsocial remote default <name>`

`Long` for `push`, 73 lines before the sweep, 29 after it, and 40 once the published list came back:

```
Send local GitMsg data to one or more remotes. A push to an s3 remote
with site.publish then rebuilds the browser static site.

Remotes resolve in order: the arguments, git config gitsocial.pushRemote,
then origin, or the first s3 remote when origin is not one. Diverged
gitmsg/* branches merge automatically; diverged code branches fail with a
hint. See documentation/S3.md for remotes and thin fork buckets.

Each push:
  branch commits  posts, comments, reposts, quotes
  state refs      lists and configs under refs/gitmsg/
  tags            every local tag
  code branches   the default branch when it is ahead, and open PR heads
  the site        rebuilt on an s3 remote with site.publish

Examples:
  gitsocial push                 # resolved remotes, data and site
  gitsocial push r2 backup       # named remotes, in order
  gitsocial push --dry-run       # print the plan, send nothing
  gitsocial push --no-code       # data and site, no code branches
  gitsocial push --site-only     # rebuild the site, send no refs
  gitsocial push --all-branches  # every local branch
  gitsocial push --full          # detach a thin fork bucket
```

The current text's explanations (the remote heuristic, the thin-fork escape hatch, why gitmsg branches merge cleanly) become guide steps and reference rows in `S3.md`; the rest goes.

## Errors

An error is one sentence, lowercase, no period: the thing that failed, then the next action when the reader has one. The same rule holds for `fmt.Errorf`, `errors.New`, `result.Err` and the CLI's `PrintError`. A wrap adds one context phrase before the colon and nothing else.

- Name the object, not the verb: `read config: %w`, not `failed to read config: %w`.
- The next action is something the reader can type, after a colon. What was refused and why goes to the commit body.
- No parenthesis, semicolon, question mark, newline or em-dash. A second clause is the next action, or it goes.
- Under 100 characters before the verbs expand.
- Change the words, not the chain: a sentinel stays, `%w` stays.

Examples, before and after (`[em-dash]` stands for the original's em-dash):

- `no S3 credentials for %s [em-dash] store them with:\n  gitsocial config credentials set %s`
- `no S3 credentials for %s: run gitsocial config credentials set %s`
- `%s exists but is not a git repository [em-dash] refusing to touch it; pick another --dir or remove it`
- `%s is not a git repository: choose another --dir`
- `invalid --state %q (valid: open, closed, merged, all)`
- `invalid --state %q: use open, closed, merged or all`
- `branch %q not found in refs/remotes/origin (run \`git fetch\`?)`
- `branch %q is not in refs/remotes/origin: run git fetch`
- `failed to init bare repo: %w`
- `init bare repo: %w`

## Documentation

Two kinds of doc. A file is a guide, a reference, or a guide that ends with a Reference section of tables.

| Kind | Purpose | Shape | Examples |
|---|---|---|---|
| Guide | do a task | steps and commands in the order a user meets them | `SOCIAL.md`, `PM.md`, `STATIC-SITE.md` |
| Reference | look a value up | tables: keys, flags, layouts, env vars, artifacts | `SETTINGS.md`, the Reference section of `STATIC-SITE.md` |

Rules:

- A guide sentence tells the reader what to type or what they will see. A sentence that starts with "because", "so that" or "the reason" belongs in the commit body, or goes.
- A reference row is one line. If it needs a paragraph, it is two rows or a guide sentence.
- Specs keep the RFC register and never reference this implementation.
- Docs use the RFC 2119 words in lowercase, with the RFC meaning: must, must not, should, may.
- Every doc opens with one sentence about its subject: what the subject is or what it does, with the subject as the first words. The site uses this sentence as the page's description. One line of section links follows it, `[Sources](#sources) · [Commands](#commands)`. The first section starts right after, with no other text before it.
- Write about the subject, not about the doc. Not "this doc", "this section" or "below": the headings and the section links show the structure.
- A term the doc coins is defined where it first appears.
- Link, do not repeat. One explanation is in one place.

Example, the `commits/` bullet in `STATIC-SITE.md`, 300 words before the rewrite, becomes two things. The reasoning (why commits get no page of their own) stays in the commit that introduced the layer.

- Guide: "`commits/` lists the default branch's commits, 100 per page. Commits have no page of their own; each row links to the app's commit view."
- Reference: `| commits/<n>.html | sealed commits list page | no-cache |`

## Comments

| Place | Rule |
|---|---|
| file header | one line: `// file.go - what this file holds` |
| function | one line above each function saying what it does |
| inline | one line, only where the next lines are not obvious from the code |
| package doc | under 10 lines, only for a package with a non-trivial contract |
| struct field | trailing, one line, only for a unit or a sentinel |

Not in comments: why a design was chosen, what was tried, version history, threat models, invariants restated from another file, the same reasoning twice. When such a block comes out it becomes one of four things:

- a constraint the next editor must respect: one line at the point of constraint;
- how a mechanism works: a reference row in the owning doc;
- why this over the alternatives: the commit body;
- nothing: git history keeps the deleted text.

Examples:

- `site_pages.go`, 94 lines of version history above a constant, became a two-line comment saying when to bump it.
- `gs-core.js`, 12 lines above `fetchHTTP` on why 429 and 5xx retry, becomes `// fetchHTTP retries 429, 5xx and header timeouts with jittered backoff; transport errors fail at once.`
- `index.html`, a 17-line comment on each CSP directive, becomes no comment. The directive list is the documentation; the reasoning is in the commit that set the policy.

The same rules apply to Go, JS, CSS, HTML, shell and tests.

## Commits

- Subject: `Area: what changed`, under 72 characters, one change.
- Body: why, in two to six lines. Name the user-visible effect if there is one.
- A subject with "and" or a semicolon is two commits.
- The body has up to three parts, in this order: the behavior before the commit, the cause, the behavior after it.
- The behavior before is in the past tense, and its first sentence starts with "Before".
- The behavior after is in the present tense, and its first sentence starts with "Now".
- A fact that the commit does not change, such as how git or a linker works, is in the present tense, names its owner and is between the two.
- A commit with no behavior before it, such as a new command, has no "Before" and no "Now".

Example. Before, one commit with no body:

`S3 backend: bucket writes go out in parallel and retry transient faults, a first push publishes the whole site, and push maintenance reports progress`

After, three commits: `S3: upload bucket writes in parallel with retry`, with a body naming the concurrency default and the retried status codes; `S3: publish the whole site on a first push`; `Push: report maintenance progress`.

Example. A body with the tense of its verbs as the only signal:

> The Go linker signs an arm64 build ad hoc with the identifier a.out and does not sign an amd64 build, so rcodesign kept a.out for one and made gitsocial from the file name for the other. The sign call of the bare binary now sets org.gitsocial.cli.

The same body with the two marks and the fact between them:

> Before, the arm64 binary had the signing identifier a.out and the amd64 one had gitsocial. The Go linker signs an arm64 build ad hoc as a.out and does not sign an amd64 build, and rcodesign keeps the identifier that it finds. Now the sign call of the bare binary sets org.gitsocial.cli.

## Tests

- Names say the behavior: `TestPush_thinBucketRefusesSite`, not `TestThin3`.
- Assert on behavior and output, not on source text. A regex over a CSS or JS file tests the file, not the site.
- One shared fixture per shape. A test does not build a repo it does not need.
- A test that needs explaining gets one doc line, nothing more.

## Checks

`scripts/prose-check.sh` is stage 0 of `scripts/check.sh`. It counts the rules in the table and fails when a count rises above `scripts/prose-baseline.txt`. After a count falls, `--update` accepts the new baseline; `--list <rule>` prints the lines that a rule counts. A commit subject in the pushed range over the [Commits](#commits) limit fails with no baseline.

| Rule | Counts |
|---|---|
| `emdash` | em-dashes in any tracked file |
| `comment-block-go`, `comment-block-js`, `comment-block-css`, `comment-block-html` | comment blocks over 3 lines, outside package docs |
| `comment-heavy` | a commit in the pushed range, authored 2026-09-16 or later, whose net new comment lines, added minus removed, outnumber its added code lines; both counts read only its code files |
| `confidence` | a line carrying one of the intensifiers the prose rules ban, in any tracked file but this one |
| `func-comment` | a function in non-test Go with no comment line above it |
| `short-long` | a cobra `Short` over 50 characters |
| `flag-help` | flag help over 60 characters, or containing a parenthesis |
| `error-shape` | an error literal in non-test Go with a parenthesis, semicolon, question mark, newline, em-dash, a second sentence, "failed to", a capital first letter, or over 100 characters |

`specs/`, `testdata/`, golden files and the vendored web assets under `library/core/site/assets/` are out of scope for every rule. A commit that touches only documentation, testdata or golden files is out of scope for `comment-heavy`.
