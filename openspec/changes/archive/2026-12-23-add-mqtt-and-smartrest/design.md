## Context

The decisions are in docs/proposals/mqtt-and-smartrest.md. This document says how to build it. "Core" is Core MQTT (port 8883), "Service" is the MQTT Service (port 9883). The SDK packages `pkg/c8y/mqtt` and `pkg/c8y/smartrest` do the protocol work, see the design of the SDK change (go-c8y openspec/changes/add-mqtt-and-smartrest/design.md).

## Goals / Non-Goals

Goals: watch and publish as one device from several terminals; no way to disconnect a real device by accident without a question or a warning; a CLI that starts as fast as before.

Non-goals: a connection shared between computers or operating system users, a local broker, template collections, the Messaging Service, a product agent.

## Decisions

### D1. Packages

| Package | Content |
|---|---|
| `pkg/mqttshare` | identity, folder, lock, socket, protocol, owner, joined client, background start. It knows the SDK `mqtt` package, but no cobra |
| `pkg/cmd/mqtt` | all commands of `c8y mqtt`, one file each (`publish.manual.go`, ...), and the common flags |
| `pkg/cmd/smartrest` | all commands of `c8y smartrest`, and the builder for the template commands |

`pkg/mqttshare` offers one type to the commands, so a command does not know if it owns or joins:

```go
type Client interface {
	Publish(ctx context.Context, msg mqtt.Message) error
	Subscribe(ctx context.Context, topics ...string) *stream.Stream[mqtt.Message]
	Info() Info  // endpoint, client ID, host, tenant, owner pid and command, Shared bool
	Close() error
}
func Open(ctx context.Context, cfg Config) (Client, error)
```

`Open` joins or connects as described below. The guard question (D7) is a callback in `Config` that runs only before a new connection.

### D2. Flags for the connection

`check`, `publish`, `subscribe`, `connect`, `agent` and `smartrest send` share them (one function that adds them):

| Flag | Meaning |
|---|---|
| `--clientId` | required, except for `check`. No default and no pipeline value. Tab completion offers the client IDs of open connections |
| `--endpoint` | `core` (default) or `service`. `check` tests both when it is not given |
| `--cert`, `--key` | certificate and key file (PEM). Without them `<clientId>.crt` and `<clientId>.key` in the current folder are used when both exist, and stderr says so. Both files go through `fileguard` |
| `--host` | connect without a session, only with a certificate |
| `--brokerUrl` | another address, `mqtts://host:port`, `mqtt://host:port` or `wss://host/mqtt`. Default from the settings `settings.mqtt.coreUrl` and `settings.mqtt.serviceUrl` (`C8Y_SETTINGS_MQTT_COREURL`, `C8Y_SETTINGS_MQTT_SERVICEURL`) |
| `--useOpenConnection` | join an open connection of another user or certificate |

A device user is given with the global flags `--sessionUsername` and `--sessionPassword`, or with a session of its own. There are no new flags for passwords. A client ID with `/`, `+`, `#`, white space or control characters is a user error. The three forms `<id>`, `d:<id>` and `d:<id>:<template>` are one device on Core, so they are one key (D3).

The commands use `cmdutil.DisableAuthCheck` like `devices enroll`, and check themselves: `--host` with a certificate needs no session, everything else does.

`mqtt.ErrNoCredentials` (a session with only a token) is a user error with this text: MQTT does not accept tokens. Use a certificate (`c8y devices enroll`), or a device user (`c8y deviceregistration register-basic`, then `--sessionUsername`).

### D3. Which connections are the same

Identity of a connection: platform, endpoint, device ID.

- With a session, the platform is `tenant:<tenant id>@<domainName>` from `GET /tenant/currentTenant` (lower case). One request for each command. If the platform answers 403, the host is used and a warning is printed.
- With `--host`, the platform is `host:<host>` (lower case, without a default port).
- The device ID is the client ID without the prefix `d:` and without a template suffix.

`key = hex(sha256("c8y-mqtt/1\n" + platform + "\n" + endpoint + "\n" + deviceID))[:20]`. The full identity is compared in the greeting (D5), so a hash collision is an error and not a mix-up.

Because a host and a tenant give different keys for the same platform, `Open` also greets the other sockets of the folder (200 ms each, at most 64) when it finds nothing under its own key, and uses a connection with the same host, endpoint and device ID. Two commands that start at the same moment, one with a session and one with `--host`, can still both connect. The help of `--host` says so.

### D4. Folder, lock and ownership

