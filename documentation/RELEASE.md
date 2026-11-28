# Release Extension

A release is a commit on the `gitmsg/release` branch ([GITRELEASE.md](../specs/GITRELEASE.md)) that names a tag and a version, and can also have artifacts, checksums, an SBOM and a signing key.

[Initialize](#initialize) · [Create](#create) · [Edit and retract](#edit-and-retract) · [Query](#query) · [Artifacts](#artifacts) · [Reference](#reference)

## Initialize

```
gitsocial release init
gitsocial release config get|set|list
```

`init` is idempotent. It creates `refs/gitmsg/release/config` and the `gitmsg/release` branch.

## Create

```
gitsocial release create "v1.0.0" --tag v1.0.0 --version 1.0.0 \
    --artifacts dist/app-linux-amd64.tar.gz,dist/app-darwin-arm64.tar.gz \
    --artifact-url https://releases.example.com/v1.0.0 \
    --checksums SHA256SUMS --sbom sbom.spdx.json --signed-by 0xABCD1234 --prerelease
```

- The tag must exist. A second live release of the repository with the same tag needs `--allow-duplicate`; a release of a followed repository does not count.
- `--artifact-url` is the base URL for the file names in `--artifacts`.
- The body can come from stdin: `cat CHANGELOG.md | gitsocial release create - --tag v1.0.0 --version 1.0.0`.

## Edit and retract

```
gitsocial release edit <ref> --body "Updated notes" [--artifacts ...] [--prerelease]
gitsocial release retract <ref>
```

When an edit or a retraction changes the latest stable release, the command prints a notice on stderr: `artifacts/latest.txt` can still name the old version. Run `gitsocial release artifacts latest --update` to write it again ([Artifacts](#artifacts)). The notice is not printed when the repository had no stable release before the write. The notice reads only the release records, not the bucket, so it can stay silent when a newer release has a record and no artifacts yet.

## Query

```
gitsocial release list [-n 20] [-r <repo>]
gitsocial release show <ref>
gitsocial release artifacts list <ref>
gitsocial release artifacts record <ref> <file...>      # add artifact names to a release, no upload
gitsocial release artifacts export <ref>                # download the artifacts
gitsocial release sbom <ref>                            # format, packages, generator, licenses
```

`artifacts list` and `export` read the git artifact ref if it exists, and otherwise download from `<artifact-url>/<name>`.

## Artifacts

```
gitsocial release artifacts push <version> <file...> [--remote <name>]
gitsocial release artifacts latest [--update] [--remote <name>]
```

- Uploads the files to `artifacts/<version>/<name>` on the s3 push remote and removes a leading `v` from the version. A second push of a version overwrites its objects.
- If the version is a stable version higher than the version in `artifacts/latest.txt`, or that file holds no stable version or does not exist, the command writes it to `latest.txt`, which install scripts read. A stable version is `major.minor.patch` with no `-` suffix, no leading `v` and no leading zero, of a release whose record has no `--prerelease`. Build metadata after `+` does not count in the comparison.
- The `latest` chip of the site names the release with the highest stable version by number, not the newest by time, of the releases that the site reads. With no stable version, it names the newest release with no version. The chip and `latest.txt` can name different releases: a push only moves the file to a higher version, so a retraction or an edit to a prerelease does not change it.
- `artifacts latest` shows the version in `latest.txt` and the version of the records: the highest stable version of a live release of this repository that has objects under `artifacts/<version>/`. The version of a release is the first of its version and its tag, each without the leading `v`, that has objects in the bucket, as `artifacts push` finds the record of a version. The remote resolves as for `artifacts push` and must be an s3 remote.
- `artifacts latest --update` writes the version of the records to `latest.txt`. It writes nothing when the file is correct, and deletes the file when no release has objects, so an install fails and does not get a retracted release. It refuses, with no write, when the file names a version that has objects and the cache has no release record of this repository for it, live or retracted: run `gitsocial fetch`, or create the record with `gitsocial release create`, then run the command again. The command stops when the workspace sync fails.
- After a retraction of the latest release, or an edit that makes it a prerelease, run `gitsocial release artifacts latest --update`. The command reads the local cache: after a retraction in another clone, run `gitsocial fetch` first.
- If the release of the version has no `artifact-url`, the command sets it to the site `url` of the remote plus `artifacts/<version>`, and fails if the site has no `url`. When no release has the version, the command skips this step.
- Version objects are immutable and `latest.txt` is `no-cache` ([S3.md](S3.md#cache-policy)).

## Reference

- A release message with no `type` is a release, and a message of another type on `gitmsg/release` is not listed.
- Artifact storage, checksums and SBOM: [GITRELEASE.md §3](../specs/GITRELEASE.md#3-artifact-storage).
- `release list` excludes retracted releases ([GITMSG.md §1.5](../specs/GITMSG.md#15-versioning)) and stale commits ([ARCHITECTURE.md](ARCHITECTURE.md#cache)). It sorts by tag when the tags are semver, and otherwise by time, newest first.
- SBOM summaries are cached in `release_sbom_cache` ([ARCHITECTURE.md](ARCHITECTURE.md#schema)).
- New releases on followed repositories create [notifications](NOTIFICATIONS.md#types).
- In the TUI, `V` opens releases ([TUI-KEYS.md](TUI-KEYS.md#release-extension)).
