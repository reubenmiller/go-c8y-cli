# mqtt-commands Specification

## Purpose
The `c8y mqtt` commands connect to Cumulocity as a device, and protect real devices and credentials.
## Requirements
### Requirement: Publish and subscribe as a device
`c8y mqtt publish` and `c8y mqtt subscribe` SHALL connect to Core MQTT or, with `--endpoint service`, to the MQTT Service, with the credentials of the session or a device certificate. `--clientId` SHALL be required. The output SHALL be one JSON document for each message, so that `--select`, `--filter`, `--output` and views work.

#### Scenario: Publish one message
- **WHEN** `c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"` runs against the fake server
- **THEN** a measurement is stored, the output has `topic`, `payload`, `qos` 1 and `shared` false, and the exit code is 0

#### Scenario: Many messages from the pipeline
- **WHEN** 100 lines are piped to `c8y mqtt publish --clientId dev01 --topic s/us`
- **THEN** 100 messages arrive in order, and the fake broker counted one connection

#### Scenario: One question and one answer
- **WHEN** `c8y mqtt publish --clientId dev01 --topic s/us --payload 123 --replyTopic s/ds --count 1` runs
- **THEN** the output is the row `124,<id>`, and the subscription was made before the publish

#### Scenario: Decoded messages
- **WHEN** `c8y mqtt subscribe --clientId dev01 --topic s/ds --decode --count 1` runs and a c8y_Command operation is created
- **THEN** the document has `topic`, `time`, `id` 511, `name` command and the field `command`

#### Scenario: No client ID
- **WHEN** a command that connects runs without `--clientId`
- **THEN** it fails before connecting and names the flag

### Requirement: Credentials
The commands SHALL accept a certificate (`--cert` and `--key`, or `<clientId>.crt` and `<clientId>.key` in the current folder), a device user through `--sessionUsername` and `--sessionPassword`, or the username and password of the session. A session with only a token SHALL fail before any MQTT traffic and name the ways to get device credentials. Secrets SHALL not be in the output, in logs, in `--dry`, in the arguments of a child process or on the local socket.

#### Scenario: SSO session
- **WHEN** a session has only a token and `c8y mqtt subscribe --clientId dev01 --topic s/ds` runs
- **THEN** the exit code is 101 and the text names `c8y devices enroll` and a device user

#### Scenario: Without a session
- **WHEN** `--host`, `--cert` and `--key` are given and no session is active
- **THEN** the command connects with the certificate

### Requirement: Check the connection
`c8y mqtt check` SHALL report DNS, TCP, TLS and login for each endpoint as one document, with the error and a hint, and SHALL not log in without `--clientId`. It SHALL not open a second connection for a client ID with an open shared connection.

#### Scenario: Wrong password
- **WHEN** `c8y mqtt check --clientId dev01 --endpoint core` runs with a wrong password
- **THEN** `tcp` is `ok`, `login` is `failed`, the hint names the credentials and a missing permission, and the exit code is 1

#### Scenario: Only one endpoint works
- **WHEN** the MQTT Service cannot be reached and no `--endpoint` is given
- **THEN** its document has `status` failed, the one of Core has `ok`, and the exit code is 0

### Requirement: Real devices are protected
A command that opens a new connection SHALL ask before it uses the client ID of a device that the platform shows as connected, unless the last connection was one of c8y on this computer. `--force` SHALL turn the question into a warning, and without a terminal the command SHALL fail. The first use of a client ID that has a device SHALL give a warning. The session mode SHALL be checked and the usual confirmation SHALL be asked in the command that the user runs, also when it joins an open connection.

#### Scenario: The device is connected
- **WHEN** the device has `c8y_Connection.status` CONNECTED, there is no terminal, and `c8y mqtt subscribe --clientId dev01 --topic s/ds` runs
- **THEN** the exit code is 101, the text names the device, and the fake broker saw no connection

#### Scenario: Two publishes in a row
- **WHEN** `c8y mqtt publish` runs twice within a minute for a test device, without a terminal
- **THEN** both succeed, although the first one made the platform show the device as connected

#### Scenario: Production session
- **WHEN** the session mode is prod, a shared connection is open, and `c8y mqtt publish` or `c8y mqtt subscribe` runs
- **THEN** it fails with the error of the session mode and sends nothing

### Requirement: Dry run
With `--dry` no command SHALL connect, contact the platform, or use the shared connection. It SHALL print endpoint, client ID and messages, and SHALL need no credentials.

#### Scenario: Preview a message
- **WHEN** `c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25" --dry` runs without a network
- **THEN** the output shows the endpoint, the client ID, the topic and the payload, no password, and the exit code is 0

