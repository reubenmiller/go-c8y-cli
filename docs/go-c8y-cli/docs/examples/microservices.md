---
title: Microservices
---

import CodeExample from '@site/src/components/CodeExample';

## Get

### Get a microservice by name

<CodeExample>

```bash
c8y microservices get --id helloworld
```

</CodeExample>


```plaintext title="Output"
| id         | name           | key            | type              | manifest.version | availability | resources  | owner.tenant.id | requiredRoles.0           |
|------------|----------------|----------------|-------------------|------------------|--------------|------------|-----------------|---------------------------|
| 14114      | helloworld     | helloworld     | MICROSERVICE      |                  | MARKET       |            | t12345         | ROLE_INVENTORY_ADMIN      |
```

### Get a list of microservices

List microservices being hosted in the platform


<CodeExample>

```bash
c8y microservices list
```

</CodeExample>


```plaintext title="Output"
| id         | name       | key          | type              | manifest.version | availability | resources  | owner.tenant.id |
|------------|------------|--------------|-------------------|------------------|--------------|------------|-----------------|
| 12         | cep        | cep-key      | MICROSERVICE      | 1007.1.0        | MARKET        |            | management      |
| 14114      | helloworld | helloworld   | MICROSERVICE      |                 | MARKET        |            | t12345        |
| 18         | device-si… | device-simu… | MICROSERVICE      | 1007.1.0        | MARKET        |            | management      |
| 25         | report-ag… | report-agen… | MICROSERVICE      | 1007.1.0        | MARKET        |            | management      |
| 29         | smartrule  | smartrule-k… | MICROSERVICE      | 1007.1.0        | MARKET        |            | management      |
```

### Get a list of microservices with names starting with smart*

<CodeExample>

```bash
c8y microservices list --pageSize 100 --filter "name like smart*"
```

</CodeExample>


```text title="Output"
| id         | name           | key                | type              | manifest.version | availability | resources  | owner.tenant.id |
|------------|----------------|--------------------|-------------------|------------------|--------------|------------|-----------------|
| 29         | smartrule      | smartrule-key      | MICROSERVICE      | 1007.1.0        | MARKET       |            | management      |
```

## Create

### Create a new microservice

The following command will create a new microservice, upload it's binary, and also subscribe to it on the current tenant:

<CodeExample>

```bash
c8y microservices create --file helloworld.zip
```

</CodeExample>

If you don't want to subscribe to the microservice immediately then use the `skipSubscription` parameter:

<CodeExample>

```bash
# Create microservice but don't subscribe to it
c8y microservices create --file helloworld.zip --skipSubscription

# Enable/Subscribe to the microservice when you're ready
c8y microservices enable --id helloworld
```

</CodeExample>

### Use other resources for each environment

The CPU, the memory and other values are defined in the manifest (`cumulocity.json`), which is part of the zip file. Use flags to change them for a deployment, so that you can use the same zip file for every tenant:

<CodeExample>

```bash
c8y microservices create --file helloworld.zip --cpu 0.5 --memory 1Gi
```

```powershell
New-Microservice -File helloworld.zip -Cpu 0.5 -Memory 1Gi
```

</CodeExample>

| Flag | Value in the manifest |
|------|-----------------------|
| `--cpu`, `--memory` | `resources`, the limits |
| `--requestedCpu`, `--requestedMemory` | `requestedResources`, the minimum which is reserved |
| `--replicas` | `replicas` |
| `--scale` | `scale`, `AUTO` or `NONE` |
| `--isolation` | `isolation`, `MULTI_TENANT` or `PER_TENANT` |

The units are case sensitive: `1024M` and `1Gi` are valid for the memory, and `1024m` is not.

