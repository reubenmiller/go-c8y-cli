## ADDED Requirements

### Requirement: The table of the agent shows why
When the output is a table and the user chose no columns, the agent SHALL print the columns time, device, fragment, status, details (the reason, the result, or the fields of a pending or ignored operation) and duration.

#### Scenario: A simulated failure
- **WHEN** the agent runs with `--result failed --reason "No power"` and prints a table
- **THEN** the row of FAILED shows No power

### Requirement: The agent says how far --count got
With `--count`, an agent which ends before the count SHALL say `handled N of M operations (K ignored)`, with `within D` at the end of `--duration` (exit code 106). A disconnect SHALL be exit code 106 too.

#### Scenario: Only ignored operations
- **WHEN** an agent with `--count 1 --duration 5s` only receives operations which it does not support
- **THEN** it ends with exit code 106 and `handled 0 of 1 operations within 5s`

### Requirement: A closed output stops the agent
On Linux and macOS the agent SHALL notice within seconds that the pipe of its output has no reader, also while it waits, and end in order.

#### Scenario: The reader ends during a long operation
- **WHEN** the reader of the pipe ends while the agent waits for `--delay`
- **THEN** the operation is FAILED and the agent ends
