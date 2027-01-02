---
category: microservices
title: c8y microservices deploy
---
Build and deploy a microservice from its source

### Synopsis

Build the zip file of a microservice from its source (see "c8y microservices build"), create the
microservice or update the existing one with the same name, upload the zip file and subscribe the
current tenant. The session is checked before the build.

The zip file is only kept when --zipFile is set. The files of the project are not changed.
Options after "--" are passed to "docker buildx build" or "podman build".

A Dockerfile can run any command on your computer, so only build sources which you trust.


```
c8y microservices deploy [flags] [-- <options of the build>]
```

### Examples

```
$ c8y microservices deploy
Build, upload and subscribe the microservice of the current folder

$ c8y microservices deploy --name myapp
The same as "microservice pack deploy subscribe -n myapp" of the official script

$ c8y microservices deploy --dir ./myapp --version 1.2.0 --skipSubscription
Build and upload a version without subscribing to it

$ c8y microservices deploy --cpu 0.5 --memory 1Gi -- --target prod
Deploy with other limits, and pass options to the build

$ c8y microservices deploy --engine podman
Use Podman (or set the environment variable C8Y_CONTAINER_ENGINE=podman)

$ c8y microservices deploy --dry
Show the Docker commands, the manifest and the requests without building
		
```

### Options

```
      --availability string             Access level for other tenants. Possible values are : MARKET, PRIVATE (default)
      --buildArg stringArray            Build argument of the Dockerfile as KEY=VALUE. Can be used more than once
      --builder string                  How the image is built and exported, only for Docker: auto, native, export or dind (docker-in-docker) (default auto)
      --context string                  Folder which is sent to the build (default is the folder of the detected Dockerfile, else --dir)
      --contextPath string              contextPath of the hosted application (default is the name)
      --cpu string                      CPU limit, e.g. 0.5 or 500m (manifest: resources.cpu)
      --dir string                      Folder of the microservice with its cumulocity.json (default is the current folder)
      --dockerfile string               Dockerfile (default docker/Dockerfile or Dockerfile in --dir)
      --engine string                   Program which builds the image: docker or podman (default is docker when it is installed, else podman, or $C8Y_CONTAINER_ENGINE)
      --image string                    Name and tag of the image (default <name>:<version>)
      --isolation string                Isolation: MULTI_TENANT or PER_TENANT. It can not be changed for an existing microservice (manifest: isolation)
      --key string                      Shared secret of application
      --manifest string                 Changes to the manifest (cumulocity.json), as json, jsonnet or a file with it. Objects are merged and null removes a property. The original manifest is available in the variable 'manifest', and --templateVars can be used
      --memory string                   Memory limit, e.g. 512Mi or 1G (manifest: resources.memory)
      --name string                     Name of the microservice (default is the name in the manifest, else the name of the folder)
      --platform string                 Platform of the image (default linux/amd64)
      --processingMode string           Cumulocity processing mode
      --replicas int                    Number of instances. With --scale AUTO it is the minimum number (manifest: replicas)
      --requestedCpu string             Minimum CPU to reserve, e.g. 100m (manifest: requestedResources.cpu)
      --requestedMemory string          Minimum memory to reserve, e.g. 128Mi (manifest: requestedResources.memory)
      --scale string                    Scaling policy: AUTO or NONE (manifest: scale)
      --skipSubscription[=true|false]   Skip microservice subscription
      --templateVars stringArray        Variables for --manifest, e.g. memory=4Gi
      --version string                  Version in the manifest of the zip file (default is the one of the manifest)
      --zipFile string                  Zip file to write
```

### Options inherited from parent commands

