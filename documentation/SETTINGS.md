# Settings

Settings are the user preferences in `refs/gitmsg/core/config` of the personal bare repository at `~/.config/gitsocial/personal/`.

[Commands](#commands) · [Keys](#keys) · [Cross-machine sync](#cross-machine-sync) · [Environment](#environment)

## Commands

```
gitsocial settings list
gitsocial settings get <key>
gitsocial settings set <key> <value>     # the first set creates the personal repo
```

GitSocial reads an environment-scoped key from the environment and any other key from the personal repository; a key that is not set takes the default below.

## Keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `identity.dns_verification` | bool | `true` | trust `.well-known/gitmsg-id.json` for attestation; a stored `false` keeps it off ([IDENTITY.md](IDENTITY.md)) (`TestIdentityDNSVerification`, `TestLoad_storedFalseStaysOff`) |
| `output.color` | enum | `auto` | `auto`, `always`, `never` |
| `display.show_email` | bool | `false` | show the email of the author, the editor and the person who adopted a copy next to the name on cards; a card whose title is a subject shows the email that its ⚿ badge covers for each value ([IDENTITY.md](IDENTITY.md#sources)) |
| `display.theme` | enum | `auto` | `auto` detects the terminal background; `light`, `dark` |
| `log.level` | enum | `info` | `debug`, `info`, `warn`, `error`; each log line of the command, also a direct `slog` line, has this level, on stderr for the CLI and in `gitsocial.log` of the cache directory for the TUI (`TestInit_setsTheDefaultOfSlog`, `TestInit_silentSilencesSlog`) |
| `extensions.{social,pm,release,review,memo}` | bool | `true` | show the extension in the TUI sidebar |
| `fetch.parallel` | int | `4` | concurrent fetch workers |
| `fetch.timeout` | int | `30` | per-repository fetch timeout, in seconds |
| `fetch.auto.enabled` | bool | `false` | fetch periodically while the TUI is open |
| `fetch.auto.interval` | int | `300` | auto-fetch interval in seconds, minimum 5; `serve` uses at least 60 |
| `fetch.auto.backoff` | bool | `true` | make the interval 1.25 times longer after each fetch with nothing new, up to 30 minutes; reset when new items arrive; always on for an interval under 60 |
| `s3.concurrency` | int | `16` | concurrent uploads per s3 push; `GITSOCIAL_S3_CONCURRENCY` overrides |
| `notifications.desktop` | bool | `true` | send a desktop message after a fetch for each unread notification that no process sent before; `GITSOCIAL_DESKTOP_NOTIFICATIONS` overrides |
| `notifications.webhook` | string | | an http or https URL that receives, as JSON, each unread notification that no process sent before ([NOTIFICATIONS.md](NOTIFICATIONS.md#webhook)) |

`fetch.workspace_mode` is a map from each repository to `default` or `*`. The first-fetch prompt writes it, and `settings set` refuses it.

`notifications.levels` is a map from each repository to its [notification level](NOTIFICATIONS.md#levels). `gitsocial notifications level` writes it, and `settings set` refuses it. The settings view of the TUI shows the level of the workspace as `notifications.level` and changes it.

The key of a repository in these two maps is its identity, with no user information. Older code wrote a key with the user information of its URL. A read finds a value by the identity of each key, and `notifications level` prints the identity one time. The first command in a workspace whose origin has user information gives each key of the two maps its identity, and each write of a map does the same for that map; a value under the identity wins (`TestSettings_readTheOldKeyOneTime`, `TestSettings_eachKeyByIdentity`). The parent commits of `refs/gitmsg/core/config` keep the old key, and `personal sync` pushes them, so the token can be on the remote of the personal repository: when the first command removes such a key, it prints `the old settings key held the credentials of a URL; they stay in the history of the personal repository: change the token`.

The registry in `library/core/settings/scopes.go` defines the core keys. Each extension keeps its user state in `refs/gitmsg/<ext>/config` of the same repository.

## Cross-machine sync

```
gitsocial personal init --remote git@example.com:me/gitsocial-personal.git
gitsocial personal sync [--push-only | --fetch-only]
gitsocial personal status
```

Repeat `init --remote` and `sync` on each machine. `personal sync` pushes and fetches `refs/heads/gitmsg/*` and `refs/gitmsg/*` with the remote `origin`, also when `gitsocial.pushRemote` names another remote. The first sync of a machine gets each branch of the remote, and a sync with nothing to push succeeds. A change of the config ref that is not pushed stays through the fetch, and when two machines changed it, the version of the remote stays.

## Environment

| Variable | Effect |
|---|---|
| `XDG_CONFIG_HOME` | config root, default `~/.config` |
| `GITSOCIAL_PERSONAL_REPO` | the personal repository path, default `~/.config/gitsocial/personal` |
| `GITSOCIAL_DESKTOP_NOTIFICATIONS` | `true` or `false`: turn desktop messages on or off on this machine, with priority over `notifications.desktop` |
| `GITSOCIAL_PPROF` | `cpu`, `mem` or `trace`: profile this run to `/tmp/gitsocial-*` |
| `MEMO_SESSION_ID` | the active memo session id, default one session for each workspace and UTC day |
| `MEMO_SESSION_DIR` | the memo session directory, default `memo/session` of the cache directory |
| `GITSOCIAL_CACHE_DIR` | the cache directory of a command with no `--cache-dir`, default `~/.cache/gitsocial`; `gitsocial` sets it for each git process that it starts |

The rest are in [CLI.md](CLI.md#environment-variables).
