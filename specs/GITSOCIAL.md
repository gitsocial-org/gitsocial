# GitSocial Extension Specification

GitSocial is a social networking extension for the GitMsg protocol.

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119, RFC 8174) when, and only when, they appear in all capitals, as shown here.

The terms writer and reader are those of [GITMSG.md](GITMSG.md).

## 1. Messages

### 1.1. Types

Message types:
- `post`: Standard message
- `comment`: Response to content
- `repost`: Share without commentary
- `quote`: Share with commentary

A commit without a `GitMsg:` trailer is a `post`. A `post` requires a trailer only when it uses a field (e.g., `edits`, `retracted`, origin fields).

### 1.2. Fields

Subject line requirements:
- Reposts: `# <Author Name> @ <owner>/<repo>: <excerpt>` (remote) or `# <Author Name>: <excerpt>` (local)
- Comments/quotes: Subject line MUST contain user content

`GitMsg:` trailer fields:
- `original`: Reference to the message being commented on, reposted, or quoted. The target of a comment can be a message of a different extension (for example an issue [[GITPM.md §1.8](GITPM.md#18-comments)])
- `reply-to`: Reference to parent comment in nested discussions
- `labels`: MAY contain labels (core field)

Field order: `reply-to`, `original`, `labels`.

### 1.3. Reference Sections

A thread is a message (a post, or a message of a different extension) and the comments whose `original` references it.

Reference structure requirements:
- Comments: `original` field MUST reference the thread's first message, not intermediate comments
- Nested comments: MUST include both `reply-to` (parent comment) and `original` (first message) fields
- Reposts: MUST reference original posts (not other reposts) using `original` field
- Quotes: MUST NOT reference a repost
- A comment, repost or quote MUST carry a reference section [[GITMSG.md §1.3](GITMSG.md#13-reference-sections)] for each of its `original` and `reply-to` fields. An edit or a retraction MAY omit the reference sections

### 1.4. Editing and Retracting

Messages MAY be edited or retracted using core versioning [[GITMSG.md §1.5](GITMSG.md#15-versioning)]. An edit of a comment, repost or quote MUST carry `original` and `reply-to` with the values of the original message.

## 2. Lists

Lists define repositories to follow. Posts from repositories in lists appear in the timeline.

Repository entries use `<url>#branch:<branch>` format. `#branch:*` follows all branches [[GITMSG.md §2.1](GITMSG.md#21-all-branch-following)].

For each entry, a reader MUST read the named branch and the repository's `gitmsg/social` branch. On those branches, a commit without a `GitMsg:` trailer is a `post`, and a commit with a `GitMsg:` trailer whose `ext` is `social` is a social message.

## 3. Configuration

Configuration is stored at `refs/gitmsg/social/config`:

```json
{
  "version": "0.1.0"
}
```

Configuration MUST include: `version`.

Configuration MAY include: `branch`, the branch where the repository stores its social messages (default: `gitmsg/social`). The key is not a part of a list entry: a list entry for the repository names the branch [[§2](#2-lists)].

## 4. Manifest

```json
{
  "name": "social",
  "version": "0.1.0",
  "display": "GitSocial",
  "description": "Social networking extension for GitMsg",
  "types": ["post", "comment", "repost", "quote"],
  "fields": ["original", "reply-to"]
}
```

## Appendix: Examples

### Post

```
Hello world!
```

### Comment

```
Great idea!

GitMsg: ext="social"; type="comment"; original="https://github.com/user/repo#commit:abc123456789@main"; v="0.1.0"
GitMsg-Ref: ext="social"; type="post"; author="Alice"; email="alice@example.com"; time="2025-01-06T10:30:00Z"; ref="https://github.com/user/repo#commit:abc123456789@main"; v="0.1.0"
 > Original post content
```

### Nested Comment

```
I agree!

GitMsg: ext="social"; type="comment"; reply-to="#commit:def456789abc@main"; original="#commit:abc123456789@main"; v="0.1.0"
GitMsg-Ref: ext="social"; type="comment"; author="Bob"; email="bob@example.com"; time="2025-01-06T11:00:00Z"; ref="#commit:def456789abc@main"; v="0.1.0"
 > Parent comment
GitMsg-Ref: ext="social"; type="post"; author="Alice"; email="alice@example.com"; time="2025-01-06T10:30:00Z"; ref="#commit:abc123456789@main"; v="0.1.0"
 > Original post
```

### Repost

```
# Alice @ user/repo: Original content excerpt

GitMsg: ext="social"; type="repost"; original="https://github.com/user/repo#commit:abc123456789@main"; v="0.1.0"
GitMsg-Ref: ext="social"; type="post"; author="Alice"; email="alice@example.com"; time="2025-01-06T10:30:00Z"; ref="https://github.com/user/repo#commit:abc123456789@main"; v="0.1.0"
 > Original content
```

### Edit Post

```
Hello world! (updated)

GitMsg: ext="social"; type="post"; edits="#commit:abc123456789@main"; v="0.1.0"
```

### Retract Post

```
GitMsg: ext="social"; edits="#commit:abc123456789@main"; retracted="true"; v="0.1.0"
```

### Edit Comment

```
Great idea! I especially like the part about...

GitMsg: ext="social"; type="comment"; edits="#commit:def456789abc@main"; original="#commit:abc123456789@main"; v="0.1.0"
```
