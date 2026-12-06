# Contributing

How to build GitSocial, submit a pull request or report a bug.

[Get started](#get-started) · [Submit a pull request](#submit-a-pull-request) · [Report a bug or request a feature](#report-a-bug-or-request-a-feature)

## Get started

Issues and pull requests are disabled on each forge copy of this repository (GitHub, for example); GitSocial uses its own tools for collaboration.

1. Install GitSocial (see [Install](../README.md#install)). `--base upstream:main` below needs the version after 0.31.0.
2. Fork and clone: create an empty repository for your fork on any host (GitHub, GitLab, Codeberg, or self-hosted), or use an `s3://` bucket, then run `gitsocial fork create https://gitsocial.org --to <your-fork-url>` and `cd gitsocial.org`. The command clones the project into the directory `gitsocial.org` and sets `origin` to your fork and `upstream` to the project. You can also clone your fork with `git clone`.
3. Build it with Go 1.25.8 or newer: `go build -o bin/ ./...`
4. Read [Development](DEVELOPMENT.md) for the work rules and layers, and [Architecture](ARCHITECTURE.md) for system design, packages, and cache layout

## Submit a pull request

```bash
git config core.hooksPath scripts/hooks   # install the pre-push hook, once per clone
git switch -c feature/my-change           # make changes, commit
scripts/check.sh --quick                  # the quick tier that the hook runs on push

git push origin feature/my-change         # push your branch before the pull request names it
git fetch upstream                        # the current main of the project
gitsocial review pr create \
  --base upstream:main \
  --head feature/my-change \
  "Short description of change"

gitsocial push                            # push the pull request
```

The address of the project is `https://gitsocial.org`. `--base upstream:main` writes it in the pull request, and `pr create` prints `For: https://gitsocial.org`. In a clone with no `upstream` remote, or with a version of GitSocial before the short form, write the full reference:

```bash
gitsocial review pr create --base https://gitsocial.org#branch:main --head feature/my-change "Short description of change"
```

The project sees the pull request only when its `base` names `https://gitsocial.org`, the address of the origin of the project. A different address of the same repository, such as a mirror, does not count.

With `--base main`, the pull request is for your fork, and the project does not see it.

After your first push, request fork registration in the [Matrix room](https://matrix.to/#/!uZYlsFjjQgPmSBYJaY:matrix.org?via=matrix.org). A maintainer then runs `gitsocial fork add <your-fork-url>` and sees your pull requests and issues.

See [Review](REVIEW.md) for the full cross-forge pull request workflow.

## Report a bug or request a feature

```bash
gitsocial pm issue create "Bug: description"
gitsocial push
```

The issue is in your repository, and maintainers can see it after fork registration. For short questions or discussion, use the same Matrix room.
