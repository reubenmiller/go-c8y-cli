## ADDED Requirements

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
