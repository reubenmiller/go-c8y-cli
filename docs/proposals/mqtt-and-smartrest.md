# Proposal: MQTT and SmartREST in the SDK and the CLI

Status: accepted on 2026-12-23 with the recommended answers (see "Decisions"). Steps 0 to 3 are in scope. Steps 4 and 5 are decided afterwards.

## Goal

Try out Cumulocity device features from a terminal, without writing an agent. That means: connect as a device over either MQTT endpoint, send data, receive operations and answer them, and do so without knowing SmartREST template numbers by heart.

Everything is new and opt-in. No existing command or default changes.

## Facts the design rests on

From the Cumulocity documentation, read on 2026-12-23. The links are at the end.

| | Core MQTT | MQTT Service |
|---|---|---|
| Port with TLS | 8883 | 9883 |
| Port without TLS | 1883 | 2883 (off in shared public environments) |
| WebSocket | yes, 443, path `/mqtt` | no |
| MQTT versions | 3.1 and 3.1.1 only | 3.1, 3.1.1 and 5.0 |
| QoS | 0, 1, 2 | 0, 1 |
| Topics | SmartREST and JSON via MQTT only | any topic; SmartREST is a public preview, off by default (toggle `mqtt-service.smartrest`) |
| Username and password | `<tenant>/<user>` | `<tenant>/<user>`, and the user needs ADMIN for "Mqtt service" |
| Device certificate | CN = device part of the client ID | CN = client ID; username = tenant ID |
| Clean session | required | required |
| Pending operations on connect | sent after the subscription | not sent, ask with template 500 |
| Largest message | 16184 bytes | quota per tenant |

Four of these shape the design:

1. **Two protocol versions.** Core MQTT refuses MQTT 5. The SDK example `examples/device-enrollment` uses `paho.golang`, which speaks MQTT 5 only, so it works with the MQTT Service but not with Core MQTT.
2. **A client ID can be connected once.** Connecting with the ID of a real device takes that device offline, and a subscription to `s/ds` collects its operations. The tool has to protect users from this. It also means that a separate `publish` would disconnect a running `subscribe` with the same client ID, so the commands must share one connection.
3. **MQTT Service isolates devices.** A client sees only the messages of its own client ID. `subscribe '#'` does not show what other devices publish. Applications read those messages through the Messaging Service (Apache Pulsar, port 6651).
4. **Only passwords and certificates are documented.** A CLI session that holds only a token (for example after SSO) has no documented way to connect. It needs device credentials.

What exists already:

- The SDK has device enrollment with certificates, registration with a password, and the `smartresttemplates` service for template collections.
- The CLI has `devices enroll`, `deviceregistration register-basic` and `register-ca`. Its help tells users to continue with `mosquitto_sub`. This proposal replaces that step.

## Part 1: MQTT

### SDK: `pkg/c8y/mqtt`

One connection type for both endpoints. The endpoint selects the port, the protocol version and the rules, so the caller does not have to know the table above.

```go
conn, err := mqtt.Connect(ctx, client, mqtt.Options{
	Endpoint: mqtt.Core, // or mqtt.Service
	ClientID: "dev01",
	Auth:     mqtt.CertificateFiles("dev01.crt", "dev01.key"), // default: the client's username and password
})
if err != nil {
	return err
}
defer conn.Close()

err = conn.Publish(ctx, mqtt.Message{Topic: "s/us", Payload: []byte("211,25")})

for msg, err := range conn.Subscribe(ctx, "s/ds", "s/e").Items() {
	// ...
}
```

- It takes the host, tenant, TLS and proxy settings from the API client, and respects dry run.
- What an endpoint does not support is an error before anything is sent: QoS 2 or a retained message on the MQTT Service, or a WebSocket with a certificate on Core MQTT.
- Errors say what to do. "Not authorized" on port 9883 names the missing permission, or the certificate name that does not match the client ID.
- Subscriptions are `stream.Stream` values, like realtime and Notification 2.0.
- It is a separate package that `api.Client` does not import. Programs that do not use MQTT do not compile it.

Libraries: `paho.mqtt.golang` v1.5.2 for MQTT 3.1.1 (Core MQTT) and `paho.golang` v0.24.0 for MQTT 5 (MQTT Service). Both are maintained by Eclipse. Neither shows in the exported API, so they can be replaced later.

### CLI: `c8y mqtt`

```sh
# Is it reachable, and with which credentials? Checks DNS, TLS, login and permission for both endpoints
c8y mqtt check --clientId dev01

# Core MQTT is the default
c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
c8y mqtt subscribe --clientId dev01 --topic s/ds --topic s/e --duration 5m

# MQTT Service, with the files that "c8y devices enroll" wrote
c8y mqtt publish --endpoint service --clientId dev01 --topic sensors/room1 --payload '{"t":25}'

# Many messages over one connection
c8y util repeat 100 | c8y mqtt publish --clientId dev01 --topic s/us --template "'211,' + (20 + rand.int % 5)"
```

