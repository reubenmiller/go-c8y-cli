## ADDED Requirements

### Requirement: Input of send and decode
`c8y smartrest send` and `decode` SHALL end with 0 and a warning for an empty pipe, and with 101 when there are no rows and no pipe. `decode` SHALL accept the documents which `c8y mqtt subscribe` prints and add their topic, and SHALL fail with 101 for a template ID which is not a number.

#### Scenario: A received message
- **WHEN** the output of `c8y mqtt subscribe --clientId dev01 --topic s/ds --count 1` is piped to `c8y smartrest decode`
- **THEN** the document has the fields of the operation and `topic` `s/ds`

#### Scenario: Not a row
- **WHEN** `c8y smartrest decode garbage` runs
- **THEN** the exit code is 101
