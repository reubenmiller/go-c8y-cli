## ADDED Requirements

### Requirement: Renew an expired or refused token
A command SHALL renew the token of its session when the token has expired or the platform refuses it with a 401, and SHALL then continue with the new token. It SHALL do this at most once for each command. A valid token SHALL be used as it is, without a login.

#### Scenario: Valid token
- **WHEN** the token is valid and `c8y devices list` runs
- **THEN** one request is sent with this token, and no login

#### Scenario: Expired token
- **WHEN** the token has expired, the session file has the password, and `c8y devices list` runs
- **THEN** there is one login, the list is returned with exit code 0, and the next command sends no login

#### Scenario: Revoked token on a create command
- **WHEN** the platform answers a create command with a 401 because the token was revoked
- **THEN** there is one login, the command is sent again once, and one object exists

#### Scenario: Several commands at the same time
- **WHEN** ten commands of the same session start with an expired token
- **THEN** there is one login, and all ten succeed

#### Scenario: Another terminal
- **WHEN** a command in one terminal has renewed the token, and a command starts in a second terminal with the old token
- **THEN** the second command uses the token of the session file, without a login

#### Scenario: Wrong clock
- **WHEN** the token has expired by the clock of the computer, but the platform accepts it
- **THEN** the command uses the token, without a login

#### Scenario: A 401 with a valid token
- **WHEN** a request gets a 401 and the platform still accepts the token
- **THEN** there is no login, and the request is not sent again

#### Scenario: Turned off
- **WHEN** `session.autoRenewToken` is `false` and the token has expired
- **THEN** the command fails as in v2.60.0

### Requirement: Keep the password out of the environment
The password of a session with a token SHALL not be exported, logged, passed to a child process or stored in a new place because of the renewal. `session.alwaysIncludePassword` SHALL stay the only way to export it.

#### Scenario: Variables of set-session
- **WHEN** a session with a token is activated with the default settings
- **THEN** `C8Y_PASSWORD` is not set, and the renewal still works

#### Scenario: Look for the password
- **WHEN** a token is renewed with `--debug`
- **THEN** the password is in no output, log, activity log or argument of a process

#### Scenario: Another session
- **WHEN** a command runs with `--session`, and `C8Y_PASSWORD` is set
- **THEN** this password is not sent to the platform of the other session

#### Scenario: Redirected login
- **WHEN** the platform redirects the login to another host
- **THEN** the password is not sent there

#### Scenario: Token storage turned off
- **WHEN** `storage.storeToken` is `false`
- **THEN** the renewed token is used for this command and is not written to a file

### Requirement: No renewal in unsafe cases
The renewal SHALL not ask for input or open a window. It SHALL not log in as another user than the one of the token. After a failed login it SHALL not try again until the session changes.

#### Scenario: No password available
- **WHEN** the token has expired and the session has no password that can be read
- **THEN** the command fails with the exit code of v2.60.0, and the error gives the reason and names `set-session`

#### Scenario: Wrong password
- **WHEN** the token has expired, the stored password is wrong, and five commands run
- **THEN** there is one login attempt in total

#### Scenario: Token of another user
- **WHEN** the token belongs to another user than the session
- **THEN** there is no login
