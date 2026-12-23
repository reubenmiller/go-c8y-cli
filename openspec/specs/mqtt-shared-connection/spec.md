# mqtt-shared-connection Specification

## Purpose
Commands for one device share one MQTT connection on the computer of the user.
## Requirements
### Requirement: Commands for one device share one connection
The first command that connects for a tenant, endpoint and device SHALL own the connection. A later command of the same computer user for the same tenant, endpoint and device SHALL use it and SHALL not open a second one. It SHALL print once on stderr whose connection it uses.

#### Scenario: Publish joins a running subscribe
- **WHEN** `c8y mqtt subscribe --clientId dev01 --topic s/ds` runs and `c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"` runs in another terminal
- **THEN** the measurement is stored, the subscription goes on, the fake broker counted one connection, and the output of the publish has `shared` true

#### Scenario: Ten commands start at the same moment
- **WHEN** ten `c8y mqtt subscribe` commands for one client ID start at once
- **THEN** the fake broker counts one connection, and each command gets the next operation

#### Scenario: Another endpoint
- **WHEN** a connection for dev01 is open on Core and a command uses `--endpoint service`
- **THEN** it opens its own connection and both stay open

### Requirement: The owner is found after a crash
Ownership SHALL be an operating system lock that is released when the process dies. A left-over socket SHALL be removed only by the holder of the lock.

#### Scenario: SIGKILL
- **WHEN** the owner is stopped with SIGKILL and `c8y mqtt publish` runs for the same client ID
- **THEN** the publish connects by itself and succeeds, and no file has to be removed by hand

### Requirement: The local socket is private
The socket SHALL be in a folder that only the current user can open, and the command SHALL fail when the folder belongs to another user, is a link or has permissions for others. The socket SHALL carry no password, token, key or certificate content. No input on the socket SHALL end the owner or its MQTT connection.

#### Scenario: Wrong permissions
- **WHEN** the folder has the permission 0755 or is a symbolic link
- **THEN** the command fails, names the folder and does not connect

#### Scenario: Bad input
- **WHEN** a client sends a line of 2 MiB, broken JSON, a request before `hello`, or the protocol version 99
- **THEN** only that client is closed, with an error where possible, and the subscription of the owner goes on

#### Scenario: Long path
- **WHEN** `C8Y_MQTT_SOCKET_DIR` gives a socket path of more than 103 bytes
- **THEN** the error names the variable

### Requirement: Joined commands get their messages and cannot disturb others
The owner SHALL subscribe to a topic once and give each message to every command that asked for it, and SHALL unsubscribe when the last one leaves. A command that does not read SHALL be closed with an error and SHALL not delay the others or the owner.

#### Scenario: Two readers
- **WHEN** two joined commands subscribe to `s/ds` and one ends
- **THEN** the other still gets operations, and the broker saw one SUBSCRIBE

#### Scenario: A reader that does not read
- **WHEN** a joined subscription is paused (SIGSTOP) while many messages arrive
- **THEN** the other commands get all messages, and the paused one ends with an error when it goes on

#### Scenario: Late subscription
- **WHEN** a command joins `s/ds` after an operation was delivered
- **THEN** it prints the hint to ask again with `c8y smartrest send 500`

### Requirement: The end of the owner is visible
When the owner ends, joined subscriptions SHALL end with a text that names the owner and a non-zero exit code, and SHALL not connect by themselves. A joined publish SHALL be reported as failed or as possibly sent, and SHALL be repeated only when the owner said that it was not processed.

#### Scenario: Ctrl-C in terminal 1
- **WHEN** the owner is interrupted while a joined subscription runs
- **THEN** the joined one ends within 3 s with exit code 100, and the broker counted no new connection

#### Scenario: A publish owner ends
- **WHEN** a `c8y mqtt subscribe` starts while a short `c8y mqtt publish` owns the connection
- **THEN** the subscription waits, connects when the publish has ended, and keeps running

### Requirement: Several sessions
Commands of another tenant SHALL never join. The same tenant SHALL be recognized through its ID and domain name, also with another host name or session file. A command with another user or certificate SHALL fail and name the owner, unless `--useOpenConnection` is given.

#### Scenario: Two tenants with the same client ID
- **WHEN** two sessions for two fake servers with different tenants use the client ID dev01 at the same time
- **THEN** both have their own connection, and each publish arrives at its own tenant

#### Scenario: Another user of the same tenant
- **WHEN** the owner uses a device user and a second command uses the session user
- **THEN** the second fails with exit code 101 and names command, pid and user of the owner, and works with `--useOpenConnection`

### Requirement: Background connection
`c8y mqtt connect --background` SHALL return when the connection works, with its document, and keep the connection in a process of its own without a terminal. Credentials SHALL go to that process only through a pipe. A failure to connect SHALL be reported by the command that the user started.

#### Scenario: Start, use, stop
- **WHEN** `connect --background`, `publish`, `subscribe --count 1` and `disconnect` run one after the other for one client ID
- **THEN** all succeed, the broker counted one connection, and no c8y process is left

#### Scenario: Nothing to see for other processes
- **WHEN** the background process runs with the username and password of the session
- **THEN** the password is not in its arguments, its environment, its log file or on the socket

#### Scenario: Refused login
- **WHEN** the password is wrong
- **THEN** the command prints the MQTT error, ends with exit code 1, and no process is left

### Requirement: List and close connections
`c8y mqtt connections` SHALL list the open connections of all sessions of the computer user without contacting a platform. `c8y mqtt disconnect` SHALL close only a connection of the tenant of the current session and SHALL never send a signal to a process.

#### Scenario: Another tenant
- **WHEN** a connection of tenant A is open and `c8y mqtt disconnect --clientId dev01` runs with a session of tenant B
- **THEN** the exit code is 4 and the connection stays open

### Requirement: Background does not borrow a connection
`c8y mqtt connect --background` SHALL start nothing and end with 100 when the connection belongs to a command which is not a background connection, and SHALL name that command. An owner which is closed by `c8y mqtt disconnect` SHALL say so on stderr.

#### Scenario: A subscribe holds the connection
- **WHEN** `c8y mqtt connect --clientId dev01 --background` runs while `c8y mqtt subscribe` owns the connection
- **THEN** the exit code is 100 and the text names `c8y mqtt subscribe` and its pid

#### Scenario: Disconnect
- **WHEN** `c8y mqtt disconnect --clientId dev01` closes the connection of a running subscribe
- **THEN** the subscribe prints `closed by c8y mqtt disconnect` and ends with 0

### Requirement: The end of a background connection is reported
When a background connection ends on its own, the next command which connects the client ID, and `disconnect`, SHALL print once when and why it ended.

#### Scenario: The platform closed the connection
- **WHEN** the platform closes a background connection and `publish` runs for the same client ID
- **THEN** standard error says when and why the background connection ended

### Requirement: The table of connections shows the tenant
The table of `connections` SHALL have the client ID, tenant and user as its first columns.

#### Scenario: Two tenants
- **WHEN** two tenants have a connection with the same client ID
- **THEN** the table shows the tenant of each one

