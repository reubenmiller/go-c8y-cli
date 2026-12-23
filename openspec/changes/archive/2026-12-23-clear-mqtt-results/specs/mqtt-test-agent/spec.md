## MODIFIED Requirements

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

## ADDED Requirements

### Requirement: Ctrl-C ends the agent without the network
When the agent is stopped while the status of an operation cannot be sent, it SHALL give up after a few seconds and warn about the operation.

#### Scenario: The network is lost
- **WHEN** the network is lost while the agent sends a status and Ctrl-C is pressed
- **THEN** the agent ends within 10 s and says which status was not sent