Folder: `/tmp/c8y-mqtt-<uid>` on Linux and macOS, `%LOCALAPPDATA%\c8y\mqtt` on Windows, or the environment variable `C8Y_MQTT_SOCKET_DIR` (for tests, and for paths that are too long). `$TMPDIR`, `$XDG_RUNTIME_DIR` and the session folder are not used: they can differ between two terminals of one user, and `$TMPDIR` on macOS is long.

On Linux and macOS the folder is created with 0700 (`os.Mkdir`, not `MkdirAll` for the last part). Before each use `Lstat` has to show a real folder (no link), owned by the user, without any permission for group and others. If not, the command fails and names the folder; it never repairs or deletes it. On Windows the folder inherits the permissions of the user profile; for a folder from the environment variable the help says that the user is responsible.

A socket path longer than 103 bytes is an error that names `C8Y_MQTT_SOCKET_DIR`.

Files: `<key>.lock`, `<key>.sock` (0600), `<key>.log` (0600, only in background mode). No file has a credential.

**The lock is the owner.** Every command that connects first takes an exclusive operating system lock on `<key>.lock` (`flock` on Linux and macOS, `LockFileEx` on Windows, both through `golang.org/x/sys`, opened with close-on-exec) and holds it until its MQTT connection is closed. The system releases it when the process dies, also after SIGKILL or a crash. c8y never deletes the lock file, because that would allow two locks. After taking the lock, compare the open file with the file at the path (`os.SameFile`); if they differ, the system has cleaned the folder: open and lock again. It has a small JSON text (`pid`, `command`, `startedAt`), written after the lock is taken, only for messages. On Windows the locked range lies far behind the text (offset 1 << 30), so others can read it.

`Open`:

1. Connect to `<key>.sock` (1 s) and greet. Success: join.
2. No socket, or refused: try the lock without waiting.
3. Got the lock: nobody owns the connection. Try step 1 once more, remove a left-over socket file, run the guard (D7), connect to the platform, then listen on the socket. The order matters: other commands see the socket only when the connection works.
4. Did not get the lock: the owner is starting or stopping. Repeat from step 1 every 50 ms, for at most 40 s (a connect may take 30 s, a guard question may take longer). After 1 s, print whom it waits for. At the end fail with the text "`<command>` (pid) uses the client ID".

If the guard question is open in another terminal, the text of step 4 says that the other command waits for an answer: the owner writes `"waiting":"confirmation"` into the lock file first.

So ten commands that start at once give one connection: one gets the lock, nine wait and join.

A folder in `/tmp` can be cleaned by the system. The owner sets the times of its lock and socket every 30 s, and checks that the socket path is still its own. If not, it listens again under the same path. If the lock file is gone, it creates and locks it again, and if somebody else holds the new one, it ends with an error.

**Who listens.** Every owner listens, also a short one. The commands that stay open (`subscribe`, `connect`, `agent`) accept everything. The short ones (`publish`, `smartrest send`, `check`) accept `publish`, and answer a subscription or an agent with `busy`. The other command then waits for the lock (step 4) and becomes the owner. This way a joined subscription never ends only because a publish has finished. If the publish runs longer than 40 s (a long pipe), the waiting command fails and says to start the subscription first.

A short owner that has finished stops accepting, answers every request it has read (at most 2 s), sends `bye` and closes.

### D5. The protocol on the socket

One JSON object per line (UTF-8), at most 1 MiB. Payloads are base64 in both directions. The first line in each direction is `hello`.

Client to owner:

| Type | Fields |
|---|---|
| `hello` | `v`, `id`, `pid`, `command` (name only, like `c8y mqtt publish`, never the arguments), `platform`, `host`, `endpoint`, `deviceId`, `login` {`kind`: `user` or `certificate`, `name`}, `useOpen`, `role` (`agent` or empty) |
| `publish` | `id`, `topic`, `payload`, `qos`, `retain` |
| `subscribe` | `id`, `topics` |
| `unsubscribe` | `id`, `sub` (the ID of the subscribe request) |
| `status` | `id` |
| `disconnect` | `id` |

Owner to client:

| Type | Fields |
|---|---|
| `hello` | `v`, `id`, `pid`, `command`, `version` (of c8y), `platform`, `host`, `tenant`, `endpoint`, `clientId`, `login`, `state`, `startedAt`, `accepts` |
| `ok` | `id`, and for `subscribe`: `already` (topics that were subscribed before) |
| `error` | `id`, `code`, `message`, `hint` |
| `status` | `id`, the fields of `hello`, `clients`, `topics` |
| `message` | `sub`, `topic`, `payload`, `qos`, `retain`, `time` |
| `end` | `sub`, `code`, `message`: this subscription ended |
| `bye` | `reason`, `handled`: the last request `id` that was processed |

