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

## Live check

Done on 2026-12-23 with a read-only test in PR CI (reubenmiller/go-c8y#347, closed without merging). It used two password logins with `POST /tenant/oauth/token`.

Seen on the test tenant:

- The session configuration is in `GET /tenant/loginOptions/OAUTH2_INTERNAL`. The list of login options does not have it.
- Renewal timeout 1 day, absolute timeout 14 days, 5 parallel sessions per user.
- A token is valid for 2 days (`basic-token.lifespan.seconds`). Its claims are `aud exp iat iss jti nbf sub tci ten tfa xsrfToken`.
- The login returns the token in the body (`access_token`) and sets no cookie. A request with the bearer token returns no cookie and no token before the renewal timeout.
- After a second login, the first token still works.

Not confirmed:

- Whether a bearer token gets a new token after the renewal timeout, and where it is. A job cannot wait for 1 day, and the check must not change the timeout.
- Whether a password login counts as a parallel session. Two logins stay below the limit of 5. The docs say that the oldest session ends when the limit is passed, so c8y keeps logins rare (D2, D4, D6).

## Decisions

**D1: Two sources, the password last.**
1. The token in the session file, when it is for the same host and user and is not the one which was refused or has expired.
2. One login with the password of the session.

A new token from the platform was planned as a source between these two. It is dropped, because the live check could not confirm it (see "Live check").

A login counts as failed when the platform refuses it (a 4xx other than 408 and 429). A login which got no answer (network error, timeout, 429, 5xx) does not block the next command, as it does not count against the account.

**D2: Only when needed.** Before a request, when the expiry time of the token has passed. After a 401, once for each command. The platform has to refuse the token itself (`GET /user/currentUser`) before there is a login. The refused request is sent again one time, also a POST, because the platform refused it before it did anything. A second 401 is returned to the user. `--dry` never renews.

**D3: The password stays where it is.** It is read from the session file at the moment of the login, kept in memory for this login, and never written to the environment, a log, the activity log, an argument or a child process. No password, and no copy of one, is stored in a new place. When the user sets `C8Y_TOKEN`, `C8Y_USER` and `C8Y_PASSWORD` without a session file (CI), the renewal uses these values and keeps the new token in memory.

**D4: Only the token is saved.** It replaces the old token in the session file, encrypted when the file is. The write is atomic and holds a lock, so parallel commands log in once and the others take the new token from the file. With `storage.storeToken` `false` nothing is written, and only this command uses the new token.

**D5: The same user.** The user of the token has to be the user of the session. Otherwise there is no login.

**D6: No locked accounts.** After a failed login, c8y does not try again with this session until the session file changes, for example by `set-session`. The mark holds the path and the time of the file, not the password.

**D7: Never a prompt.** A missing passphrase, a two-factor code, SSO, a certificate login and a session of a password manager end with the 401, the reason and the hint to run `set-session`. A command in a script must not wait for input or open a window.

**D8: MCP.** `c8y mcp serve` already renews its session. It turns the renewal off for the commands it starts, so that there is one owner.

**D9: Without a stored password.** `storage.storePassword` `false` is a supported way of working: the first source still works. An expired token then needs `set-session`.

## Notes from the implementation

- The renewal is a round tripper below the cache of the CLI, so a cached response causes no login. Websockets don't use it, so the token is renewed when the connection is prepared. A subscription whose token expires or is revoked later is not renewed.
- A token of the session file which replaces a refused token is checked with `GET /user/currentUser` first, so a refused request is sent again at most once.
- A 401 can have another reason than the token, for example from a microservice, which may have done something already. So c8y checks the token with `GET /user/currentUser` and only renews when the platform refuses it too. A command which gets many 401 asks at most every 10 seconds.
- The expiry times of two tokens are not compared. The platform can revoke a token and then give new ones a shorter life, and each command would sign in again.
- The renewal only talks to the host of the session. A redirect to another host is not followed, as it would send the password there.
- `C8Y_PASSWORD` is not used with `--session`, as it belongs to the session of the terminal.
- The new token is only saved when the session file belongs to the user of the token. A file without any secret gets no plain token when `encryption.enabled` is on.
- A killed command can leave the new file next to the session file. The next renewal removes it. The owner of the session file stays the same, also with `sudo`.
- The lock and the mark of a failed login are in `.token-renewal` in the session home folder (or in the user cache folder when that is read-only). Without a session file the mark holds a hash of the old token.
- A request body up to 32 MiB is kept in memory to send it again. A larger refused request is not sent again.

## Risks

- Two users in one terminal: D5.
- Programs that read `C8Y_TOKEN` keep the old token. The docs show `c8y sessions login` for them.
- The clock of the computer is wrong: the platform decides whether the token has expired, so there is one more request for each command, but no login.
