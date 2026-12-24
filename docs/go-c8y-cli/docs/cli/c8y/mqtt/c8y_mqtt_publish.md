---
category: mqtt
title: c8y mqtt publish
---
Publish MQTT messages as a device

### Synopsis

Publish MQTT messages as a device. It uses the open connection of the client ID
when there is one, and else connects, sends and disconnects.

Lines from the pipeline are sent one after the other, one message for each line.
On the MQTT Service a device user may only use SmartREST topics, other topics
need a certificate, and no client receives its own messages there.

A topic on which only the platform sends is refused. publish does not check the
payload and does not show errors of the platform (s/e): "c8y smartrest send"
does both, and "--replyTopic s/e" prints the errors.

An empty pipe sends nothing (exit code 0, with a warning). Publishing asks for
confirmation when the session asks: without a terminal give --force.

```
c8y mqtt publish [flags]
```

### Examples

```
$ c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
Send a temperature measurement as the device dev01

$ c8y mqtt publish --clientId dev01 --topic s/us --payload 123 --replyTopic s/ds
Ask for the ID of the device and print the reply

$ c8y util repeat 10 | c8y mqtt publish --clientId dev01 --topic s/us --template "'211,' + (20 + rand.int % 5)"
Send 10 messages over one connection

$ c8y mqtt publish --endpoint service --clientId dev01 --cert dev01.crt --key dev01.key --topic sensors/room1 --payload '{"t":25}'
Publish to a free topic of the MQTT Service with a device certificate

```

### Options

```
      --brokerUrl string                 Another broker address: mqtts://host:port, mqtt://host:port or wss://host/mqtt (settings.mqtt.coreUrl and settings.mqtt.serviceUrl)
      --cert string                      Device certificate (PEM file). Default: <clientId>.crt in the current folder
      --clientId string                  MQTT client ID, the device which the command connects as (required)
      --count int                        Number of replies to wait for with --replyTopic (default 1)
      --duration string                  Longest time to wait for the replies with --replyTopic (default "30s")
      --endpoint string                  MQTT endpoint: core (Core MQTT) or service (MQTT Service) (default "core")
      --file string                      Send the content of a file as one message
      --host string                      Connect to this host without a session, only with a certificate. It can not see that a command with a session connects the same device at the same moment
      --key string                       Private key of the certificate (PEM file). Default: <clientId>.key in the current folder
      --payload string                   Payload of the message (accepts pipeline)
      --qos int                          Quality of service: 0, 1 or 2 (2 only on Core MQTT) (default 1)
      --replyTopic strings               Subscribe to this topic before sending, and print the replies
      --retain[=true|false]              Keep the message for later subscribers (only Core MQTT)
      --template string                  Body template
      --templateVars stringArray         Body template variables
      --topic string                     Topic, e.g. s/us (required)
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

