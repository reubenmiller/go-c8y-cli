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
- **THEN** the renewed token is used for this command and is not written to a file or the keyring

### Requirement: Take over the token which the platform sends
When the platform sends a new token in place of the token of the session, the command SHALL use it, and SHALL keep it for the next commands and the other terminals of the same session file. This SHALL need no password, passphrase or input. The new token SHALL be of the same user and tenant.

#### Scenario: Renewal timeout has passed
- **WHEN** the renewal timeout has passed, `c8y devices list` runs, and the platform then revokes the old token
- **THEN** the next command of the terminal sends one request, with the new token, and there is no login

#### Scenario: Another terminal
- **WHEN** another terminal of the session has a token which was replaced once or several times
- **THEN** its next command uses the last token, without a login

#### Scenario: set-session
- **WHEN** the token of the encrypted session file was replaced, and `set-session` runs
- **THEN** it exports the new token, without a login

#### Scenario: MCP server
- **WHEN** a command of `c8y mcp serve` gets the new token
- **THEN** the next commands of the server and of the terminals of the user use it

#### Scenario: Nothing would keep the new token
- **WHEN** `session.autoRenewToken` or `storage.storeToken` is `false`, or the session is not in a file
- **THEN** the login gets a token which the platform does not replace

#### Scenario: Debug output
- **WHEN** a command gets a new token with `--debug` and with the cache on
- **THEN** the new token is in no output, log or cache file

#### Scenario: Dry run
- **WHEN** a command with `--dry` sends a lookup, and the response has a new token
- **THEN** the token is kept for the next commands and is in no output, and there is no login

#### Scenario: Renewal turned off
- **WHEN** a command does not take over new tokens, and a response has one
- **THEN** the new token is in no output, log or cache file

### Requirement: Remove stored tokens
A stored token SHALL be removed from the keyring and from the folder of c8y after it has expired, also when its session is not used anymore. The keyring SHALL have at most one token for each session.

#### Scenario: A session which is not used anymore
- **WHEN** the stored token of a session has expired, and `set-session` runs for another session
- **THEN** its token and its files are removed, and the tokens of other sessions stay

#### Scenario: The keyring is locked
- **WHEN** the keyring cannot be opened during the cleanup
- **THEN** the file which names the token stays, and a later cleanup removes both

#### Scenario: Logout
- **WHEN** `c8y currentuser logout` ends the session of the stored token
- **THEN** the token is removed

### Requirement: Keep the renewed token of a session
When the platform sent the renewed token, or the passphrase had to be asked for, it SHALL be kept for the next commands: in the keyring of the operating system, or, when there is none or `storage.useKeyring` is `false`, in a file which is encrypted with the old token. It SHALL never be written to a file as plain text. A command whose token was not replaced SHALL not open the keyring.

#### Scenario: No keyring
- **WHEN** the keyring returns an error, does not answer or cannot hold a token of this size
- **THEN** the file is used, and the command succeeds

#### Scenario: Another session
- **WHEN** a command uses another session file, host or user
- **THEN** it does not get the token

### Requirement: No renewal in unsafe cases
The renewal SHALL not ask for input in the terminal. It SHALL only run the pin entry command of the user when a user is at the terminal and a login is needed and allowed. It SHALL not log in as another user than the one of the token. After a failed login it SHALL not try again until the session changes.

#### Scenario: No password available
- **WHEN** the token has expired and the session has no password that can be read
- **THEN** the command fails with the exit code of v2.60.0, and the error gives the reason and names `set-session`

#### Scenario: Pin entry command
- **WHEN** the session is encrypted, `C8Y_PASSPHRASE` is not set, the setting `pinEntry` is set, the token was revoked, and three commands run in a terminal
- **THEN** the pin entry command runs once, there is one login, and all three commands succeed

#### Scenario: Pin entry command in a script
- **WHEN** the same commands run without a terminal or in CI mode
- **THEN** the pin entry command does not run, and the command fails with the reason

#### Scenario: No confirmation of the login
- **WHEN** a command which only reads renews the token in a terminal
- **THEN** the user is not asked to confirm anything

#### Scenario: Wrong password
- **WHEN** the token has expired, the stored password is wrong, and five commands run
- **THEN** there is one login attempt in total

#### Scenario: Token of another user
- **WHEN** the token belongs to another user than the session
- **THEN** there is no login
