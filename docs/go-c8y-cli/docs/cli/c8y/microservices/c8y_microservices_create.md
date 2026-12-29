---
category: microservices
title: c8y microservices create
---
Create microservice

### Synopsis

Create a new microservice or update the application binary of an existing microservice

The manifest (cumulocity.json) of the zip file can be changed for the deployment, e.g. to use other CPU and
memory limits for each environment. The given file is not changed. The platform also uses the new values for an existing
microservice, and replaces its running instances. Only the isolation can not be changed afterwards.


```
c8y microservices create [flags]
```

### Examples

```
$ c8y microservices create --file ./myapp.zip
Create new microservice

$ c8y microservices create --name my-application --file ./myapp.zip
Create or update a microservice using an explicit name

$ c8y microservices create --file ./manifest/cumulocity.json
Create or update an existing microservice using it's manifest file. This will set the requiredRoles and roles defined in the given manifest file

$ c8y microservices create --file ./myapp.zip --cpu 0.5 --memory 1Gi
Create or update a microservice with other limits than the ones in its manifest

$ c8y microservices create --file ./myapp.zip --cpu 2 --memory 4Gi --replicas 2 --scale AUTO
Create or update a microservice which has at least two instances, and more under high load

$ c8y microservices create --file ./myapp.zip --manifest "{requiredRoles+: ['ROLE_ALARM_READ'], livenessProbe: null}"
Change any value of the manifest: add a required role, and remove the liveness probe

$ c8y microservices create --file ./myapp.zip --manifest ./production.jsonnet --memory 8Gi --dry
Show the manifest and the requests when using the changes from a file and a flag
		
```

### Options

```
      --availability string             Access level for other tenants. Possible values are : MARKET, PRIVATE (default)
      --contextPath string              contextPath of the hosted application. Required when application type is HOSTED
      --cpu string                      CPU limit, e.g. 0.5 or 500m (manifest: resources.cpu)
  -d, --data stringArray                static data to be applied to body. accepts json or shorthand json, i.e. --data 'value1=1,my.nested.value=100'
      --file string                     Microservice file to be uploaded (or Cumulocity.json) file
      --isolation string                Isolation: MULTI_TENANT or PER_TENANT. It can not be changed for an existing microservice (manifest: isolation)
      --key string                      Shared secret of application
      --manifest string                 Changes to the manifest (cumulocity.json) of the given file, as json, jsonnet or a file with it. Objects are merged and null removes a property. The original manifest is available in the variable 'manifest', and --templateVars can be used
      --memory string                   Memory limit, e.g. 512Mi or 1G (manifest: resources.memory)
      --name string                     Name of application
      --processingMode string           Cumulocity processing mode
      --replicas int                    Number of instances. With --scale AUTO it is the minimum number (manifest: replicas)
      --requestedCpu string             Minimum CPU to reserve, e.g. 100m (manifest: requestedResources.cpu)
      --requestedMemory string          Minimum memory to reserve, e.g. 128Mi (manifest: requestedResources.memory)
      --resourcesUrl string             URL to application base directory hosted on an external server. Required when application type is HOSTED
      --scale string                    Scaling policy: AUTO or NONE (manifest: scale)
      --skipSubscription[=true|false]   Skip microservice subscription when creating the new microservice
      --skipUpload[=true|false]         Skip uploading the binary to the platform
      --template string                 Body template
      --templateVars stringArray        Body template variables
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