- Output is one JSON document per message (`topic`, `payload`, `qos`, `time`), so `--select`, `--filter`, `--output` and views work as for `realtime subscribe`. `--raw` prints only the payload.
- Credentials: `--cert` and `--key`, or a device user, or the session. If `<clientId>.crt` and `<clientId>.key` exist in the current folder, they are used.
- `--count`, `--duration` and Ctrl-C end a subscription as in the other subscribe commands.
- `--dry` prints the endpoint, client ID and messages, and does not connect.

### One connection for several commands

A user wants to watch `s/ds` in one terminal and publish in another, as the same device. Two connections cannot do this: the broker closes the first one. So commands for the same device share a connection.

**The first command that stays open owns the connection. Later commands for the same device join it.** There is nothing extra to start or to learn:

```sh
# Terminal 1: connects, and keeps the connection
c8y mqtt subscribe --clientId dev01 --topic s/ds --topic s/e

# Terminal 2: finds the open connection and publishes through it
c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
c8y smartrest send temperature --clientId dev01 --temperature 26
```

Terminal 2 prints `Using the open connection of dev01 (c8y mqtt subscribe, pid 4211)` on standard error. If no connection is open, `publish` connects, sends and disconnects, as before. This is how `ssh` shares a connection with ControlMaster.

Every command that stays open can be the owner: `subscribe`, `agent`, and a new `connect` for two more cases:

```sh
# Keep a device online, for scripts and CI
c8y mqtt connect --clientId dev01 --background
c8y mqtt publish --clientId dev01 --topic s/us --payload "114,c8y_Restart"
c8y mqtt subscribe --clientId dev01 --topic s/ds --count 1
c8y mqtt disconnect --clientId dev01

# One terminal for both directions: type SmartREST rows, see the replies
c8y mqtt connect --clientId dev01 --topic s/ds --interactive
```

For one question and one answer, a single command is enough. It subscribes first, so the reply cannot be missed:

```sh
c8y mqtt publish --clientId dev01 --topic s/us --payload 123 --replyTopic s/ds --count 1
```

How it works:

- The owner listens on a local socket (a Unix domain socket, which Windows 10 and later also support). The name is a hash of tenant, endpoint and client ID, so a command never joins the connection of another tenant or endpoint (see "Several sessions" below).
- The socket lies in a folder that only the current user can open. It carries messages, never credentials.
- The owner subscribes to a topic once and gives each message to every command that asked for it. It unsubscribes when the last one leaves.
- A joined command publishes with the login of the owner.
- The session mode and the confirmation are checked in the command that the user runs, so joining is not a way around them.
- When the owner ends, joined subscriptions end with a clear error and a non-zero exit code. They do not reconnect by themselves, because two of them would push each other out.
- After a crash, the next command finds a dead socket, removes it and connects itself. A lock file decides when two commands start at the same moment.
- `c8y mqtt connections` lists the open connections with their owner.
- A command that joins `s/ds` later does not get the operations that were already delivered. It prints a hint to ask again with `c8y smartrest send 500`.

This works on one computer and for one user. A connection from another computer, or the real device, is still replaced, which is what the next section is about.

#### Several sessions

Each terminal can have its own c8y session. What counts is the tenant and the user behind the session, not the session file:

| Terminal 2 compared with terminal 1 | Result |
|---|---|
| another tenant | its own connection. Both run side by side, also with the same client ID |
| same tenant, same user (also through another session file) | joins the open connection |
| same tenant, another user or certificate | stops with an error that names the owner. The platform would see the same device, so a second connection would close the first, and joining would send with the wrong login. `--useOpenConnection` joins anyway |

- The tenant is recognized by its ID and its own domain name (`domainName` of the current tenant), not by the host in the session. The same tenant reached through a custom domain is still the same device to the platform. A connection without a session, with only a certificate, can compare only the host it was given, and the help says so.
- The owner keeps the tenant and login it started with. Switching the session in its terminal with `set-session` changes the next commands there, not the open connection.
- `c8y mqtt connections` lists the open connections of all sessions, with host, tenant, user, client ID and endpoint. `c8y mqtt disconnect` closes only a connection of the tenant of the current session.
- The sockets lie in one folder per operating system user, not in the session folder, so sessions from different session folders find each other.

Other ways that were considered:

| Option | Why not as the main way |
|---|---|
| Only an interactive command | cannot be used from a second terminal or a script |
| Always a background process | something to start, stop and forget; still available as `connect --background` |
| A local MQTT broker on `localhost` that forwards to Cumulocity | works with any MQTT tool, but opens a port that every program on the computer can use, and needs topic and login rules of its own. thin-edge.io already does this well |
| Add a suffix to the client ID | the platform would see another device |

