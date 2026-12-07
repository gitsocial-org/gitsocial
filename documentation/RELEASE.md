# Release Extension

A release is a commit on the `gitmsg/release` branch ([GITRELEASE.md](../specs/GITRELEASE.md)) that names a tag and a version, and can also have artifacts, checksums, an SBOM and a signing key.

[Initialize](#initialize) · [Create](#create) · [Edit and retract](#edit-and-retract) · [Query](#query) · [Artifacts](#artifacts) · [LFS objects](#lfs-objects) · [Reference](#reference)

## Initialize

```
gitsocial release init
gitsocial release config get|set|list
```

`init` is idempotent. It creates `refs/gitmsg/release/config` and the `gitmsg/release` branch.

## Create

```
gitsocial release create "v1.0.0" --tag v1.0.0 --version 1.0.0 \
    --artifacts app-linux-amd64.tar.gz,app-darwin-arm64.tar.gz \
    --artifact-url https://releases.example.com/v1.0.0 \
    --checksums SHA256SUMS --sbom sbom.spdx.json --signed-by 0xABCD1234 --prerelease
```

- The tag must exist. A second live release of the repository with the same tag or the same version needs `--allow-duplicate`; a release of a followed repository does not count.
- `--version` is `major.minor.patch` with an optional `-suffix`, such as `1.0.0` or `2.0.0-rc.1`. The command removes a leading `v` and refuses each other form, also in `release edit`. With no `--version`, the version of a release is its tag without the `v` when the tag starts with `v` and a digit or with a digit.
- `--artifact-url` is the base URL for the file names in `--artifacts`.
- `--artifacts`, `--checksums` and `--sbom` take plain filenames: not empty, not `.` or `..`, with no outer space and no `/`, `\`, `%`, `?`, `#`, comma or control character. `--artifact-url` is an `http://` or `https://` URL or a path from the root, and a path from the root starts with one `/` that no `/` or `\` follows. The command refuses each other value, also in `release edit`; an edit keeps a stored value that it does not change.
- A field value cannot contain a `"` or a line break: the command refuses it and names the field.
- A line of the subject or the body cannot start with `GitMsg: `: the command refuses it and names the line.
- The body can come from stdin: `cat CHANGELOG.md | gitsocial release create - --tag v1.0.0 --version 1.0.0`.

## Edit and retract

```
gitsocial release edit <ref> --body "Updated notes" [--artifacts ...] [--prerelease]
gitsocial release retract <ref>
```

An edit that changes the tag or the version refuses the tag or the version of another live release of the repository. `retract` and the `X` key of the TUI retract only a release of this repository, also one of another author: for a release of another repository, `retract` fails with `cannot retract: only the author can retract their release`, exit code 1, and writes nothing, and the detail view does not offer `X`.

`<ref>` is a reference to a release, or the tag or the version of a release of this repository, with or without a leading `v`: `v1.0.0` and `1.0.0` name the same release. The command finds the release by its tag first, then by its version. When the text names two or more live releases, `edit`, `retract`, `artifacts record` and `artifacts push` write nothing and list the reference of each: run the command again with one of them. `release show` takes the same forms, takes the newest release of such a text, and also reads the releases of followed repositories.

When an edit or a retraction changes the latest stable release, the command prints a notice on stderr: `artifacts/latest.txt` can still name the old version. Run `gitsocial release artifacts latest --update` to write it again ([Artifacts](#artifacts)). The notice is not printed when the repository had no stable release before the write. The notice reads only the release records, not the bucket, so it can stay silent when a newer release has a record and no artifacts yet.

## Query

```
gitsocial release list [-n 20] [-r <repo>]
gitsocial release show <ref>
gitsocial release artifacts list <version>
gitsocial release artifacts record <version> <file...>  # add artifact names to a release, no upload
gitsocial release artifacts export <version>            # download the artifacts
gitsocial release sbom <ref>                            # format, packages, generator, licenses
```

`artifacts record` records the complete set of a version, with a `SHA256SUMS` of those files, and replaces the files of an earlier `record` of that version: give each file of the version in one call.

`artifacts list`, `export` and `sbom`, also with `--raw`, read the git artifact ref if it exists, and otherwise download from `<artifact-url>/<name>`. `export` and `sbom` refuse a name that is no plain filename, which an older version of GitSocial could store, and write no file for it; `release show` gives such an SBOM name with no summary and no error. With `--json`, `export` prints one list with the `filename` of each artifact and its `path` or its `error`.

Each artifact command takes the tag or the version of a release, with or without a leading `v`. The artifact ref and the bucket key are at the version of that release, such as `refs/gitmsg/release/1.0.0/artifacts` for the tag `v1.0.0`; when no release has the text, they are at the text without a leading `v`. An older version of GitSocial wrote the ref at the text that the user typed: `refs/gitmsg/release/v1.0.0/artifacts`, or the tag of a release such as `refs/gitmsg/release/release-2024/artifacts`. Such a ref stays. Each reader reads the ref of the version first, then the ref of `v` and the version when the version starts with a digit, then the ref of the tag of the release.

## Artifacts

```
gitsocial release artifacts push <version> <file...> [--remote <name>]
gitsocial release artifacts latest [--update] [--remote <name>]
```

- Uploads the files to `artifacts/<version>/<name>` on the s3 push remote, with the version of the release that the text names ([Query](#query)). A second push of a version overwrites its objects.
- If the version is a stable version higher than the version in `artifacts/latest.txt`, or that file holds no stable version or does not exist, the command writes it to `latest.txt`, which install scripts read. A stable version is `major.minor.patch` with no `-` suffix, no leading `v` and no leading zero, of a release whose record has no `--prerelease`. Build metadata after `+` does not count in the comparison.
- The `latest` chip of the site names the release with the highest stable version by number, not the newest by time, of the releases that the site reads. With no stable version, it names the newest release with no version. The chip and `latest.txt` can name different releases: a push only moves the file to a higher version, so a retraction or an edit to a prerelease does not change it.
- `artifacts latest` shows the version in `latest.txt` and the version of the records: the highest stable version of a live release of this repository that has objects under `artifacts/<version>/`. The version of a release is the first that has objects in the bucket of its version and the version of its tag, under which an older `artifacts push` wrote when the two differ. The remote resolves as for `artifacts push` and must be an s3 remote.
- `artifacts latest --update` writes the version of the records to `latest.txt`. It writes nothing when the file is correct, and deletes the file when no release has objects, so an install fails and does not get a retracted release. It refuses, with no write, when the file names a version that has objects and the cache has no release record of this repository for it, live or retracted: run `gitsocial fetch`, or create the record with `gitsocial release create`, then run the command again. The command stops when the workspace sync fails.
- After a retraction of the latest release, or an edit that makes it a prerelease, run `gitsocial release artifacts latest --update`. The command reads the local cache: after a retraction in another clone, run `gitsocial fetch` first.
- If the release of the version has no `artifact-url`, or one that names another key under `artifacts/` of the site `url` of the remote, the command sets it to the site `url` plus `artifacts/<version>`, and fails if the site has no `url`. An `artifact-url` of another place stays. When no release has the version, the command skips this step.
- Version objects are immutable and `latest.txt` is `no-cache` ([S3.md](S3.md#cache-policy)).

## LFS objects

`release artifacts record` stores each file over 1 MiB as a Git LFS pointer in the artifact ref, and the content in the LFS store of the repository, `.git/lfs/objects/`. The record needs no `git-lfs` program. A linked worktree stores the content in the LFS store of its main repository, and reads a file that an older version of GitSocial stored in the git directory of the worktree.

`git-lfs` reads only the LFS store of the main repository. A file that an older version stored in the git directory of a linked worktree is read by `release artifacts export`, and `git lfs push` reports it as missing. To repair it, run `release artifacts record` with the file again, from any work tree: the record stores the file in the LFS store of the main repository.

`gitsocial push` and the `p` key of the TUI send the LFS objects of the artifact refs after the refs, with one `git lfs push <remote> <ref...>` for each remote. Only the objects of the artifact refs go: `git push` and its hook send the LFS objects of the code branches. A workspace with no pointer starts no `git-lfs`, and a dry run sends no object. A push to an s3 remote has no LFS step and shows no LFS line. Before the upload, the progress on stderr shows `<remote> LFS objects: sending <n>`. The `L` key of the release views sends only the LFS objects, to each push remote that is not an s3 remote.

| Output | Meaning |
|---|---|
| `LFS objects: <n>` | the count of the objects that the pointers of the artifact refs name |
| `gitsocial: <n> LFS objects not sent to <remote>: <cause>` | on stderr: `git-lfs` is not installed, the upload failed, or it did not end in 15 minutes; the refs are on the remote and the exit code stays 0 |
| ` · <n> LFS objects not sent` | the end of the push toast of the TUI, with the warning tone |

With `--json`, the result of each remote has `lfsObjects`, `lfsUnsent` and `lfsError`, and the command writes no stderr line. The count of the objects not sent is the count of the pointers, an upper limit. The next push sends them again.

Known limits:

- A forge with no LFS support keeps the pointers with no content, and each push says so.
- A new clone of a remote that is a local path cannot export an artifact over 1 MiB: the reader has the local LFS store and the LFS Batch API over http only.
- An s3 remote holds no LFS object. For a bucket, upload the files with `gitsocial release artifacts push`, which also sets `artifact-url` ([Artifacts](#artifacts)).
- `L` does not send the LFS objects of the code branches.

## Reference

- A release message with no `type` is a release, and a message of another type on `gitmsg/release` is not listed.
- Artifact storage, checksums and SBOM: [GITRELEASE.md §3](../specs/GITRELEASE.md#3-artifact-storage).
- `release list` with no `--repo` lists the releases of the workspace, and `release status` counts them. It excludes retracted releases ([GITMSG.md §1.5](../specs/GITMSG.md#15-versioning)) and stale commits ([ARCHITECTURE.md](ARCHITECTURE.md#cache)). It sorts by tag when the tags are semver, and otherwise by time, newest first.
- SBOM summaries are cached in `release_sbom_cache` ([ARCHITECTURE.md](ARCHITECTURE.md#schema)).
- New releases on followed repositories create [notifications](NOTIFICATIONS.md#types).
- In the TUI, `V` opens releases ([TUI-KEYS.md](TUI-KEYS.md#release-extension)).
