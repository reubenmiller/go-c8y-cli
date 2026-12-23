Rules for all groups: read design.md, a neighbor command (`pkg/cmd/realtime/subscribe_subscribe.manual.go`, `devices enroll`) and `internal/guardrails` first. Session mode, confirmation, `--dry`, views, completion, examples and generated docs for every command. Few Go packages (D1). `GOOS=windows go vet ./...`. Offline tests use the fake server only. If the SDK, the platform or cobra behaves differently from the design, follow the fact, change the design in the same PR and say so in the PR text.

## 1. CLI-A: `c8y mqtt` and the shared connection (branch feat/v3-mqtt)

- [x] 1.1 Pin go-c8y to the merged SDK head. `tool` directive for the fake server, `golang.org/x/sys` as a direct dependency. `tests/run-offline.sh` with the MQTT addresses and a private socket folder (D13).
- [x] 1.2 `pkg/mqttshare`: identity and key (D3), folder checks, lock for Linux, macOS and Windows, `Open` (D4). Tests with several processes: ten starts, SIGKILL, waiting for a short owner, wrong folder, long path.
- [x] 1.3 `pkg/mqttshare`: the protocol (D5) with owner and client, peer check, limits, slow readers, `bye` and `handled`, another version, another login. Fuzz test for the reader. `-race`.
- [x] 1.4 Connection flags, credentials, settings `settings.mqtt.coreUrl` and `serviceUrl` (D2), the protection and the confirmation (D7), the exit codes (D8), `--dry`.
- [x] 1.5 `publish` and `subscribe`. `--decode` uses the SDK package.
- [x] 1.6 `check`, `connections`, `disconnect`.
- [x] 1.7 `connect` with foreground, `--interactive` and `--background` (D9). The common list of secret variables. The test that looks for the password in arguments, environment, log and socket.
- [x] 1.8 MCP: write list, denied commands and flags (D10), with tests in `pkg/mcpserver`. Guardrail tests pass without new exceptions, or each one has a reason in the PR.
- [x] 1.9 Views, generated docs, the concept page `docs/go-c8y-cli/docs/concepts/mqtt-connection.md` (sharing, several sessions, limits, protection), and `devices enroll` help that names `c8y mqtt subscribe` next to mosquitto.
- [x] 1.10 Offline suites for every scenario of specs/mqtt-commands and specs/mqtt-shared-connection.

## 2. CLI-B: `c8y smartrest` (branch feat/v3-smartrest, after CLI-A is merged)

- [ ] 2.1 `templates list` and `templates get`, `decode`, with views and without a session.
- [ ] 2.2 `send` with raw rows, check, `s/e`, replies, `--child`, `--mode`, `--noCheck`, `--wait` (D11).
- [ ] 2.3 The builder for template commands: flags from fields, groups, dates, help, completion, number alias, suggestions for unknown names. The rule when it runs, with a test and the start time before and after in the PR.
- [ ] 2.4 `encode` with the same builder, also for downstream templates, hidden in the generated docs.
- [ ] 2.5 The tests for flag names (catalog against global flags and flags of `send`), session mode of every template command, and MCP classification.
- [ ] 2.6 Generated docs, offline suites for every scenario of specs/smartrest-commands.

## 3. CLI-C: `c8y mqtt agent` and the tutorial (branch feat/v3-mqtt-agent, after CLI-B is merged)

- [ ] 3.1 Start, work list, status rows, children, output, end (D12). The role `agent` on the socket.
- [ ] 3.2 `--on` with all safety rules of D12. Tests for hostile text, exit codes, time limit with a grandchild, large output, no credentials in the environment.
- [ ] 3.3 Offline suites for every scenario of specs/mqtt-test-agent, one with an agent that joins `connect --background`.
- [ ] 3.4 Tutorial `docs/go-c8y-cli/docs/tutorials/mqtt-device.md`: enroll or register, check, subscribe and publish in two terminals, send by name, answer an operation, the agent, a safe `--on` script, clean up. Every command was run against the fake server.
- [ ] 3.5 Notes for the release (new commands, the names `mqtt` and `smartrest`), ai-agents page (which commands are writes), known limits.
- [ ] 3.6 Archive this change and the one in go-c8y. `openspec validate --all --strict` in both.
