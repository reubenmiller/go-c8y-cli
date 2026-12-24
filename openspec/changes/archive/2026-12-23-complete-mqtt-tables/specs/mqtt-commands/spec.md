## ADDED Requirements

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
