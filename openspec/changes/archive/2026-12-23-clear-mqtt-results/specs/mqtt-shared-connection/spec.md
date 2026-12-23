## ADDED Requirements

### Requirement: Background does not borrow a connection
`c8y mqtt connect --background` SHALL start nothing and end with 100 when the connection belongs to a command which is not a background connection, and SHALL name that command. An owner which is closed by `c8y mqtt disconnect` SHALL say so on stderr.

#### Scenario: A subscribe holds the connection
- **WHEN** `c8y mqtt connect --clientId dev01 --background` runs while `c8y mqtt subscribe` owns the connection
- **THEN** the exit code is 100 and the text names `c8y mqtt subscribe` and its pid

#### Scenario: Disconnect
- **WHEN** `c8y mqtt disconnect --clientId dev01` closes the connection of a running subscribe
- **THEN** the subscribe prints `closed by c8y mqtt disconnect` and ends with 0
