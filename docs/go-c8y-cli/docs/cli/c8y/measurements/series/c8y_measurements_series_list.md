---
category: series
title: c8y measurements series list
---
List the values of measurement series

### Synopsis

List the values of the measurement series of a device, optionally aggregated per time interval.

The output has one item per time and series, with the properties time, source.id, series, unit and one
property per aggregation function (min and max by default). Without an aggregation min and max are both
the measured value. A table, csv and tsv have the columns in this order, with the functions as you gave them.
Use --raw to get the response of the platform instead, which has all values in one object.

The platform returns a limited number of values (5000) and drops the rest. A warning is shown when this happens.
Use a shorter time range or a larger aggregation interval then.

--aggregationInterval and --aggregationFunction need the time series persistence of the tenant to be enabled.
--aggregationType works on every tenant.


```
c8y measurements series list [flags]
```

### Examples

```
$ c8y measurements series list --device 12345 --series c8y_Temperature.T --dateFrom -1h
List the values of one series from the last hour

$ c8y measurements series list --device 12345 --series c8y_Temperature.T --dateFrom -1d --aggregationInterval 1h --aggregationFunction avg,min,max
List the average, minimum and maximum of each hour

$ c8y measurements series list --device 12345 --dateFrom -30d --aggregationType DAILY --output csvheader > values.csv
Save the daily minimum and maximum of all series of a device to a csv file

$ c8y devices list --type c8y_Linux | c8y measurements series list --series c8y_Temperature.T --dateFrom -1d --aggregationInterval 1d --aggregationFunction avg --filter "avg gt 80" | c8y devices get --select id,name
Get the devices with an average temperature of more than 80 (using pipeline)
        
```

### Options

```
      --aggregationFunction strings   Values to calculate for each interval, used with aggregationInterval. Defaults to min,max
      --aggregationInterval string    Size of the intervals as a number (1 to 999) and a unit: (s)econds, (m)inutes, (h)ours, (d)ays, (w)eeks, (M)onths, (q)uarters or (y)ears, e.g. 15m
      --aggregationType string        Size of the intervals on tenants without time series persistence
      --dateFrom string               Start date or date and time of measurement occurrence. Defaults to last 7 days (default "-7d")
      --dateTo string                 End date or date and time of measurement occurrence. Defaults to the current time (default "0s")
      --device strings                Device ID (required) (accepts pipeline)
      --series strings                Series to list as <fragment>.<series>, e.g. c8y_Temperature.T. Defaults to all series of the device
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

