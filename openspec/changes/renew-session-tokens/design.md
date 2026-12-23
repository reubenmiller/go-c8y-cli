## Context

Facts of the code (origin/v3 and v2.60.0):

- `set-session` exports `C8Y_TOKEN` and leaves `C8Y_PASSWORD` empty when the session has a token. Only the setting `session.alwaysIncludePassword` (default `false`) changes this.
- `C8Y_SESSION` points to the session file. The password is in this file unless `storage.storePassword` is `false`, and it is encrypted by default.
- The settings of the addons turn on `encryption.cachePassphrase`, so `C8Y_PASSPHRASE` is in the terminal. Every program started there can decrypt the file. Leaving out `C8Y_PASSWORD` prevents accidents (logs, child processes, screenshots), not a program that searches for it.
- A running command cannot change the environment of the terminal. `C8Y_TOKEN` keeps the old token until the next `set-session`.

Facts of the platform (https://cumulocity.com/docs/authentication/oai-secure/):

- With session management, the platform issues a new token after the renewal timeout, when a request arrives with a token that is still valid. The old token stays valid for one minute.
- Without session management, a token cannot be renewed. A new login is needed.
- The number of parallel sessions of a user is limited, and the oldest one ends. A login on every command can therefore end the sessions of the user in the browser.

## Decisions

**D1: Three sources, the password last.**
1. The token in the session file, when it is for the same host and user and expires later than the one in the environment.
2. The new token of the platform. This needs no password. The live check (task 1.1) has to show how it arrives for a client that sends a bearer token. If it does not work, this source is dropped and the design says so.
3. One login with the password of the session.

**D2: Only when needed.** Before a request, when the expiry time of the token has passed. After a 401, once for each command: the refused request is sent again one time, also a POST, because the platform refused it before it did anything. A second 401 is returned to the user. `--dry` never renews.

**D3: The password stays where it is.** It is read from the session file at the moment of the login, kept in memory for this login, and never written to the environment, a log, the activity log, an argument or a child process. No password, and no copy of one, is stored in a new place. When the user sets `C8Y_TOKEN`, `C8Y_USER` and `C8Y_PASSWORD` without a session file (CI), the renewal uses these values and keeps the new token in memory.

**D4: Only the token is saved.** It replaces the old token in the session file, encrypted when the file is. The write is atomic and holds a lock, so parallel commands log in once and the others take the new token from the file. With `storage.storeToken` `false` nothing is written, and only this command uses the new token.

**D5: The same user.** The user of the token has to be the user of the session. Otherwise there is no login.

**D6: No locked accounts.** After a failed login, c8y does not try again with this session until the session file changes, for example by `set-session`. The mark holds the path and the time of the file, not the password.

**D7: Never a prompt.** A missing passphrase, a two-factor code, SSO, a certificate login and a session of a password manager end with the 401, the reason and the hint to run `set-session`. A command in a script must not wait for input or open a window.

**D8: MCP.** `c8y mcp serve` already renews its session. It turns the renewal off for the commands it starts, so that there is one owner.

**D9: Without a stored password.** `storage.storePassword` `false` is a supported way of working: the first two sources still work. The docs recommend it when the live check confirms the second source.

## Risks

- Two users in one terminal: D5.
- Programs that read `C8Y_TOKEN` keep the old token. The docs show `c8y sessions login` for them.
- The clock of the computer is wrong: an expiry time in the past leads to one unneeded renewal, not to a loop.
