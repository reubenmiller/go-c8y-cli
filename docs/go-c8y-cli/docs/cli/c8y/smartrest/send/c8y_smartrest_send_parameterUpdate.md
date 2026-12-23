---
category: send [row...]
title: c8y smartrest send parameterUpdate
---
Create a parameter update event. It needs the device-parameter microservice (408)

### Synopsis

Create a parameter update event. It needs the device-parameter microservice.

Template 408. Fields in the order of the row:

- text (string)
- time (date)
- detectChanges (boolean)
- parameters (group, required, repeated)
  - path (string, required)
  - type (string, required)
  - value (string)

Example row:

```
408,,,,c8y_RelayStatus.left,BOOLEAN,true,c8y_RelayStatus.right,BOOLEAN,false
```

```
c8y smartrest send parameterUpdate [flags]
```

### Examples

```
$ c8y smartrest send parameterUpdate --clientId dev01 --parameters 'c8y_RelayStatus.left,BOOLEAN,true' --parameters 'c8y_RelayStatus.right,BOOLEAN,false'
Create a parameter update event. It needs the device-parameter microservice
```

### Options

```
      --brokerUrl string                 Another broker address: mqtts://host:port, mqtt://host:port or wss://host/mqtt (settings.mqtt.coreUrl and settings.mqtt.serviceUrl)
      --cert string                      Device certificate (PEM file). Default: <clientId>.crt in the current folder
      --child string                     Send for a child device, its ID on the topic
      --clientId string                  MQTT client ID, the device which the command connects as (required)
      --detectChanges[=true|false]       true or false. Default of the platform: false
      --endpoint string                  MQTT endpoint: core (Core MQTT) or service (MQTT Service) (default "core")
      --host string                      Connect to this host without a session, only with a certificate. It can not see that a command with a session connects the same device at the same moment
      --key string                       Private key of the certificate (PEM file). Default: <clientId>.key in the current folder
      --mode string                      Processing mode: persistent, transient, quiescent or cep (default "persistent")
      --noCheck[=true|false]             Do not compare the rows with the catalog
      --parameters stringArray           One CSV text for each entry: path*,type*,value. Can be repeated (required)
      --text string                      Parameter '<name>' was updated, when empty. Text
      --time string                      the server time, when empty. Date and time, also relative (e.g. -1h)
      --useOpenConnection[=true|false]   Use an open connection which has another user or certificate
      --wait string                      Time to wait for errors and replies after the last row. 0 does not wait (default "2s")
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

