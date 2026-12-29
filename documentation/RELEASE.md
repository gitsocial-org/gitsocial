# Release Extension

A release is a commit on the `gitmsg/release` branch ([GITRELEASE.md](../specs/GITRELEASE.md)) that names a tag and a version, and can also have artifacts, checksums, an SBOM and a signing key.

[Initialize](#initialize) · [Create](#create) · [Edit and retract](#edit-and-retract) · [Query](#query) · [Artifacts](#artifacts) · [LFS objects](#lfs-objects) · [Reference](#reference) · [Rules](#rules)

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
- A subject that is empty or only space characters is refused with `release subject cannot be empty` and exit code 2. The accept of a proposal that gives such a subject is refused with the same text. Nothing is written. The import gives a release whose name is empty or only space characters its tag as its name. The edit form of the TUI always sends its subject field and requires one.
- A line of the subject or the body cannot start with `GitMsg: `: the command refuses it and names the line.
- The body can come from stdin: `cat CHANGELOG.md | gitsocial release create - --tag v1.0.0 --version 1.0.0`.

## Edit and retract

```
gitsocial release edit <ref> --body "Updated notes" [--artifacts ...] [--prerelease]
gitsocial release retract <ref>
```

An edit that changes the tag or the version refuses the tag or the version of another live release of the repository. `retract` and the `X` key of the TUI retract only a release of this repository, also one of another author: for a release of another repository, `retract` fails with `cannot retract a release owned by another repository`, exit code 1, and writes nothing, and the detail view does not offer `X`.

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

- Uploads the files to `artifacts/<version>/<name>` on the s3 push remote, with the version of the release that the text names ([Query](#query)). A second push of a version overwrites its objects. With `commit.gpgsign` on, the push writes a test signature before the upload, because the edit of the release record after the upload is signed: a locked key gives the error of the signature, and nothing is uploaded. The test signature is written also when the record needs no edit.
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
- `release list` with no `--repo` lists the releases of the workspace, and `release status` counts them. It excludes retracted releases ([GITMSG.md §1.5](../specs/GITMSG.md#15-versioning)) and stale commits ([ARCHITECTURE.md](ARCHITECTURE.md#cache)). In the CLI and the TUI (`release.GetReleaseItems`), the list is newest first by the origin time of an imported release, else the author time of its first version, then by the higher hash. The tag has no part in the order.
- SBOM summaries are cached in `release_sbom_cache` ([ARCHITECTURE.md](ARCHITECTURE.md#schema)).
- New releases on followed repositories create [notifications](NOTIFICATIONS.md#types).
- In the TUI, `V` opens releases ([TUI-KEYS.md](TUI-KEYS.md#release-extension)).

## Rules

These are the rules of the code of this area; each row names its test. [ARCHITECTURE.md](ARCHITECTURE.md) has the rules that all areas share.

| Rule | Test |
|---|---|
| The version of a release is its `version` field with the outer spaces and one lower-case `v` before a digit removed, else its tag with the same removal when the result starts with a digit, else none (`resolve.VersionOf`); a display adds one `v` to a version that starts with a digit, and never a second one (`resolve.VersionLabel`) | `TestCorpus/version_of.json`, `TestCorpus/version_label.json`, `unit_resolve.js` |
| A release head with no tag, the version chip of a head and the phrase of a release notification label the version with one `v` (`resolve.VersionLabel` of `resolve.VersionOf`), on the page and in the app | `TestSiteHeadSubject_versionWithV`, `unit_render_cards.js`, `TestNotificationText_fields` |
| The latest release is the highest stable version, `major.minor.patch` by number with no leading zero and the build metadata after `+` not compared; a prerelease, by its mark or by a `-` suffix, and a retracted release are never the latest; of two equal versions the later version wins; with no stable version, it is the latest release with no version | `TestCorpus/latest_release.json`, `unit_resolve.js`, `TestCacheEqualsResolve_release` |
| `latest.txt` names the release of `resolve.LatestRelease` over the version in the file and the pushed version, and the `latest` chip of the app the release of `latestRelease` over the releases that the app reads | `TestAdvancesLatest`, `unit_resolve_adapters.js`, `unit_render_detail.js` |
| The download link of an asset is the `artifact-url` with no trailing slash, a slash and the file name; only an `http://` or `https://` link, in any case, or a root path with no `/` or `\` after its first `/` is a link, on the page, in the app, in `artifacts export` and in the SBOM fetch | `TestCorpus/asset_url.json`, `unit_resolve.js`, `TestGetArtifactURL_assetRule`, `TestBuildSiteReleaseAssets_assetURL`, `TestParityReleaseAssets`, `unit_resolve_adapters.js`, `unit_parity.js` |
| `release sbom --raw` and the SBOM summary read the SBOM with one function: the artifact ref, else the download link of the `artifact-url` | `TestReleaseSBOM_rawOverTheArtifactURL` |
| The TUI detail and the TUI SBOM view read and store the cache row of the SBOM summary under the repository of the release, as `release show` and `release sbom` do, not under the identity of the workspace | `TestReleaseViews_sbomOfTheRepositoryOfTheRelease` |
| An SBOM whose LFS object is not in the clone has no summary and no raw text: the error says that it is not available and names `git lfs fetch` | `TestGetSBOMSummary_lfsObjectNotLocal` |
| `CreateRelease` and `EditRelease` refuse a subject that the caller gives and that is empty or only space characters with `INVALID_ARGUMENT` and `release subject cannot be empty`, and write no commit; an edit that gives no subject writes also for a release of another writer with an empty subject | `TestReleaseWriters_refuseAnEmptySubject` |
| `release create` refuses a second live release with the same tag only in its own repository | `TestCreateRelease_tagOfAnotherRepository` |
| `release create` and `edit` store `--version v1.0.0` as `1.0.0`, and refuse with no write a version that is not `major.minor.patch` with an optional `-suffix`; an edit keeps a version that it does not change | `TestCreateRelease_versionForm`, `TestEditRelease_versionForm` |
| `release create` and `release edit` refuse an `artifacts`, `checksums` or `sbom` name that is no plain filename (`release.PlainFilename`: not empty, not `.` or `..`, with no outer space and no `/`, `\`, `%`, `?`, `#`, comma or control character) and an `artifact-url` that `resolve.AssetURL` makes no link of, with `INVALID_ARGUMENT` and no write; an edit keeps a stored value that it does not change | `TestCreateRelease_artifactNames`, `TestEditRelease_artifactNames` |
| An import and an `--update` leave out a forge asset name that is no plain filename, with a warn line, and write the release | `TestImportRelease_assetNameThatIsNoFilename`, `TestImportUpdate_assetNameThatIsNoFilename` |
| `release artifacts export`, the export of the TUI and `release sbom` refuse a stored name that is no plain filename, with the name in the error: they write no file and read no URL for it; the SBOM line of `release show` gives the name with no summary and no error | `TestExportArtifacts_nameOutsideTheDirectory` |
| `release create` refuses a second live release of the repository with the same tag or the same version by `resolve.VersionOf`, and `--allow-duplicate` permits both; `release edit` and the accept of a proposal refuse the same when they change the tag or the version, with no write | `TestCreateRelease_versionOfAnotherRelease`, `TestEditRelease_tagOfAnotherRelease`, `TestApplyRelease_tagOfAnotherRelease` |
| `release artifacts latest --update` writes to `latest.txt` the version of `resolve.LatestRelease` over the live releases of the workspace repository that have one object or more under `artifacts/<version>/`; the version of a release is the first that has objects of its version by `resolve.VersionOf` and the version of its tag, under which older code pushed | `TestUpdateLatest_afterRetraction`, `TestUpdateLatest_noChange`, `TestUpdateLatest_versionOrTag` |
| `--update` refuses, with no write and no delete, when `latest.txt` names a version that has objects and no release record of the workspace repository in the cache, live or retracted | `TestUpdateLatest_refusesUnknownRelease` |
| `release artifacts latest` stops with no bucket read when the workspace sync fails, and prints the two values, the write, the delete, the correct file, the refusal and JSON | `TestReleaseArtifactsLatest_command` |
| The repair names no prerelease, no retracted release, no release of another repository and no version with no object in the bucket | `TestUpdateLatest_skipsNotInstallable` |
| With no installable release the repair deletes `latest.txt`, and with a correct file it writes nothing | `TestUpdateLatest_noneDeletesTheFile`, `TestUpdateLatest_noChange` |
| `release retract`, `release edit` and the TUI give one notice that names the repair when the write changes the latest stable release of the repository by its records, and none when it does not or when the repository had no stable release before | `TestReleaseWrites_latestNotice`, `TestResultMessage_latestNotice` |
| The record lookup of `release artifacts push`, `list` and `export` is by repository: a record of a followed repository under the same tag gives no prerelease mark, gets no `artifact-url` and gives no artifact name | `TestPushArtifacts_recordOfAnotherRepository` |
| The TUI link of a `#tag:` reference with a repository opens a release of that repository only | `TestResolveRefLocation` |
| `RetractRelease` and `release retract` refuse a release of another repository with `INVALID_TARGET` and write no commit; a release of the workspace repository is retracted, also when another author wrote it; the TUI detail offers `X` and its prompt only for a release of the workspace | `TestRetract_refusesAnItemOfAnotherRepository`, `TestRetract_itemOfAnotherRepositoryOrAuthor`, `TestDetailViews_retractOnlyOwnItems` |
| `release edit` and `retract` take a reference, or the tag or the version of a release of the workspace repository, through the one lookup of `show`: the tag as typed, then the version by `resolve.VersionOf` | `TestReleaseEdit_byTagOrVersion` |
| `release edit`, `retract`, `artifacts record` and `artifacts push` by a text that names two or more live releases of the workspace stop with `AMBIGUOUS`, list the reference of each and write nothing; `show` takes the first | `TestReleaseWrites_textOfTwoReleases` |
| The version of an imported release is the version of its tag by `resolve.VersionOf`: `vault` gives none, `1.0.0` gives `1.0.0` and `v1.0.0` gives `1.0.0`; the import writes the `version` field only in the form of the spec (`release.IsSpecVersion`), so a tag `v1.0` gives no field; an update of an imported release keeps the version that the release has | `TestImportRelease_versionOfTheTag`, `TestImportRelease_versionOfTheSpecForm`, `TestImportRelease_updateKeepsTheVersion` |
| With `commit.gpgsign` on and a locked key, `artifacts push` gives the error of the signature before it uploads an object or edits the release record | `TestArtifactsPush_lockedKeyUploadsNothing` |
| `artifacts push` writes the key of the version of the release, also for a release whose tag is not its version, and the record names that key in place of another key under `artifacts/` of the same site; an `artifact-url` of another place stays | `TestPushArtifacts_keyOfTheVersion` |
| `artifacts record`, `list`, `export`, `push`, `sbom` and the TUI detail use one ref and one bucket key for `v1.0.0` and `1.0.0`: the version of the release that the text names by its tag, else by its version, and with no release the text by `resolve.VersionOf`; `release sbom`, the SBOM line of `release show`, the TUI SBOM view and the SBOM summary and artifact sizes of the TUI detail read the version by `resolve.VersionOf`, also for a stored `v1.0.0` and for a tag with no version | `TestArtifacts_oneRefForEachForm`, `TestPushArtifacts_keyOfTheVersion`, `TestReleaseSBOM_versionByTheRule`, `TestReleaseDetail_versionByTheRule` |
| `artifacts record` writes the complete set of its version: a second `record` of one version makes a tip with only the files of that call, and `SHA256SUMS` names only those files | `TestArtifacts_recordReplacesTheSet` |
| A linked worktree stores an LFS object of an artifact in the LFS store of the common git directory, where `git-lfs` reads it, and reads an object that older code stored in the git directory of the worktree | `TestStoreLFSObject_linkedWorktreeUsesTheCommonDir`, `TestReadLFSObject_oldPlaceOfALinkedWorktree` |
| A push sends the LFS objects of the artifact refs that hold a pointer to the remote of the push, not to `origin`, in one `git lfs push` that names only those refs, also from a linked worktree and for a file name that git quotes; an object that older code stored in the git directory of a linked worktree is reported missing until a new record | `TestPush_sendsTheLFSObjectsOfAnArtifact`, `TestPushLFS_remoteOfThePush`, `TestPushLFS_onlyArtifactRefs`, `TestPush_linkedWorktreeSendsTheLFSObjects`, `TestPush_sendsAnArtifactWithANameThatGitQuotes`, `TestArtifactLFSRefs_nameThatGitQuotes`, `TestPush_worktreeObjectOfOlderCodeNeedsANewRecord` |
| The read of the artifact refs that hold a pointer starts two git processes for any count of refs, and one push to several remotes reads them one time | `TestArtifactLFSRefs_processesDoNotGrowWithTheRefs`, `TestPushAll_scansTheArtifactRefsOneTime` |
| With no `git-lfs`, a failed upload or an upload past 15 minutes, the push sends the refs and gives the count of the objects not sent with the cause, one line on stderr, in `--json` with no stderr line and in the TUI toast, and the exit code stays 0; the library logs no line for it | `TestPush_withoutGitLFSKeepsTheDataPush`, `TestPushLFSObjects_failureTextOfGitLFS`, `TestPushLFS_deadlineGivesTheTimeout`, `TestLFSErrorText_timeout`, `TestPush_lfsNotSentGivesOneStderrLine`, `TestPush_lfsLines`, `TestFormatPushCompletion_lfsNotSentIsWarning` |
| An s3 remote, a dry run, a site-only push and a workspace with no pointer start no `git-lfs` and give no LFS outcome; the step shows `LFS objects: sending <n>` in the progress before the upload | `TestPush_s3RemoteStartsNoGitLFS`, `TestPush_dryRunAndSiteOnlyStartNoGitLFS`, `TestPush_noPointerStartsNoGitLFS`, `TestPush_lfsProgressStep`, `TestPushStep_stepWithNoCount` |
| `L` of the release views sends the LFS objects to the push remotes less the s3 remotes, and its toast names the objects not sent | `TestLFSRemotes_lessS3`, `TestLFSPushToast` |
| `record` writes the ref of the version, and a ref that older code wrote stays; each reader reads the ref of the version, then the ref of `v` and the version only when the version starts with a digit, then the ref of the tag of a release record, so `ault` reads no ref of the release `vault` | `TestArtifacts_oldRefForm`, `TestArtifacts_refOfTheTag`, `TestArtifacts_noLookOfAnotherRelease` |
| The latest stable release of the Go records and the `latest` chip of the app read each release through `resolve.VersionOf`: a version with a `v` or outer spaces, a tag with no version, a tag with no `v` | `TestLatestStableVersion_versionOf`, `unit_resolve_adapters.js` |
| A release of the workspace has the mark `IsUnpushed` when its commit is on `gitmsg/release` and no branch of the push remote has it: each reader and each writer of `release` sets it, an edit of the import sets none, and the `--json` of `release list`, `release show` and `show` prints it | `TestUnpushed_eachReaderAndWriter`, `TestUnpushed_importWriteReadsNoSet`, `TestCLI_unpushedMarkInJSON`, `TestLibrary_unpushedMarkByTheLibrary` |

The `git grep` of the three pointer lines in `release.ArtifactLFSRefs` is a filter, and `git.ParseLFSPointer` decides each file that it finds.

Known limits of the SBOM summary: for a release of another repository, the reader reads the artifact ref of the workspace, so with the version of a workspace release it shows the SBOM of the workspace release, and stores it under the other repository. The summary cache has the key repository and version, so a release edit that names another SBOM file of the same version shows the old summary until the cache is cleared. The site shows the SBOM of a release as a link to its file, on the page and in the app, and no summary, which `release show`, `release sbom` and the TUI show.