Any other value can be changed with `--manifest`. It takes the changes only, as json or [jsonnet](https://jsonnet.org/), or a file with them:

<CodeExample>

```bash
c8y microservices create --file helloworld.zip --manifest ./production.jsonnet --templateVars memory=4Gi
```

</CodeExample>

```jsonnet title="File: production.jsonnet"
{
  resources: {memory: var('memory', '2Gi')},  // the cpu of the manifest stays
  requiredRoles+: ['ROLE_ALARM_ADMIN'],       // adds to the list
  roles: ['ROLE_MYAPP_READ'],                 // replaces the list
  livenessProbe: null,                        // removes the property
  version: manifest.version + '-prod',        // "manifest" is the manifest of the zip file
}
```

A flag wins over `--manifest`. The given zip file is not changed. Add `--dry` to see the changed manifest without sending anything.

The same command changes a microservice which exists already, also when the version stays the same. The platform then replaces its running instances. You always have to give the zip file: `c8y microservices update` can't change these values. The isolation can only be set when the microservice is created.

To check the values which are used:

<CodeExample>

```bash
c8y microservices get --id helloworld --select "manifest.resources.*,manifest.replicas" --output json
```

</CodeExample>

## Build and deploy from source

`c8y microservices build` makes the zip file from the source of a microservice, and `c8y microservices deploy` builds, uploads and subscribes in one step. They only need the `docker` CLI with buildx, or `podman`, and work on Linux, macOS and Windows.

The folder of the microservice has a `cumulocity.json` and either `docker/Dockerfile` (built with the folder `docker/`) or a `Dockerfile` next to it. If both Dockerfiles exist, set one with `--dockerfile`.

<CodeExample>

```bash
# in the folder of the microservice
c8y microservices deploy

# only the zip file, e.g. in a pipeline. No session is needed
c8y microservices build --dir ./myapp --version 1.2.0
c8y microservices create --file ./myapp/myapp.zip

# other limits for this tenant, as in "create"
c8y microservices deploy --dir ./myapp --cpu 0.5 --memory 1Gi

# a build argument, and options of "docker buildx build" after "--"
c8y microservices deploy --buildArg GOPROXY=https://proxy.example.com -- --target prod --no-cache
```

</CodeExample>

* `build` prints one JSON object with the zip file, name, version and image. The output of the build goes to stderr.
* The zip file is `<name>.zip` in `--dir`. `deploy` keeps it only when `--zipFile` is set.
* The files of your project are not changed. `--version` and the [manifest flags](#use-other-resources-for-each-environment) only change the manifest in the zip file.
* The image is built for `linux/amd64` and checked before the zip file is written, so that the platform can load it, also with the containerd image store of Docker.
* The proxy variables (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`) are passed to the build.
* `--dry` shows the commands and the manifest without building. For `deploy` it also shows the requests.
* `c8y mcp serve` refuses both commands.
* Do not pass secrets with `--buildArg`. The value is stored in the history of the image and in the activity log of c8y. Use a secret of the build instead, for example `-- --secret id=token,env=TOKEN`.

:::caution
A Dockerfile can run any command on the computer which builds it, so only build sources which you trust.
:::

### Coming from the microservice script

The two commands replace the [`microservice` script](https://github.com/Cumulocity-IoT/cumulocity-examples/blob/develop/microservices/scripts/microservice) of the Cumulocity examples. Projects with its `docker/Dockerfile` layout work without a change.

| Script | c8y |
|--------|-----|
| `pack -n myapp` | `c8y microservices build --name myapp` |
| `pack deploy subscribe -n myapp` | `c8y microservices deploy --name myapp` |
| `pack deploy` | `c8y microservices deploy --skipSubscription` |
| `deploy` of an existing zip file | `c8y microservices create --file myapp.zip --skipSubscription` |
| `subscribe -id 123` | `c8y microservices enable --id 123` |
| `-dir`, `-t` | `--dir`, `--image myapp:tag` |
| `-d`, `-u`, `-p`, `-te` | the session, or the `C8Y_*` variables in a pipeline |
| `-a otherName` | `c8y microservices deploy --name otherName` |

A new microservice gets the key `<name>`, as with `create`, and not `<name>-microservice-key`. Use `--key` to set another one. The key of an existing microservice does not change.

### Podman

Podman is used when `docker` is not installed. To choose the program, use `--engine` or the environment variable `C8Y_CONTAINER_ENGINE`:

<CodeExample>

```bash
c8y microservices deploy --engine podman
```

</CodeExample>

Options after `--` go to `podman build`, which does not have every option of buildx. `--builder` is only for Docker. On macOS and Windows, the podman machine has to run.

### Building for amd64 on an arm64 computer

On a Mac with Apple Silicon, a Dockerfile with a `RUN` instruction needs an emulator for `amd64`. With Docker it is installed when a build fails without it. This starts a privileged container, and the emulator stays active until the Docker host restarts. With Podman you have to install it yourself, and the error tells you how.

A build which compiles for another platform does not need the emulator and is faster, for example:

```dockerfile
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o /app .

FROM scratch
COPY --from=build /app /app
CMD ["/app"]
```

## Update

### Update the availability of the microservice to MARKET

<CodeExample>

```bash
c8y microservices update --id helloworld --availability MARKET
```

</CodeExample>

```plaintext title="Output"
| id         | name       | key          | type              | manifest.version | availability | resources  | owner.tenant.id |
|------------|------------|--------------|-------------------|------------------|--------------|------------|-----------------|
| 14114      | mytestapp  | mytestapp    | MICROSERVICE      |                  | MARKET       |            | t12345          |
```

### Adding custom data to the application

<CodeExample>

```bash
c8y microservices update --id helloworld --template "{c8y_application_details: { branch: 'master' }}"
```

</CodeExample>


```plaintext title="Output"
| id         | name       | key          | type              | manifest.version | availability | resources  | owner.tenant.id |
|------------|------------|--------------|-------------------|------------------|--------------|------------|-----------------|
| 14114      | mytestapp  | mytestapp    | MICROSERVICE      |                  | MARKET       |            | t12345          |
```

The full response can be printed to the console by setting the `output` to `json` or using the `raw` option

<CodeExample>

```bash
c8y microservices get --id helloworld --raw
```

</CodeExample>

```json title="Output"
{
  "owner": {
    "self": "https://mytenant.example.com/tenant/tenants/goc8yci01",
    "tenant": {
      "id": "goc8yci01"
    }
  },
  "requiredRoles": [],
  "manifest": {
    "noAppSwitcher": true,
    "settingsCategory": null
  },
  "roles": [],
  "contextPath": "helloworld",
  "availability": "MARKET",
  "type": "MICROSERVICE",
  "name": "helloworld",
  "self": "https://mytenant.example.com/application/applications/9994",
  "id": "9994",
  "key": "helloworld-microservice-key",
  "c8y_application_details": {
    "branch": "master"
  }
}
```

## Delete/Remove

### Remove microservice

<CodeExample>

```bash
c8y microservices delete --id helloworld
```

</CodeExample>


```plaintext title="No Output"
✓ Deleted /application/applications/9994 => 204 No Content
```

### Remove microservices with starting with "citest"

<CodeExample>

```bash
c8y microservices list --pageSize 100 --filter "name like citest*" |
  c8y microservices delete
```

```powershell
Get-MicroserviceCollection -PageSize 100 -Filter "name like citest*" | batch |
    Remove-Microservice
```

</CodeExample>


```plaintext title="Output"
✓ Deleted /application/applications/97388 => 204 No Content
```

## Enable/Disable a microservice

Enabling a microservice can be done using:

<CodeExample>

```bash
c8y microservices enable --id helloworld
```

</CodeExample>

```text title="Output"
| application.id | application.name | application.type  | self                                                                             |
|----------------|------------------|-------------------|----------------------------------------------------------------------------------|
| 97388          | helloworld       | MICROSERVICE      | https://t12345.latest.stage.c8y.io/http://t12345.latest.stage.c8y.io/tenant… |
```

Once the microservice has started up (this can take a few minutes), then any endpoints made available by it, then it can be reached using the following:


<CodeExample>

```bash
c8y api GET /service/helloworld/health --raw
```

```powershell
Invoke-ClientRequest -Method "Get" -Uri "/service/helloworld/health" -Raw
```

</CodeExample>


```json title="Output"
{
  "status": "UP"
}
```

To disable/unsubscribe a microservice from the current tenant use the following:

<CodeExample>

```bash
c8y microservices disable --id helloworld
```

</CodeExample>

```text title="Output"
✓ Deleted /tenant/tenants/t12345/applications/97388 => 204 No Content
```

## Advanced use cases

### Create a new microservice that will be hosted outside of Cumulocity (in private docker/kubernetes host)

<CodeExample>

```bash
c8y microservices create --file helloworld.zip --skipUpload
```

</CodeExample>

The `skipUpload` parameter tells the command to skip the binary upload, however it will still parse the cumulocity.json manifest file which is used to update the microservice's required roles.

Then the microservice's bootstrap credentials can be retrieved using:

<CodeExample>

```bash
c8y microservices getBootstrapUser --id helloworld --raw
```

</CodeExample>

```json title="Output"
{
  "name": "servicebootstrap_helloworld",
  "password": "1dkd8ajd8DJ8djd9sk)lpoyHGGOpai8s",
  "tenant": "t12345"
}
```
