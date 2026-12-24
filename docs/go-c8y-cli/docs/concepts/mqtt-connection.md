---
title: MQTT connections
---

New here? Start with the tutorial [Try a device with MQTT](../tutorials/mqtt-device.md).

`c8y mqtt` connects as a device to Core MQTT (port 8883) or, with `--endpoint service`, to the MQTT Service (port 9883). `--clientId` says which device. The commands use the username and password of the session, or a device certificate (`--cert` and `--key`, or `<clientId>.crt` and `<clientId>.key` in the current folder).

MQTT does not accept tokens. A session with only a token (for example after SSO) needs a certificate (`c8y devices enroll`) or a device user (`c8y deviceregistration register-basic`, then `--sessionUsername` and `--sessionPassword`).

## One connection for several commands

A client ID can be connected once. So the commands for one device share a connection: the first command which stays connected owns it, and later commands join it.

```bash title="Terminal 1"
c8y mqtt subscribe --clientId dev01 --topic s/ds --topic s/e
```

```bash title="Terminal 2"
c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
```

Terminal 2 prints `Using the open connection of dev01 (c8y mqtt subscribe, pid 4211)`. If no connection is open, `publish` connects, sends and disconnects.

For scripts and CI, keep a device online in the background:

```bash
c8y mqtt connect --clientId dev01 --background
c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
c8y mqtt disconnect --clientId dev01
```

`--background` does not take over the connection of a command which runs in a terminal: it starts nothing and ends with exit code 100, because that connection ends with its owner.

A background connection has no terminal to report to. When it ends on its own, for example because the platform closed it, the next command for this client ID and `c8y mqtt disconnect` print `the background connection of dev01 ended at <time>: <reason>`. Its standard error is in the file `<id>.log` of the folder of the sockets (see [Limits](#limits)), where `<id>` is a hash of the platform, the endpoint and the device. The newest `.log` file belongs to the connection which was started last.

`c8y mqtt connections` lists the open connections. When the owner ends, joined subscriptions end with an error. They do not reconnect by themselves.

Operations are sent once on `s/ds`. A command which subscribes later does not get the delivered ones. Ask again with `c8y smartrest send 500 --clientId dev01`.

`c8y mqtt publish` refuses a topic on which only the platform sends, like `s/ds`. It does not check the payload and does not show errors of the platform on `s/e`. Use `c8y smartrest send` for that, or `--replyTopic s/e`.

## SmartREST

`c8y smartrest send` publishes SmartREST rows over the same connection. It checks them with the built-in catalog of the static templates before it sends anything, and prints what the platform reports on `s/e`.

```bash
c8y smartrest send --clientId dev01 211,25
c8y smartrest send temperature --clientId dev01 --temperature 25
c8y smartrest send --clientId dev01 < startup.csv
c8y smartrest send 500 --clientId dev01
```

`c8y smartrest templates list`, `templates get`, `encode` and `decode` work without a session and without network:

```bash
c8y smartrest templates get 511
c8y smartrest encode criticalAlarm --type c8y_Overheat --text 'Too hot, stop'
c8y smartrest decode '511,dev01,"echo \"hi\""'
```

## The test agent

`c8y mqtt agent` pretends to be a device. It registers the operations of `--supports`, and moves each pending operation to `EXECUTING` and then to `SUCCESSFUL` or `FAILED`. By default it executes nothing. `--on <operation>=<program>` starts a program of your own, without a shell and with the operation as JSON on standard input.

```bash
c8y mqtt agent --clientId dev01 --supports c8y_Restart,c8y_Command
```

It is a test tool, not a device agent. It joins a connection of `connect`, and other commands use the connection of the agent. A connection has one agent.

## Several sessions

Each terminal can have its own session.

| The other command | Result |
|---|---|
| another tenant | its own connection |
| same tenant, same user or certificate | joins |
| same tenant, another user or certificate | error. `--useOpenConnection` joins anyway |
| another endpoint | its own connection |

## Limits

- The sharing works on one computer and for one operating system user. A connection from another computer, or the real device, can still take over the client ID, or stop getting operations.
- The local socket is in `/tmp/c8y-mqtt-<uid>` (Windows: `%LOCALAPPDATA%\c8y\mqtt`). Set `C8Y_MQTT_SOCKET_DIR` for another folder. Only its owner may open it. It carries messages, never passwords, tokens or keys.
- On the MQTT Service a device user may only use SmartREST topics, free topics need a certificate, and no client receives its own messages.
- Core MQTT refuses `s/ds` until the device exists. Send `100,<name>,<type>` to `s/us` first.

Limits of the test agent:

- The static templates have no operation ID. `501`, `502` and `503` change the oldest operation of a kind. An operation which an earlier run left in `EXECUTING` gets the next result, so set it to `FAILED` first.
- It replaces the list of supported operations of the device, and does not restore it.
- When the command which owns a shared connection ends, the agent can not answer any more. A running operation stays in `EXECUTING`. The same happens when the agent is killed.
- It answers the static templates only, not SmartREST 2.0 templates of your own and not JSON via MQTT.
- On Windows only the program of `--on` itself is stopped at `--onTimeout`, not the programs which it started.

## Protection of real devices

Before a new connection the command looks up the device with the client ID:

- When the platform shows it as connected, the command asks first. `--force` turns the question into a warning. Without a terminal the command fails.
- When the device exists and this computer did not connect it before, the command prints a warning. The platform does not always show that a device is connected.

Publishing and subscribing count as writes: the session mode applies, and `c8y mcp serve` treats them as writes.
