## Why

A second try-out of `c8y mqtt` and `c8y smartrest` found tables which lose fields, early ends which exit with 0, and rows and topics which were sent although they can not work.

## What Changes

Only the `mqtt` and `smartrest` commands change.

- The tables of `subscribe`, `connect --topic`, `agent` and `connections` have fixed columns.
- With `--count`, a disconnect before the count is exit code 106.
- `publish` refuses topics on which only the platform sends, and white space at the ends of a topic.
- `smartrest send` refuses a name in place of the number and templates which only the platform sends. `decode` adds the description and warnings.
- A background connection which ended on its own is reported.
- Clearer help and messages.
