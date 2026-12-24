## 1. SDK

- [x] 1.1 `ext:` for agents, device groups, smart groups, device profiles, software, firmware and configuration, with the check of the kind (D4).
- [x] 1.2 Device-only `ext:` and `query:` (D8), strict `query:` (D5), and an error for a form without a value (D3).

## 2. CLI

- [x] 2.1 Read the forms in `pkg/c8ystream` (D1, D2, D6) and use them in the commands, request bodies and extension commands.
- [x] 2.2 `--id` of the inventory commands which only take an id.
- [x] 2.3 Tests for each kind of flag, for delete commands with bad values, and a guard so that new commands use the shared functions.

## 3. Docs and checks

- [x] 3.1 The page about references by name, the upgrade guide and docs/proposals/BREAKING_CHANGE_CANDIDATES.md.
- [x] 3.2 Compare all commands with v2.60.0 for ids and plain names: no difference.
