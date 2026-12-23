---
title: MQTT connections
---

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

`c8y mqtt connections` lists the open connections. When the owner ends, joined subscriptions end with an error. They do not reconnect by themselves.

Operations are sent once on `s/ds`. A command which subscribes later does not get the delivered ones. Ask again with `c8y mqtt publish --clientId dev01 --topic s/us --payload 500`.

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

## Protection of real devices

Before a new connection the command looks up the device with the client ID:

- When the platform shows it as connected, the command asks first. `--force` turns the question into a warning. Without a terminal the command fails.
- When the device exists and this computer did not connect it before, the command prints a warning. The platform does not always show that a device is connected.

Publishing and subscribing count as writes: the session mode applies, and `c8y mcp serve` treats them as writes.
