# Releasing a version 3 beta

Version 2 is released from the branch `v2` (the default branch) and version 3 betas from the branch `v3`. A tag uses the workflow and the GoReleaser configuration of the commit it points to, so a beta does not use anything from `v2`.

## What a tag publishes

| | `v2.x.y` (from `v2`) | `v3.0.0-beta.1` (from `v3`) | `v3.0.0` (from `v3`) |
|---|---|---|---|
| GitHub release | release | pre-release, never "Latest" | release |
| Homebrew | `go-c8y-cli` | `go-c8y-cli@3` | `go-c8y-cli` and `go-c8y-cli@3` |
| Docker | version tag and `latest` | version tag | version tag and `latest` |
| apt, rpm and apk repositories | yes | no | yes |
| PowerShell Gallery | yes | no | yes |

**`v3.0.0` without a suffix moves every user to version 3.** Only use it for the final release.

## Steps

1. Merge the newest `v2` release into `v3`, so the beta has all released fixes.
2. Check that the build of `v3` is green. It runs `task generate` and fails if that changes a file, as the release stops on a dirty tree.
3. Tag the head of `v3` and push the tag. Use an annotated tag, as the version of the PowerShell module is read with `git describe`. Write the number after a dot (`beta.2`), so that `beta.10` is newer than `beta.9`.

    ```sh
    git fetch origin
    git tag -a v3.0.0-beta.1 -m v3.0.0-beta.1 origin/v3
    git push origin v3.0.0-beta.1
    ```

4. The `release` workflow creates a draft. Check that it is marked as a pre-release and that it has the same 41 files as a version 2 release. The notes list every commit since the previous tag, so shorten them for the first beta. Then publish it. The Homebrew formula is updated before that, so `brew install` fails until the draft is published.

If the workflow is started by hand on a branch, it builds a snapshot and publishes nothing.

## Installing it

See [Version 3 (beta)](./go-c8y-cli/docs/installation/4-v3-beta.md).
