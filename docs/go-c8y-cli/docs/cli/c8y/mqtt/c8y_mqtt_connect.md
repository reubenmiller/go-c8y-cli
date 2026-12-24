---
category: mqtt
title: c8y mqtt connect
---
Keep a device connected

### Synopsis

Keep a device connected, so that other commands for its client ID use the
connection.

In the background the process has no terminal. It gets the credentials of the
session once, and keeps running until "c8y mqtt disconnect", --duration or the
end of the connection. Messages of --topic which no command reads are dropped.
--background succeeds when a background connection is open already. When another
command holds the connection, nothing is started (exit code 100). When the
background connection ends on its own, the next command for the client ID and
"c8y mqtt disconnect" say when and why. Its log is a .log file in the folder of the
sockets: /tmp/c8y-mqtt-\<uid>, on Windows
%LOCALAPPDATA%\c8y\mqtt, or C8Y_MQTT_SOCKET_DIR.

With --interactive and rows from a pipe or a file, the exit code is 100 when a
row could not be sent or the platform reported an error on s/e. The command asks
for confirmation when the session asks: without a terminal give --force.

```
c8y mqtt connect [flags]
```

### Examples

```
$ c8y mqtt connect --clientId dev01 --topic s/ds
Stay connected and print the operations of dev01

$ c8y mqtt connect --clientId dev01 --interactive
Type SmartREST rows and see the replies

$ c8y mqtt connect --clientId dev01 --background
$ c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
$ c8y mqtt disconnect --clientId dev01
Keep dev01 online for several commands, for example in CI

```

### Options

```
      --background[=true|false]          Keep the connection in a process of its own
      --brokerUrl string                 Another broker address: mqtts://host:port, mqtt://host:port or wss://host/mqtt (settings.mqtt.coreUrl and settings.mqtt.serviceUrl)
      --cert string                      Device certificate (PEM file). Default: <clientId>.crt in the current folder
      --clientId string                  MQTT client ID, the device which the command connects as (required)
      --decode[=true|false]              Print the fields of SmartREST messages, one document for each row
      --duration string                  Stop after this duration, e.g. 30s or 5m (default: no limit)
      --endpoint string                  MQTT endpoint: core (Core MQTT) or service (MQTT Service) (default "core")
      --host string                      Connect to this host without a session, only with a certificate. It can not see that a command with a session connects the same device at the same moment
      --interactive[=true|false]         Publish each line of the standard input to s/us, and print the replies
      --key string                       Private key of the certificate (PEM file). Default: <clientId>.key in the current folder
      --topic strings                    Topic filter, e.g. s/ds. Can be repeated
      --useOpenConnection[=true|false]   Use an open connection which has another user or certificate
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

