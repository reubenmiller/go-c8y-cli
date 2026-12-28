---
category: configurations
title: c8y remoteaccess configurations upsert-webssh
---
Create or update web ssh configuration

### Synopsis

Update the web ssh configuration of a device, or create it when it does not exist. Running the command again
changes nothing, unless a password or private key is given.

The configuration is found by the device (--device), its name (--name, "webssh" by default) and the protocol
SSH. More than one match is an error, and so is a "*" in the name.

Only the given values are changed. The defaults of --hostname, --port and the credentials type are only
used for a new configuration.

The platform returns the password and the private key encrypted, so they cannot be compared: an update is sent
each time they are given. A change of a configuration which has a password or private key needs --password or
--privateKey again, as the platform does not accept it without.

A given password sets the credentials type USER_PASS, and a private key KEY_PAIR. Use --credentialsType CERTIFICATE
with the private key of a certificate.


```
c8y remoteaccess configurations upsert-webssh [flags]
```

### Examples

```
$ c8y remoteaccess configurations upsert-webssh --device device01 --username admin --password "$PASSWORD"
Create the configuration "webssh", or set its user and password

$ c8y remoteaccess configurations upsert-webssh --device device01 --username admin --privateKey "$KEY" --publicKey "$PUBLIC_KEY"
Use an ssh key (sets the credentials type KEY_PAIR)
		
```

### Options

```
      --createOnly[=true|false]    Only create a missing configuration. One which exists is returned unchanged
      --credentialsType string     Credentials type. Defaults to the one of --password or --privateKey when they are given, else it is only used for a new configuration (default "USER_PASS")
  -d, --data stringArray           static data to be applied to body. accepts json or shorthand json, i.e. --data 'value1=1,my.nested.value=100'
      --device strings             Device (accepts pipeline)
      --hostname string            Hostname (the default is only used for a new configuration) (default "127.0.0.1")
      --name string                Connection name, which says which configuration it is (default "webssh")
      --password string            Password. It is sent each time it is given
      --port int                   Port (the default is only used for a new configuration) (default 22)
      --privateKey string          Private ssh key. It is sent each time it is given
      --processingMode string      Cumulocity processing mode
      --protocol string            Protocol (default "SSH")
      --publicKey string           Public ssh key
      --template string            Body template
      --templateVars stringArray   Body template variables
      --username string            Username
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