### Requirement: MCP treats the commands as writes
`c8y mcp serve` SHALL treat `mqtt check`, `mqtt publish`, `mqtt subscribe`, `mqtt agent` and `smartrest send` with all its subcommands as writes, SHALL not offer `mqtt connect` and `mqtt disconnect`, and SHALL refuse the flags `--on` and `--brokerUrl`. `mqtt connections`, `smartrest templates`, `smartrest encode` and `smartrest decode` SHALL be reads.

#### Scenario: Subscribe with the read tool
- **WHEN** an agent runs `mqtt subscribe --clientId dev01 --topic s/ds` with `c8y_read`
- **THEN** it is refused as a write, although other `subscribe` commands are reads

#### Scenario: A template name that looks like a read
- **WHEN** an agent runs `smartrest send getPendingOperations --clientId dev01` with `c8y_read`
- **THEN** it is refused as a write

### Requirement: A script can tell the results apart
With `--count`, `c8y mqtt subscribe` and `c8y mqtt agent` SHALL end with exit code 106 and `received N of M messages within D` on stderr when `--duration` ends first. Without `--count` the end of `--duration` SHALL be a normal end. An empty pipe SHALL send nothing, print a warning and end with 0. Without a payload, a file, a template and a pipe (terminal or `/dev/null`), `publish` SHALL fail with 101. `connect --interactive` with rows from a pipe or a file SHALL end with 100 when a row was not sent or `s/e` reported an error for it.

#### Scenario: Nothing arrives
- **WHEN** `c8y mqtt subscribe --clientId dev01 --topic s/ds --count 1 --duration 2s` gets no message
- **THEN** stderr has `received 0 of 1 messages within 2s` and the exit code is 106

#### Scenario: A rejected row
- **WHEN** `211,abc` is piped to `c8y mqtt connect --clientId dev01 --interactive`
- **THEN** the exit code is 100

### Requirement: Messages say what to do
Without a terminal, a needed confirmation SHALL fail with 101 and one message which names `--force`, without a prompt. A refused login of the session SHALL be one line which says that nothing was sent. The error of the session mode SHALL name `--sessionMode dev`. `check` SHALL use the exit code of `publish` for a failed connection, and SHALL not report TCP and TLS as ok for a certificate with a plain `mqtt://` address. A subscription to a Core MQTT topic without wildcard which is not a known one SHALL give a warning. The hints SHALL name flags of the command, not Go identifiers.

#### Scenario: Refused port
- **WHEN** `c8y mqtt check --clientId dev01 --endpoint core` runs against a closed port
- **THEN** the error says that the connection was refused and the exit code is 100

#### Scenario: A script without --force
- **WHEN** three lines are piped to `c8y mqtt publish` in a session which asks, without a terminal
- **THEN** one message names `--force`, the exit code is 101 and nothing was sent

### Requirement: A table shows all fields of a stream
When the output is a table and the user chose no columns (`--select`, `--view`), `subscribe` and `connect --topic` SHALL use fixed columns: time, topic, qos and payload, or with `--decode` time, topic, id, name and the other fields. Long values SHALL be wrapped. JSON, csv and piped output SHALL stay as they are.

#### Scenario: Rows of different kinds arrive one after the other
- **WHEN** `subscribe --decode` prints a table and a restart, a command and an error row arrive seconds apart
- **THEN** the table shows the command text and the error text

### Requirement: An early end of --count is visible
With `--count`, a command which ends before the count SHALL say `received N of M messages`. The end of `--duration` and a disconnect SHALL be exit code 106. A signal SHALL print the line on standard error and keep the exit code of the other subscribe commands: 0 for Ctrl-C and 143 for SIGTERM.

#### Scenario: Disconnect from another command
- **WHEN** `c8y mqtt disconnect` closes the connection of `subscribe --count 5` before a message arrived
- **THEN** it ends with exit code 106 and `received 0 of 5 messages`

### Requirement: Publish refuses topics which can not work
`publish` SHALL refuse a topic on which only the platform sends, and a topic with white space at its start or end, with exit code 101 and the topic which was probably meant. Its help SHALL say that it does not show errors of the platform and that `smartrest send` does.

#### Scenario: A topic to receive
- **WHEN** `publish --topic s/ds` runs
- **THEN** it fails with `Did you mean s/us?` and nothing is sent

### Requirement: An unknown host name has its own hint
When the host name of the broker does not exist, the hint SHALL say so and name the settings of the address.

#### Scenario: Mistyped broker
- **WHEN** `check` runs with a broker host which does not exist
- **THEN** the hint says that the host name is not known

