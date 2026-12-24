# mqtt-test-agent Specification

## Purpose
`c8y mqtt agent` pretends to be a device which answers operations, to try a feature without writing an agent.
## Requirements
### Requirement: A pretend device answers operations
`c8y mqtt agent` SHALL register the operations of `--supports`, and move each pending operation of the device to EXECUTING and then to SUCCESSFUL or FAILED (`--result`, `--reason`), after `--delay`. It SHALL handle each operation once, also operations that were pending before, and print each step as a JSON document. By default it SHALL execute nothing. For a mistyped operation name it SHALL name the one which was probably meant.

#### Scenario: The full loop
- **WHEN** `c8y mqtt agent --clientId dev01 --supports c8y_Restart --count 1` runs for a new device and `c8y operations create` with c8y_Restart is piped to `c8y operations wait`
- **THEN** the wait ends with SUCCESSFUL, and the agent ends with exit code 0

#### Scenario: Operations from before
- **WHEN** three operations are pending when the agent starts and a fourth is created while it works
- **THEN** each of the four is SUCCESSFUL, and each was set to EXECUTING once

#### Scenario: Operations of several users at once
- **WHEN** several c8y_Command operations with different texts are created at the same moment
- **THEN** each one is handled once, and has the result of its own text

#### Scenario: Not supported
- **WHEN** an operation arrives that is not in `--supports`
- **THEN** it is printed with the status IGNORED and stays PENDING

#### Scenario: Child device
- **WHEN** an operation for the child pump01 arrives
- **THEN** the answers go to `s/us/pump01` and the operation of the child is SUCCESSFUL

#### Scenario: Second agent
- **WHEN** a second agent starts for the same client ID
- **THEN** it fails with exit code 101, and the first goes on

### Requirement: Own programs are started without a shell
With `--on <operation>=<program>` the agent SHALL start the program without arguments and without a shell, with the operation as JSON on standard input, and SHALL set the result from its exit code. No text from the platform SHALL be in the arguments, the environment or a path. The program SHALL not get the credentials of the session in its environment, and SHALL be stopped with its children after `--onTimeout`.

#### Scenario: Hostile command text
- **WHEN** a c8y_Command operation has the text `"; touch /tmp/x; $(touch /tmp/y) #` with quotes and line feeds
- **THEN** no file is created, the program reads exactly this text from the JSON, and the operation ends SUCCESSFUL with its output as result

#### Scenario: The program fails
- **WHEN** the program writes `disk full` to standard error and ends with 3
- **THEN** the operation is FAILED with the reason `disk full`

#### Scenario: The program hangs
- **WHEN** the program and a child of it sleep for an hour and `--onTimeout` is 1 s
- **THEN** both are stopped, the operation is FAILED within 5 s, and the next operation is handled

#### Scenario: A program that does not exist
- **WHEN** `--on c8y_Command=./missing.sh` is given
- **THEN** the agent fails before it connects

### Requirement: The agent leaves no open operation
When the agent ends, an operation in EXECUTING SHALL be set to FAILED with the reason that the agent was stopped, and its program SHALL be stopped. This also applies when its terminal is closed, and when nobody reads its output any more. When the connection itself has ended, the agent can not send the status: it SHALL stop the program and warn that the operation stays in EXECUTING.

#### Scenario: Ctrl-C while an operation runs
- **WHEN** the agent is interrupted during `--delay 60s`
- **THEN** it ends within 3 s and the operation is FAILED with `The agent was stopped`

#### Scenario: The terminal is closed
- **WHEN** the agent gets SIGHUP while a program of `--on` runs
- **THEN** the program is stopped, and the operation is FAILED with `The agent was stopped`

#### Scenario: The output has no reader
- **WHEN** `c8y mqtt agent | head -1` runs and an operation arrives
- **THEN** the operation is FAILED with `The agent was stopped`, and the agent ends

#### Scenario: The owner of the connection ends
- **WHEN** a joined agent runs a program and the owner of the connection ends
- **THEN** the program is stopped, the agent warns that the operation stays in EXECUTING, and ends with exit code 100

### Requirement: Ctrl-C ends the agent without the network
When the agent is stopped while the status of an operation cannot be sent, it SHALL give up after a few seconds and warn about the operation.

#### Scenario: The network is lost
- **WHEN** the network is lost while the agent sends a status and Ctrl-C is pressed
- **THEN** the agent ends within 10 s and says which status was not sent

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