```
      --abortOnErrors int                Abort batch when reaching specified number of errors (default 10)
      --allowEmptyPipe[=true|false]      Don't fail when piped input is empty (stdin)
      --cache[=true|false]               Enable cached responses
      --cacheBodyPaths strings           Cache should limit hashing of selected paths in the json body. Empty indicates all values
      --cacheTTL string                  Cache time-to-live (TTL) as a duration, i.e. 60s, 2m (default "60s")
  -c, --compact[=true|false]             Compact instead of pretty-printed output when using json output. Pretty print is the default if output is the terminal
      --confirm[=true|false]             Prompt for confirmation
      --confirmText string               Custom confirmation text
      --currentPage int                  Current page which should be returned
      --customQueryParam strings         add custom URL query parameters. i.e. --customQueryParam 'withCustomOption=true,myOtherOption=myvalue'
      --debug[=true|false]               Set very verbose log messages
      --delay string                     delay after each request, i.e. 5ms, 1.2s (default "0ms")
      --delayBefore string               delay before each request, i.e. 5ms, 1.2s (default "0ms")
      --dry[=true|false]                 Dry run. Don't send any data to the server
      --dryFormat string                 Dry run output format. i.e. json, dump, markdown or curl (default "markdown")
      --examples[=true|false]            Show examples for the current command
      --filter stringArray               Apply a client side filter to response before returning it to the user
      --flatten[=true|false]             flatten json output by replacing nested json properties with properties where their names are represented by dot notation
  -f, --force[=true|false]               Do not prompt for confirmation. Ignored when using --confirm
  -H, --header strings                   custom headers. i.e. --header "Accept: value, AnotherHeader: myvalue"
  -h, --help[=true|false]                Show help. Optionally give a level to limit the flags shown: all, local, global, category (list the categories), or one or more categories, i.e. --help local,output
      --includeAll[=true|false]          Include all results by iterating through each page
  -k, --insecure[=true|false]            Allow insecure server connections when using SSL
  -l, --logMessage string                Add custom message to the activity log
      --maxJobs int                      Maximum number of jobs. 0 = unlimited (use with caution!)
      --noAccept[=true|false]            Ignore Accept header will remove the Accept header from requests, however PUT and POST requests will only see the effect
      --noCache[=true|false]             Force disabling of cached responses (overwrites cache setting)
  -M, --noColor[=true|false]             Don't use colors when displaying log entries on the console
      --noLog[=true|false]               Disables the activity log for the current command
      --noProgress[=true|false]          Disable progress bars
      --noProxy[=true|false]             Ignore the proxy settings
  -n, --nullInput[=true|false]           Don't read the input (stdin). Useful if using in shell for/while loops
  -o, --output string                    Output format i.e. table, json, csv, csvheader (default "table")
      --outputFile string                Save JSON output to file (after select/view)
      --outputFileRaw string             Save raw response to file (before select/view)
      --outputTemplate string            jsonnet template to apply to the output
  -p, --pageSize int                     Maximum results per page (default 5)
      --paginationStrategy string        Pagination strategy used when iterating results (e.g. with --includeAll): auto (default), offset, id, time
      --progress[=true|false]            Show progress bar. This will also disable any other verbose output
      --proxy string                     Proxy setting, i.e. http://10.0.0.1:8080
  -r, --raw[=true|false]                 Show raw response. This mode will force output=json and view=off
      --retries int                      Max number of attempts when a failed http call is encountered (default 3)
      --select stringArray               Comma separated list of properties to return. wildcards and globstar accepted, i.e. --select 'id,name,type,**.serialNumber'
      --session string                   Session configuration
      --sessionMode string               Override default session mode for a single command which would normally be disabled
  -P, --sessionPassword string           Override session password
  -U, --sessionUsername string           Override session username. i.e. peter or t1234/peter (with tenant)
      --silentExit[=true|false]          Silent status codes do not affect the exit code
      --silentStatusCodes string         Status codes which will not print out an error message
      --timeout string                   Request timeout duration, i.e. 60s, 2m (default "600s")
      --totalPages int                   Total number of pages to get
  -v, --verbose[=true|false]             Verbose logging
      --view string                      Use views when displaying data on the terminal. Disable using --view off (default "auto")
      --withError[=true|false]           Errors will be printed on stdout instead of stderr
      --withTotalElements[=true|false]   Request Cumulocity to include the total elements in the response statistics under .statistics.totalElements (introduced in 10.13)
  -t, --withTotalPages[=true|false]      Request Cumulocity to include the total pages in the response statistics under .statistics.totalPages
      --workers int                      Number of workers (default 1)
```

