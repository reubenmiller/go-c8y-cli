# Proposal: build and deploy a microservice from its source

Status: implemented. Accepted on 2027-01-02 with the answers in [Questions](#questions), with Podman from the start. The checks on older Docker versions and on a real tenant were done on the same day.

It replaces the official [`microservice` script](https://github.com/Cumulocity-IoT/cumulocity-examples/blob/develop/microservices/scripts/microservice) (`pack`, `deploy`, `subscribe`).

## Short answer

- Two new commands: `c8y microservices build` makes the zip file, and `c8y microservices deploy` builds, uploads and subscribes in one step.
- `deploy` is `build` followed by what `microservices create` does today. `create` itself does not change.
- The image is always exported in a format which the platform accepts, also with a Docker version which has the `docker save` problem. The user does not have to know about it.
- Most of the code exists: `internal/tools/microservice_builder` in go-c8y v2. It becomes a public package of the SDK, with the fixes listed below.
- The only requirement is the `docker` CLI with buildx, or `podman`. `bash`, `zip`, `jq`, `curl` and `base64` are not needed, so it also works on Windows.

```bash
# in a folder with cumulocity.json and docker/Dockerfile, or a Dockerfile next to it
c8y microservices deploy

# only the zip file, e.g. in a pipeline. No session is needed
c8y microservices build --dir ./myapp --version 1.2.0
c8y microservices create --file ./myapp.zip

# other limits for this tenant, as in "create"
c8y microservices deploy --dir ./myapp --cpu 0.5 --memory 1Gi
```

## The problem

`v3` can upload a zip file, but not make one. Each project has its own script for that. The three `build.sh` files in the examples of go-c8y are such copies.

The official script has problems of its own, read from its code:

| Script | Effect |
|---|---|
| `docker build` without a platform | On an Apple Silicon Mac the image is `arm64`, and the platform needs `amd64` |
| `docker save` without a check | The image can have a format which the platform refuses, see below |
| `find -maxdepth 1` without a path | `pack` can not find its files on macOS, where `find` stops with an error (checked) |
| `--password` as an argument | The password is visible in the process list and in the shell history |
| No check of the result of `docker save` | A broken image is only found after the upload |

### The image format

Docker can store images in two ways: the classic store, and the containerd store, which new installations use. With the containerd store, `docker save` can write:

1. **an index inside the index**, as the image also has build attestations (provenance). Measured with Docker 29.9.0: this still happens with a plain `docker build` and `docker save`.
2. **an image with missing layers**, which is [moby/moby#49473](https://github.com/moby/moby/issues/49473). The issue is about pulled images which share layers. A user still reports it for 29.6.2.

The builder in the SDK treats the containerd store before 29.9 as not usable, and 29.9 as fixed. The checks below show that this is too strict, at least for the current platform: what matters is that the image is complete.

## How the image is exported

1. **`docker save`, without attestations, for every Docker version.** `--platform` is added when Docker knows it (28.0 or newer).
2. **The file is checked**, see [Every image is checked](#every-image-is-checked).
3. **If `docker save` fails or the file is not complete**, `docker buildx build --output type=docker,dest=image.tar` writes it. This does not use `docker save` at all.
4. **Docker-in-docker only when it is asked for** with `--builder dind`, for a platform which refuses the other files.

The version of Docker does not decide any more. Today the SDK starts a privileged docker-in-docker container for each older version with the containerd store. It has its own layer cache, downloads the base images again, and keeps running after the build.

Measured with Docker 29.9.0, buildx 0.29.1 and the containerd store, for an `amd64` image with two layers:

| | `docker save --platform` or without attestations | `--output type=docker` |
|---|---|---|
| Files in the tar | config, manifest, 2 layers, `index.json`, `manifest.json`, `oci-layout` | the same |
| Checksums of the config, manifest and layers | | identical |
| Index inside the index | no | no |
| Difference | | annotations in `index.json`, such as the creation date |

The same export with the separate BuildKit container (`docker-container` driver) has the same structure and the same layers.

### Older versions of Docker

Measured on 2027-01-02 in temporary containers with Docker 29.8.2 and 28.5.2, both with the containerd store. The results are the same for both:

| Image | Way | File |
|---|---|---|
| Built | `docker save`, with the default attestations | index inside the index, and an attestation |
| Built | `docker save`, without attestations, also with `--platform` | complete, no index inside the index |
| Built | `--output type=docker` | complete, no index inside the index |
| Built on the base image of the moby issue | `docker save --platform`, and `--output type=docker` | complete, all 14 layers |
| Pulled, the second image of the moby issue | `docker save --platform` | fails: `does not provide the specified platform` |
| Pulled, 29.8.2 | `docker save` | fails: `content digest ... not found` |

So the moby issue was only seen for an image which is pulled and saved as it is. `build` never does that. For a built image, the attestations made the difference, and the builder already turns them off.

For each version, the config, manifest and layers from `docker save` without attestations and from `--output type=docker` have the same checksums.

### What the platform accepts

Checked on 2027-01-02 on a development tenant with the platform version 2026.475.0. Each zip file was uploaded as a microservice of its own, and its `/health` was called. All were deleted afterwards.

| Image | Docker 28.5.2 | Docker 29.8.2 |
|---|---|---|
| `docker save`, index inside the index and attestation | runs | runs |
| `docker save --platform`, without attestations | runs | runs |
| `--output type=docker` | runs | runs |

| Image | Podman 5.6.2 |
|---|---|
| `podman save`, as it is | the upload is refused: 400 `Unable to untar file` |
| The same without the symbolic links and the files of the old format | runs |

So this platform version accepts also the index inside the index, which was expected to fail. Limits of this check:

- It is one platform version. An older one, for example a dedicated or Edge installation, may still refuse that format. So the attestations stay off, and `--builder dind` stays.
- An image with missing layers was not uploaded. It can not run, as the files are not there.

### Every image is checked

After each export, before a zip file is written:

1. `manifest.json` exists and has exactly one image
2. the config and every layer which it names are in the file. This finds the missing layers of the moby issue
3. there is no index inside the index, no attestation and no symbolic link
4. the image is for the requested platform

With the automatic choice, a failed check first leads to the export with `--output`. If that fails too, the error names the Docker version and what to do.

## `microservices build`

| Flag | Meaning | Default |
|---|---|---|
| `--dir` | Folder of the microservice | current folder |
| `--dockerfile` | Dockerfile | see below |
| `--context` | Folder which is sent to the build | folder of the detected Dockerfile |
| `--name` | Name of the zip file and the image | `name` in the manifest, else the name of the folder |
| `--version` | `version` in the manifest of the zip file | the manifest |
| `--zipFile` | The file to write | `<name>.zip` in `--dir` |
| `--image` | Name and tag of the image | `<name>:<version>` |
| `--platform` | Platform of the image | `linux/amd64` |
| `--buildArg` | `KEY=VALUE` for the Dockerfile, can be repeated | |
| `--engine` | `docker` or `podman` | `docker` when it is installed, else `podman` |
| `--builder` | Only for Docker: `auto`, `native`, `export` or `dind` (docker-in-docker) | `auto` |
| `--manifest`, `--templateVars`, `--cpu`, `--memory`, ... | Changes to the manifest, as in `create` | |
| after `--` | Any other option of `docker buildx build` or `podman build`, e.g. `-- --target prod --no-cache` | |

**The Dockerfile.** `docker/Dockerfile` with the context `docker/` is the layout of the script, so its projects work without a change. Otherwise `Dockerfile` in the folder is used, with the folder as the context. When both exist, the command stops and asks for `--dockerfile`.

**The result** is one JSON object on stdout. The output of Docker goes to stderr.

```json
{"file": "myapp.zip", "name": "myapp", "version": "1.2.0", "image": "myapp:1.2.0", "platform": "linux/amd64", "engine": "docker", "builder": "native", "size": 10485760}
```

Rules:

1. **No session is needed.** Nothing is sent to a tenant.
2. **The files of the project are not changed.** `--version` and the manifest flags only change the manifest in the zip file. Properties which the CLI does not know are kept.
3. **The zip file is replaced at the end**, in one step. A failed build leaves the last one as it is, and no `image.tar` is left in the folder.
4. **The name is `<name>.zip` without the version**, as in the script. `create` takes the name of the microservice from the file, and removes `_1.2.0` but not `_1.2.0-rc.1`. The default of the SDK builder (`<name>_<version>.zip`) would create a second microservice for such a version.
5. **`--dry`** prints the Docker commands and the manifest, and runs only commands which read information about the engine, such as `docker info` and `docker version`.
6. **Ctrl-C** stops the build and removes the temporary files.

## `microservices deploy`

It has the flags of `build`, and `--key`, `--availability`, `--contextPath` and `--skipSubscription` of `create`. The result is the microservice, as from `create`.

1. **The session and the mode are checked before the build**, so a production session is refused at once and not after five minutes.
2. **The zip file is temporary**, unless `--zipFile` is set.
3. **An existing microservice is updated**, and its subscription is not an error. The script does the same.
4. **`--name` is the name of the microservice**, as in `create`. Without it the name in the manifest counts, not the name of a file.
5. **`--dry`** does not build. It shows the Docker commands, the manifest and the requests.

`c8y mcp serve` refuses `build` and `deploy`, as a Dockerfile can run any command on the computer of the user.

### From the script to the commands

| Script | `c8y` |
|---|---|
| `pack -n myapp` | `microservices build --name myapp` |
| `pack deploy subscribe -n myapp` | `microservices deploy --name myapp` |
| `pack deploy` | `microservices deploy --skipSubscription` |
| `deploy` of an existing zip file | `microservices create --file myapp.zip --skipSubscription` |
| `subscribe -id 123` | `microservices enable --id 123` |
| `-dir`, `-t` | `--dir`, `--image myapp:tag` |
| `-d`, `-u`, `-p`, `-te` | the session, or the `C8Y_*` variables in a pipeline |
| `-a otherName` | `microservices deploy --name otherName` |

One difference: a **new** microservice gets the key `<name>`, as with `create`, and not `<name>-microservice-key`. `--key` sets another one. The key of an existing microservice does not change.

## Podman

Podman is supported from the start (Q6), mostly because it needs less than Docker:

- It is free for every company, runs without a daemon and without root, and is the default on Red Hat and Fedora. Some pipelines do not allow a Docker daemon.
- **It does not have the problem of the moby issue**, as it does not use the containerd store. But its file needs a small change: `podman save` writes symbolic links for an old format, and the platform refuses the upload. The builder leaves them out, which is a copy of the tar file without these entries. With this change the microservice runs (checked with Podman 5.6.2).

A `docker` command which is a link to Podman is not enough: `podman save` has no `--platform` (checked), and the builder reads fields of `docker info` which Podman names differently. So it needs its own short path in the builder: `podman build --platform`, `podman save --format docker-archive`, the copy without the links, and the same checks of the image.

- `--engine docker|podman`, and `C8Y_CONTAINER_ENGINE` for the same. The default is `docker` when it is installed, otherwise `podman`.
- Options after `--` go to `podman build`. Not every option of buildx exists there.
- The checks need to accept both layouts: `blobs/` and the classic one.
- The cost is a second engine in the tests: one more CI job on Linux.

## Emulation

On an Apple Silicon Mac, a Dockerfile with `RUN` needs an emulator for `amd64`. Today the SDK builder runs `docker run --privileged tonistiigi/binfmt --install all` before **every** such build, also when it is not needed, for example for a Go program which is compiled for another platform.

The emulator is installed automatically, but only when it is required (Q4):

1. When `docker buildx inspect` lists the platform, nothing is installed.
2. Otherwise the build starts without it. A Dockerfile which compiles with `--platform=$BUILDPLATFORM` and has no `RUN` in the last stage does not need it.
3. When the build fails with `exec format error`, the emulator for this one platform is installed (`--install amd64`, not `all`), and the build runs once more. The layers which are done come from the cache.

A line on stderr says that it is installed, as it starts a privileged container and stays active in the Docker host until that restarts. The message also names the `--platform=$BUILDPLATFORM` way, which is faster.

## SDK

`internal/tools/microservice_builder` moves to `pkg/microservice/builder`, so the CLI can import it.

```go
result, err := builder.Build(ctx, builder.Options{
	Dir:           "./myapp",
	Version:       "1.2.0",
	ManifestPatch: map[string]any{"resources": microservices.Resources{CPU: "0.5"}},
})
// result.File, result.Name, result.Version, result.Builder
```

| Change | Reason |
|---|---|
| Public: `Build`, `Options`, `Result`, `Engine`, `Strategy` and `RemoveBuilder`. The rest is not exported | it stays small, as it can not be changed after `v2.0.0` |
| The manifest is read from the file and changed with `PatchManifest` | today it is a `microservices.Manifest`, which drops the properties it does not know |
| `docker save` with the check, then `--output type=docker`. Docker-in-docker only when it is set | no privileged container |
| The checks of the image | today only attestations are found |
| `Options.DryRun` returns the commands | `--dry` |
| Zip file through a temporary file, default name `<name>.zip` | rules 3 and 4 of `build` |
| `tools/scripts/check-api-surface.sh` and the changelog | they say that this package must stay internal |
| The three `build.sh` files of the examples | replaced with the command |

The package only uses the standard library and starts the `docker` CLI, so no new module is added to `go.mod`. The Docker client library would add many.

## Not part of this proposal

- **Images which are already built or only in a registry.** This is the case of the moby issue itself. It could be added later as `build --fromImage`.
- **`nerdctl`.**
- **Waiting until the microservice runs.** `deploy` ends after the subscription, as the script and `create`.
- **A new project from a template.**
- **PowerShell cmdlets.** They can follow when the flags are settled.

## Work

| Step | Repository | Content |
|---|---|---|
| 0 | | Done: the export with Docker before 29.9, and the upload to a real tenant |
| 1 | go-c8y | Move the package, the changes above, Podman, tests |
| 2 | go-c8y-cli | `build` and `deploy`, the rule for `mcp serve`, `go.mod` |
| 3 | go-c8y-cli | The documentation: `microservices.md` with the table for users of the script, and the command pages |

Each of steps 1 and 2 is one pull request. Step 3 is part of the second.

Tests:

- **Without Docker**, in the normal CI: a stand-in `docker` program records its arguments and returns prepared files. It covers each way of the export, the fallback, a missing layer, a nested index, a wrong platform, Ctrl-C, and a failed build which keeps the old zip file.
- **With Docker**, in one CI job on Linux: a build with the classic store and one with the containerd store, and the checks of the image.
- **Offline**: `deploy` with the stand-in `docker` and the fake server, for a new and an existing microservice, and for a session which is not allowed to create.
- **By hand**: macOS on Apple Silicon and Windows.

## Questions

Decided on 2027-01-02: (a) for each question.

| | Question | a (decided) | b |
|---|---|---|---|
| Q1 | Which commands? | `build` and `deploy`. `deploy` is the word of the script, and `create` stays as it is | only `build`, and `create --file ./myapp` also accepts a folder. One command less, but `create` then starts Docker |
| Q2 | Docker before 29.9 with the containerd store | `docker save` with the check, then `--output type=docker`. Docker-in-docker only with `--builder dind` | docker-in-docker without being asked, as the SDK does today. Safer for an old platform version, but slower and with a privileged container |
| Q3 | Where is the code? | a public package in go-c8y v2, so Go programs can use it too | move it to the CLI. The API of the SDK stays smaller |
| Q4 | The emulator for `amd64` | **decided: installed automatically when it is required**, see [Emulation](#emulation) | never without being asked |
| Q5 | The checks of step 0 | **done**, see [What the platform accepts](#what-the-platform-accepts) | |
| Q6 | Podman | yes, as a second engine. **Decided: from the start**, not in a later pull request | no. Less to test, but users of Podman keep their own script |
