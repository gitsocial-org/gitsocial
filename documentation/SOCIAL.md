# Social Extension

Posts, comments, reposts and quotes are commits ([GITSOCIAL.md](../specs/GITSOCIAL.md)), written to the `gitmsg/social` branch unless `init` names another. The timeline is the union of the lists a workspace follows.

[Initialize](#initialize) · [Post](#post) · [Blog](#blog) · [Lists and timeline](#lists-and-timeline) · [Followers](#followers) · [Reference](#reference) · [Rules](#rules)

## Initialize

```
gitsocial social init [-b <branch>]
gitsocial social config get|set|list
```

`init` is idempotent. It creates `refs/gitmsg/social/config` and the `gitmsg/social` branch. `-b` names the branch that `post`, `comment`, `repost` and `quote` write to. A second `init` keeps the config, and with `-b` it changes only the branch.

On each branch that the timeline reads, a commit without a `GitMsg:` trailer is a post, so a plain `git commit` is also a post. Commits with a trailer are comments, reposts, quotes, edits or retractions.

## Post

```
gitsocial social post "Hello world" [-l kind/note]
gitsocial social comment <ref> "Great idea!"
gitsocial social repost <ref>
gitsocial social quote <ref> "Worth reading:"
gitsocial social edit <ref> "Updated text"
gitsocial social retract <ref>
```

The `original` of a comment is the root post of the thread, and a nested reply adds `reply-to` for its parent. Edits and retractions use core versioning, and the latest version has priority. `social edit` keeps the labels of the post; `--labels` replaces them, and `--labels ""` removes them.

## Blog

A blog uses one branch and has no `gitmsg/social` branch.

```
gitsocial social init -b main
git commit -m "Hello world"                 # a plain commit on main is a post
gitsocial social post "A shorter note"
gitsocial social edit <ref> "Updated text"
gitsocial social retract <ref>
```

`edit` and `retract` write to the branch that the post is on; for a blog, this is `main`. A follower names that branch with `list add -b main`, or lets `list add` record the repository's default branch.

## Lists and timeline

A list is a named set of repositories. The timeline shows posts from every list, or from one list with `-l`.

```
gitsocial social list create following
gitsocial social list add following https://github.com/user/repo [-b <branch> | --all-branches]
gitsocial social list remove following https://github.com/user/repo
gitsocial social list show [following]
gitsocial social list ls
gitsocial social list delete following
gitsocial social list repo <repo-url>       # the lists a remote repository publishes
gitsocial social timeline [-l following] [-r <repo-url> [-b <branch>]] [-n 50]
gitsocial social fetch                      # every repository in every list; `gitsocial fetch` does this and more
```

`list add` refuses a URL with a `#`, such as `<url>#branch:*`: give the branch with `--branch` or `--all-branches`. With no `--branch` and no `--all-branches`, `list add` reads the default branch from the URL as you type it, one time; it stores the URL, and each later fetch uses the stored URL. A push sends the stored URL, so its user information is removed, except for an ssh URL, and the command prints `credentials in the URL are not stored: use a git credential helper`. An add of a member that older code stored with user information stores it again without it, on its own branch. `list remove` accepts each form of the URL, because GitSocial compares URLs by identity. A repository is in a list one time, on one branch or on all branches. `list remove` and `list delete` reach the remote on the next `gitsocial push`. The timeline reads the branch that the member names, the `gitmsg/social` branch of the repository, and all branches of the workspace. `timeline -r` shows the posts of one repository: a URL, or `my` or `workspace` for this repository; `-b` reads one branch of it, and with no `-b` it reads all branches; `-r <url>@<branch>` is exit code 2 when the cache knows `<url>` and not the full text, so give the branch with `-b`. `timeline -l` takes the ID or the name of a list, and a list that the workspace does not have is exit code 1 with `list '<name>' not found`.

In the TUI, the Repository view reads all branches of a repository unless a branch is picked. My Branches in the navigation, or `b` on a repository, lists the branches with their commit counts, and Enter opens one ([TUI-KEYS.md](TUI-KEYS.md#branches)). `c` on a repository or a branch opens its code: the tree of the branch, and each file with line numbers ([TUI-KEYS.md](TUI-KEYS.md#code)). My Tags, or `t`, lists the tags of the local clone with the commits since the previous tag, and Enter opens the release that names a tag ([TUI-KEYS.md](TUI-KEYS.md#tags)). `w` on My Repository shows the working tree: `s` and `u` stage and unstage a file, and `C` commits the index with a subject and a body ([TUI-KEYS.md](TUI-KEYS.md#changes)).

## Followers

A repository follows the workspace when one of its lists contains the workspace URL. GitSocial finds followers during a fetch, and a repository that removes the workspace from its lists is no follower after the next fetch. A followed repository that is a workspace of the same cache is read from its clone, so its lists count also before a push, and `fetch` prints its `=` line ([CLI.md](CLI.md#gitsocial-fetch)).

```
gitsocial social followers [--json]
```

## Reference

- Where social messages are stored is specified in [GITMSG.md §3.4](../specs/GITMSG.md#34-content-branch).
- Lists are at `refs/gitmsg/social/lists/<name>/`, one ref per member and metadata at `_meta` ([ARCHITECTURE.md](ARCHITECTURE.md#refs-and-keys)). A list with no `_meta` ref, or with a `_meta` that is not JSON, is not a list in the CLI, the TUI or the site.
- The timeline excludes retracted posts ([GITMSG.md §1.5](../specs/GITMSG.md#15-versioning)) and stale commits ([ARCHITECTURE.md](ARCHITECTURE.md#cache)). It sorts by effective timestamp, newest first, and imported content sorts by its origin time.
- The timeline shows an action as an entry at the time of the action; see [Timeline actions](#timeline-actions). The TUI words the entry as one line. The site shows the glyph of the item, the actor and the verb on the author line, then the subject of the item, with its text as the excerpt.
- The thread of an item lists its comments. A repost or a quote is an item of its own, and the counts of the item it names include it. A reply whose parent is retracted or absent shows at the first level of the thread.
- The comment, repost and quote counts of a card include only the items that are not retracted, so retracting a comment decreases the comment count. A comment also counts for each comment up its `reply-to` chain, so the card of a comment shows the count of the replies under it.
- A comment names the branch that its commit was on. After a merge moves the commit to another branch, its thread and its counts follow the commit, and a new comment names the branch that the commit is on now ([ARCHITECTURE.md](ARCHITECTURE.md#workspace-home-branch)).
- `gitsocial log` lists an item by its own type: a comment on a post is a comment, not a post. An entry names the actor of its commit: the person who adopted a copy, not the author of the original.
- A comment, a repost or a quote of an adopted copy stores the shown author and time of the copy, the author and the time of the original, in its reference section.
- Mentions, replies, comments and reposts of workspace posts create [notifications](NOTIFICATIONS.md#types).
- In the TUI, `S` opens the timeline ([TUI-KEYS.md](TUI-KEYS.md#social-extension)).

### Timeline actions

An action is derived from commits that exist already: an edit that changes a state or adds a person, or a review. No command writes an action.

| Action | Shown for | Source |
|---|---|---|
| `closed`, `reopened`, `canceled` | issue, milestone, sprint | an edit whose `state` differs from the version before it |
| `started`, `completed` | sprint | an edit that changes `state` to `active` or `completed` |
| `merged`, `closed`, `reopened` | pull request | an edit whose `state` differs from the version before it |
| `ready` | pull request | an edit that removes `draft="true"` from an open pull request |
| `approved`, `changes-requested` | pull request | a review with `review-state`; an edit of the review only when the value changes |
| `assigned` | issue | an edit whose `assignees` has an email that the version before it does not have |
| `review-requested` | pull request | an edit whose `reviewers` has an email that the version before it does not have |

- The version before an edit is the earlier version of the same repository by author time, then by hash.
- An edit has one action, in this order: a review state, a state change, `ready`, `assigned`, `review-requested`. An edit that closes an issue and assigns it shows `closed`.
- An edit with no `assignees` or `reviewers` field has an empty list. The lists are split at commas, and emails compare with no case of the ASCII letters. The entry does not name the person.
- An edit of text or labels, an edit that only removes a person, a retraction, an edit from another repository and a conversion to draft are not actions. A first version has no action other than a review: an issue that is created with assignees shows as the item.
- A merge that closes issues shows one entry that names them. The `closed` entry of an item is hidden when a merge by the same person who closed it, the actor compared by the [key of the person](ARCHITECTURE.md#the-key-of-a-person), names the item in `closes`, and the close is 0 to 60 seconds after the merge.
- Only the timeline shows an action entry, for all lists or for one list (`-l`). Issue, pull request and repository lists show items only, and a review shows there with its full text.
- The site derives an action only when the first version of the item is in the part of the history that the browser has loaded. Before that, it shows no entry for the edit.

## Rules

These are the rules of the code of this area; each row names its test. [ARCHITECTURE.md](ARCHITECTURE.md) has the rules that all areas share.

The thread and the counts of an item (GITSOCIAL.md 1.3) have one definition each, `resolve.Threads` and `resolve.InteractionCounts`, and `resolve.RefTarget` reads each reference. The static pages call them, and the site app calls `threads`, `interactionCounts` and `refTarget` in `gs-resolve.js`. `social.GetComments` and the counters of `social_interactions` are SQL. Two SQL statements count: one for the targets of a write, one for all targets after a fetch and a removal (`RecountAllInteractions`); `TestCacheEqualsResolve_social` holds the result of each to `resolve.InteractionCounts`, with no list of accepted cases: the count of a write in the given order, and the full count after the reconcile of the close of a fetch in each order of `testutil.ArrivalOrders`.

| Rule | Test |
|---|---|
| The members of a thread are the social items of type `comment` whose `original` names its root; a repost and a quote are root items that are counted, and a message of another extension is neither | `TestCorpus/threads.json`, `TestCorpus/interaction_counts.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `TestBuildSitePageThreads_threadsAndCounts`, `unit_resolve_adapters.js` |
| A reference names its target by a hash of 12 or more lowercase hex characters, cut to 12; the text after `@` is not read, also in the `reply-to` chain of the counts and of the thread reader | `TestCorpus/ref_target.json`, `TestCorpus/threads.json`, `TestCorpus/interaction_counts.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social` |
| A reply whose parent is absent, a member of another thread or in a `reply-to` cycle with it, has the root as its parent; a retracted parent stays its parent, and the readers of the cache, which leave a retracted row out, show the reply under the root | `TestCorpus/threads.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `TestSortThreadTree_absentParent`, `TestSortThreadTree_cycle`, `TestGetComments_retractedParentKeepsReply`, `TestBuildSitePageThreads_threadsAndCounts` |
| The reply chain of the thread view of a comment is the root, then each parent of `resolve.Threads`, a retracted one included, and above the root the chain of the root; an absent parent, a member of another thread and a `reply-to` cycle give the root | `TestCacheEqualsResolve_social`, `TestGetParentChain_absentParent`, `TestGetParentChain_cycle`, `TestGetParentChain_memberOfAnotherThread`, `TestGetParentChain_anotherBranchText` |
| The thread reader of the TUI post view lists the root and its comments, and no repost, quote or other item with `original` | `TestCacheEqualsResolve_social`, `TestFlows/PostThreadKeys` |
| After the retraction of a comment of its thread, the TUI post view loads the thread again, so the comment is not shown and the next `X` acts on the row that is then selected | `TestFlows/PostKeysActOnTheSelectedRow` |
| After a comment on a post or a reply to a comment through the TUI form, the post view and the timeline show the new comment count of each target, with no restart: the post view loads the thread again at the return, and the timeline loads at each return | `TestCommentForm_targetShowsTheNewCount` |
| A page shows the thread of a feedback on the page of its pull request, one level under the feedback, and the reply chip of the pull request counts each live feedback and the comments of its thread | `TestBuildSitePageThreads_feedbackThread` |
| A new comment writes the page of its root again, a new repost or quote also the page of the item it names, and a new edit the page of its item | `TestAffectedSitePageRoots_commentRepostEdit` |
| The page of a comment on the site and the thread view of a comment in the TUI list the same replies: the live comments whose `original` names it and those below it in the thread of its root, apart from the known limit of [STATIC-SITE.md](STATIC-SITE.md#invariants) | `TestCacheEqualsResolve_social`, `unit_resolve_adapters.js`, `unit_render_detail.js` |
| A retracted item counts for nothing; a live comment counts for its original and for each item up its `reply-to` chain, a retracted one included | `TestCorpus/interaction_counts.json`, `unit_resolve.js`, `TestCacheEqualsResolve_social`, `TestBuildSitePageThreads_threadsAndCounts`, `unit_resolve_adapters.js` |
| The thread reader takes the commit key of its reference from `resolve.RefKey`: the thread and the post of one reference name one item, also with a hint that `protocol.ParseRef` refuses, such as `@feature+x`, the thread of the hash of an edit is that of its item, the thread of a retracted root lists its comments, and a bare hash is `INVALID_REF` | `TestGetThread_hintThatParseRefRefuses`, `TestGetThread_hashOfAnEditGivesItsItem`, `TestGetThread_retractedRootKeepsItsComments` |
| `GetPost` of a reference that names no post gives `NOT_FOUND` with `post not found: <ref>`; a failed read of the cache gives `CACHE_ERROR` | `TestGetPost_referenceOfNoItem` |
| Each writer of a post, `CreatePost`, `CreateComment`, `CreateRepost`, `CreateQuote` and `EditPost`, returns the labels and the origin that `GetPost` gives for the post: the labels in sorted order with no duplicate, and for an edit the origin of the first version | `TestWriters_returnTheStoredLabelsAndOrigin` |
| The `--json` of a post has no second copy of its text, no workspace mark outside its display, no remote, no edit key, no flat editor fields and no directory: `Content` is the text as written and `Subject` and `Body` are its first line and the rest, each with no outer space (`protocol.SplitSubjectBody`), and `Display.IsWorkspacePost` is the mark, and `Editor` is the editor of the latest edit by another person, an object with `Name` and `Email` or `null`; the cache row of an edited post holds the repository and the hash of its edit, which the verification of the editor reads | `TestPostJSON_hasNoDeadKeys`, `TestEditPost_cacheHasTheEditKey`, `TestPostJSON_editorObject`, `TestGetPost_editorOfTheRow`, `TestPostJSON_keys`, `TestWriters_returnTheTextOfThePost` |
| The status gives its unpushed counts as `gitmsg.UnpushedCounts` under the keys `posts` and `lists`; a month of a window fetch and a fetched range of a repository are one `social.DateRange` with the keys `Start` and `End`; `social.FetchOptions` embeds `fetch.Options`, so each option of the core fetch is an option of the social fetch, and a fetch does not change the options of its caller | `TestStatusJSON_unpushedKeys`, `TestRepositoryJSON_rangeKeys`, `TestFetchOptions_embedsTheCoreOptions`, `TestFetch_keepsTheOptionsOfItsCaller`, `TestLibrary_noEqualStructTypes` |
| A post gives its original and its reply-to as `Original` and `ReplyTo`, a `protocol.ResolvedRef` or none: the original when its stored repository is valid and it has a hash, the reply-to when it has a repository and a hash; the key of each in a thread is made as the key of a post ID (`normalizedKey`), so a stored hash of more than 12 characters or a repository in another spelling names the same post, and each writer of a comment, a quote and a repost, and an edit of a comment, returns those that `GetPost` gives | `TestThread_orderAndDepthOfStoredRows`, `TestThread_referenceOfAnOlderRow`, `TestWriters_returnTheReferencesOfThePost`, `TestPostJSON_hasNoDeadKeys` |
| Each reader of the posts, `GetTimelinePosts`, `GetRepositoryPosts`, `GetListPosts`, `GetPost` and `GetThread`, marks a post whose signer key has a verified binding of its author | `TestPostReaders_markTheVerifiedAuthor` |
| On the site, a reply follows the reply it answers, and siblings are oldest first, then by hash, at a depth of at most `resolve.ThreadMaxDepth` | `TestCorpus/order_thread.json`, `TestCorpus/thread_max_depth.json`, `unit_resolve.js`, `TestBuildSitePageThreads_threadsAndCounts`, `unit_resolve_adapters.js` |

The thread of the cache readers (`social.GetThread`, `social.GetComments`) has the order of the site: a reply follows the reply it answers, and the replies of each depth go oldest first, then by hash (`social.sortThreadTree`, `TestSortThreadTree_oldestFirstThenHashAtEachDepth`). The TUI indents a reply at most 8 levels (`maxThreadDepth` in `tuisocial`).