The sharing is part of the CLI. In the SDK one `mqtt.Conn` can publish and subscribe at the same time from several goroutines, so a program does not need it.

### Protecting real devices

- `--clientId` is required. There is no hidden default that could match a device.
- A command that joins an open connection of the same user does not ask, because nobody is disconnected.
- Otherwise, if the platform reports the device with this external ID as connected, the command asks first. `--force` skips the question, and a run without a terminal fails instead of asking. The MQTT Service does not support this connection status, so there the command warns when the device exists.
- Publish, subscribe and agent all count as writes, for the session mode and for `c8y mcp serve`. Subscribing counts too, because it can take over a connection and collect operations.

## Part 2: SmartREST

Five ways to make SmartREST easier. They build on each other and share one SDK package, `pkg/c8y/smartrest`, which holds the CSV rules (quotes are escaped with a backslash, not doubled as in normal CSV) and a catalog of the static templates (number, name, fields, types, required or not, direction). The package does not use the network.

### S1. Send rows without topics or quoting

```sh
c8y smartrest send --clientId dev01 211,25
c8y smartrest send --clientId dev01 --child pump01 --mode transient 211,25
c8y smartrest send --clientId dev01 < startup.csv
```

The command picks the topic (`s/us`, `t/us/pump01`), checks the row against the catalog, and listens on `s/e`. An error message from the platform is printed and gives a non-zero exit code. No error message is not proof of success, because `s/e` is a debugging aid, and the help says so.

- **For:** small, and useful on its own. Good for copying examples from the documentation.
- **Against:** users still need the numbers.

### S2. Templates by name, with real flags (recommended)

```sh
c8y smartrest send temperature --clientId dev01 --temperature 25
c8y smartrest send criticalAlarm --clientId dev01 --type c8y_Overheat --text "Too hot, stop"
c8y smartrest send measurement --clientId dev01 --fragment c8y_Water --series level --value 3.2 --unit m

c8y smartrest templates list
c8y smartrest templates get 511
```

Tab completion shows the names. `--help` shows the fields and the template number, so people learn the protocol while using it. The number works as an alias: `send 211 --temperature 25`.

The commands are built from the catalog when the CLI starts, in the way extension commands are built today. A new platform template is a new catalog entry, not a new Go package. This matters because command packages drive the build time of the CLI.

- **For:** the easiest to discover, and the catalog also serves the SDK, the agent and the documentation.
- **Against:** the catalog must follow the platform. Template 602 returns the valid numbers of a tenant, so a live test can report what is missing.

### S3. Explain and convert, offline

```sh
$ c8y smartrest decode '511,dev01,"echo \"hi\""'
{"id":"511","name":"command","device":"dev01","command":"echo \"hi\""}

$ c8y smartrest encode criticalAlarm --type c8y_Overheat --text 'Too hot, stop'
301,c8y_Overheat,"Too hot, stop"
```

`c8y mqtt subscribe --decode` adds the same fields to received messages. No tenant is needed, so this also helps in firmware tests and support cases.

### S4. A device in one command: `c8y mqtt agent`

This is closest to "without building their own agent".

```sh
# Registers the capabilities, then answers every operation with SUCCESSFUL
c8y mqtt agent --clientId dev01 --supports c8y_Restart,c8y_Command,c8y_SoftwareUpdate

# See how the UI handles slow and failing devices
c8y mqtt agent --clientId dev01 --supports c8y_Restart --delay 20s --result failed --reason "No power"

# Answer with a script of your own
c8y mqtt agent --clientId dev01 --on c8y_Command=./handle-command.sh
```

It connects, sends templates 114 and 500, subscribes to `s/ds`, and moves each operation to EXECUTING and then SUCCESSFUL or FAILED. Each step is printed as JSON. Rows sent with `c8y smartrest send` from another terminal go through the same connection. There, `c8y operations create ... | c8y operations wait` completes the loop, which also makes it useful in CI.

Safety: by default nothing from the tenant is executed. The agent only pretends. A script runs only when the user names it with `--on`, and it gets the operation on standard input, never as part of a command line.

- **For:** tests a whole feature (UI, operation, device, result) with two commands.
- **Against:** the largest piece. It must stay a test tool, not a product agent. thin-edge.io is the answer for real devices.

### S5. Your own templates (SmartREST 2.0)

The SDK can manage template collections, but the CLI has no commands for them.

```sh
c8y smartrest collections create --name myCollection --file templates.csv
c8y smartrest collections export --name myCollection > templates.csv
c8y smartrest send --clientId dev01 --collection myCollection 999,,25
```

`templates.csv` uses the documented `10,...` and `11,...` rows. Collections are created through REST, so they can be updated later. Over MQTT a collection cannot be changed once it exists.

