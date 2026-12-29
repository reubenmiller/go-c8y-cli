# Proposal: change the manifest when a microservice is deployed

Status: accepted on 2026-12-29, with the answers in [Questions](#questions). Implemented on a branch of the SDK and of the CLI. The effect of each value was checked on a real tenant.

Issue: [reubenmiller/go-c8y-cli#546](https://github.com/reubenmiller/go-c8y-cli/issues/546)

## Short answer

- `c8y microservices create` gets seven flags for the common values: `--cpu`, `--memory`, `--requestedCpu`, `--requestedMemory`, `--replicas`, `--scale` and `--isolation`, with tab completion.
- `--manifest` changes any other value of the manifest, as JSON, jsonnet or a file with it.
- The zip file of the user is never changed. The SDK uploads a copy with the new `cumulocity.json`, and the image in it is copied as it is.
- The platform uses the new values also for a microservice which is running, without another version.
- The work is mostly in the SDK (`Microservices.Deploy`), so Go programs can use it too.

```bash
# the same zip file, with other limits for each environment
c8y microservices create --file ./myapp.zip --cpu 0.5 --memory 1Gi
c8y microservices create --file ./myapp.zip --cpu 2 --memory 4Gi --replicas 2 --scale AUTO

# any other value
c8y microservices create --file ./myapp.zip --manifest "{requiredRoles+: ['ROLE_ALARM_READ']}"

# one file per environment, together with a flag
c8y microservices create --file ./myapp.zip --manifest ./production.jsonnet --memory 8Gi
```

## The problem

The platform reads the CPU and memory from the `cumulocity.json` in the zip file. This file is part of the build, so one build has one size for all tenants. To change it, a pipeline has to unpack and pack the zip file itself.

Measured with a build of `v3` (`38c0895af`) and the fake server:

| Command | Today |
|---|---|
| `microservices create --file app.zip --template "{resources: {cpu: '2'}}"` | exit code 0. The zip file is uploaded unchanged, without a warning |
| the same with a template which is not valid jsonnet | exit code 0 |
| `microservices create` with a zip file whose `cumulocity.json` is not valid JSON | exit code 0. The application is created and the file is uploaded |
| `microservices createBinary --template "{x: 1}"` | exit code 0. The template is not used |

`v2.60.0` has the `--data` and `--template` flags on `create` too, and its code does not read them either.

## The flags

| Flag | Value in the manifest | Completion |
|---|---|---|
| `--cpu` | `resources.cpu`, the limit | `100m`, `250m`, `500m`, `1`, `2` |
| `--memory` | `resources.memory`, the limit | `128Mi`, `256Mi`, `512Mi`, `1Gi`, `2Gi` |
| `--requestedCpu` | `requestedResources.cpu`, the minimum which is reserved | `50m`, `100m`, `250m`, `500m`, `1` |
| `--requestedMemory` | `requestedResources.memory`, the minimum which is reserved | `64Mi`, `128Mi`, `256Mi`, `512Mi`, `1Gi` |
| `--replicas` | `replicas` | |
| `--scale` | `scale` | `AUTO`, `NONE` |
| `--isolation` | `isolation`, only for a new microservice | `MULTI_TENANT`, `PER_TENANT` |

The completion of the CPU and memory only suggests values. Every value in the format of the [manifest documentation](https://cumulocity.com/docs/microservice-sdk/general-aspects/#microservice-manifest) is accepted:

- CPU: a number (`0.5`) or millicores (`500m`).
- Memory: a number with one of the units `E`, `P`, `T`, `G`, `M`, `K`, `Ei`, `Pi`, `Ti`, `Gi`, `Mi`, `Ki`, or the number of bytes.

Another format is an error, and nothing is sent. This matters for the example in the issue: `--memory 1024m` has a small `m`, which is not a unit for memory. The platform refuses it too (422), but only after a new microservice was created. The CLI checks the format before that.

The documented minimum values (0.1 CPU, 10M memory) are not checked by the CLI, as the platform decides about them.

## `--manifest`

`--manifest` describes what changes, not the whole manifest:

```jsonnet
{
  resources: {cpu: '0.5'},                  // the memory of the manifest stays
  requiredRoles+: ['ROLE_ALARM_ADMIN'],     // adds to the list
  roles: ['ROLE_MYAPP_READ'],               // replaces the list
  livenessProbe: null,                      // removes the property
  version: manifest.version + '-large',     // reads a value of the manifest
}
```

1. **Objects are merged, also nested ones.** `{resources: {cpu: '0.5'}}` keeps the memory. A plain jsonnet `+` would remove it without a word, and the platform would use its default. The templates of the other commands use the plain `+`.
2. **Lists are replaced**, and `+:` adds to them.
3. **`null` removes a property.**
4. **`manifest` is the manifest from the file**, next to the usual `var()`, `input` and the `_` helpers. `--templateVars` works as in other commands.
5. **A flag wins over `--manifest`**, as for the body of other commands.
6. Properties which the CLI does not know are kept.

Rules 1 to 3 are `std.mergePatch(manifest, manifest + template)`.

`--data` and `--template` still have no effect, as in `v2.60.0`, but print a warning which names `--manifest`. A script which passes them keeps working.

## Rules for the command

1. **Nothing is sent when the manifest cannot be changed**: a zip file without `cumulocity.json`, invalid JSON in it, an invalid `--manifest`, a result which is not an object, or an invalid or empty flag, for example from an unset variable. The exit code is 101.
2. **Without the new flags nothing changes.** The original file is uploaded, byte for byte, also when its manifest is not valid JSON.
3. **An existing microservice** gets the new manifest too, as `create` uploads the binary again. The values of the last upload count: a flag which is left out goes back to the value of the zip file.
4. **Without an upload** (`--skipUpload`, or `--file cumulocity.json`) the command only sends `requiredRoles` and `roles`. They are taken from the changed manifest. The seven flags are an error there, as they would have no effect.
5. **The name does not change.** `--name`, `--key` and `--contextPath` are properties of the application, as today. A `name` in `--manifest` only changes the manifest.
6. **`--dry` shows the changed manifest** on stderr, as the upload is only shown as `<binary data: 464 bytes>`. The requests on stdout can still be parsed. No copy of the zip file is written.

The result can be checked with the command which already exists:

```bash
c8y microservices get --id myapp --select "manifest.resources.*,manifest.requestedResources.*"
```

On a real tenant (read only, 2026-12-29) the platform returned both objects for the microservices which have them. The property is `requestedResources`, as in the manifest documentation. The OpenAPI specification calls it `requestResources`.

## SDK

```go
result := client.Microservices.Deploy(ctx, "", "", microservices.DeployOptions{
	File: "myapp.zip",
	ManifestPatch: map[string]any{
		"resources": microservices.Resources{CPU: "0.5", Memory: "1Gi"},
	},
})
```

| Change | Detail |
|---|---|
| `DeployOptions.ManifestPatch any` | A JSON merge patch ([RFC 7396](https://www.rfc-editor.org/rfc/rfc7396)) for the manifest. Not set: as today |
| `microservices.ReadManifest(path) (json.RawMessage, error)` | The manifest of a zip or JSON file. It returns an error for a missing or invalid one, which `Deploy` only logs. The CLI needs it for `manifest` in the template |
| `microservices.PatchManifest(manifest []byte, patch any) ([]byte, error)` | The merge itself, for `--dry` |
| `microservices.ErrInvalidManifest` | The manifest is missing or is not a JSON object |

- `ManifestPatch` is not a `microservices.Manifest`. That type always writes `requiredRoles` and `provider`, so a patch with only the CPU would also remove the required roles.
- The copy is written before the first request. A full disk does not leave a new microservice without a binary.
- **The copy**: a temporary folder with a file of the same name, removed after the upload. The upload can be sent again and shows its progress, as with the original file. A stream could not be sent again. It needs free disk space of the size of the zip file.
- **The image is not packed again.** Go can copy a packed entry (`zip.Writer.Copy`). A test with a zip file of 300 MB took 0.2 seconds, and the image had the same checksum. This also matters for the platform, which accepts the same version again only with the same image.
- **The fake server** keeps the manifest of an uploaded microservice, and sets `requiredRoles` and `roles` from it. Today it stores the zip file only, so an offline test could not see the result.

It is an addition, so it can go in before or after `v2.0.0` of the SDK.

### Why in the SDK

The CLI could write the changed zip file itself and give it to `Deploy`. That needs no SDK change, but then the CLI also has to repeat how the manifest is found, and Go programs would not have the feature.

## What the platform does

Checked on a real tenant on 2026-12-29, with a small microservice which returns the limits of its own container (`cpu.max` and `memory.max` of the cgroup). So these are the values which the kernel enforces, not only the ones in the manifest.

| Deployment | Result |
|---|---|
| New, 0.5 CPU and 128Mi | the container has 0.5 CPU and 128Mi |
| Same version and image, 0.25 CPU and 256Mi | the running instance is replaced within a minute, and the new one has 0.25 CPU and 256Mi. No `disable` and `enable` is needed |
| `replicas: 2`, `scale: AUTO` | two instances |
| 0.1 CPU, without `requestedResources` | starts with 0.1 CPU, although the documented default of the request is 0.25 |
| `resources.cpu` as a number (`0.3`) | accepted, the container has 0.3 CPU |
| `resources.memory: 1024m` | 422, the message lists the units |
| Another `isolation` for an existing microservice | 422 `Microservice isolation cannot be changed`. Nothing changes |
| `microservices update` with `manifest.resources` | 200, but the values stay as they were. Only an upload changes them |
| The upload which the new CLI makes for `--cpu 0.6 --memory 300Mi --replicas 2` | two instances with 0.6 CPU and 300Mi |
| New, the upload for `--isolation MULTI_TENANT --manifest "{resources: {cpu: '0.35'}}"` | runs as `MULTI_TENANT` with 0.35 CPU, and the memory of the zip file |

The issue says that the CPU and memory are only used at creation. That holds for `microservices update`, but not for another upload.

The response of `create` is the application from before the upload, so it still shows the old values.

## Work

| Step | Content |
|---|---|
| 1 | SDK: `ManifestPatch`, `ReadManifest`, `PatchManifest`, the fake server |
| 2 | CLI: the seven flags, `--manifest`, `--dry`, the errors, the warning for `--data` and `--template` |
| 3 | The parameters of `New-Microservice`, the documentation page, the upgrade page |

- Step 2 needs a version of the SDK with step 1 in `go.mod`.
- Tests: `manifest_patch_test.go` in the SDK, `pkg/c8ystream/microservice_manifest_cli_test.go` and `tests/offline/microservices/create_manifest.yaml` in the CLI.

Not part of this proposal:

- `microservices createBinary`. `create` also updates an existing microservice, so one command is enough. Its `--template` still does nothing, which is a bug of its own.
- `applications createHostedApplication`, which also has `--template` and `--data` flags that its code does not read.

## Questions

Decided on 2026-12-29:

| | Question | Decision | Not chosen |
|---|---|---|---|
| Q1 | How are the other values of the manifest given? | a new flag `--manifest`, as written in the issue. It is clear that the manifest is meant, not the application | `--template` and `--data`, which exist but do nothing |
| Q2 | Which values get their own flag? | the four resource flags, `--replicas`, `--scale` and `--isolation` | only the four resource flags |
| Q3 | Are nested objects merged? | yes, so `{resources: {cpu: '0.5'}}` keeps the memory | plain jsonnet as in the other commands |
| Q4 | Where is the zip file changed? | in the SDK, see above | in the CLI only |
