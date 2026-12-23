## Why

A try-out of `c8y mqtt` and `c8y smartrest` found results which a script cannot tell apart and messages which do not say what to do.

## What Changes

Only the `mqtt` and `smartrest` commands change.

- With `--count`, the end of `--duration` before the count is exit code 106.
- An empty pipe sends nothing with a warning. No input at all is exit code 101.
- `connect --background` fails when a command in a terminal holds the connection.
- No question is drawn without a terminal.
- `smartrest decode` reads the documents of `subscribe`, and refuses an ID which is not a number.
- Clearer messages for a refused login, the session mode, a refused port, unknown topics and operations.
- `connect --interactive` with piped rows is exit code 100 when a row failed.
- Ctrl-C ends the agent within seconds when the network is lost.
