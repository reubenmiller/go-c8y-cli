# smartrest-commands Specification

## Purpose
The `c8y smartrest` commands send, explain and convert SmartREST messages.
## Requirements
### Requirement: Send rows
`c8y smartrest send` SHALL send SmartREST rows from its arguments, standard input or a template subcommand to the right topic (`--child`, `--mode`), SHALL check them with the catalog before anything is sent, and SHALL report messages of `s/e` on stderr with a non-zero exit code. It SHALL use the shared connection like the `mqtt` commands.

#### Scenario: A raw row for a child
- **WHEN** `c8y smartrest send --clientId dev01 --child pump01 --mode transient 211,25` runs
- **THEN** `211,25` is published to `t/us/pump01`

#### Scenario: The platform reports an error
- **WHEN** `c8y smartrest send --clientId dev01 --noCheck 211` runs
- **THEN** stderr has `requires '1' value: temperature` and the exit code is 100

#### Scenario: A bad row in a file
- **WHEN** the second of three rows on standard input has no value for a required field
- **THEN** the exit code is 101, the text names row 2 and the field, and nothing was sent

#### Scenario: Unknown template number
- **WHEN** `c8y smartrest send --clientId dev01 999,1` runs
- **THEN** a warning is printed and the row is sent

### Requirement: One command for each template
`c8y smartrest send` SHALL have a subcommand for each upstream template of the catalog, with the number as alias, flags from the fields, help with the fields and the number, and completion. They SHALL be built from the catalog of the SDK at run time, not generated as code, and only when they can be used.

#### Scenario: By name and by number
- **WHEN** `c8y smartrest send criticalAlarm --clientId dev01 --type c8y_Overheat --text 'Too hot, stop'` and the same with `301` run
- **THEN** both send `301,c8y_Overheat,"Too hot, stop"`

#### Scenario: Repeated group
- **WHEN** `c8y smartrest encode softwareList --software "app,1.0,https://example.com/a" --software "tool,2.0"` runs
- **THEN** the output is `116,app,1.0,https://example.com/a,tool,2.0`

#### Scenario: The CLI does not start slower
- **WHEN** `c8y version` runs
- **THEN** no template command is built

#### Scenario: Names do not collide
- **WHEN** the offline test compares the fields of the catalog with the global flags and the flags of `send`
- **THEN** there is no common name

### Requirement: Explain and convert without a tenant
`c8y smartrest templates list`, `templates get`, `encode` and `decode` SHALL work without a session and without network.

#### Scenario: Decode an operation
- **WHEN** `c8y smartrest decode '511,dev01,"echo \"hi\""'` runs without a session
- **THEN** the output is `{"id":"511","name":"command","device":"dev01","command":"echo \"hi\""}`

#### Scenario: Encode uses the quoting of the platform
- **WHEN** `c8y smartrest encode event --type c8y_Test --text 'say "hi"'` runs
- **THEN** the output is `400,c8y_Test,"say ""hi"""`

### Requirement: Input of send and decode
`c8y smartrest send` and `decode` SHALL end with 0 and a warning for an empty pipe, and with 101 when there are no rows and no pipe. `decode` SHALL accept the documents which `c8y mqtt subscribe` prints and add their topic, and SHALL fail with 101 for a template ID which is not a number.

#### Scenario: A received message
- **WHEN** the output of `c8y mqtt subscribe --clientId dev01 --topic s/ds --count 1` is piped to `c8y smartrest decode`
- **THEN** the document has the fields of the operation and `topic` `s/ds`

#### Scenario: Not a row
- **WHEN** `c8y smartrest decode garbage` runs
- **THEN** the exit code is 101

### Requirement: Rows which can not work are refused
Before anything is sent, `send` SHALL refuse a name in place of the template number and a template which only the platform sends, with one `row N:` line for each refused row and `Nothing was sent`. `--noCheck` SHALL send the rows anyway.

#### Scenario: A name in place of the number
- **WHEN** `send temperature,25` runs
- **THEN** it fails with exit code 101 and names the number 211

### Requirement: Decode says what is wrong with a row
`decode` SHALL add the description of the template, warn on standard error about a template which is not static and about a missing required field, and treat empty arguments as no rows.

#### Scenario: Missing value
- **WHEN** `decode 211` runs
- **THEN** standard error says that temperature is missing

### Requirement: Closing an operation says what it can not report
The help of `send executing`, `successful` and `failed` SHALL say that the platform gives no error when no operation matches.

#### Scenario: Help
- **WHEN** `send failed --help` runs
- **THEN** it says so

