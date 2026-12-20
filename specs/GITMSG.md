# GitMsg Core Protocol Specification

GitMsg is a decentralized messaging protocol using Git commits as message containers.

A message is a commit that carries its metadata in a `GitMsg:` trailer [[§1](#1-messages)]. An extension defines the message types of one domain, such as posts or issues, and stores its messages on its own branch [[§3](#3-configuration-identity-and-extensions)]. A list names the repositories that a user follows [[§2](#2-lists)]. Mutable state, such as lists and configuration, is stored in refs under `refs/gitmsg/`.

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119, RFC 8174) when, and only when, they appear in all capitals, as shown here.

This document names an implementation by its role in an operation. A writer is an implementation that creates a message, writes a ref under `refs/gitmsg/`, or stores an artifact that a message names; the checks that it makes before the write are part of that role. A reader is an implementation that fetches messages and refs, validates them, resolves them, stores them, or shows them to a user. One implementation can have the two roles, and a requirement binds it only in the role that the requirement names.

## 1. Messages

Messages are immutable Git commits. A message is a commit with a `GitMsg:` trailer, and a regular commit is a commit without one. The social extension reads a regular commit as a `post` [[GITSOCIAL.md §1.1](GITSOCIAL.md#11-types)].

### 1.1. Basic Structure

```
[<subject-line>]

[<message-body>]

GitMsg: ext="<extension>"; [field-name="value"]; v="<version>"

GitMsg-Ref: ext="<extension>"; author="<author>"; email="<email>"; time="<timestamp>"; [field-name="value"]; ref="<reference>"; v="<version>"
 > Referenced content on each line
```

GitMsg uses standard git trailers (`git-interpret-trailers(1)`). The `GitMsg:` trailer is the header and carries message metadata. `GitMsg-Ref:` trailers carry reference sections with quoted content as continuation lines (lines starting with a space).

### 1.2. Header Requirements

The `GitMsg:` trailer MUST use semicolon-separated `field="value"` pairs as its value. All field values MUST be UTF-8 encoded (RFC 3629). A field value, in the header and in a reference section [[§1.3](#13-reference-sections)], MUST NOT contain a `"`, a line feed or a carriage return.

The `GitMsg:` trailer MUST contain `ext` (extension namespace) and `v` (protocol version) fields. Extensions with message types MUST include a `type` field. Third-party extensions MAY include `ext-v` (extension version) for compatibility tracking. Extension-specific fields are OPTIONAL.

Field order in the `GitMsg:` trailer value MUST be:
1. `ext` (REQUIRED, first); `ext-v` (if present, immediately after `ext`)
2. `type` (if present)
3. `edits` (if present)
4. `accepts` (if present)
5. `adopts` (if present)
6. `retracted` (if present, boolean modifier for `edits`)
7. Origin fields in alphabetical order (if present): `origin-author-email`, `origin-author-name`, `origin-platform`, `origin-time`, `origin-url`
8. Extension-specific fields and `labels` in the order defined by the extension (alphabetical by default). Extensions SHOULD order fields for human readability since headers appear in git commit messages — group related fields and lead with the most important (e.g., state first, categorization last).
9. `v` (REQUIRED, last)

Extensions SHOULD include semantic reference fields in the `GitMsg:` trailer for performance and searchability. A reference section [[§1.3](#13-reference-sections)] for a header reference field is OPTIONAL unless this document or the extension requires it. When a message has one, its `ref` value MUST match the value of the header field.

### 1.3. Reference Sections

Reference sections use `GitMsg-Ref:` trailers. Referenced content MUST appear as continuation lines [[§1.4](#14-trailer-block-structure)].

References use `<type>:<value>` format, and `commit` and `file` references can have an `@<branch>` suffix. On a `file` reference the branch suffix is REQUIRED. On a `commit` reference the branch suffix is OPTIONAL: it represents the branch context at time of reference (historical, can become stale), and it is a hint, not a part of the identity of the commit. A writer SHOULD add it when the target is on a different branch than the message. A reference is remote or local:
- Remote: `<repository-url>#<type>:<value>[@<branch>]` (e.g., `https://github.com/user/repo#commit:abc123456789@main`)
- Local: `#<type>:<value>[@<branch>]` (e.g., `#commit:abc123456789@main`)

A local reference MUST be resolved in the repository that contains the message.

Repository URLs MAY use the `s3` scheme and MUST use the form `s3://<endpoint-host>/<bucket>/<prefix>` (e.g., `s3://s3.example.com/bucket/repo`).

A reader MUST recognize the following core reference types:
- `commit:<hash>[@<branch>]` - Git commit, with its branch context if present (hash MUST be exactly 12 characters)
- `branch:<name>` - Git branch (no branch suffix)
- `tag:<name>` - Git tag (no branch suffix)
- `file:<path>@<branch>` - File at branch HEAD
- `file:<path>@<branch>:<ref>` - File at specific commit/tag
- `file:<path>@<branch>:L<n>` - File at specific line
- `file:<path>@<branch>:L<n>-<m>` - File at line range
- `list:<id>` - List [[§2](#2-lists)] (no branch suffix)

`GitMsg-Ref:` trailers MUST include the following fields:
- `ext`: Extension name
- `author`: Name of the author that the referenced message shows
- `email`: Email of the author that the referenced message shows
- `time`: Time that the referenced message shows, in RFC 3339 format
- `ref`: Reference with proper commit hash
- `v`: Protocol version

A writer MUST take each of `author`, `email` and `time` from the first of these sources that has it: the origin fields [[§1.9](#19-origin)] of the referenced message, the `GitMsg-Ref:` section of the message that it adopts [[§1.5](#15-versioning)], its commit. When the origin has `origin-author-email` and no `origin-author-name`, `author` is a handle of that email: `@` and the login of a GitHub no-reply address (`12345+octocat@users.noreply.github.com` gives `@octocat`), else `@` and the part of the email before its first `@`, else `@` and the full email when that part is empty. The section of an accepted proposal [[§1.5](#15-versioning)] holds the author name, the author email and the time of the commit of the proposal. These fields and `ref` enable traceability, decentralization, and message reconstruction without requiring commit fetches. `GitMsg-Ref:` trailers MAY include a `type` field to describe the referenced message type. Third-party extensions MAY include `ext-v` (extension version) for compatibility tracking.

Field order in `GitMsg-Ref:` trailer values MUST be:
1. `ext` (REQUIRED, first)
2. `type` (if present)
3. `author` (REQUIRED)
4. `email` (REQUIRED)
5. `time` (REQUIRED)
6. Extension-specific fields in alphabetical order (extensions MAY define exceptions)
7. `ref` (REQUIRED)
8. `v` (REQUIRED, last)

Extensions MAY add extension-specific metadata fields to `GitMsg-Ref:` trailers. These fields provide contextual information about the referenced message without requiring content parsing. Extension-specific fields:
- SHOULD be small structured values (strings, numbers, booleans)
- SHOULD represent immutable or stable metadata (file paths, line numbers, status at time of reference)
- MUST be declared in the extension manifest's `fields` array [[§3.5](#35-manifest)]
- can become stale (they represent state at time of reference, not current state)

When multiple `GitMsg-Ref:` trailers reference a dependency chain, references SHOULD be ordered with the most immediate dependency first and the root/original last.

### 1.4. Trailer Block Structure

All `GitMsg:` and `GitMsg-Ref:` trailers MUST appear in a single contiguous trailer block at the end of the commit message, separated from the body by a blank line. The `GitMsg:` trailer MUST appear first, followed by `GitMsg-Ref:` trailers. A writer MUST NOT write a subject or body with a line that starts with `GitMsg: `, because a reader takes the first such line as the header.

Continuation lines (quoted content) MUST start with a space followed by `> ` (e.g., ` > quoted text`). Blank lines within quoted content MUST use ` >` (space followed by `>`).

GitMsg trailers MAY coexist with standard git trailers (`Signed-off-by:`, `Co-authored-by:`, etc.) in the same trailer block.

### 1.5. Versioning

Messages MAY be edited or retracted using the `edits` field. The original is the first version of a message, and its commit hash is the canonical ID.

#### Edits and Retraction

- `edits` MUST reference the original message, not intermediate edits
- Edits MUST be stored on the same branch as the original message
- Edit commits MUST contain complete replacement content: a field that is absent from an edit has no value in the new version
- An edit MUST carry `type` with the value of the original. An edit MAY omit `adopts`, which keeps the value of the original
- An edit MAY omit the origin fields; the origin of the message stays that of its original [[§1.9](#19-origin)]
- The latest edit by the author timestamp of its commit is the current version; tie-breaker: commit hash lexicographically descending
- An edit whose original is not in the repository has no effect, and it is not a message of its own
- `retracted="true"` marks a message as retracted, and a reader SHOULD hide a retracted message from normal views
- Retracted messages MAY omit the `type` field

```
GitMsg: ext="social"; type="post"; edits="#commit:abc123456789@main"; v="0.1.0"
```

```
GitMsg: ext="social"; edits="#commit:abc123456789@main"; retracted="true"; v="0.1.0"
```

A reader MUST resolve a reference by locating the original commit, finding all same-repository edits (those whose repository equals the original's), and returning the latest (or retracted state).

#### Proposals

A cross-repository edit (whose repository differs from the original's) is a "proposal" and MUST NOT change resolved state. The owner, the repository of the original:

- MAY accept a proposal by authoring a same-repository edit carrying `accepts="<proposal-ref>"`; the accepting edit resolves normally and SHOULD carry a matching `GitMsg-Ref:` snapshot preserving the proposer's identity and content
- MAY decline a proposal by publishing a marker at `refs/gitmsg/core/declines/<hash>` whose subject is the proposal ref. `<hash>` is a 12-character hexadecimal key that the writer derives from the proposal ref. The ref name is only a key, and the subject carries the proposal ref

A proposal with neither is pending. An accepting edit MUST take precedence over a decline marker for the same proposal.

```
GitMsg: ext="pm"; type="issue"; edits="#commit:abc123456789@gitmsg/pm"; accepts="https://github.com/alice/fork#commit:def456789abc@gitmsg/pm"; v="0.1.0"
```

#### Adoption

A repository MAY adopt a message from another repository, typically one of its registered forks [[§3.1](#31-core-configuration)], by authoring a copy on its own branch for the extension, carrying `adopts="<original-ref>"`:

- The copy MUST contain complete content and MUST carry a `GitMsg-Ref:` trailer for the adopted message, preserving its author's identity
- Origin fields [[§1.9](#19-origin)] of the adopted message MUST be copied unchanged
- `adopts` MUST reference the adopted message's original, not an edit of it
- The copy is a new original: its own commit hash is its canonical ID, and later changes MUST be same-repository edits of the copy
- The copy MUST NOT change the adopted message's resolved state, and later edits of the adopted message in its own repository do not change the copy
- A repository SHOULD adopt a message of a repository it registers as a fork the first time it changes it, instead of authoring a cross-repository edit; a change to any other repository's message stays a proposal
- A repository MUST NOT adopt the same original twice

```
GitMsg: ext="pm"; type="issue"; adopts="https://github.com/alice/fork#commit:def456789abc@gitmsg/pm"; state="open"; assignees="bob@example.com"; v="0.1.0"
GitMsg-Ref: ext="pm"; type="issue"; author="Alice"; email="alice@example.com"; time="2025-01-20T10:00:00Z"; ref="https://github.com/alice/fork#commit:def456789abc@gitmsg/pm"; v="0.1.0"
 > Crash on startup
```

### 1.6. Mentions

Mentions reference a person within message content using the syntax `@<email>` where `<email>` is a valid address per RFC 5322 `addr-spec`. The leading `@` distinguishes mentions from plain email addresses in text.

Mentions MAY appear in subject lines and message bodies of any extension's messages.

- A reader MUST recognize `@<email>` patterns in message bodies and subject lines
- `@@<email>` is an escaped mention and MUST NOT be treated as a mention; a reader SHOULD render it as literal `@<email>`

### 1.7. Labels

Messages MAY include a `labels` field containing comma-separated scoped values in `<scope>/<value>` format (e.g., `labels="kind/feature,priority/high"`). Labels provide categorization and filtering across extensions.

- Label format: `^[a-z]+/[a-zA-Z0-9._-]+$`
- Labels are a core field: available to all extensions without manifest declaration
- Extensions define the position of `labels` within their field order

Messages MAY use `vocab/<name>` labels to declare a formal taxonomy, with `<name>/*` labels carrying terms from that taxonomy (e.g., `vocab/dewey,dewey/005.8`).

### 1.8. Commit Trailers

Regular commits (without `GitMsg:` trailers) MAY use git trailers to reference GitMsg messages. A reader MUST recognize these trailer keys:

- `Fixes:`, `Closes:`, `Resolves:`, `Implements:` — closing references
- `Refs:` — non-closing reference

Trailer values MUST be a GitMsg reference, a URL, or an opaque external identifier (e.g., `PROJ-123`). Each reference MUST use a separate trailer line. A reader SHOULD scan for trailers containing GitMsg references during fetch and surface them in the referenced message's activity.

Closing trailers MUST NOT trigger state changes. Only structured GitMsg messages (e.g., pull requests with `closes` field) control message state. A reader MAY ignore unresolvable external identifiers.

### 1.9. Origin

Messages MAY include origin fields to indicate content imported from external platforms. Origin fields provide machine-readable provenance metadata and are OPTIONAL.

Available origin fields:
- `origin-author-email`: Author email address on the source platform (e.g., `alice@example.com`)
- `origin-author-name`: Author display name on the source platform (e.g., `Alice Smith`)
- `origin-platform`: Source platform name (e.g., `github`, `gitlab`)
- `origin-time`: Creation timestamp on the source platform in RFC 3339 format
- `origin-url`: URL of the content on the source platform

All origin fields are OPTIONAL and independent. A writer SHOULD include `origin-url` when available for traceability. The origin of a message is the origin of its original. Origin fields on an edit give the author and the time of that edit on the source platform.

```
GitMsg: ext="pm"; type="issue"; origin-author-email="alice@example.com"; origin-author-name="Alice Smith"; origin-platform="github"; origin-time="2025-01-06T10:30:00Z"; origin-url="https://github.com/user/repo/issues/42"; state="open"; v="0.1.0"
```

## 2. Lists

A list names the repositories that a user follows. Lists are mutable collections stored under `refs/gitmsg/<extension>/lists/<id>/`: one ref for the metadata and one ref per member, so that concurrent additions from several clones do not collide.

The metadata MUST be stored at `refs/gitmsg/<extension>/lists/<id>/_meta`. Each update MUST create a new commit whose message is the complete metadata as JSON (RFC 8259):

```json
{
  "version": "0.1.0",
  "id": "reading",
  "name": "Reading",
  "source": "https://github.com/alice/lists#list:reading"
}
```

The metadata MUST include: `version`, `id` (matching `[a-zA-Z0-9_-]{1,40}`), `name`.

The metadata MAY include: `source` (reference to source list, `<url>#list:<id>`). A list with `source` follows the changes of the source list.

A member reference is a repository URL with a branch, in the form `<url>#branch:<branch>` (e.g., `https://github.com/user/repo#branch:main` or `git@github.com:owner/repo#branch:main`). Each member MUST be stored at `refs/gitmsg/<extension>/lists/<id>/items/<hash>`, where `<hash>` is the first 12 hexadecimal characters of the SHA-256 (RFC 6234) of the member reference. The commit message of the ref MUST be the member reference:

```
https://github.com/user/repo#branch:main
```

To remove a member, a writer MUST add a commit with an empty message to the ref of the member, with the current tip as its parent. The writer MUST NOT delete the ref, because a fetch does not transfer a ref deletion. A ref whose tip has an empty message is not a member. To add the member again, a writer MUST add a commit whose message is the member reference.

To delete a list, a writer MUST add a commit with an empty message to the metadata ref in the same way. A list whose metadata ref has an empty message does not exist.

### 2.1. All-Branch Following

Member references MAY use `#branch:*` to follow all branches. When fetching a `*` repository, a reader MUST store each commit with its actual refname rather than a single hardcoded branch.

```
https://github.com/user/repo#branch:*
```

## 3. Configuration, Identity and Extensions

Extensions define message types and operations. A message declares its extension in the `ext` field of its `GitMsg:` trailer [[§1.2](#12-header-requirements)]. The core configuration and identity verification, which apply to all extensions, are in [§3.1](#31-core-configuration) and [§3.2](#32-identity-verification). The rules for an extension are in [§3.3](#33-extension-requirements) to [§3.5](#35-manifest).

### 3.1. Core Configuration

Core protocol configuration MUST be stored at `refs/gitmsg/core/config` as JSON. A writer MAY store arbitrary keys.

A registered fork is a repository with a ref at `refs/gitmsg/core/forks/<hash>`. The commit message of the ref MUST be the repository URL of the fork. `<hash>` is a 12-character hexadecimal key that the writer derives from the URL. The ref name is only a key, and the commit message carries the URL. To remove a fork, a writer MUST add a commit with an empty message to its ref, as for a list member [[§2](#2-lists)].

### 3.2. Identity Verification

A binding is the `(signing key, author email)` pair of a commit. An attestation source is an external authority that attests bindings. A signed commit is "verified" when a source attests its binding. Verification is a property of the binding, not of an individual commit: once a `(key, email)` binding is verified, every signed commit matching that binding is verified.

The verified state of a commit covers the git author and the content of that commit only. A reader MUST NOT show as verified an author that is not the git author of the verified commit (an origin author [[§1.9](#19-origin)], the author of an adopted message [[§1.5](#15-versioning)]), and MUST NOT show the content of an edit as verified from the commit of another version.

A reader MUST NOT reject unsigned commits; unsigned commits are unverified. A reader MUST check the signature of a commit before it reads the binding of the commit, and a commit whose signature the reader cannot check is unverified. A reader MAY consult any number of attestation sources; sources attest the binding independently. A binding is verified when at least one source attests it, and a reader MUST NOT treat a negative response from one source as evidence against another.

This protocol defines one attestation source: the domain-owner well-known endpoint. For commits whose author email is on a domain the user controls, a reader MAY fetch `https://<domain>/.well-known/gitmsg-id.json`. The response MUST be a JSON document of the form:

```json
{
  "identities": {
    "<local-part>": {
      "key": "ssh-ed25519 AAAAC3...",
      "repo": "https://example.com/user/repo"
    }
  }
}
```

Each entry MUST contain `key`; `repo` is OPTIONAL.

A document fetched from host `<host>` attests bindings at `<host>` only. A reader MUST NOT treat such a document as attesting a binding at any other domain. The binding is verified when the document contains an entry whose `<local-part>` matches the local part of the author email and whose `key` matches the commit's signing key.

If the email's exact host has no document, a reader MAY apply a single mail-subdomain fallback: for an email at `<prefix>.<parent>` where `<prefix>` is one of `mail`, `email`, `smtp`, `imap`, `pop`, or `mx`, the document at `<parent>` MAY also attest the binding at `<prefix>.<parent>`. A reader MUST NOT walk more than one level up, and MUST NOT apply the fallback when `<parent>` contains no dot (which would attempt fetches against TLDs).

A reader MAY consult additional attestation sources, such as forge-published key/UID mappings or forge commit-verification APIs. The conventions of those services are defined by their providers and are out of scope for this specification.

### 3.3. Extension Requirements

- An extension MUST store its lists and its configuration under `refs/gitmsg/<extension-name>/`. Its messages are on its content branch [[§3.4](#34-content-branch)]
- An extension MUST store its configuration at `refs/gitmsg/<extension-name>/config` as JSON
- A reader SHOULD handle unknown extensions gracefully

The name of a first-party extension (`social`, `pm`, `review`, `release`, `memo`) MUST use the form `<name>`. The name of a third-party extension MUST use the form `<vendor>/<name>`. `<vendor>` MUST NOT be `core`, `social`, `pm`, `review`, `release` or `memo`.

### 3.4. Content Branch

Messages with a `GitMsg:` trailer MUST be stored on the `gitmsg/<extension-name>` branch, the content branch of the extension. A reader MUST ignore a message of the extension that is on another branch.

Exception: `social` messages MAY be stored on any branch [[GITSOCIAL.md §2](GITSOCIAL.md#2-lists) and [§3](GITSOCIAL.md#3-configuration)].

### 3.5. Manifest

The manifest of an extension declares its name, its message types and its fields. It is a part of the specification of the extension, and it is not stored in a repository. A message of a different extension is read with its `ext` field and the manifest of that extension.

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

Extension manifests MUST include: `name` (the extension name, see 3.3), `version` (semver), `description`.

Extension manifests MAY include: `display` (human-readable name), `types` (array of valid values for the `type` field), `fields` (array of extension-specific field names for both `GitMsg:` and `GitMsg-Ref:` trailers).

Core fields (`type`, `author`, `email`, `time`, `ref`, `edits`, `accepts`, `adopts`, `retracted`, `labels`, `origin-author-email`, `origin-author-name`, `origin-platform`, `origin-time`, `origin-url`) are available to all extensions and do not need to be declared in the manifest.

## 4. Normative References

- BCP 14: RFC 2119, "Key words for use in RFCs to Indicate Requirement Levels", and RFC 8174, "Ambiguity of Uppercase vs Lowercase in RFC 2119 Key Words"
- RFC 3339: "Date and Time on the Internet: Timestamps"
- RFC 3629: "UTF-8, a transformation format of ISO 10646"
- RFC 5322: "Internet Message Format"
- RFC 6234: "US Secure Hash Algorithms (SHA and SHA-based HMAC and HKDF)"
- RFC 8259: "The JavaScript Object Notation (JSON) Data Interchange Format"
- `git-interpret-trailers(1)`: https://git-scm.com/docs/git-interpret-trailers

## Appendix: Validation

- Header trailer: `^GitMsg: (.*)$`
- Reference trailer: `^GitMsg-Ref: (.*)$`
- Continuation line: `^ > .*$` or `^ >$`
- Required Fields: `ext="[a-z][a-z0-9_-]*(/[a-z][a-z0-9_-]*)?"`, `v="\d+\.\d+\.\d+"`
- Optional Fields: `ext-v="\d+\.\d+\.\d+"` (for third-party extensions)
- Versioning Fields: `edits="<reference>"`, `accepts="<reference>"`, `adopts="<reference>"`, `retracted="true"` (boolean, requires `edits`)
- Origin Fields: `origin-author-email="<email>"`, `origin-author-name="<name>"`, `origin-platform="<string>"`, `origin-time="<RFC 3339>"`, `origin-url="<URL>"`
- Extension Name: `^[a-z][a-z0-9_-]*(/[a-z][a-z0-9_-]*)?$` (second segment for third-party extensions)
- Version: `^\d+\.\d+\.\d+$`
- Repo Prefix (HTTPS): `^https?://[^#]+#`
- Repo Prefix (SSH): `^git@[^:]+:[^#]+#`
- Reference (commit): `#commit:[a-f0-9]{12}(@[a-zA-Z0-9/_.-]+)?`
- Reference (branch): `#branch:[^\s#]+`
- Reference (tag): `#tag:[^\s#]+`
- Reference (file): `#file:[^@\s]+@[a-zA-Z0-9/_.-]+(:(L\d+(-\d+)?|[a-zA-Z0-9/_.-]+))?`
- Reference (list): `#list:[^\s#]+`
- Label: `^[a-z]+/[a-zA-Z0-9._-]+$`
- List Names: `^[a-zA-Z0-9_-]{1,40}$`
- Namespace: `^refs/gitmsg/[a-z][a-z0-9_-]*/.*$`
- Mention: `@([a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,})`
- Trailer key: `^(Fixes|Closes|Resolves|Implements|Refs):$`
- Trailer line: `^(Fixes|Closes|Resolves|Implements|Refs): .+$`
- Identity key (SSH): `^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)) [A-Za-z0-9+/=]+$`
- Identity key (GPG): `^gpg:[A-Fa-f0-9]{16,40}$`
- DNS well-known: `https://<domain>/.well-known/gitmsg-id.json`

## Appendix: Examples

### Minimal Message

A commit without a `GitMsg:` trailer. The social extension reads it as a `post` [[GITSOCIAL.md §1.1](GITSOCIAL.md#11-types)]:

```
Hello world!
```

### Message with Reference

```
This is a response

GitMsg: ext="social"; type="comment"; original="https://github.com/user/repo#commit:abc123456789@main"; v="0.1.0"
GitMsg-Ref: ext="social"; author="Alice"; email="alice@example.com"; time="2025-01-06T10:30:00Z"; ref="https://github.com/user/repo#commit:abc123456789@main"; v="0.1.0"
 > Original message content
```

### Cross-Extension Example: PM + Review Integration

Extensions can reference each other's messages to create integrated workflows.

Step 1 - Create issue (pm extension):

```
Add dark mode support

Users can toggle between light and dark themes in settings.

GitMsg: ext="pm"; type="issue"; state="open"; labels="kind/feature,priority/high"; v="0.1.0"
```

Regular commit referencing the issue via trailer:

```
Implement theme toggle component

Refs: #commit:abc123456789@gitmsg/pm
```

Step 2 - Create pull request that closes the issue (review extension):

```
Add dark mode support

Implements theme toggle with system preference detection.

GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; base-tip="f1e2d3c4b5a6"; head="#branch:dark-mode"; head-tip="a1b2c3d4e5f6"; closes="#commit:abc123456789@gitmsg/pm"; reviewers="bob@example.com"; v="0.1.0"
```

Step 3 - Merge PR (auto-closes the linked issue):

```
Add dark mode support

Implements theme toggle with system preference detection.

GitMsg: ext="review"; type="pull-request"; edits="#commit:def456789abc@gitmsg/review"; state="merged"; base="#branch:main"; base-tip="f1e2d3c4b5a6"; head="#branch:dark-mode"; head-tip="a1b2c3d4e5f6"; closes="#commit:abc123456789@gitmsg/pm"; merge-base="f1e2d3c4b5a6"; merge-head="a1b2c3d4e5f6"; reviewers="bob@example.com"; v="0.1.0"
```

### Imported Message with Origin

Content imported from external platforms uses origin fields for provenance:

```
Add dark mode support

Users can toggle between light and dark themes in settings.

GitMsg: ext="pm"; type="issue"; origin-author-email="alice@example.com"; origin-author-name="Alice Smith"; origin-platform="github"; origin-time="2025-01-06T10:30:00Z"; origin-url="https://github.com/user/repo/issues/42"; state="open"; labels="kind/feature,priority/high"; v="0.1.0"
```
