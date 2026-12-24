## ADDED Requirements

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