Rules:

- `v` is 1. Another version gets `error` with code `version` and the version of the owner, then the connection is closed. The user reads "The open connection belongs to another version of c8y (<version>, pid <pid>). End it, or use the same version". The version only changes when an old client cannot work any more. Unknown fields are ignored, an unknown type gets the error `unsupported`.
- `id` is a number that the client counts up from 1. Requests of one client are answered in any order, publishes are sent in order.
- `login.name` is the username, or the common name and the SHA-256 fingerprint of the certificate. A password, token, key or certificate content is never sent. `login` of the owner tells who owns the connection.
- Codes: `version`, `bad_request`, `unsupported`, `other_login`, `other_device`, `busy`, `agent_running`, `too_many_clients`, `not_supported`, `not_authorized`, `refused`, `connection_lost`, `replaced`, `slow_reader`, `closed`, `failed`. The client turns them into the same Go errors and exit codes as a direct connection (`errors.Is` with the SDK sentinels works).
- The owner checks: `hello` first and within 5 s, line length, at most 64 clients, at most 32 topics in one request, 16 open requests per client (more are not read until one is answered). Bad JSON or a broken rule: `error`, then close this client. No input from a client may end the owner or its connection. A fuzz test feeds the reader.
- Login: when `login` differs and `useOpen` is false, the owner answers `other_login` and does nothing. The client compares too.
- On Linux and macOS both sides check that the peer has the same user ID (`SO_PEERCRED`, `LOCAL_PEERCRED`). On Windows the folder protects the socket.

**Delivery.** For each `subscribe` the owner calls `Subscribe` of the SDK, which counts the users of a topic, subscribes once at the broker, and unsubscribes with the last one. A client that disconnects leaves its topics. A new subscription to a topic in `already` does not get operations that were delivered earlier. For `s/ds` the command prints a hint then: ask again with `c8y smartrest send 500 --clientId <id>`.

**Slow readers.** Each client has a queue of 256 lines and 4 MiB in the owner, written by one goroutine with a time limit of 10 s for each write. When it is full, the owner stops this client's subscriptions, sends `end` with `slow_reader` if possible and closes the client. It never waits for a client while reading from the broker. The joined command ends with an error. The output of the owner's own command is a reader like the others: when its terminal is paused for so long that its buffer is full, its own subscription ends with an error, and with it the command.

**End of the owner.** Ctrl-C, SIGTERM, `--duration`, `--count`, `disconnect` or a lost connection: the owner stops reading requests, answers those it has read (2 s), sends `bye` to all, closes the MQTT connection, removes the socket, then releases the lock. A joined `subscribe` or `agent` ends with the text "The connection was closed by its owner (c8y mqtt subscribe, pid 4211)" and exit code 100. It does not connect by itself, because several of them would compete. A `publish` with an ID above `handled` was not sent: the client calls `Open` again, once, and sends it there. A `publish` that was read but not answered, or a socket that ends without `bye` (crash), is an error that says that the message may have been sent.

When the SDK reconnects after a network failure, the clients stay joined. Publishing fails with `connection_lost` meanwhile, and every command prints one line on stderr for the loss and one for the recovery.

### D6. Several sessions

| Terminal 2 compared with terminal 1 | Result |
|---|---|
| another tenant, or another domain name | another key: its own connection |
| same tenant, same user or same certificate, also through another session file or host name | joins |
| same tenant, another user or certificate | error, exit code 101: names command, pid and login of the owner, and `--useOpenConnection` |
| the same with `--useOpenConnection` | joins, and stderr says as whom the messages are sent |
| another endpoint | another key. The platform allows both at the same time |

The owner keeps the session it started with. A joined command prints once, on stderr: `Using the open connection of dev01 (c8y mqtt subscribe, pid 4211)`.

### D7. Protection of real devices

It applies to every command that opens a new connection, after the lock and before connecting. It does not apply when joining.

1. The session mode must allow creating data (`f.CreateModeEnabled(cmd)` in `PreRunE`, also when the command joins later).
2. If a session is there, look up the external ID `c8y_Serial` with the device ID, then `c8y_Connection.status` of the device.
3. `CONNECTED`, and the lock file was not touched in the last 3 minutes: ask "Device <name> (<id>) is connected. A connection with its client ID can take it offline and receive its operations. Continue?", default no. `--force` skips the question and prints it as a warning. Without a terminal and without `--force` the command fails with exit code 101. The lock file shows that the status comes from an earlier c8y command on this computer.
4. The device exists and there was no lock file before: one warning on stderr, on the first use of this client ID on this computer. "The device <name> (<id>) exists. If a real device uses this client ID, stop it first. The platform does not always show that a device is connected." The Service has no status, so this is the only protection there.
5. The lookup fails with 401: the command fails. With 403, a network error or without a session: warning that the check was not possible.

