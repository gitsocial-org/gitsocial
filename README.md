# <img src="documentation/images/gitsocial-icon-title.svg" alt="" width="52" height="65" align="absmiddle"> GitSocial

*Git-native collaboration platform*

---

GitSocial is a single open source binary (CLI, terminal UI and web UI) that stores issues, pull requests, releases, discussions and AI agent memory as git commits. It turns your repository into its own forge: every clone has the code and the collaboration, and any S3-compatible bucket can be its git remote and its static site.

[GitSocial.org](https://gitsocial.org) is hosted this way, as static files in a bucket: `git clone https://gitsocial.org` gets the repository, and `git log --remotes=origin/gitmsg` shows its issues, pull requests and releases.

## Why GitSocial

### Own a full local copy of your data

All collaboration data is stored in git, so you can read, write and review offline and sync with fetch and push.

### Host on any S3 bucket

Any S3-compatible bucket works as both a git remote and a static site at your own domain, so you pay only for storage, with no server, database or per-seat cost.

### Adopt without migrating

Contributors keep their existing workflows while you pull issues, pull requests and releases from GitHub or GitLab with `gitsocial import`, or mirror them to a bucket with `gitsocial mirror`.

### Keep AI agent memory in git

Store conventions and lessons as commits with `gitsocial memo`, organized across session, personal, project, inherited and external tiers and portable across any model, harness or platform.

### Verify identity with keys and domains

Your identity is tied to a signing key and a domain you control, not to a host account that someone else can close.

*See [Why GitSocial](documentation/WHY-GITSOCIAL.md) for the details and a comparison with GitHub, GitLab, Radicle, Fossil, git-bug and others.*

## Install

The binary is written in Go and needs git 2.38 or later.

### macOS / Linux with Homebrew

```bash
brew trust gitsocial-org/tap
brew install gitsocial-org/tap/gitsocial
```

### Windows

```bash
scoop bucket add gitsocial https://github.com/gitsocial-org/scoop-bucket.git
scoop install gitsocial
```

### Other

- Install script: `curl -fsSL https://gitsocial.org/install.sh | sh`
- Go: `go install github.com/gitsocial-org/gitsocial/cli/gitsocial@latest`
- Binary: download from the [releases](https://gitsocial.org/releases/index.html) page

## Quick Start

In any cloned repository, open the local web UI to browse code, commits and tags:

```bash
gitsocial serve
```

Bring in issues, pull requests and releases from GitHub (through the `gh` CLI) or GitLab (set `GITLAB_TOKEN` for a private project):

```bash
gitsocial import -n 20
```

`-n` caps the items per type. Omit it for a full import, which can take a long time on a large repository due to forge rate limits.

Open the terminal UI ([demo](documentation/demo/demo.gif)) to browse, create and review items or configure the repository:

```bash
gitsocial tui
```

Store AI agent memos as project commits:

```bash
gitsocial memo project init
gitsocial memo create "Cache writes use ExecLocked" --scope project --labels kind/policy,priority/high
```

See [Memo](documentation/MEMO.md) for tiers, promotion and inheritance, and the [Agent Skill](https://github.com/gitsocial-org/gitsocial-agent-skill) for Claude Code, Cursor and other agents.

## Publish to a Bucket

Any S3-compatible bucket works, including AWS S3, Cloudflare R2, DigitalOcean Spaces and Hetzner Object Storage.

To mirror a GitHub or GitLab project into a bucket:

```bash
gitsocial mirror https://github.com/owner/repo s3://s3.example.com/mybucket/repo
```

To publish your own repository (replace `s3` with `origin` if the repository has no remote yet):

```bash
gitsocial config credentials set s3.example.com
gitsocial remote add s3 s3://s3.example.com/mybucket/myrepo --default --site
gitsocial push
```

A private bucket needs no further setup, and anyone with the credentials can clone it:

```bash
gitsocial clone s3://s3.example.com/mybucket/myrepo
```

For a public project, enable public reads in the hosting provider's dashboard; anyone can then `git clone` from the bucket's public URL. To serve crawlable HTML pages at your own domain, configure the domain in the dashboard, enable `pages`, set the URL and push again:

```bash
gitsocial config site set pages true
gitsocial config site set url https://example.org/
gitsocial push
```

## Documentation

### Core

| Document | Description |
|----------|-------------|
| [GitMsg Protocol](specs/GITMSG.md) | Core message format, headers, refs, versioning |
| [S3 Remote](documentation/S3.md) | Buckets as git remotes, clone, push, thin fork buckets |
| [Static Site](documentation/STATIC-SITE.md) | Repository website served from the bucket: timeline, issues, pull requests, releases, code |
| [Identity Verification](documentation/IDENTITY.md) | Attestation sources, commands, caching |
| [Notifications](documentation/NOTIFICATIONS.md) | Notification types, scopes, and triggers |
| [Settings](documentation/SETTINGS.md) | User preferences, keys, `personal sync` across machines |

### Extensions

| Document | Description | Spec |
|----------|-------------|------|
| [Social](documentation/SOCIAL.md) | Posts, comments, lists, timeline, followers | [GitSocial](specs/GITSOCIAL.md) |
| [PM](documentation/PM.md) | Issues, milestones, sprints, labels, boards | [GitPM](specs/GITPM.md) |
| [Review](documentation/REVIEW.md) | Pull requests, feedback, forks, version tracking, cross-forge scenarios | [GitReview](specs/GITREVIEW.md) |
| [Release](documentation/RELEASE.md) | Releases, artifacts, checksums, signatures, SBOM | [GitRelease](specs/GITRELEASE.md) |
| [Memo](documentation/MEMO.md) | Tiered memos for knowledge as commits | - |

### Clients

| Document | Description |
|----------|-------------|
| [CLI](documentation/CLI.md) | Commands, flags, output formats |
| [TUI](documentation/TUI-DIAGRAMS.md) | Per-view layouts, [keybindings](documentation/TUI-KEYS.md) |
| [Agent Skill](https://github.com/gitsocial-org/gitsocial-agent-skill) | AI-assisted workflows for Claude Code, Cursor and other agents |

### Development

| Document | Description |
|----------|-------------|
| [Contributing](documentation/CONTRIBUTING.md) | Fork, build, submit a pull request, report a bug |
| [Development](documentation/DEVELOPMENT.md) | Branch flow, gates, code rules, layers, rules by area |
| [Architecture](documentation/ARCHITECTURE.md) | Packages, cache schema, rule tables, TUI structure |
| [Style](documentation/STYLE.md) | Prose, help text, errors, comments, commits |
| [Testing](documentation/TESTING.md) | Test tiers, check stages, coverage, supported platforms |
| [Signing](documentation/SIGNING.md) | macOS release code signing and notarization |

## How GitSocial Is Built

Almost all of the code is written by AI coding agents at this point (Claude Fable and Opus). The maintainers decide what gets built and how it should work.

Changes to storage, sync or the protocol start with a written design and get a separate review. Every code branch has to pass the full test suite before it merges to `main`.

The [development guide](documentation/DEVELOPMENT.md) has the rules the agents work under, and the [specs](specs/GITMSG.md) are open, so you can check the work or write your own implementation.

## License

[MIT](LICENSE)
