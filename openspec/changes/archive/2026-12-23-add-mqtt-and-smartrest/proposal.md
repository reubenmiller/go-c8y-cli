## Why

Trying a device feature with c8y stops at `c8y devices enroll`. After that, users need `mosquitto_sub`, the numbers of the SmartREST templates and the quoting rules. The proposal docs/proposals/mqtt-and-smartrest.md was accepted on 2026-12-23 with answer (a) to Q1 to Q6 (#930). This change is the CLI part of its steps 0 to 3. The SDK part is the change with the same name in go-c8y (reubenmiller/go-c8y#342).

## What Changes

Everything is new and opt-in. No existing command, flag, default or output changes.

- `c8y mqtt check | publish | subscribe | connect | disconnect | connections`: an MQTT client for Core MQTT and the MQTT Service.
- One connection for several commands: the first command that stays open owns the connection, later commands for the same device join it, also from other terminals.
- `c8y smartrest send | templates list | templates get | encode | decode`: SmartREST rows, with one subcommand and real flags for each static template.
- `c8y mqtt agent`: a pretend device that answers operations.
- `c8y mcp serve` treats the new commands that connect as writes, and does not offer the ones that keep running in the background.
- Docs: generated command pages, a tutorial, and a concept page about the shared connection.

Not included: template collections (`smartrest collections`) and the Messaging Service (`mqtt messages`).

## Where the live facts change the proposal

Live probe of 2026-12-23 (reubenmiller/go-c8y#341, closed unmerged).

| Proposal | Fact | This change |
|---|---|---|
| A second connection closes the first one, so the CLI can rely on the broker to notice | Core MQTT often keeps both open, and only the newer one gets operations | The CLI itself prevents a second connection on one computer: the owner holds a lock for its whole life (design.md D4) |
| Pending operations are not sent on the MQTT Service, ask with 500 | They are sent after subscribing, as on Core MQTT. `s/ds` sends each operation once | The hint to use 500 is only for operations that were already delivered |
| (not known) | Core MQTT refuses `s/ds` until the device exists | A clear error that names template 100. The agent creates the device first |
| "If the platform reports the device as connected, ask first" is the protection | The status only changes when data arrives, so a connected but quiet device looks disconnected. After an own command it stays CONNECTED for up to 75 s | Ask when CONNECTED, but not when it comes from this computer. The first use of a client ID that already has a device gives a warning (D7) |
| (open point) | No token works | A session with only a token (SSO) fails early and names the ways to get device credentials |
| `--delay 20s` of the agent | `--delay` is a global flag already | The agent gives the global flag this meaning (D12) |
| The agent sends 114, 500 and subscribes | Rows of 500 and rows that are pushed cannot be told apart and have no operation ID | A pushed row is only a trigger. The list of 500 is the work list, so nothing is done twice (D12) |
| MQTT Service with a free topic from the session | Device users may only use SmartREST topics there. Free topics need a certificate. Nothing is echoed | Hints in the errors, and in the help of publish and subscribe |

## Capabilities

### New Capabilities
- `mqtt-commands`: check, publish, subscribe and connect, with their flags, output, exit codes, protection and MCP rules.
- `mqtt-shared-connection`: ownership, local socket, protocol, several sessions, background mode, connections and disconnect.
- `smartrest-commands`: send, templates, encode and decode, built from the catalog of the SDK.
- `mqtt-test-agent`: the pretend device.

### Modified Capabilities
None.

## Impact

- New packages: `pkg/cmd/mqtt`, `pkg/cmd/smartrest`, `pkg/mqttshare`. No package per template (build time).
- go.mod: the pinned go-c8y, `golang.org/x/sys` becomes a direct dependency, and a `tool` directive for `github.com/reubenmiller/go-c8y/v2/cmd/c8y-fakeserver`, so that `go mod tidy` keeps the go.sum entries of its broker.
- `pkg/mcpserver`: a list of write commands that wins over the read rules, because `* subscribe` is a read today.
- An extension that is called `c8y-mqtt` or `c8y-smartrest` can no longer be started by its short name, as for every new built-in command. The release notes say so.