Confirmation: `publish` and `smartrest send` ask for each message as other create commands do (`cfg.ShouldConfirm("POST")`, with "yes to all"), also when joined. `subscribe`, `connect` and `agent` ask once before a new connection. If the question of step 3 was answered with yes, the second question is not asked. All of them follow `--force`, `--confirm` and the CI setting like other commands.

`--dry` prints what would happen and does not connect, does not read the platform, does not touch the folder and needs no credentials: endpoint, address, client ID, kind of login (without the username's password or any key), and the topic and payload of each message. The format follows `--dryFormat` where the format makes sense (`json`, otherwise text).

### D8. The commands of `c8y mqtt`

**`check`** (POST for the session mode when `--clientId` is given). Tests the endpoints step by step and prints one document for each: `endpoint`, `address`, `dns`, `tcp`, `tls`, `login` (each `ok`, `failed`, `skipped`), `status` (`ok`, `failed`), `error`, `hint`, `clientId`, `shared`. Without `--clientId` the login is skipped and nothing is sent. With it, D7 applies. The steps come from the SDK error (DNS error, connect error, TLS error, `mqtt.Error`); no second dial. If a shared connection is open for the endpoint, `login` is `ok` and `shared` is true, without a new connection. Exit code 0 when at least one of the tested endpoints is `ok`, so with `--endpoint` it is the result of that one. Both endpoints are tested at the same time.

**`publish`** `--topic` (required), and one of `--payload` (also from the pipeline, one message for each line), `--file` (the content of a file, one message, through `fileguard`), `--template` (the usual template flags; a string result is sent as it is, everything else as compact JSON). `--qos` 0, 1 (default) or 2, `--retain`. `--replyTopic` (repeatable) with `--count` (default 1 when a reply topic is given) and `--duration` (default 30 s): subscribes first, publishes, then prints the received messages like `subscribe`. Without a reply it is exit code 106. All messages of one command use one connection. `--workers` has no effect on the order: messages are sent one after the other; `--delay` works as for other commands.

Output without `--replyTopic`: one document for each acknowledged message with `topic`, `payload`, `qos`, `endpoint`, `clientId`, `shared`.

**`subscribe`** `--topic` (required, repeatable, comma-separated), `--count`, `--duration`, `--decode`. Output: one document for each message: `topic`, `payload` (or `payloadBase64` when it is not text), `qos`, `retain` (only when true), `time`. `--raw` prints only the payload and a line feed. With `--decode` a SmartREST payload gives one document for each row, with `topic`, `qos`, `time` and the fields of `smartrest decode`; a payload of another topic stays as it is. `--filter`, `--select`, `--output` and views work as for `realtime subscribe`. Ctrl-C ends with the same exit code as there.

**`connect`** `--topic` (repeatable), `--duration`, `--decode`, and one of:
- nothing: stays open in the foreground, prints the messages of the topics.
- `--interactive`: reads lines from standard input and publishes each to `s/us`. The default topics are `s/ds` and `s/e`, and `--decode` is on. A row is checked with the catalog; a problem is printed as a warning and the row is still sent. The end of the input (Ctrl-D) closes the connection after waiting 2 s for replies. There is no confirmation for each line, because the user types it.
- `--background`: see D9.

If a connection is open already, `connect` joins it for `--interactive` and for topics, and otherwise prints its document and ends with exit code 0, so a script can call it twice.

**`connections`** lists all open connections of the computer user: `clientId`, `endpoint`, `host`, `tenant`, `user` (or the common name of the certificate), `state`, `command`, `pid`, `startedAt`, `clients`, `topics`. It greets every socket (1 s). A socket that nobody answers is removed only under its lock. It needs no session, and never contacts the platform.

**`disconnect`** `--clientId`, `--endpoint` (default: all endpoints with this client ID), `--host`. Sends `disconnect` to the owner and waits until the lock is free (5 s). It closes only connections of the tenant of the current session (or of `--host`). Exit code 4 when there is none. It never sends a signal to a process.

Exit codes, new for these commands but with the existing meanings:

| Case | Code |
|---|---|
| login refused (`ErrNotAuthorized`) | 1 |
| question answered with no | 2 |
| publish or subscription refused by the platform | 3 |
| no such connection (`disconnect`) | 4 |
| `ErrNotSupported`, wrong flags, another login owns the connection, no answer possible without a terminal | 101 |
| `ErrNoCredentials`, no session | 102 for no session, 101 for a token only |
| no reply, connect timeout | 106 |
| connection lost or replaced, owner ended, slow reader, `s/e` error | 100 |
| Ctrl-C | as `realtime subscribe` |

### D9. Background mode

`connect --background` does everything that needs the user in the visible process: session, passphrase, guard, confirmation. Then it starts the same executable with the arguments `mqtt connect --background-child` (hidden flag) and nothing else.

- The settings go to the child as one JSON document through its standard input: address, tenant, identity, client ID, topics, duration, TLS and proxy settings, username and password, or the paths of certificate and key. Never through arguments, the environment or a file.
- The environment of the child is the one of the parent without all variables that hold a secret (`C8Y_TOKEN`, `C8Y_PASSWORD`, `C8Y_PASSPHRASE`, `config.EnvCredentialsFD`, and the variables of settings that hold a token or a password). Move the list of `pkg/mcpserver` to a common place and use it for both.
- The child leaves the terminal: a new session (`Setsid`) on Linux and macOS, `DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP` on Windows. Its working folder is the user's home folder; paths are made absolute before. Standard error goes to `<key>.log`, which is emptied at the start and has states and errors, no payloads.
- The child takes the lock itself. The parent does not hold it. So the parent runs the guard without the lock, and the child joins the rules of D4: if another command has taken the lock meanwhile, the child reports that and ends.
- The child writes one line to its standard output, `{"ready":true,...}` or `{"error":{...}}`, and closes it. The parent waits for it (40 s), prints the document of `connections` for the new connection and `Close it with: c8y mqtt disconnect --clientId dev01` on stderr, and ends. If the child does not answer, the parent stops the process it started by its handle.
- Topics given with `--topic` stay subscribed in the background, but messages that no command reads are dropped. The help says this.
- It ends with `disconnect`, `--duration`, or when the connection is replaced or refused. There is no limit by default. `connections` shows it.

### D10. MCP

- New `DefaultWriteCommands`, checked before `ReadCommands`, the read verbs and `* subscribe`: `mqtt check`, `mqtt publish`, `mqtt subscribe`, `mqtt agent`, `smartrest send`. A user pattern in the policy file can still deny them. `smartrest send getPendingOperations` is a write although its name starts with `get`.
- `DefaultDenyCommands`: `mqtt connect` and `mqtt disconnect`, because they leave something behind or end something the user started.
- Reads: `mqtt connections`, `smartrest templates`, `smartrest encode`, `smartrest decode`.
- Denied flags, for every command: `--on` (would start a local program), `--brokerUrl` (would send the credentials to another server), `--background-child`. Check that no existing command has a flag with one of these names; otherwise deny them for the new commands only.
- `--cert`, `--key` and `--file` use `fileguard`, so the denied paths of the policy apply.
- Writes get `--force`, so the question of D7 becomes a warning on stderr. The server passes stderr on to the agent. The text of the tool's approval names the client ID.
- A run without `--duration` ends at the time limit of the server. The help of `subscribe` and `agent` in the MCP instructions says to use `--count` or `--duration`.

### D11. The commands of `c8y smartrest`

**`send`** connects like `mqtt publish`. Rows come from the arguments (one argument is one row), from standard input (one row per line; a quoted value may contain line feeds), or from a template subcommand. Own flags: the connection flags, `--child`, `--mode` (`persistent` default, `transient`, `quiescent`, `cep`), `--noCheck`, `--wait` (default 2 s).

1. All rows are read with the SDK parser and checked before anything is sent. A missing required field or a wrong type is a user error (101) that names row number, field and template. An unknown template number is a warning, because it can be an own template. An unknown name (not a number, no comma) is a user error with suggestions. `--noCheck` skips the check.
2. Subscribe to `s/e`. If that is refused, go on with a warning.
3. Publish. Each row is a message of its own, sent in order. The document for each row is the one of `decode`, plus `topic`.
4. Wait `--wait` after the last row (the live answers took 0.1 to 0.3 s). A row on `s/e` that names a sent template, or no template (`50,,...`), is printed on stderr, and the exit code is 100. Rows for other templates belong to another command on the same connection and are ignored. For a template with a reply (`105`, `123`, `600`, `602`) and for `500`, subscribe to `s/ds` first and print the decoded reply rows on stdout. No reply to `500` is no error.

The help says that no error message is not a proof of success.

Rows are sent as typed, so what the user quotes is what the platform gets, except for the check. Rows from flags are written by the SDK.

**Template subcommands** are built from `smartrest.Templates()`: one for each upstream template, named like the catalog (`temperature`), with the number as an alias (`211`). Short text: description and number. Long text: a table of the fields, and the example. Flags from the fields:

| Field | Flag |
|---|---|
| string, number, integer | string flag, checked as number or integer (so the text is sent as typed) |
| boolean | `--name` without a value is `true`; `--name=false` |
| date | like `--time` of other commands, also relative (`-1h`). Sent as RFC 3339 |
| repeated | repeatable, a comma separates values, and a value with a comma is quoted: `--parameter '"a, b"'` |
| repeated group | repeatable, one CSV text for each entry: `--software "app,1.0,https://..."`. The help shows the order |

Required fields are required flags. Defaults of the platform are shown in the help, not sent. Completion: boolean values, `severity`, and the template names. The flags do not take pipeline input in this version; many rows come through standard input of `send`. A test holds that no field of the catalog has the name of a global flag or of a flag of `send`.

The commands are built only when they can be used: when one of the arguments (also after an alias was expanded) is `smartrest`, `__complete`, `__completeNoDesc`, `mcp`, `cli` or `help`, and always outside of the c8y binary (docs, tests). Otherwise `send` and `encode` have no subcommands and nobody sees it. `c8y version` must not get slower: compare 20 runs before and after with `hyperfine` or a benchmark of the root command, and put the numbers into the PR.

**`templates list`** `--direction up|down`, `--name <wildcard>`: documents of the catalog (`id`, `name`, `direction`, `description`, `fields` as text like `type*, text, time`). **`templates get <id or name>`**: the full catalog entry. Both work without a session and without network.

**`decode`** rows from arguments or standard input. Output: the JSON of the SDK (`id`, `name`, fields). An unclosed quote is an error with the row number. **`encode`** has the same subcommands as `send`, and those for downstream templates (without 40, 41 and 50); it prints the row. Its subcommands are hidden in the generated docs (the page of `encode` points to `templates list`), so there is one page per template only. Both work without a session.

### D12. `c8y mqtt agent`

Flags: the connection flags, `--supports` (repeatable, comma), `--on <operation>=<program>` (repeatable), `--onTimeout` (default 60 s), `--result successful|failed` (default successful), `--reason`, `--deviceName`, `--deviceType`, `--count` (end after so many operations), `--duration`. The global flag `--delay` is the time an operation stays in EXECUTING; the runner must not apply it a second time. At least one of `--supports` and `--on` is required. An operation of `--on` is supported too.

Start: publish 100 when a name or type is given (`41,100,Device already existing` is no error), then 114 with the supported operations. This creates the device if there is none. Then subscribe to `s/ds` and `s/e`. Core refuses `s/ds` until the device exists, so try five times, 500 ms apart. 114 replaces the list of an existing device, and the agent does not restore it. The help and the warning of D7 say so.

**Work list.** Static templates have no operation ID, and 501, 502 and 503 change the oldest operation with a fragment. The rows that the platform pushes and the rows of 500 look the same. To do nothing twice:

1. A row with an operation on `s/ds` is a trigger, not work.
2. When idle and triggered (and once at the start), send 500. Collect the messages that arrive until 500 ms after the first one (3 s when nothing comes), and take the message with the most rows as the list of pending operations.
3. Work through that list, one after the other, oldest first. Rows that arrive meanwhile are triggers.
4. Go to 2 when there was a trigger, else wait for one.

For each operation: 501, wait `--delay` or run the program, then 503 or 502. The fragment comes from a table in the code (510 `c8y_Restart`, 511 `c8y_Command`, 513 `c8y_Configuration`, 515 and 525 `c8y_Firmware`, 516 `c8y_SoftwareList`, 517 `c8y_MeasurementRequestOperation`, 518 `c8y_Relay`, 519 `c8y_RelayArray`, 520 and 526 `c8y_UploadConfigFile`, 521 and 524 `c8y_DownloadConfigFile`, 522 `c8y_LogfileRequest`, 523 `c8y_CommunicationMode`, 527 and 531 `c8y_DeviceProfile`, 528 and 529 `c8y_SoftwareUpdate`, 530 `c8y_RemoteAccessConnect`, 532 none). An operation that is not in the supported list, or whose fragment is not known, is printed as `ignored` and stays PENDING. An operation of a child device (`device` is not the client ID) is answered on `s/us/<child>`, where the child is the external ID without the prefix `<clientId>:`.

Output, one document for each step: `time`, `device`, `fragment`, `status` (`PENDING`, `EXECUTING`, `SUCCESSFUL`, `FAILED`, `ignored`), `operation` (the decoded row), and at the end `result` or `reason`, `duration`. An error on `s/e` is printed on stderr and does not end the agent.

End: with `--count`, `--duration` or Ctrl-C. An operation that is EXECUTING then is set to FAILED with the reason `The agent was stopped` (at most 2 s), its program is stopped first. The exit code is 0 with `--count` and `--duration`, and as in `subscribe` for Ctrl-C.

A second agent on the same connection would answer the same operations. `hello` has the role `agent`, and the owner allows one (`agent_running`, exit code 101). An agent can join a `connect`.

**Programs (`--on`).** Without `--on` nothing is executed and nothing from the tenant is interpreted.

- The value is a path to one program, split at the first `=`. No arguments, no shell, no variables. A value with a space is a path with a space. The program must exist and be executable when the agent starts; it is resolved once to an absolute path (a name without a slash is looked up with `safeexec`, so the current folder of Windows is not searched). It passes `fileguard`.
- It is started with `exec.Command(path)`, without arguments. The operation is one JSON document on standard input: the decoded row plus `fragment`. No text of the operation is in the arguments, the environment, a file name or the working folder.
- Its environment is the one of the user without the variables that hold a secret (the list of D9), plus `C8Y_MQTT_OPERATION=<fragment>`, which comes from the table and not from the platform.
- It has `--onTimeout`. Then the whole process group is stopped (as in `pkg/mcpserver`), and the operation is FAILED with `Stopped after 60s`. The agent never waits longer than 2 s after that, also when a grandchild keeps the output open (`cmd.WaitDelay`).
- Exit code 0: SUCCESSFUL. For `c8y_Command` standard output is the result (parameter of 503), for others it is only in the JSON output. Another exit code: FAILED, with the last line of standard error as reason (500 characters), or `exit status <n>`.
- Output is read up to 64 KiB, the rest is dropped. The row is kept below the limit of the endpoint: the result is cut and ends with `... (cut)`. The SDK writes the row, so a quote or line feed in the output cannot start another row.

The help says that a program gets text from everybody who may create operations for the device, and must not pass it to a shell. The tutorial shows a script that reads the JSON with `jq` and compares the command with a fixed list.

### D13. Tests

- `tests/run-offline.sh` reads the MQTT addresses of the fake server and exports `C8Y_SETTINGS_MQTT_COREURL` and `C8Y_SETTINGS_MQTT_SERVICEURL`, and sets `C8Y_MQTT_SOCKET_DIR` to a private folder with a short path (`mktemp -d /tmp/c8ymq.XXXXXX`), removed at the end. A new suite folder `tests/offline/mqtt` and `tests/offline/smartrest`. A second fake server with `--tenant t67890` for the tests with two sessions is started by the test that needs it.
- Test commands run with `/bin/sh`. A background process of a test is stopped by its pid.
- Unit tests of `pkg/mqttshare` run two or more real processes (the test binary re-executes itself) for: ten starts at once, SIGKILL of the owner, the end of the owner while a publish waits, a reader that stops reading, bad lines on the socket, another version, a folder with wrong permissions or a link, a path that is too long. All with `-race` and without the network.
- `GOOS=windows go vet ./...`, and one test of lock and socket that runs on Windows if a Windows job exists.
- A test runs `connect --background` and reads the arguments and the environment of the child (`ps`, `/proc`) and the traffic on the socket: the password is in none of them.

## Facts found while building CLI-A

- D7: the age of the lock file can not show an earlier connection, because a refused command writes the lock file too, and a second try would then pass without a question. A file `<key>.used` is written only after a connection worked.
- D5: `connections` and `disconnect` greet with the role `admin`, which skips the device and login checks and is used for `status` and `disconnect` only.
- D8: with `--replyTopic` and several messages, the command waits for the replies of each message before it sends the next one, so questions and answers stay together.
- D5: the hint for a late subscription of `s/ds` names `c8y mqtt publish ... --payload 500`, because `c8y smartrest send` comes with CLI-B.
- D8: `check` without `--clientId` dials by itself and does not use a proxy. With `--clientId` the steps come from the error of the SDK.
- D9: the secret variables are recognized by their names (`config.IsSecretEnvVar`). The list of `pkg/mcpserver` also holds variables which are not secrets, so it was not moved.
- D10: the certificate of the session is not checked with `fileguard`, because the agent can not choose it. `mqtt connections` and the offline `smartrest` commands are listed as read commands, as their names are no read verbs.

Found by the review of CLI-A:

- D7: the platform has one connection status for both endpoints. So the last connection of this computer counts for both, or else a command for the MQTT Service would be refused while c8y has its own connection to Core MQTT.
- D5: before the owner says `bye`, it hands over the messages which arrived before the end, and a joined command prints them before it ends. A joined command waits at most 45 s for an answer of a suspended owner.
- D3: another socket of the folder gets 1 s to answer (not 200 ms), which is enough on a busy computer.
- D2: MQTT uses a client of its own, because the SDK can not read the TLS settings of the session client (`insecure`) through its wrapped transport.
- D2: a broker address with a user, a password or another scheme is refused, and is not shown.
- D8: a question which is answered with no gives exit code 101, as in all other commands, and not 2.
- D10: `--useOpenConnection` is a denied flag, because the agent would send with the login of another user.

## Facts found while building CLI-B

- D11: the commands of the templates have the flags of `send` as own flags, not inherited ones. A number alone (`send 211`) reaches the command of the template; without a field flag it is a row as typed, so it behaves like every other row.
- D11: required fields are not required flags of cobra. The check of the catalog names them (exit code 101), and `--noCheck` can leave them out.
- D11: `--wait 0` subscribes to nothing, so no errors and no replies are received.
- D11: a template with a reply (105, 123, 600, 602) without an answer within `--wait` is exit code 106. When the subscription of `s/ds` is refused (Core MQTT, no device yet) the rows are sent and the exit code is the one of the refusal (3).
- D11: the platform sends pending operations once after the subscription of `s/ds` and again for 500. A row is printed as often as one message has it, so two equal operations are printed twice, and no operation four times.
- D11: the hint of a late subscription of `s/ds` is left out for `send`, which subscribes for replies only.
- D11: the commands of `encode` are not hidden commands, so help and completion show them. An annotation leaves their pages out of the docs.

Found by the review of CLI-B:

- D11: the answer "no" to the question for one row skips this row, as in other commands. The next rows are asked for and sent, and the exit code is 101. "No to all" ends the command.
- D11: `--child` with an empty value is a user error, so an unset variable does not send the rows for the device itself.
- D11: a byte order mark at the start of the standard input is left out.

## Risks / Trade-offs

- [`/tmp` can be cleaned while an owner runs] → the owner renews its files every 30 s and listens again.
- [Two containers or two computers] → not covered, a second connection is made. D7 and the hint in the error are the only protection. The docs say so.
- [An owner with an old version blocks a new c8y] → the error names the pid and the version. The version of the protocol changes only when needed.
- [Rows without an ID in the agent] → an operation of the same type that is created with another content between the list and 501 could be answered in place of the older one. For a test tool this is accepted, and the help says to create one operation after the other when it matters.
- [One more request per command for the tenant] → about 100 ms. Not cached, because a wrong answer would join the wrong device.
- [More than 45 new docs pages] → generated, one for each template that can be sent.

## Migration Plan

CLI-A pins go-c8y to the merged SDK-B head. CLI-B and CLI-C follow. CLI-C archives this change and the one in go-c8y. Nothing is removed; a rollback is a revert.

## Open Questions

None that block. After the first release: does background mode need a time limit by default?

## Facts found while building CLI-C

- D12: several messages in the window of one list mean that a new operation may be among them and not in the list, so the agent asks once more after the list. A list which was worked through does not ask again by itself, so an operation which the platform can not move to EXECUTING is not repeated in a loop.
- D12: an ignored operation is printed once, also when later lists still have it.
- D12: without `--reason` a simulated failure has the reason `Failed by the test agent`.
- D12: `--delay` is the time of a simulated operation only. A program of `--on` is started at once.
- D12: the owner gives the role of the agent only when it accepts subscriptions, so a short owner does not refuse an agent which waits for it.
- D12: an operation of a child of a child is answered on `s/us/<child>/<grandchild>`.
- D12: with `--on` the stop of the agent, also by the end of the connection, stops the program.
- D12: when several messages have the most rows and differ, the agent can not tell the list from a pushed operation. It asks again (at most three times in a row) instead of working on the first one, because the platform would give the result to an older operation.
- D12: SIGHUP (closed terminal) and the end of standard output stop the agent like Ctrl-C. Before, the signal ended the process at once, so the operation stayed in EXECUTING and the program ran on without a time limit. With `nohup` the agent goes on.
- D12: when the owner of the connection ends, a joined agent can not set its running operation to FAILED. It does not connect by itself, so the operation stays in EXECUTING. The docs say so.
- D13: the offline tests are Go process tests in `pkg/cmd/mqtt`, as for CLI-A and CLI-B, not commander suites.
