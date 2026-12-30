Start after the fix of finding P4 (token first) is merged in the CLI. Test first. Offline tests use the fake server only.

## 1. Platform renewal

- [x] 1.1 Live check through the GitHub workflow, without changing the tenant: does a request with a valid bearer token return a new token after the renewal timeout, and in which header? Does a login with a password count as a parallel session? Write the answers into design.md. (Not confirmed: the renewal timeout is 1 day.)
- [x] 1.2 If it works: take the new token from the response and save it (D4). If not: remove source 2 from D1. (Removed.)

## 2. Renewal

- [x] 2.1 Token source of the CLI with the sources and triggers of D1 and D2.
- [x] 2.2 Lock, atomic write and the mark after a failed login (D4, D6), with tests of several processes on Linux, macOS and Windows.
- [x] 2.3 Errors with a reason (D7), the setting, and `c8y mcp serve` (D8).
- [x] 2.4 Offline suites for every scenario, including the search for the password.

## 3. Docs

- [x] 3.1 Settings, the sessions page (how renewal works, working without a stored password, `C8Y_PASSPHRASE`), and the upgrade guide.
- [x] 3.2 docs/proposals/BREAKING_CHANGE_CANDIDATES.md: do not export `C8Y_PASSWORD` for BASIC sessions, as c8y can read it from the session file.

## 4. Tokens from the platform (D13)

- [x] 4.1 Live test of 24 hours: a token of `POST /tenant/oauth`, sent as a bearer token, is replaced after the renewal timeout.
- [x] 4.2 Take over the new token in the transport, the login commands and the MCP server, and keep it for the next commands.
- [x] 4.3 Log in with `POST /tenant/oauth` when the next commands take over the new token.
- [x] 4.4 Offline tests of every scenario, and the docs.
- [x] 4.5 Remove stored tokens which have expired, and the token of a logout (D14).
- [x] 4.6 Security review, and fixes for its findings (D15).
