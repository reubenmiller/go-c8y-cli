## Why

When the token of a session has expired or was revoked, v2.60.0 fails with a 401 and the user has to run `set-session` again. The maintainer wants v3 to renew the token by itself (decided on 2026-12-23: on by default), and wants passwords to be stored and passed on as little as possible.

Today v3 seems to do this, but only because of a bug (finding P4 of the production audit): it ignores the token and logs in with the password on every command. The fix of P4 makes v3 use only the token. This change adds the renewal on top of it.

## What Changes

- An expired or refused token is renewed when a command needs it, and only then. The command continues with the new token.
- Sources, in this order: a newer token in the session file, a new token from the platform, a login with the password of the session.
- The new token replaces the old one in the session file, so other commands and terminals use it too.
- The password is never exported for a session with a token. This is already so, and gets a test.
- When a renewal is not possible, the error says why and names `set-session`.
- New setting `session.autoRenewToken` (default `true`).

A command that failed in v2.60.0 can now work. Nothing else changes.

Not included: a system keychain, and leaving `C8Y_PASSWORD` out of the environment of BASIC sessions. The second one can break scripts and is added to docs/proposals/BREAKING_CHANGE_CANDIDATES.md.

## Capabilities

### New Capabilities
- `session-token-renewal`: when and how the token of a session is renewed, and what happens to the password.

## Impact

`pkg/config`, `pkg/cmdutil`, `pkg/c8ysession`, `pkg/mcpserver`, the settings docs and the sessions page. The SDK needs reubenmiller/go-c8y#344.
