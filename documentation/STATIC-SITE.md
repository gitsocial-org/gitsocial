# Static Site

The static site is a website of the repository that `gitsocial mirror` and `gitsocial push` build in a bucket, as static files that the browser reads directly: timeline, issues and boards, pull requests, releases, code, search, analytics.

[Mirror](#mirror) · [Publish](#publish) · [Customization](#customization) · [HTML pages](#html-pages) · [Fork pull requests](#fork-pull-requests) · [Design](#design) · [Testing](#testing) · [Reference](#reference)

## Mirror

For a project on a forge, one command clones the project, imports its issues, pull requests, releases and discussions, pushes data and code, and builds the site:

```bash
gitsocial mirror https://github.com/owner/repo s3://<endpoint>/<bucket>/<prefix> --url https://your-domain/
gitsocial mirror                       # later, from the workspace: refresh
```

- `--url` is the site's public URL and enables the [HTML pages](#html-pages).
- The remaining flags, the refresh behavior and the provider checklist are in [CLI.md](CLI.md#gitsocial-mirror).

## Publish

```bash
gitsocial remote add s3://<endpoint>/<bucket>/<prefix>   # once, see S3.md
gitsocial config site set publish true
gitsocial push
```

- `publish` is off by default. It is in the pushed config ref, so a plain `git push` that carries that ref also rebuilds the site.
- Each site pass reads each site key from the config ref that the bucket holds, with the [override](#per-remote-overrides) of the remote over it, so a site key that is not pushed has no effect on the site.
- A `gitsocial push` runs the site pass one time, in its site step after the last git push: it gives `-c gitsocial.pushSite=false` to each git push, so the helper runs no site hook and opens no cache. A plain `git push` runs the pass in the hook of the helper.
- `--no-site` skips the site for one push: the site step and the site hook of the helper. `git config gitsocial.pushSite false` opts a machine out, also for a plain `git push`. `push --site-only` still publishes with this key, because it sends no refs and is a site step that the user asks for. Neither turns the site on. The refs, `refs.json`, `info/refs` and the packs still follow the push, and the next push with the site publishes what the site does not have.
- `gitsocial push --site-only [remote...]` rebuilds the site from the refs the bucket holds and sends none, so a changed site config needs a `gitsocial push` first. It fails when the remote is not s3, and when `publish` is off in the config that the bucket holds, with an error that names `gitsocial push`. After `config site set publish true` that is not pushed, `--site-only` refuses; after `config site set publish false` that is not pushed, it still publishes. `forkPullRequests` and the other keys follow the same rule. When the core config ref of the workspace is not the one of the bucket, `--site-only` prints `the site config of the workspace is not in the bucket: run gitsocial push` on stderr, with no line for `--json`, and runs the pass with the config of the bucket.
- The site needs public reads on the bucket or the domain in front of it. A private bucket still works as a remote, without a site.
- A rebuild from a newer binary re-uploads the shell, the app's own files.
- A [thin fork bucket](S3.md#thin-fork-buckets) gets no site. `gitsocial push --full` detaches it and the site returns.

## Customization

```bash
gitsocial config site set <key> <value>    # or in the TUI under Configuration, Site
gitsocial config site list
```

Values are in the `site` object of the core config ref and reach the bucket as `.gitsocial/site/site-config.json` on the next push. `config site set` stores a value as the push uses it, or refuses it, and changes no other key. An empty value removes its key, and the site object goes when no key is left. `config site list` shows the values of the workspace, so before the next push it can show a value that the site does not have yet. A stored value that fails validation, such as a hand edit, uses its default and is not in `config site list`; set it again. The last four keys belong to the [HTML pages](#html-pages).

| Key | Example | Validation |
|---|---|---|
| `title` | `"My Project"` | plain string, trimmed, up to 200 bytes, cut between two characters |
| `description` | `"One sentence for search results"` | plain string, trimmed, up to 300 bytes, cut between two characters |
| `accent`, `accentDark` | `"#0a7"` | `#rgb` or `#rrggbb` |
| `favicon` | `favicon.png` | shown beside the sidebar title: a key relative to the site root (upload with `gitsocial remote put`) or an absolute `https://` URL, up to 500 bytes |
| `image` | `og-card.png` | `og:image` for every page: a key relative to the site root (upload with `gitsocial remote put`) or an absolute `https://` URL, up to 500 bytes |
| `forkPullRequests` | `true` | `true` or `false`, default false; see [Fork pull requests](#fork-pull-requests) |
| `objectStore` | `false` | `true` or `false`, default true; the app keeps the git objects it read in the browser's Cache API |
| `url` | `https://example.com/` | absolute `https://` base (`http://` for localhost only), no query or fragment, up to 500 bytes |
| `publish`, `pages` | `true` | `true` or `false`, both default false |
| `filesInclude`, `filesExclude` | `"internal/**"` | comma-separated repo-relative globs; `**` spans segments; a leading `/` or a `..` segment is dropped |

### Per-remote overrides

Only `url`, `publish` and `pages` can differ per remote; the other keys are the same for all remotes of the repository. An override is in the local git config as `remote.<name>.gitsocial-site-<key>`, rebuilds the full site of that remote on the next push, and applies to pushes by remote name, not by URL.

```bash
gitsocial config site set publish false --remote backup
gitsocial config site list --remote backup     # the values that a push to backup publishes
```

## HTML pages

HTML pages are crawlable pages that a browser shows without JavaScript; with JavaScript on, a page starts the app in the same browser tab.

```bash
gitsocial config site set pages true
gitsocial config site set url "https://example.com/"   # absolute base for canonicals, OG tags and the sitemap
```

Effective when `publish`, `pages` and a valid `url` are all set. Every push then maintains:

- One page per top-level item, with its thread inlined up to a limit.
- A list page per type, paged oldest-first with `older →` and `← newer` links. A full page holds a complete page of rows, and later pushes do not rewrite it; the newest rows are on the head page, `index.html`. Milestones and sprints are in `issues`.
- The commits list of the default branch, one row per commit with no diffs, its body as the excerpt the code index carries. A row is citable as `commits/<n>.html#c-<sha12>`.
- A file page for each prose document on the default branch, at `f/<path>.html`, and their list at `f/index.html`. [File pages](#file-pages) has the selection and the key rule; `filesInclude` and `filesExclude` change the selection.
- The front page: one section with the branch, the latest commit and the root files, each with the type icon of the app, two of them shown and the rest behind a chevron, then the README. A root file with a page links its page.
- `sitemap.xml` with every indexable page, and Atom feeds: `feed.xml` and one per type directory, memos and commits excluded; each push reads the bodies of a feed's entries before it writes the feed.

What a page shows:

- Item bodies render as escaped plain text, with each typed ref (`#commit:`, `#branch:`, `#tag:`, `#file:`, `#list:`) and each bare URL linked; a mention stays text. Only the README and file pages, the bucket owner's own content, render as markdown, with raw HTML rebuilt against an allowlist.
- An item page heads with its title alone, leads its meta line with the avatar, level with the top of the meta line when the chip row follows it, puts the type glyph after the author and ends the line with the state pill, open included, and shows the chip row of a card under the line, the version of a release at its front. It lists the header fields that no chip carries, the rows of the app's trailer list, between the chip row and the body, so the reader has every fact of the item before its first paragraph. A body-only item has no head.
- A thread reply puts its chip row before its text, which takes the clamp; a feedback reply carries its verdict, a suggestion mark and its anchor as chips, and a nested reply sits on the rail of the one it answers. A reply follows the reply it answers, siblings are oldest first, then by hash, and a retracted reply shows as a tombstone line with its replies under it. The page of a reply, quote or repost shows the quote box of its card under its body, read from the GitMsg-Ref its message carries.
- A repository-relative image in the README shows as its alt text.
- A relative link in a file page or the README to a published document links its page, a section as `#md-<slug>`; any other relative link opens its file route in the app. A new or removed document writes every file page again, and the README links the documents of the same push.
- A pull request page carries a Files changed section: each changed file with its status letter, path and line counts, then the unified hunks up to a cap. Past the cap, a notice links the app for the rest. A generated file, such as a lockfile or a file under `vendor/`, shows closed with a `generated` label on the page and in the app; a click opens it, and the page leaves its hunks to the app. A range that does not resolve in the object database of the pusher shows a one-line notice in its place.
- The pages of retracted items, very short file pages and list pages with no entry carry `noindex,follow`.
- Every `<title>` is unique, and every description is prose with the markdown stripped.

What a page leaves to the app:

- An item page has no members, sub-issues or Reviews section. These change with each new issue or review, and a full list page is not written again, so the app adds them.
- A list entry has no quote box, because the items index carries no quoted text.
- A full list page keeps the counts of the push that wrote it. A new repost or quote writes the list and the page of the item it names again; no other new count does.
- A commit row that the code index holds from before the excerpt field has no excerpt until the code index is built again.

On a large repository, several pushes can be necessary to write every page; `GITSOCIAL_SITE_PAGES_BUDGET` limits the item pages that one push writes ([S3.md](S3.md#environment-variables)). Setting `pages false` or removing `url` deletes the pages on the next push.

### File pages

The selection reads the tree of the default branch. A file is published when it passes each row, in this order.

| Rule | Value |
|---|---|
| Excluded first | a path with a space or one of `@ : # ? % \ " < >`, a submodule, a symlink, the root README, and a path that a `filesExclude` glob matches |
| Skipped directories | a directory whose name starts with `.`, and `node_modules`, `vendor`, `testdata`, `third_party`, `fixtures`, `golden`, `corpus`, `snapshots`, `__snapshots__`, at any depth, case-insensitive |
| Markdown | `.md`, `.markdown`, `.mdown`, `.mdx`, case-insensitive; rendered as markdown, front matter stripped, MDX import, export and component blocks dropped |
| Convention names | an extensionless file named, in any case, `AUTHORS`, `CHANGELOG`, `CHANGES`, `CONTRIBUTING`, `CONTRIBUTORS`, `COPYING`, `INSTALL`, `MAINTAINERS`, `NOTICE`, `README`, `SECURITY`, `TODO`, or a name that starts with `LICEN`; shown as preformatted text |
| Included by glob | any other file that a `filesInclude` glob matches; shown as preformatted text |
| Key | the extension swapped for `.html`, else `.html` appended: `docs/A.md` is `f/docs/A.html`, `LICENSE` is `f/LICENSE.html`; when two files map to one key, or to `f/index.html`, the later one by path takes `f/<path>.html`, and a third is skipped |
| Size | the first 256 KiB of the source, cut at a line, with a truncation notice |
| Sitemap | a page under 100 words carries `noindex,follow` and is not in the sitemap |
| Rewrite | a page is written again when its blob or key changes, when the default branch changes, and when a document is added or removed |

A source file is not published by default. To publish one, add its glob to `filesInclude`, for example `cmd/**/*.go`; each matching file then gets a page under `f/` with its source as text, and the file route of the app shows that page's URL.

## Fork pull requests

```bash
gitsocial config site set forkPullRequests true
```

With `publish` and `forkPullRequests` set, each push writes the open pull requests of [registered forks](REVIEW.md#forks) whose base is this repository under `.gitsocial/forks/`: one pack per head that `gitsocial fetch` brought, and a manifest. The app lists each one with a fork chip and the fork URL, and reads its pack when a reader opens it. A relative `head` of such a pull request is a branch of the fork, and its `base` is a branch of this repository, on the chips and the tip links. A head not fetched yet, or one whose pack is over 32 MB, shows the pull request with a notice in place of the diff. Setting the key to `false` deletes the area on the next push. A `lock` key in the area, put with `gitsocial remote put .gitsocial/forks/lock <file>`, freezes it: the push writes and deletes nothing there and prints one note.

Each review commit of a fork pull request carries `check`, the record of the signature that the cache of the pusher checked, by the rules of `verified.json` for the facts of the fork repository and against the entry of the same full hash in the manifest before, of any pack version. A denial gives no check and deletes a check of the domain source, a commit with no fact keeps its check until it is 90 days old, and a commit whose first 12 characters name two objects of the fork repository gets none. A source of the facts that fails gives one note, `signature records:` and the cause, and each check before stays. The code commits of a fork head get no check.

## Design

The site is the app shell, the pre-rendered pages and the two stylesheets. Five rules hold across all three.

1. Every page shows its content without JavaScript; the app adds to what the reader sees and never replaces it.
2. The page layer and the app render a component from the same class names and the same tokens. Two markups for one component is a defect.
3. Three faces, by role: sans to scan, the base of every page, its lists, cards and controls, and the author of a meta line; serif to read, the title and the text of an item on its own page and a document; small mono for the frame and the data, the page and view titles, the sidebar, the meta lines, the chips, the fields and the code. Two weights, regular and bold. Nothing is decorative.
   - The serif has its own sizes for prose and headings, and a smaller set on a narrow screen. A heading has more space above it than below it.
   - The text of a card is one size, and it has more line height than a control, a chip or a meta line.
   - Prose stops at the measure, `--measure`, in the fixed and the full-width layout. Code, tables, centered text and a paragraph with an image take the column.
   - The gaps in prose are in `em`, so they follow the size of the text.
   - The buttons of a code block show on hover, and on a touch screen they are in a row above the block; a card has none on a touch screen.
4. Every rule holds on any repository: no README, no issues, a tree of thousands of files, an `.mdx` documentation site.
5. A missing asset or a failed fetch shows a one-line notice at the position of the content, never a blank or an endless spinner.

A card has the shape of a post in a feed, on both renderers:

1. The avatar, in a mark column at the left, level with the author line: the initials of the author in a circle. The hue of the circle comes from the email of the author, so each card of one author has the same hue. A picture that the bucket holds under the avatar key of the email of the author fills the circle, and the initials are its alt text; `gitsocial import avatars` copies the pictures ([CLI.md](CLI.md#import)). A branch, list or feedback card has no avatar; a tag card has the avatar of its tagger.
2. The type glyph, in the text color, under the avatar in the same column and level with the first line of the title, or at the top of the column when the card has no avatar. The shape of the glyph shows the state of an issue, a milestone or a sprint. A commit has no glyph: a card with a face and no mark is a commit, and the card of a commit with no GitMsg header on `gitmsg/social`, which is a post in the data, has no glyph also. A board tile has no glyph and no mark column. An item with no glyph keeps the column, empty.
3. The author line: the author, the time, the hash and the markers, such as edited. A state other than open or planned, such as closed or merged, or a marker, such as draft, prerelease or retracted, is the last word of the line, and it replaces the edited marker. An action and a repost put the verb after the author: "Ada closed", "Ada reposted". The precise time in the `title` of the time is in the zone of the reader in the app and in UTC on a page.
4. One row of chips: the chips that name the item (the version of a release, the sub-issue count of an issue); then the counts, each only when it is not zero (comments, reposts, quotes and the latest verdict of each reviewer, on every card and every static entry, the assets of a release), and on a milestone or sprint the issue count, after the dates of a sprint; then the references (the original a reply, repost or quote names, the comment it replies to, the pull request of a feedback, the branch pair, the head and base tips, stacked, milestone, sprint, parent, closes, refs, blocks, blocked-by, related); then the due date and the expired mark of a memo; then the facets (priority, assignees, reviewers, labels); then the provenance (origin, bot, the fork mark). Each chip has one kind of six, state, count, reference, facet, date or provenance, and the kind gives its class; one glyph at its start marks the kind or the target, and a label, a priority or a date has none. A reference takes the glyph of the type of its target, so the original of a comment on a sprint shows ◷, and a reference to a target of unknown type takes the glyph of its branch, the issue glyph for `gitmsg/pm`. A reference names the subject of its target, else its short hash; a card shows three chips per relation and a "+n" chip that opens the page, and a past due date on an open item and the expired mark of a memo take the closed tint. A card with no chip has no row. The card of an action has the row of the card of its item, with the fields of the edit and the counts of the item; the card of a review has the row of its pull request. The detail page and the item page show every chip of the same row under the meta line, and a field with a chip has no definition row: the rows are the merge base, the merge head, the commit of a feedback or release, and the fields no chip names. A feedback detail puts its verdict and anchor in the chip row, as its card does, and the edited marker and the thread carry the edits and root fields.
5. The title of a titled item, alone on its line. A comment, quote or repost has no title.
6. The excerpt, the body under a clamp of five lines, on every list, a search result included, or the text of a comment, quote or repost; until the body loads, a card shows the excerpt of its index entry, and a release headed by its tag leads its excerpt with its subject; then the quote box of a reply, a quote or a repost, which leads with the avatar, the glyph and the author line of the quoted item. The button `↕` at the right of a heading steps the cards under it through three levels: the excerpt, the full text, and compact cards, which show no excerpt and one line of a text with no title; a quote box keeps its excerpt. Each list, the comments, the replies and the parents of an item, and its reviews have the button; the browser keeps one choice for the lists and one for the sections of an item, and the chevron under a cut text opens and closes that card only; at the full text there is no chevron. Every other body takes the same clamp: a reply, a feedback and a quote box on an item page or a detail, and the text of a static entry. A fork pull request and a search result after the first 25 keep the excerpt of the index entry, because the bucket holds no fork body and search fills 25 bodies at a time. A branch, a tag, a board tile, a member row and a list row have no excerpt.

A board tile is not a card: it is a `.tile`, a box in its lane, with its title and its labels, and a click on it opens the issue.

The quote box has one look on both renderers, `.reply-quote`, in a card, on an item page and in the reply context. A page builds the first two rows, and there the hash is the link; the click on the box and the source line are in the app only:

| Original | Hash in the head | A click opens the original | Source line |
|---|---|---|---|
| in this repository | yes | yes | none |
| in another repository | no | no | "from" and the address |
| a parent that cannot be found | no | no | "in reply to" and the reference |

In a list, the quote box of a reply to another repository has no source line. In the app the text of the box is one block that keeps its line breaks; on a page it is paragraphs. Known limit: a generated page does not name the repository of an original in another repository; the app names it on the item page.

The two stylesheets have design tokens and component classes, and no CSS framework and no utility classes, because two renderers write the markup:

1. One component has one class, one block in `pages-full.css` and one function in each renderer. A base that many components share, such as the buttons, the inputs, the panel surface and the chips, is in the block Controls, before the components.
2. The blocks are in a fixed order, and each starts with a marker such as `/* == Card == */`: Fonts and base, Controls, Shell and sidebar, Prose, Card, Quote box, Item head, Lists and search, Board, Code and diff, Other views. A new rule goes into the block of its component.
3. A variant is a class on the component, such as `.card.feedback`. A selector does not exclude another component with `:not()`; a `:not()` for a state, a child or a part of the same component is correct. The one exception is `.markdown:not(.card *)`, the text of a document and not of a card.
4. A component does not style the inside of another component. It sets a token or a variant class.
5. A value comes from a token. A new token needs a role that no present token has.
6. A media query is in the block of the component that it changes, after the rule that it changes. Known limit: the query for reduced motion is before the ring that shows while a page loads, so that ring still turns.
7. A browser feature that is not in all current browsers needs a fallback that keeps the content readable, as the avatar hues have. The guides of Modern Web Guidance (GoogleChrome/modern-web-guidance) are a reference for such a feature; these rules win over them.

These are the rules for a new or a changed rule. Some older rules do not follow 1, 4 and 5, such as `.heading-row .filter-bar` and the fill of the state chips; a change of such a rule corrects it.

The bell in the sidebar header of the app opens the panel of [browser notifications](NOTIFICATIONS.md#in-the-browser), on the panel surface and tokens of the sidebar; a generated page shows the bell when the app starts on it.

The tokens are declared once, in `pages-core.css`; `site_pages_tokens_test.go` fails on a spacing value off the scale or a token declared elsewhere. `sitetest/parity_fixtures.json` records the markup and wording that the page layer and the app share. A visual change includes its golden and baseline update in the same commit.

## Testing

```bash
scripts/site-test.sh                                              # the full battery
scripts/site-test.sh --unit                                       # the unit suites only; the gate runs them
go test -tags sitetest -timeout 30m ./library/core/site/      # the same from go test; skipped without node
bin/locals3 -root <dir>                                           # serve a pushed site locally, see S3.md
GS_STYLES_UPDATE=1 node library/core/site/sitetest/verify_styles.js   # recapture the style baselines
go test -tags sitetest -run TestSiteShapeGoldens ./library/core/site/ -update   # regenerate the goldens
```

- The harness is `library/core/site/sitetest/`. The gate runs the `unit_*` suites, which need no fixture, no server and no Chrome, in each tier. The `verify_*` suites run at release, and no test in `go test ./...` covers the browser side.
- Every suite but `verify_styles.js` and `verify_place.js` runs under a DOM shim. `verify_place.js` drives a real Chrome through the place in a list on the bucket `place-demo`, at 1280 and 390 px. `verify_styles.js` drives a real Chrome, compares computed styles and structure on the routes of its `ROUTES` table in both themes to `sitetest/styles/`, and checks that the main routes fit a 390 px viewport.
- `shapes.sh` builds six repository-shape fixtures: a non-`main` default branch, an `.mdx` docs site, an empty repository, code only, a 6,000-file tree, binary and LFS objects. `TestSiteShapeGoldens` compares their screenshots at 1280 and 390 px to `sitetest/goldens/`.
- The runner lists each suite: `runner.js` fails before it runs a suite when a `unit_*` or `verify_*` file of `sitetest` is not in its list, so each suite runs in a tier.
- Two source gates hold the forms of a hand reader of a message value: `TestLibrary_siteReadsThroughResolve` for the page, with an empty list, and `unit_one_reader.js` for each `.js`, `.mjs` and `.html` file of `assets/` and its directories other than `gs-resolve.js`. Known limit: the item route of `pageURLForHash` in `gs-upgrade.js` captures the hash by its own regexp, because the page entry runs before `gs-resolve.js` loads; it is the one listed line. Each rule names a form by its tokens: a time parse, a regexp that captures a hash or a branch name, a cut of `#commit:` or `#branch:`, a compare of the `ref` of a section, a read of the `type` of a raw header, a compare of a state with a canceled spelling or its `cancel` prefix, the `Metadata` of a section outside `UnquoteContent`, two git trailer keys joined by `|` in the app; a form that no rule names passes. A regexp for a bare hash, such as a tip or an object name, and the repository part of a reference as written for a link have no rule. The corpus of `core/resolve`, not the gates, holds that the Go reader and its twin in `gs-resolve.js` give equal results.
- `extractHeaderLine` cuts the raw `GitMsg: ` line of a git object for the items index at `protocol.HeaderLineStart`, the start that `protocol.ParseMessage` reads (`TestExtractHeaderLine_equalsTheParser`).
- `chrome.js` finds Chrome from a `CHROME` override or a list of absolute paths. Without Chrome the style suite and the goldens skip; `release.sh` fails in its first step when it cannot find Chrome.

## Reference

### Page keys

The pages are at the prefix root, next to the shell; the cache classes are in [S3.md](S3.md#cache-policy).

| Key | Content | Cache |
|---|---|---|
| `index.html` | front page while the page layer is on, otherwise the shell; its asset references carry the shell revision | no-cache |
| `.gitsocial/site/gs-sw.js` | the service worker of browser notifications, at the same key for all shells, so a site has one registration; written before the index flip | no-cache |
| `.gitsocial/site/shell/<rev>/` | the shell assets of one binary version; the current and previous revisions are kept, older ones swept on a shell change | immutable |
| `i/<short>.html` | one page per top-level item | no-cache |
| `issues/`, `prs/`, `posts/`, `releases/`, `memos/` | `index.html` head plus full `<n>.html` pages | head no-cache, full pages immutable |
| `commits/index.html`, `commits/<n>.html` | the default-branch commit list | no-cache |
| `f/<path>.html`, `f/index.html` | file pages and their list | no-cache |
| `sitemap.xml`, `sitemap-head.xml`, `sitemap-<n>.xml` | the sitemap, an index over parts when it is large | head no-cache, parts immutable |
| `robots.txt` | `Allow: /` and the sitemap location | no-cache |
| `feed.xml`, `<dir>/feed.xml` | Atom feeds | no-cache |
| `.gitsocial/forks/manifest.json` | the open fork pull requests: the entries of each one, the pack of its head and the bytes of the area; written last, version 1, pack version 1. An entry can carry `check`, the record of `verified.json` for its own commit | no-cache |
| `.gitsocial/forks/pack/pack-<hash>.{pack,idx}` | the objects reachable from one fork head and from no bucket ref, plus the review commits of its pull request; non-thin, offset deltas, 32 MB at most | immutable |
| `.gitsocial/forks/lock` | the owner's marker: while it exists the push writes and deletes nothing under `.gitsocial/forks/` | no-cache |

Item pages and full list pages are rewritten only when `sitePagesVersion` in `site_pages.go` changes; the commit that bumps it says why. Everything else is rewritten on every push.

### Artifacts

The app reads the artifacts under `.gitsocial/site/`, and the bucket's ref list at `.gitsocial/refs.json` ([S3.md](S3.md#bucket-layout)), in place of object walks.

| Key | Content |
|---|---|
| `version` | shell version marker, a hash of the raw assets |
| `items/<ext>/` | per-extension metadata index: full shards, a mutable head, a manifest; an adopted copy's entry also names its original author and time, the entry of a comment, feedback, repost or quote carries the first line of its content as `text`, and every other entry the first paragraph after its subject, cut at 280 characters on a word boundary, as `excerpt` |
| `bodies/<ext>/` | message bodies, loaded on demand |
| `items/code/` | one index of plain commits across code branches, with parent shas |
| `bodies/code/` | the message of each commit in `items/code/`, which the commit lists of the app read for their excerpts |
| `pages.json` | page-layer manifest: schema version, consumed tips, bootstrap cursor, list and commits partitions, the file pages with their keys |
| `counts.json` | `{"v":1,"items":{"issues":8,"prs":1,...},"commits":4}`, the sidebar counts of the app: the open items of each list, and the commits of the default branch in the code index; written only from a complete item index, and with no `commits` when the code index is not complete |
| `site-config.json` | the customization values, `avatarManifest`, the digest of `avatars.json`, and `verified`, the digest of `verified.json`, which only the push sets |
| `avatars/<key>` | the picture of one author, as the forge served it, under the avatar key of the email; written by `gitsocial import avatars` and by the push from the avatar store; its `Cache-Control` is in [S3.md](S3.md#cache-policy) |
| `avatars.json` | `{"v":1,"keys":[...]}`, the sorted avatar keys that `avatars/` holds; written after the pictures by the import and the push; no-cache |
| `verified.json` | `{"v":1,"checks":[{"by","on","source","host","email"}],"commits":{"<hash of 40 characters>":<index of checks>}}`, brotli, no-cache: the records of the checked signatures of the commits that the bucket refs reach. A record says that on the UTC day `on`, the cache of the pusher `by` (`user.email`) held a good signature of the commit and a positive binding of its key to `email` from `source`, with the forge `host`. The checks are sorted and distinct, so equal records give equal bytes. A document of an older version, or with a version that is no number, reads as absent; the push does not write over a document of a newer version, and gives one note |
| `pm-config.json` | the resolved PM board of `resolve.ResolveBoard`: its name, `<framework> Board` for the board of a framework and empty for a custom board with no name, its columns, `[]` when it has none, its default lane field, and whether the framework has milestones and sprints; the sidebar hides the links of a feature the framework lacks, and the app shows no board name |
| `stats.json` | the default branch of the bucket `HEAD`, and the commit time of each commit that its tip in the bucket reaches, from the local object database |
| `tags.json` | each tag's commit, date, author, previous tag and its commit, the commit count since it, and whether its range document is written, in display order, from the local object database |
| `ranges/v1/<prev>..<commit>.json` | one range document for each pair of adjacent tag commits: the merge base, the commits since the previous tag (up to 2,000) and the files changed (up to 1,000); immutable |
| `push-state` | skip digest for push-time maintenance |
| `.gitsocial/forks/` | the fork area: `manifest.json` lists the open pull requests of registered forks, each entry with the fields of a shard entry, the fork URL, the head and its pack; `pack/pack-<hash>.{pack,idx}` holds the objects of one head that no bucket ref reaches; `lock` freezes the area for the push |

The app keeps these keys in the localStorage of the browser, and works without them. The last three are for [browser notifications](NOTIFICATIONS.md#in-the-browser).

| Key | Content |
|---|---|
| `theme` | `light-mode` or `dark-mode` |
| `navCollapsed` | `1` for a collapsed sidebar, else `0` |
| `layout` | `wide` or `fixed` |
| `cards` | `excerpts`, `full` or `compact`, the choice of the button `↕` of the lists |
| `comments` | the same values, the choice of the button `↕` of the comments, the replies, the parents and the reviews of an item |
| `issues-view` | `list` or `board`, the choice of the List and Board buttons of the issues |
| `diffview` | `split`, else the unified diff |
| `gs-notify-email` | the email of the reader, one per origin |
| `gs-notify-probe` | a test write, removed at once, that tells if the storage takes a write |
| `gs-notify-seen:<base>` | `["<hash12>",...]`: the items of the newest window of each lane, then the older seen items, 500 at most, one per site base |

The app keeps this key in the sessionStorage of the tab, and works without it.

| Key | Content |
|---|---|
| `gs-place:<base>` | `{"<list>":{"row":"<hash>","top":<px>,"rows":<n>,"y":<px>}}`: for each list, the row at the top of the window, empty at the top of the page, its distance from the top, the rows loaded and the scroll offset of the page, which a restore uses when the row is gone |

### Invariants

The shell and the pages:

- `pages-core.css` is inlined into every page head, carries no `url()`, and bumps `sitePagesVersion` when it changes. `pages-full.css` loads after first paint, and the app uses the same two stylesheets.
- The blocks of `pages-full.css` are in the fixed order of [Design](#design), each one time, and no rule is before the first (`TestSitePagesSheetOrder`).
- No selector of the two sheets excludes a class with `:not()`, other than the avatar and the glyph of a card and `.markdown:not(.card *)` (`TestSitePagesNoComponentExclusion`).
- Each author line of the app comes from `authorLine` in `gs-render.js`: only it calls `authorEl` and `authorSpan`, other than the call of `authorSpan` in `authorEl`, and no other code writes the class `author` (`TestSiteAssets_oneAuthorLine`).
- Each quote box of the app comes from `quoteBox` in `gs-render.js` with the class `.reply-quote`, and no class starts with `embedded` (`TestSiteAssets_oneQuoteBox`). The app and the page write the same head and classes of a quote box, and `quoteBoxes` in `parity_fixtures.json` pins the two; the text differs, because a page has paragraphs.
- A post, a comment, an issue, a pull request, a release, a memo, a commit and a review feedback are an `<article class="card">` in the app and on a page; a branch, a tag, a list and a board tile are a `div` (`unit_render_cards.js`, `TestSitePages_itemCardIsAnArticle`).
- Each push writes a configured accent as a `:root` override after the inlined core, so the shell version comes from the binary alone.
- `index.html` has two owners: the page layer while it is effective, the shell otherwise. Every rebuild with an effective page layer writes it again.
- The page layer and the app render markdown with one grammar, ported between JS and Go and asserted equal.
- A line that would continue a paragraph stays in the list item above it; a blank line and each other block end the list. So a line of text directly after a list joins its last item, as in CommonMark. `lists` in `parity_fixtures.json` pins it.
- A body ref (`#commit:`, `#branch:`, `#tag:`, `#file:`, `#list:`) renders as `<a class="hash">` with the ref as its text on the page and in the app. The grammar is `protocol.FindRefs` in Go and `REF_LINK_RE` in `gs-render.js`, and `refTokens` in `parity_fixtures.json` pins the two, with `protocol.FindMentions` and `MENTION_RE` for a mention. The app links a mention to `#/search/author:<email>`; the page shows it as text. A ref inside a URL or a markdown link stays text, and a trailing period or comma stays outside the ref.
- On an item page, a body ref to a root item with a page links `i/<short>.html`, and any other ref links its route through `index.html`; a bare URL in a body is an external link with `rel="nofollow ugc"`, and no markup from a body reaches the page. `pageBodyRefs` in `parity_fixtures.json` pins the anchors of a body on both renderers.
- The definition rows of an item page are the trailer rows of the app detail: the same keys in key order, a merge hash linked to its commit on its branch, an email or label to its search facet, each ref of a list to its route, and a browsable cross-repository ref to its URL as written. `itemPageMeta` in `parity_fixtures.json` pins the rows and the chip row on both renderers, and `chipKinds` the class, glyph and text of each chip kind.
- The app links what a page shows as text: the author of a meta row to the author search when the email is known, an assignee, reviewer or label chip to its search facet (`assignee:`, `reviewer:`, `label:`), each ref of a trailer row to its route, a tip or merge hash to its commit, a browsable cross-repository ref or repository URL to the URL as written, the branches of a pull request card and every branch chip to the branch log, the file chip of a feedback to its lines on the head branch (the old lines on the base), a release head to its tag page, and the hash and parents of a commit page to their commits. The author bit, the feedback file chip and the release head are shared with the page, which links them to the same routes through `index.html`; `metaRow`, `feedbackFileRefs` and `detailHeads` in `parity_fixtures.json` pin the three. The page links the branch pair and the tip pair of a pull request to the same routes, and both read a side by `resolve.BranchTarget` or `branchTarget`, so a bare `base` such as `main` is a branch of this repository, and shows a head or a base in another repository as the identity of that repository with no scheme, a colon and the branch, such as `forge.example/team/app:main`. A branch of another repository links to the field as written with its user information removed (`protocol.WithoutUserInformation` and `withoutUserInformation`), only when that starts with `https://`; a relative field of a fork pull request links to the fork. A raw pane, a quoted excerpt and a search snippet stay text.
- An edited item has the fields and the content of its latest edit on the page and in the app, and its `type`, `adopts`, origin fields, `original`, `reply-to` and `pull-request` from its first version. The latest edit is the one with the later author time, then the higher hash, and an edit whose original is absent is not an item. `resolve.Items` gives the versions and the fields of an item to the page, `items` in `gs-resolve.js` gives them to the app, and the [corpus](TESTING.md#corpus) holds the two equal.
- The latest verdict of each reviewer is the same on the page and in the app: one reviewer by email with no case of the ASCII letters, the later time, then the higher hash, and only `approved` and `changes-requested` are a verdict. A reviewer that `reviewers` names more than one time is pending one time. `resolve.IsVerdict`, `resolve.LatestVerdicts` and `resolve.ReviewSummary` give it to the page, `isVerdict`, `latestVerdicts` and `reviewSummary` in `gs-resolve.js` give it to the app, and the corpus holds the two equal. In the app, a feedback gives a verdict only when `canReview` admits it, and the app trusts its own repository and the fork of each pull request in the fork area. Each message of a page is in the own repository, so each feedback of a page can review.
- The feedback of a pull request, its draft marker, the anchor of a feedback and the stacked chip are the same on the page and in the app. A pull request page shows the feedback of the fork original that it adopts, and its chips count it. A feedback that names its pull request in `original` alone, by a hash of 7 characters, or that names a feedback or an issue, is on no page and in no count. A closed or merged pull request that kept `draft` shows its state. The anchor of a feedback is its new line, else its old line, and a line that is not a positive number is no line. The stacked chip links only a commit reference of this repository. `resolve.Feedback`, `resolve.IsDraft`, `resolve.Anchor` and `resolve.RefTarget` give them to the page, `feedback`, `isDraft`, `anchor`, `diffLineKeys` and `refTarget` in `gs-resolve.js` give them to the app, and the corpus holds the two equal. In the app, a suggestion with no suggestion fence shows its body as text (`suggestion` in `gs-resolve.js`). A review message with no type is a pull request on the page, in the sidebar count, and in the app list, its detail with its Reviews and Changes sections, the timeline, the search and the analytics (`laneType` in `gs-core.js`). The card of a pull request, its detail and its timeline entry agree on the pull request of a feedback; a feedback that names another repository by URL counts under that hash only on the card of a fork pull request, which the review lane does not hold.
- The counts of an item are the same on the page and in the app, apart from the reply chip of a pull request: the comments, reposts and quotes that are not retracted, and each comment up its `reply-to` chain. The thread of an item is the comments whose `original` names it, each under the reply that its `reply-to` names. The page and the app show it differently for two shapes. A retracted reply is a tombstone line with its replies under it on the page; the app shows no line for it and its replies at the first level. A comment on a feedback is under the feedback on the page of the pull request, and the reply chip of the pull request counts it; the app shows it on the page of the feedback. `resolve.Threads`, `resolve.OrderThread` and `resolve.InteractionCounts` give them to the page, `threads`, `orderThread` and `interactionCounts` in `gs-resolve.js` give them to the app, and the corpus holds the two equal.
- A direct visit of an item reads the older shards of the item index until it finds the item, and each shard of the social index for its comments, so the age of an item does not change what its page shows. The bound of 2,000 commits is for a bucket with no index (`unit_deep_index.js`).
- The page of a comment in the app shows its parents, the root of the thread first, up to 50, then the comment with a bar in the accent color at its left side, then the replies below it under "Replies (n)": the live comments below it in the thread of its root and the comments whose `original` names it, oldest first, with up to 4 steps of indent from it. A reply under a retracted reply is at the first level. A parent that cannot be found shows the quote that its reply carries, and the chain goes on at the root of the thread that `original` names (`unit_render_detail.js`, `unit_resolve_adapters.js`). Known limit: a reply whose `reply-to` names a comment of another thread, a comment with `reply-to` and no `original`, and a reply in a `reply-to` cycle are on the page of the comment in the TUI and not in the app (`TestCacheEqualsResolve_social`).
- The sub-issues, the links and the members of a pm item, the board column of an issue, the lanes and the overdue mark on the same day are the same on the page and in the app: a first-level child that carries only `root` counts as a sub-issue, an issue shows the links that other issues give it, and a canceled member counts in the issue count. `resolve.Hierarchy`, `resolve.Links`, `resolve.Members` and `resolve.Overdue` give them to the page, `hierarchy`, `links`, `members`, `boardColumn`, `laneValue`, `laneOrder` and `overdue` in `gs-resolve.js` give them to the app, and the corpus holds the two equal. Milestones or sprints with one origin URL, else with one subject, show as one group in a list and in the counts: a view choice of `sitePmGroupKey` and `dedupePmGroups`.
- A pm item shows each inverse link that its `blocks`, `blocked-by` or `related` field does not name at the end of that field, as a reference of `gitmsg/pm`, on the page and in the app. `resolve.LinkFields` gives the fields to the page and `linkFields` in `gs-resolve.js` to the app (`pmLinkHeaders` in `gs-core.js`), and the corpus holds the two equal (`link_fields.json`).
- A release or a memo message with no type is a release or a memo on the page, in the sidebar count and in the app; one of another type has no page and no row. Each lane of the app reads the type of an item through `itemType` in `gs-resolve.js` (`laneType` in `gs-core.js`), so the releases tab, the memos tab, the tag chips, the search and the analytics leave out a message of another type. The `latest` chip of the analytics page names the release of `latestRelease` in `gs-resolve.js` over the releases that the app reads. `latest.txt` changes only when `release artifacts push` or `release artifacts latest --update` runs, so after the retraction of the latest release, after an edit that makes it a prerelease, or for a release with no artifact push, the chip and `latest.txt` name different releases until `release artifacts latest --update` runs ([RELEASE.md](RELEASE.md#artifacts)). An asset link is the `artifact-url` with no trailing slash, a slash and the file name, and only an `http`, `https` or root path link is a link; a root path with a `/` or `\` after its first `/` names another host and is no link (`resolve.AssetURL` and `assetURL`).
- A page has no clock but for two values, the overdue mark of a pm item and the expired mark of a memo, which the generator sets from the UTC date of the build. Known limit: a mark of a page is true for the day of the build; the app reads the clock of the browser and shows the present state when its data replaces the page.
- The site marks a memo whose `expires/` date is past with an `expired` chip and does not hide it. `resolve.Expired` gives the mark to the page and `expired` in `gs-resolve.js` to the app, and `itemPageMeta` in `parity_fixtures.json` pins the two. Known limit: a push writes an item page again only for an edit, a reply, a repost or a quote of its item, and a full list page only when it writes all pages, such as after a change of `sitePagesVersion`; a memo that expires after these writes has the mark only in the head list and in the app.
- The lists page shows a list only when the tip of its `_meta` ref is a JSON object, with its live members, and a fork registered under two spellings of one address shows one time (`lists` and `forks` in `gs-resolve.js`).
- The search of the app reads a query through `parseSearch` in `gs-resolve.js`, the grammar of the CLI: a filter prefix in upper case is text, `after:` and `before:` are the start of their UTC day, a bare token of 7 to 40 hex characters is a hash prefix, and `repo:` and `list:` are text. The free words match the content with the `labels`, `tag`, `version`, `type`, `state` and `assignees` fields, or the shown name and email of the author, and `author:` and `@<name>` match the shown name and email, by `matchWords` in `gs-resolve.js`, the rule of the cache search ([Tags and search](ARCHITECTURE.md#tags-and-search)).
- A `#commit:<hash>` route with no branch resolves by hash through the item indexes first, so an item opens as its detail and a code commit as the raw commit page.
- An adopted copy (GITMSG.md §1.5) shows its original author and time, and the repository it came from, on both renderers. Neither renderer lists a cross-repository edit, which is a proposal.
- The type, the state and the latest version of an item are those of `core/resolve` on the page and of `GSR` in the app: the type of `ItemType` and `itemType`, a `state:canceled` search that finds each spelling of `IsCanceled`, and the subject of an items index entry that is the subject of the latest version of `items`; the edits of an original that is not in the loaded window stand for its item, their oldest edit as its first version, and the merged heads of the graph come from the same versions. A feedback that names no pull request is on no page and in no list.
- A header reference names its target by `resolve.RefKey` on the page and `refKey` in the app, and the section of a field by `resolve.RefSection` and `refSection`, so a chip, a quote box and a notification of a hash of 7 to 11 characters show the reference as written. The quote box reads its text by `protocol.UnquoteContent` and its time by `resolve.ParseTime` on both renderers ([Refs and keys](ARCHITECTURE.md#refs-and-keys)).
- A list row of a comment, feedback, repost or quote shows the first line of its content, read from its index entry on both page passes. `rowText` in `parity_fixtures.json` pins that line on both renderers.
- `stripLinkRefDefs` in `gs-core.js` and `siteStripLinkRefDefs` in `site_items.go` remove the HTML comments and the link reference definitions of a content, and `linkRefDefs` in `parity_fixtures.json` pins the two (`TestParityLinkRefDefs`). Known limit: for a content with no `]:`, the Go function returns before it removes a carriage return or a leading newline, and the app removes them; a definition line whose address holds a space character outside ASCII is removed on the page and stays in the app.
- `pageHeadChips` and `rowHeadChips` in `gs-core.js` and `sitePageHeadChips` and `siteRowHeadChips` in `site_pages_html.go` split the head chips of an item between the meta line and the chip row, and `pageHeadSlots` and `rowHeadSlots` in `parity_fixtures.json` pin the pairs (`TestParityHeadSlots`). Known limit: a first version that carries `retracted="true"`, which no GitSocial writer writes, has the retracted chip in the app, which reads the header field, and its state on the page, which reads the retracted flag of the item.
- `siteFaviconHref` in `gs-core.js` and `sitePageIcons` in `site_pages_html.go`, which reads `NormalizeSiteImage`, give the address of the favicon, and `faviconHrefs` in `parity_fixtures.json` pins the two (`TestParityFaviconHref`). Known limit: the two differ for a crafted value, such as a hand edit of `site-config.json` in the bucket: the app reads a URL as the browser does, so it accepts `https:///x.png`, `http://127.1/f.png` and `http://%6cocalhost/f.png`, and the page refuses them; the app counts the length limit in UTF-16 units and the page in bytes; the app removes a leading U+FEFF and keeps a leading U+0085, and the page does the reverse.
- The avatar of an author is the same on both renderers: the first code point of the first two words of the name, uppercased, else the first letter of the local part of the email, else `?`, and the class `av-<n>`, where n is FNV-1a 32 of the [key of the person](ARCHITECTURE.md#the-key-of-a-person) of the email, or of the lowercase name without an email, modulo 12. `authorAvatar` in `gs-render.js` and `sitePageAvatar` in `site_pages_html.go` build it, and `avatars` in `parity_fixtures.json` pins the two. The avatar key of an email is FNV-1a 64 of the [key of the person](ARCHITECTURE.md#the-key-of-a-person) of the email as 16 hex digits, from `AvatarKey` in `site_avatars.go` and `avatarKey` in `gs-core.js`, and `avatarKeys` in `parity_fixtures.json` pins the two.
- The timeline of the app shows [timeline actions](SOCIAL.md#timeline-actions). The app derives them in the browser from the edits and reviews that the item shards hold, so the artifacts do not change. `resolve.Actions` gives them to the cache, `actions` and `timeline` in `gs-resolve.js` give them to the app, and the corpus holds the two equal with `resolve.Timeline`. The timeline of the page layer lists posts only.
- The first window of the timeline comes from the newest shards of each index. After the first paint the interaction counts load the full indexes of the posts and the reviews, the app loads the rest of the issue index one time for each load of the page, and it draws the window again with the same number of rows, unless the first window already had each index in full; that window equals the window of a timeline that had the full indexes from the start (`unit_timeline_hydration.js`). Known limit: on a large site each visit of the timeline reads the older shards of the issue index after the first paint.
- Every list of the app shows the body of a commit, an issue or a pull request as an excerpt under its head, with the clamp of a post, and an action shows its text the same way. The git trailers of a message, `Closes:` and the like, show as reference chips under the text, each with the glyph of its target, as a header relation has, and a link to what it names, and the Raw view keeps the lines. The trailer keys and the footer rule are in `protocol.ExtractTrailers` and in `splitTrailers` of `gs-resolve.js`, and the corpus holds the two equal (`extract_trailers.json`). The page shows the trailer lines as text of the body. Known limit: the cache reads the trailers of the full message of a plain commit, and the app reads them from the text that it shows, the clean content with no subject. So a commit whose body is only trailers shows them as text in the app, and the cache stores their references; the app shows the trailer chips of a GitSocial item, whose trailers the cache does not store. A commit gets its body from `bodies/code/` and reads no object, so a commit that the corpus does not hold shows its subject only.
- File discovery reads the default branch's tree from the local object database of the pusher and, when it cannot read the tree, keeps the published set.
- A changed default branch rewrites every page.
- The Tags page shows each tag's date and author, its commit count since the previous tag, and a release chip for a tag that a release names.
- The Tags page uses a `tags.json` entry only when its sha is the tag's sha in `refs.json`; for any other tag it reads the tag objects. It shows commit counts only when the file covers every tag and the previous tag of each entry is the next row.
- A push from a clone that does not have a tag keeps that tag's entry while its sha is the same in `refs.json`.
- The tag page reads its commits and files from the range document when the `tags.json` entry flags one for the commit of the previous row, and walks objects otherwise. A push writes the range documents before `tags.json`, and flags only the documents that it wrote or found flagged for the same pair. A shallow clone writes none.
- The order of tags has one definition, `resolve.TagOrder` for the tags artifact and `tagOrder` in `gs-resolve.js` for the app, and the corpus holds the two equal. A hash suffix (`v<version>.<hash>`) is not part of the version, and tags that differ only by that suffix are in date order. Names with no version compare by code point.
- When the code index does not hold both tips of a compare, a tag page or a pull request diff, the app walks commit objects as `git rev-list base..head` does, newest committer time first. The number of reads follows the range, not the history. A range longer than 2,000 reads shows as truncated, with no commit from under the base. A 12-character tip of a pull request expands through the code index, then the pack indexes, then a bounded walk of its branch; a short that names two objects does not expand. The merge head of a merged pull request comes from `refs/gitmsg/review/merged/<hash>` in `refs.json` first, so a squash or rebase merge whose head branch is gone still shows its files.
- On a bucket with packs, the app reads an object through its pack map shard, then the loose key, then the pack indexes; a mapped object costs one shard read and one range read.
- The app copies these values from Go, because it runs no Go, and `TestSiteAssetValues_equalTheGoSource` holds each to its Go source: `HEX_RE` in `gs-app.js` to `siteHexRe`, and in `gs-core.js` `SITE_FAVICON_KEY_RE` to `siteImageKeyRe`, `COMMITS_PAGE_SIZE` to `sitePagesListSize`, `BODY_ONLY_TYPES` to `sitePageBodyOnly`, and `LFS_POINTER_PREFIX` and `isLFSPointer` to the pointer prefix and `IsLFSPointer` of `core/git/lfs.go`, with `lfsPointers` in `parity_fixtures.json` for the last pair. Known limit: the test reads the types of `BODY_ONLY_TYPES` and of the `typeGlyphs` fixture, so it does not see a type that only `sitePageBodyOnly` holds.
- The app keeps each commit, tree and blob it read from the bucket in the browser's Cache API, one cache per bucket base, and a later visit reads it from there. An object over 1 MiB, a pack window and an index slice are not kept. A bucket's store holds 64 MiB and 20,000 objects; a boot that finds it full removes the oldest entries down to three quarters. The store is off when the browser has no Cache API or refuses a write, and when the `objectStore` key is `false`. A navigation aborts the object transfers of the route before it.
- The pull request page and the app render the Files changed section from the same classes and wording: the head, the file row with its status letter and counts, the unified rows and the notices, pinned in `parity_fixtures.json`. The page reads the range from the local object database of the pusher, the merged head ref first for a merged pull request, and lists up to 100 files and 500 rows; the app shows the rest.
- A fork pull request reads from the fork area only: its pack first, then the bucket packs for the base and the shared objects; the manifest alone paints the list.
- The pack of a fork pull request holds each commit that its manifest entries list; a push uses the pack of the pass before only for the same head and the same set of commits, so a new edit builds a new pack. A manifest with no pack version, which an older binary wrote, gives no pack to use again, so the first pass after the upgrade builds each pack one time and uploads only a pack with new content. `TestForkPack_holdsEachListedCommit` and `TestForkPack_olderManifestBuildsEachPack` pin it.
- The sections of an item detail are in the order of its page, whatever the order their reads finish in: for a pull request, the body, then Reviews, then Files changed, then Comments.
- Only the app shows sidebar counts: branches and tags come from `refs.json`, and commits and the item counts from `counts.json` alone, with the pages on or off (`TestSiteCounts_equalWithAndWithoutPages`, `unit_nav_counts.js`). A site with no `counts.json` shows no item count and no commit count. Known limit: a site shows no item counts until its first push with a binary that writes `counts.json`.
- An item count is the open work, the rows that its list shows first: Issues, Pull Requests, Milestones and Sprints show their Open filter first, and a sprint is open when it is planned, active or open (`itemCounts` in `parity_fixtures.json`). A push changes the counts (`TestSiteCounts_followAPush`), and an item index that is not complete writes no counts (`TestSiteCounts_notFromAPartialIndex`). The sidebar of a generated page carries no count.
- The sidebar has the group Work, with Issues, Pull Requests, Milestones and Sprints, and the group Repository, with Code, Commits, Branches, Graph and Tags. The app hides Milestones and Sprints when the framework lacks them; a generated page shows them.
- The issues have one page with two views, the list at `#/issues` and the board at `#/board`, each with the heading Issues, Issues marked in the sidebar, and the List and Board buttons last on the heading line. A click on a button keeps the choice under `issues-view`, and the Issues link of the sidebar and the "← Issues" link of an issue then open that view; with no choice, or with a storage that refuses, they open the list. A link to `#/issues` or `#/board` opens as sent and changes no choice (`unit_issues_view.js`). The generated page `issues/index.html` is the list. Known limit: on a generated page, before the app starts, the Issues link opens the list also for a reader who chose the board.
- On the code route the file tree sits under Code in the sidebar, and a click on Code hides it or shows it again for the visit. The « control collapses the sidebar, » brings it back, and the content starts under that handle.
- The sidebar of a generated page is the app's, read from the shell: a destination with a page links the page, and every other, from Search to Configuration, links its route in the shell, which needs JavaScript.
- The nav of `index.html`, the chrome of `gs-upgrade.js` and the nav of a generated page show the same group, glyph and label for each row (`TestShellNav_copiesAreEqual`); the rows of the issues, the milestones, the sprints and the pull requests show the glyph of `protocol.TypeGlyph` for an open item (`TestShellNav_glyphsOfTheTypes`).
- On a narrow screen, the sidebar of a generated page is a bar with a hamburger, and the hamburger opens the links with no script.

The place in a list:

- The app keeps the place of the timeline, the issues, the pull requests, the milestones, the sprints, the releases and the memos for the tab: the row at the top of the window, its distance from the top and the number of rows loaded. It writes the place while the reader scrolls a drawn list, and stops at the start of a navigation, before the spinner.
- Back, Forward, a reload and the "←" list link of an item load as many rows as before and put the row at the same distance, within 2 px, with more than one window loaded. The app puts it back after each redraw of the list until the reader uses the wheel, a touch, a key or a press (`verify_place.js`). A place at the top of the page stays at the top, so new cards show. The redraw of the timeline after the full index and the second drawing of the milestones and the sprints draw as many rows and keep the row at the top of the window where it was.
- A click on the sidebar or on another link, and a first visit that is no reload and no Back, such as a typed address or a link of a generated page, delete the place of the list and open it at its top (`verify_place.js`, `unit_place.js`).
- An item that is gone gives the stored pixels, and a storage that refuses keeps no place and opens each list as with no place (`unit_place.js`).
- Each card of a list has the hash of its own commit in `data-row`, and an action the hash of its edit (`unit_place.js`).
- The app sets `history.scrollRestoration` to `manual` while a list is shown and to `auto` on each other route, so the board, the search, the commits and the files keep the scroll of the browser (`verify_place.js`).
- Known limits: there is one place for each list and tab, not one for each step of the history. The filter of a list is lost after a reload, so the place can then be in another list. A browser with no Navigation API opens the list at its top for a Back within one second of a click on a control that is no link, and restores the place also for an address that the reader types in the hash.

Commits pages:

- Rows come from the code index, not a second git walk, so the list, the timeline and the front page show the same commits. The app's `/commits` route reads the pagination from `pages.json` and renders the rows that the page shows.
- Full commits pages are `no-cache` and re-derived after a rebase or force-push. The frontier is the newest row of the full pages. Every pass finds the recorded frontier sha in the current list, with the same number of rows below it; when either check fails, the pass re-derives every full page.

Page entry:

- A page hands the app its route in `<meta name="gs-route">` and its base in `data-base` on `#gs-page`. `gs-upgrade.js` loads the shell from that base.
- The page's head script sets the stored theme before the body is parsed and marks `<html>` with `gs-boot`, which hides the page during boot; the front page is not hidden. The script states the theme key and the two route tests inline (`sitePagesBootScript`), because it runs before each asset.
- Every step of the app start is reversible: a shell asset that fails or hangs, a throw during boot, or a route that does not settle restores the served page and its URL.
- A `location.hash` that names a route has priority over the page's own route; a bare anchor stays on the page.
- A file route on the default branch shows the URL of its page when `pages.json` has a record for the path, with a section anchor as `#md-<slug>`. A line range, another branch or a path with no page keeps the hash URL. A page that starts the app keeps its own URL. In the app, a relative markdown link, a file tree row, a home row and a file search row that point to such a file carry its page URL, and a plain click on one opens the file route in the app.
- An item route shows the URL of the page of its item, `i/<short>.html`. An item with no page keeps the hash URL of its route: a comment that names what it answers, a feedback, a release or memo message of another type and a fork pull request. The app reports the item after its load, and the page entry then puts back the hash URL, also for Back, Forward and a reload (`itemPages` in `parity_fixtures.json`, `verify_upgrade_boot.js`). "Copy link" copies the page URL of an item that has a page, else its hash URL (`unit_render_detail.js`). Known limit: until the item of such a route loads for the first time in a tab, the URL is that of a page that does not exist, so a reload at that time fails.
- The path of a file route is URL-encoded, except `/`, and the app decodes it one time, so a path with a space, an `@` or a character outside ASCII opens. `fileRef` in `gs-core.js` and `siteFileRoute` in `site_pages_html.go` write it, and `feedbackFileRefs` in `parity_fixtures.json` pins the two. A relative link or image in a markdown file is a URL, so its path is decoded before the app or the page resolves it.

Browser notifications:

- The app asks the browser for notification permission only from the button of the bell panel, never on load. `unit_notify_permission.js` pins it.
- With an email, the app shows the new items that mention it, assign an issue to it or request its review, and the comments on its posts, never an item whose actor is that email; without an email it shows every new item. The actor is the rule of `GSR.actor`, as in the cache: the person who adopted a copy, the origin author of an imported item, else the git author, and the title names the actor. A post that a comment answers is the post of the reader by its shown author. A comment on a post outside the newest window, and a reply to a comment of the reader, give no notification. Up to three items give one notification each, more give one summary. `unit_notify_filter.js` pins it.
- Each item shows once per browser. An item is new when the seen mark does not hold its hash, whatever its date. A run writes the mark after the load and after the notifications show, and a failed load keeps the mark as it was. The first run in a browser with no mark writes it and shows nothing; a grant with a mark shows the items after it. `unit_notify_seen.js` pins it.
- With permission granted, the notifier runs once after the page loads and after each change of `.gitsocial/refs.json`, on one context for the life of the tab. A change during a run gives one more run after it. Without permission it does not run. `unit_notify_poll.js` pins it.
- The app shows a notification through the registration of `.gitsocial/site/gs-sw.js` when its worker is active, else through the page, also when the worker refuses it. A register that fails or a worker that is not active in 5 seconds gives the page path for that run, and the next run tries again. A click on a worker notification focuses the tab whose URL without its hash is the page that showed it and sends it the route, or opens that page at the route; each tab of the app takes the route. `unit_notify_filter.js`, `unit_notify_sw.js`, `unit_notify_poll.js` and `TestUploadSiteFiles_serviceWorkerStableKey` pin it.
- The text of a notification has one definition in two places, `notificationText` and `safeLine` in `gs-render.js` and `MessageText` and `text.SafeLine` in Go, and `notificationTexts`, `safeLines`, `typeGlyphs` and `newItemPhrases` in `parity_fixtures.json` pin the two. The site title is in line 2 of the body, not in the title. `unit_notify_filter.js` pins the parts that the app fills from the items it holds.
- The app reads `.gitsocial/refs.json` for notifications only while permission is granted, once a minute, also from a background tab, and a page load makes no request for them. The notification code names no host; `verify_site_features.js` checks it.

Index maintenance:

- Each extension keeps two append-only corpora, `items/<ext>/` and `bodies/<ext>/`: content-hash-keyed full shards, a mutable head and a manifest. The code index keeps the same two, `items/code/` and `bodies/code/`, in the same write order.
- Artifacts are built from objects that the push uploaded before any ref moved, so they never name a commit that a reader cannot resolve.
- One rebuild writes bodies shards, items shards, bodies head, items head, bodies manifest, items manifest, then the cursor. The manifests are the only commit points.
- A document at another schema version reads as absent, and the reader uses a bounded object walk instead.
- A rebuild takes one action: no-op, append, repair, bootstrap or backfill. Append owns the newest end and backfill the oldest. After an items manifest exists, the only reset is a manifest tip that is unreachable from the pushed tip.
- `items/code/` takes its tip as a digest over the default branch and the sorted branch tips, attributes each commit to a branch by the reader's own rule, and repairs the index when the tip changes or `bodies/code/` is not at its tip. The default branch is the HEAD of the bucket, in the hook of a push and in a rebuild, so the checkout of the pusher has no effect on the index. The site step points `HEAD` at the default branch of the workspace before its pass, so a new default branch is in the index of the same `--site-only`. A new default branch builds the index again one time: the key of a code shard covers the branch of each entry, so each shard whose branches change gets a new key, and a bootstrap in progress starts again, because its cursor records its default branch. After the passes, the index is the index that a build from empty gives. A pass that cannot read the bucket HEAD does not update the code index and stops with the reason, with no skip marker; the next pass updates it. `TestSiteCodeIndex_defaultBranchOfTheBucket`, `TestSiteCodeIndex_rebuildsAfterADefaultBranchChange`, `TestSiteCodeIndex_defaultBranchChangeEqualsEmptyBuild` and `TestSiteCodeIndex_unreadableHeadSkipsThePass` pin it.

### Push-time maintenance

Every ref-moving push to an s3 remote runs the site rebuild as its part of push maintenance ([S3.md](S3.md#push-maintenance)), through the `site.PostPushMaintenance` hook that the CLI gives the remote helper. The hook and the site step run one pass, `sitePass`, in one sequence: the guard, `HEAD`, the avatars, the marks, the marker check, the shell, the config and tags artifacts, the item indexes, the stats, the pages, the marker and the fork area. Each entry gives only what it alone knows: the site step gives the `HEAD` of the workspace, and `push --site-only` gives the repair of the shell. After the marker check, each pass lists the refs of the bucket again, writes `refs.json` and `info/refs` from that listing and builds from it, so a marker never covers a ref that its pass did not see, also when another clone pushes during the pass. So for one bucket `HEAD`, on the same refs, each entry gives the same bucket, with the pages and the avatars also after a plain `git push`. A first plain `git push` from a checkout of another branch writes that branch as `HEAD`, and the site step writes the default branch of the workspace.

- `.gitsocial/site/push-state` records the last full pass: the shell version, a digest over the ref listing, the avatar manifest and `verified.json`, and the page layer's state. A matching marker skips the pass.
- Before the marker check, the push syncs the avatar store of its `origin` URL (`<cache-dir>/imports/<url-slug>.avatars/`) to the bucket: it uploads each picture that `avatars.json` lacks, then writes `avatars.json` with the union. It writes nothing when no picture is missing, reads no bucket key when the store is empty, and deletes nothing under `avatars/`. A store file that is not a PNG, JPEG or GIF within the size cap of the import is skipped with a note and stays in the store.
- After the avatars and before the marker check, also in a pass that the marker skips, the push writes the records of the signatures that the cache of the pusher checked to `verified.json`. The facts come from `identity.Attestations` of the workspace repository; the step sends no request and runs no domain pass. With no fact, the step reads and writes nothing; each pass still reads the file for its digest, one GET in a pass that the marker skips and two in a full pass, for the skip digest and for `site-config.json`. Else it reads the file and the full hashes that `git rev-list` gives for the bucket tips that the local object database has, and for each of those commits whose first 12 characters name one object of that database: an attested commit gets the check of the pusher when its record is absent, older than 30 days, after today or of another email; a denied commit loses a `dns` record, also of another pusher. A record older than 90 days, or with a day more than one day after today, ends, also when its commit has no fact. A record of a commit that no ref reaches ends only when each bucket tip is local and the clone is not shallow. The step writes only when the bytes change, and deletes the key when no record is left. A source, a read or a write that fails gives one note, `signature records:` and the cause, and the pass goes on with the file as it is. The pages show no mark, and the digest is not in the site hash, so a pass in which only the records change writes no page again.
- Each pass brings the item index of each data branch to its ref in the bucket, not only the branches of its own git push, so a `gitsocial push` of several data branches updates each index. Each pass reads the index of each data branch, about 5 GET requests for each. A complete index whose tip equals its ref is not written; an index whose bootstrap is not complete gets one more backfill segment in each pass, also in the pass of a push of only code (`TestPush_itemsOfEachPushedBranch`, `TestPush_deletedDataBranchLosesItsItems`).
- The [fork pull request area](#fork-pull-requests) follows the fork heads, which no bucket ref names, so every pass maintains it and the marker does not gate it.
- The marker is written only at the end of a full pass, and not after a step that failed or while a bootstrap or the page layer has work left. A step that fails stops the pass: the hook writes the cause to stderr, and the site step ends with `Site: failed:`. A step error also stops the fork area, in the hook as in the site step.
- A pass uploads the shell when the shell version of the bucket is not that of the binary, and then sweeps the old revisions. `push --site-only` runs all the steps of the pass also when the marker matches, and uploads each shell file and sweeps also at the same version, so it repairs a lost shell file or an interrupted sweep. The shell comes before the page layer, so with the pages on, `index.html` is the generated front page after each pass.
- A pass deletes the item index of a data branch that the bucket does not hold, with the cursor of a bootstrap that is not complete, while the manifest of the index exists (`TestDeleteLostSiteItems_deletesTheCursor`); an index with no manifest keeps its files and its cursor, and a bootstrap ignores an old cursor. For a branch with no index, this costs one GET request.
- The site walks read commits from the local object database of the pusher, and from the bucket when an object is not there. `parseBucketCommit` parses the raw body of a commit object by hand, for the read from the local object database and for the read from the bucket. It and `parseCommit` in `gs-core.js` read an author line as `git log` reads it: the name before the first `<` with no trailing space, the email up to the next `>`, and the time after the last `>` when a zone follows it; a line with no address gives no name, no email and no time, and of two author lines the last one counts (`authorIdents` in `parity_fixtures.json`, `TestParityAuthorIdent`). Known limit: the author time of a crafted commit with a time past 63 bits differs from that of git; the name and the email are equal.
- A config commit of the bucket that is no JSON object gives no site pass, and the pass writes nothing. `gitsocial push` logs the cause in one warn line of its site step and ends with `Site: failed:` and the cause; `push --site-only` fails with the cause alone; a plain `git push` logs the warn line.

| Rule | Test |
|---|---|
| A site pass reads `publish`, `forkPullRequests` and each other site key from the config ref of the bucket, with the override of the remote, and reads the refs before the guard with no write; a key that is not pushed has no effect on `--site-only`, in each direction, and a bucket with no `publish` gets no write | `TestSitePass_configOfTheBucket` |
| `push --site-only` prints one stderr line that names `gitsocial push` when the core config ref of the workspace differs from that of the bucket, and runs the pass with the config of the bucket; equal tips, no local config ref and `--json` give no line | `TestSitePass_siteOnlyNamesAnUnpushedConfig` |
| A config commit of the bucket that is no JSON object writes nothing; the site step gives the cause to its caller, which logs it in one warn line for a push that sends refs, and the hook logs it in one warn line, so `gitsocial push` shows the cause one time in the log and one time in its end line, and `push --site-only` fails with the cause and no other refusal | `TestRebuild_unreadableConfigNamesTheCause`, `TestSitePass_unreadableConfigOfTheBucket` |
| The site step writes the bucket `HEAD` of the default branch of the workspace after its guard and before the marker check, so the code index of the same pass reads that branch; a step with no `publish`, and a bucket that does not hold that branch, such as after a push with `--no-code`, get no `HEAD` write | `TestRebuild_headBeforeThePass` |
| `push --no-site` gives `-c gitsocial.pushSite=false` to each git push, and the helper reads `gitsocial.pushSite` before its site hook, so no site key changes while the refs, `info/refs` and the packs follow the push; the next push with no flag publishes the new items | `TestSitePass_noSiteThenPush` |
| `push --site-only` publishes also with `gitsocial.pushSite=false` in the git config, which stops the site of a push that sends refs | `TestSitePass_siteOnlyWinsOverPushSite` |
| A `gitsocial.pushSite=false` on the git command line stops the site hook also when a `GIT_CONFIG_COUNT` pair, as `serve` sets, gives `true` | `TestSitePass_commandLineStopsTheHook` |
| For one bucket `HEAD`, on the same refs and with one cache, a plain `git push`, a `gitsocial push` and a git push with no site hook then `push --site-only` give the same keys with the same bodies, `verified.json` with the record of a signed commit too, with the page layer on, also after a deleted data branch and a new shell version | `TestSitePass_eachEntryGivesOneBucket` |
| A record is written only for a commit that a bucket ref reaches, that the local object database has and that the source gives as attested; a commit that is not pushed gets none | `TestSyncMarks_onlyAttestedPushedCommits` |
| The key of a record is the full hash, and a commit whose first 12 characters name two objects of the local object database gets no record, also when a ref has the name of the 12 characters | `TestSyncMarks_sharedPrefixGetsNoRecord`, `TestSyncMarks_sharedPrefixWithARefGetsNoRecord` |
| A record names the email of the fact, and a record of another email gets the check of the pusher | `TestSyncMarks_recordNamesItsEmail` |
| A pass with a cache that has no binding keeps each record and writes no key; with no fact it reads no key | `TestSyncMarks_secondCacheKeepsTheRecords` |
| A denial deletes a `dns` record of another pusher and no forge record | `TestSyncMarks_denialDeletes` |
| A record younger than 30 days stays; an older one and one with an `on` after today get the check of the pusher; a record older than 90 days, or more than one day after today, ends at a write | `TestSyncMarks_dates`, `TestSyncMarks_laterDayIsDeleted` |
| A file of a newer version stays as it is and gives one note; an older version and a version that is no number read as absent | `TestSyncMarks_newerVersionIsKept`, `TestSyncMarks_olderVersionReadsAsAbsent` |
| A record of a commit that no ref reaches ends only when each tip of the bucket is local and the clone is not shallow | `TestSyncMarks_unreachable` |
| Equal records give equal bytes and no write; no record left deletes the key, and the next full pass names no file in `site-config.json` | `TestSyncMarks_noChangeNoWrite`, `TestSyncMarks_lastRecordDeletesTheKey` |
| A source that fails, a file that does not parse and a write that fails each give one note; the pass is complete and the file is as before | `TestSitePass_marksFailureStopsNothing` |
| A changed `verified.json` moves the skip digest, the full pass names its digest in `site-config.json`, and a pass that the marker would skip runs the step | `TestRebuild_marksMoveMarker` |
| A pass in which only the records change changes no page, and the site hash is equal | `TestSitePages_marksWriteNoPage` |
| A dry run, `--no-site`, a git push with no site hook, a bucket with no `publish` and a thin bucket get no `verified.json`; a `gitsocial push` to a publishing bucket writes the record | `TestPush_marksFollowTheGuards` |
| The remote helper of a plain `git push` opens the cache for the records only with `cache.OpenCurrent`: with no file, an older file, a held lock and a cache that it cannot read, the push and the pass are complete, the cache directory is as before, and each but the first gives one note | `TestS3Helper_marksOpenTheCacheOnlyWhenItExists` |
| A fork entry carries the check of its own commit; a denial writes none and deletes a domain check, no fact keeps the check before until 90 days, also of another pack version, a shared 12-character prefix gets none, also with a ref of that name, the lock writes none and the key off deletes the area; a source of the facts that fails gives one note | `TestForkArea_checks`, `TestForkArea_sharedPrefixGetsNoCheck`, `TestSiteForks_factsFailureGivesOneNote` |
| A pass builds from a listing of the refs made after its marker check, so a push of another clone between the refs of the helper and the check is in the index of that pass, and the marker does not hide it | `TestSitePass_markerOverTheListingOfThePass` |
| A `gitsocial push` to an s3 remote whose later transfer fails runs its site step over the refs that the earlier transfers sent, prints the site line before the error, and exits with the error | `TestPush_failedLaterTransferRunsTheSiteStep` |
| `push --site-only` puts back a shell file that the bucket lost, also when the marker matches | `TestSitePass_siteOnlyRepairsTheShell` |
| With the pages on, `index.html` is the generated front page after a plain `git push`, a `gitsocial push` and `push --site-only` | `TestSitePass_frontPageOfEachEntry` |
| One `gitsocial push` runs one site pass, in its site step, so it lists the fork area one time and its helper opens no cache; a plain `git push` runs the pass in the helper, which opens the cache for the records only when its file exists at the present version | `TestPush_oneForkPassForOnePush`, `TestS3Helper_marksOpenTheCacheOnlyWhenItExists` |
| The page reads a time, a reference, a quoted text and a type of a message only through `core/resolve` and `core/protocol`, and the app only through `GSR`: a source gate refuses a hand reader in `library/core/site` and in each script asset of the app, outside one listed line of the page entry | `TestLibrary_siteReadsThroughResolve`, `unit_one_reader.js` |
| The adopted bit names the repository of the `RefKey` of `adopts`, normalized, and an `adopts` that names no commit by `RefKey` shows no bit | `TestSitePageAdoptedBit_refKey`, `unit_parity.js` |
| Each step of a pass, from the write of the bucket HEAD and the listing of the refs to the check of a pending items index and the marker, is called from `sitePass` alone, the upload of the shell from `sitePass` and `ensureSiteShell` alone, `sitePass` from the hook and the site step alone, and an entry calls no function of the package other than `readPassInputs`, `sitePass` and the named readers. Known limit: `siteVersion` is not a step, because the page writer and the probe of a site also read the version of the shell; the write of the dumb HTTP files (`objstore.LogDumbTransportInfo`) is not a step, because the remote helper also writes them on each push that moves a ref, before the hook; a step through a function value or in a package-level function literal passes | `TestLibrary_oneSitePass` |
| A pass with a failed write of an item index stamps no skip marker, and the next pass brings the index to its ref | `TestSitePass_itemsErrorWithholdsTheMarker` |
| `push --site-only` deletes the item index of a data branch that the bucket lost, as the hook does | `TestSitePass_deletedBranch`, `TestPush_deletedDataBranchLosesItsItems` |
| `stats.json` holds the commits of the default branch of the bucket, also from a checkout of another branch | `TestSitePass_statsOfTheDefaultBranch` |
| A hook pass whose transfer did not write `refs.json` writes it from a listing, as the site step does, before the marker | `TestPostPushMaintenance_FailedManifestIsWrittenByThePass` |
| The skip digest covers the ETag of each ref key and of `HEAD`, so it changes when a ref changes its value; the test bucket of the CLI gives the ETag in its list answer | `TestS3Fixture_digestFollowsAnObject` |

| Artifact | Writer | Reader | Guard |
|---|---|---|---|
| `.gitsocial/refs.json` | the helper, before and after each transfer that moves a ref; the site step, and the hook after a failed write of the helper, when the marker does not match | the app, a client that cannot list, the helper | compare-and-swap on its ETag ([S3.md](S3.md#anonymous-reads)) |
| `info/refs`, `objects/info/packs` | the helper, on each transfer that moves a ref and runs the maintenance; the site step, when the marker does not match | stock git over dumb HTTP; the app and the helper also read `objects/info/packs` | none; not written to a thin bucket |
| `objects/pack/`, the pack map, `.gitsocial/pack-state.json` | the helper: the upload of a large push and the seal | git, the helper, the app | `pack-state.json` by compare-and-swap ([S3.md](S3.md#sealing)) |
| `HEAD` | the helper, with no `gitsocial.pushSite` guard, on the first push and when it names a `gitmsg/*` branch, and its repair of a `HEAD` that names an absent ref; the site step, after its guard and before the marker check, when the bucket has the default branch of the workspace and `HEAD` names another branch | git, the code index and the front page of each pass, the skip digest | the site step: `publish`, and no write to a thin bucket |
| `index.html` | the shell upload of a pass that is not skipped, when the shell version of the bucket is not that of the binary; the front page of the page layer | the browser | `publish`; the page layer owns it while it is effective |
| `.gitsocial/site/version`, `.gitsocial/site/shellprev` | the shell upload | the shell check, the sweep of the old shell, the probe of a site | `publish` |
| `site-config.json`, `pm-config.json`, `tags.json` | each pass that is not skipped | the app | `publish` |
| `items/<ext>/`, `bodies/<ext>/`, `items/code/`, `bodies/code/` | each pass; the manifest of each is written last | the app, the page layer | `publish` |
| `pages.json` and the pages | each pass that is not skipped and has a complete item index | the app, the browser | `publish`, `pages` and `url` |
| `counts.json` | each pass that is not skipped and has a complete item index, before the marker; with the pages on, only a page pass that finds a change | the sidebar of the app | `publish` |
| `avatars/`, `avatars.json` | each pass, from the avatar store of its cache directory; `gitsocial import avatars` | the app, the page layer | `publish` for the push |
| `verified.json` | each pass, from the cache of the pusher: the open cache of `gitsocial push`, and in the helper only a cache of the present version | the app, the next pass | `publish`; no write to a thin bucket; a read, a merge and a plain PUT |
| `stats.json` | each pass that is not skipped, from the local object database | the analytics of the app | `publish` |
| `.gitsocial/forks/` | each pass | the app | `publish` and `forkPullRequests`; the `lock` key |
| `.gitsocial/site/push-state` | each pass, last, only after a complete pass | the next pass | a wrong or absent marker costs one pass |

`publish` in the guard column is the `publish` of the config ref of the bucket with the override of the remote; a thin bucket gets no write of a site key. Each writer of a site key in the hook of the helper also needs `gitsocial.pushSite`, which `--no-site` sets to `false`; `refs.json`, `info/refs`, the packs and the `HEAD` of the helper do not read it. With `pages` on, a reader sees the shell `index.html` during a pass that uploads a new shell, until the page step writes the front page again.