A later step is to test a collection offline: show the JSON that a row would create, without a tenant. This means rebuilding platform logic, so it stays out of the first version.

### SmartREST in the SDK

Typed functions next to the catalog, for the Go programs that need them:

```go
err := conn.Publish(ctx, smartrest.Message(
	smartrest.Temperature(25),
	smartrest.CriticalAlarm("c8y_Overheat", "Too hot, stop"),
))
op, err := smartrest.Parse(msg.Payload) // op.ID, op.Name, op.Field("command")
```

Recommendation: write by hand only the CSV rules, `Parse` and about ten common messages. The rest is reachable through `smartrest.Row("211", 25)`, so the SDK does not carry 60 functions that few people call.

## Part 3: watching messages as an application (later)

To see what devices publish on the MQTT Service, or to send them a message on a free topic, a client has to use the Messaging Service:

```sh
c8y mqtt messages subscribe --clientId dev01
c8y mqtt messages publish --clientId dev01 --topic cmd/led --payload on
```

This needs the Pulsar client, username and password, and the "Mqtt service messaging topics" roles. The Pulsar client brings many dependencies into a CLI that is already slow to build. It could ship as a binary extension (`c8y-messaging`), which keeps the CLI small. Until it exists, a free topic on the MQTT Service can be tested in one direction only: from the device.

## Offline tests

The fake server gets a small MQTT broker (`mochi-mqtt/server`, MIT, test tool only). It replaces the older of two connections with the same client ID, as the platform does, so the shared connection is tested for real. It handles the common static templates by calling the existing REST handlers, sends new operations to `s/ds`, reports bad rows on `s/e`, and refuses what the real endpoint refuses. Anything it does not support is an error, never silence.

## Suggested order

| Step | Content | Why here |
|---|---|---|
| 0 | Live probe of the open points below | settles facts before the API is fixed |
| 1 | SDK `mqtt` and `smartrest`; `c8y mqtt check`, `publish`, `subscribe`, `connect` with the shared connection; S1 and S3; fake broker for Core MQTT | useful alone, and the base for the rest |
| 2 | S2, templates by name | the largest gain in ease of use |
| 3 | S4, the test agent | tests whole features |
| 4 | S5, template collections | for people with their own protocol |
| 5 | Messaging Service, as an extension | separate decision |

Everything is additive, so it does not hold up the v3 release and can follow in a minor version.

## Open points for the live probe

- Does Core MQTT accept the token of a session in any form? If so, SSO users need no device credentials.
- Which error does each endpoint give for a wrong password, a missing permission and a client ID that does not match the certificate?
- What reaches `s/e` for an unknown template, a missing field and a bad number, and how fast?
- Is the MQTT Service subscribed on the test tenant, and may the test user connect to it? If not, the maintainer has to set it up.
- What does each endpoint do when a client ID connects a second time (close code, delay)? Can the same client ID be connected to Core MQTT and the MQTT Service at the same time?
- Does Core MQTT over WebSocket work with username and password? One documentation page lists it, another says it is not supported for devices with certificates.

## Decisions

Answered on 2026-12-23: (a) for every question.

- **Q1. Order.** (a) Chosen: steps 0 to 3, then decide on 4 and 5. (b) Steps 0 and 1 only. (c) All five.
- **Q2. Command names.** (a) Chosen: two groups, `c8y mqtt` for the connection and `c8y smartrest` for the messages. (b) Everything under `c8y mqtt`.
- **Q3. SmartREST style.** (a) Chosen: names with flags (S2) on top of raw rows (S1). (b) Raw rows only.
- **Q4. Agent.** (a) Chosen: simulate by default, scripts only with `--on`. (b) Simulate only, no scripts.
- **Q5. Messaging Service.** (a) Chosen: a separate extension, later. (b) Inside the CLI. (c) Not planned.
- **Q6. Shared connection.** (a) Chosen: the first open command owns the connection, later ones join it, plus `connect` for background and interactive use. (b) Only an explicit `c8y mqtt connect` can be joined. (c) No sharing: one interactive command does both directions.

## Sources

- [Core MQTT](https://cumulocity.com/docs/device-integration/mqtt/)
- [MQTT Service](https://cumulocity.com/docs/device-integration/mqtt-service/)
- [Device certificates](https://cumulocity.com/docs/device-certificate-authentication/device-certificates/)
- [MQTT quick reference](https://cumulocity.com/docs/smartrest/quick-reference/)
- [MQTT static templates](https://cumulocity.com/docs/smartrest/mqtt-static-templates/)
- [SmartREST 2.0](https://cumulocity.com/docs/smartrest/smartrest-two/)
- [JSON via MQTT](https://cumulocity.com/docs/smartrest/json-via-mqtt/)
