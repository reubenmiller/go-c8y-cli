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

A new token from the platform was planned as a source between these two. It was dropped, because the live check could not confirm it (see "Live check"), and added later by D13.

A login counts as failed when the platform refuses it (a 4xx other than 408 and 429). A login which got no answer (network error, timeout, 429, 5xx) does not block the next command, as it does not count against the account.

**D2: Only when needed.** Before a request, when the expiry time of the token has passed. After a 401, once for each command. The platform has to refuse the token itself (`GET /user/currentUser`) before there is a login. The refused request is sent again one time, also a POST, because the platform refused it before it did anything. A second 401 is returned to the user. `--dry` never signs in (see D15).

**D3: The password stays where it is.** It is read from the session file at the moment of the login, kept in memory for this login, and never written to the environment, a log, the activity log, an argument or a child process. No password, and no copy of one, is stored in a new place. When the user sets `C8Y_TOKEN`, `C8Y_USER` and `C8Y_PASSWORD` without a session file (CI), the renewal uses these values and keeps the new token in memory.

**D4: Only the token is saved.** It replaces the old token in the session file, encrypted when the file is. The write is atomic and holds a lock, so parallel commands log in once and the others take the new token from the file. With `storage.storeToken` `false` nothing is written, and only this command uses the new token.

**D5: The same user.** The user of the token has to be the user of the session. Otherwise there is no login.

**D6: No locked accounts.** After a failed login, c8y does not try again with this session until the session file changes, for example by `set-session`. The mark holds the path and the time of the file, not the password.

**D7: Never a prompt.** (Changed for the passphrase by D10.) A missing passphrase, a two-factor code, SSO, a certificate login and a session of a password manager end with the 401, the reason and the hint to run `set-session`. A command in a script must not wait for input or open a window.

**D8: MCP.** `c8y mcp serve` already renews its session. It turns the renewal off for the commands it starts, so that there is one owner.

**D9: Without a stored password.** `storage.storePassword` `false` is a supported way of working: the first source still works. An expired token then needs `set-session`.

**D10: The pin entry command gives the passphrase.** Added on 2026-12-28, after 3.0.0-beta.11 did not renew the token of a user with `pinEntry` and without `encryption.cachePassphrase`. When a user is at the terminal, the renewal runs the pin entry command, after all checks which make a login pointless. It does not read the standard input, which can be piped data, and it never falls back to a question in the terminal.

**D11: The keyring first, then a file.** The next command has the old `C8Y_TOKEN` and cannot read the session file, so it would ask again. The new token is therefore kept in the keyring, or in a file encrypted with the old token (AES-GCM, key from HMAC-SHA256 of the old token) when there is no keyring. A small file for each old token says where the new one is, so a valid token never opens the keyring. The password and the passphrase are not kept. The keyring was chosen by the user; on macOS, other programs of the same user can read the entry with `/usr/bin/security`, so `storage.useKeyring` turns it off.

**D12: `sessions login` starts its own binary.** The default provider command is `c8y sessions set`. The first `c8y` of the PATH can be version 2, which logs in with `POST /tenant/oauth`. According to the platform source, such a token is revoked 60 seconds after the first request which follows the renewal timeout, and the new one is only in a cookie. `POST /tenant/oauth/token` gives a token which is not replaced. This also answers the open question of the live check above.

**D13: Take over the token which the platform sends.** Added on 2026-12-30, after a live test of 24 hours. This is source 2 of the first plan, with another login: `POST /tenant/oauth` instead of `POST /tenant/oauth/token`.

Seen in the live test, with a renewal timeout of 1 day:

- The first request after 24 hours got a new token in the cookie `authorization`, although the old one was sent as a bearer token.
- Within the next minute, a request with the old token got the same new token again. So commands which run at the same time agree.
- After 90 seconds the old token was refused with "Token is terminated". The new one still worked, also after this 401 and with another user agent.

Rules:

- c8y logs in this way only when the next commands take over the new token: `session.autoRenewToken` and `storage.storeToken` are on, and the session is in a regular file. Otherwise the terminal would lose its token after the renewal timeout.
- The new token has to be of the same user and tenant. It is taken from every response to the token of the session, and the cookies are removed, so that they get into no cookie jar, cache or log.
- It is always kept in the store of D11, also for a plain session file. Otherwise each command would send its old token first and get a 401. The links of the store are followed, as a terminal can have a token which was replaced several times.
- The session file is only written when its token is the replaced one, and when that needs no passphrase.
- `set-session` and `sessions login` start with the token of the store, and store a token which they get themselves.
- The commands of `c8y mcp serve` don't renew the token, but they store a new one for the session file of the user (`C8Y_TOKEN_SESSION_FILE`). The server reads the store before each command.
- c8y does not see the answer of a websocket connection. A token which is older than an hour is used for one request before.
- A platform without this login (404, 405 or no cookie) gets the other login. A refused login is not repeated.

**D14: Remove stored tokens.** Added on 2026-12-30. The keyring has one entry for each session file, host and user, so renewals don't add entries. A session which is not used anymore would leave its entry and its files for ever.

- `set-session`, `sessions login` and each renewal remove the tokens of all sessions whose last token has expired. The keyring cannot be listed, so the files of D11 are the list. A file which names the keyring stays until the entry is gone, for example when the keyring is locked.
- The token in the entry is checked before it is removed, as another command may have stored a new one at that moment.
- A file of a session which is still used is removed 30 days after its token has expired. This is about 30 files with one renewal each day.
- `currentuser logout` removes the token which it ended. The token of another login of the same session stays.
- The empty lock file of a session stays. Removing it could let two commands renew at the same time.

**D15: Findings of the security review.** Added on 2026-12-30.

- A dry run had no transport for the token, but the lookup of an upsert is sent in a dry run too. The new token was then in the output, sent back as a cookie, or in the cache, also for an agent of `c8y mcp serve`, and the session lost it. A dry run now takes over the token, and never signs in. A client which does not take over a token removes it from the response.
- A dry run sends the stored token, which is not the one of `C8Y_TOKEN`, so it was not hidden in the output. Each bearer token is hidden now.
- A new token in the response of a microservice is only used after the platform accepted it, and a value with other characters than a token is ignored.
- `c8y mcp serve` signs in to a session of a provider or of the environment with a token which is not replaced, as its commands could not store a new one.
- The commands of `c8y mcp serve` can't read the second folder of stored tokens either.
- A keyring which stores the token after c8y stopped to wait for it is cleaned up too.
- The account of an entry is readable since 2027-01-02, for example `peter@example.com (0123456789ab)`, and the files name it. Entries of older betas, whose account is only a hash, are still read, and removed with the next renewal, logout or cleanup.

**Security.** Three things are weaker than with a token which is not replaced: a stolen token can be renewed until the absolute timeout of the session, a valid token is in the keyring where other programs of the user can read it, and an old token together with the folder opens the new token in a file. The docs name them and how to turn the renewal off.

Not solved by D13: other programs with `C8Y_TOKEN` are refused after the renewal. A tenant which checks the user agent of a session refuses them from the start. Version 2 has both limits. SSO sessions are not part of this.

## Notes from the implementation

- The login has the context of the refused request. Its approver is removed, or the user is asked to confirm a command which only reads.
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
- Programs that read `C8Y_TOKEN` keep the old token, which is revoked one minute after the platform replaced it (D13). The docs show `c8y sessions login` for them.
- The clock of the computer is wrong: the platform decides whether the token has expired, so there is one more request for each command, but no login.
