---
title: Try a device with MQTT
---

In this tutorial you create a device in Cumulocity, send data as this device, and answer an operation with the test agent. You do not write an agent.

You need:

* %%c8y%% version 3 with an active session in the `dev` or `qual` mode. The commands which connect (also `mqtt check --clientId`) do not run in the `prod` mode. Change the mode of the session with `set-session --mode dev` or `c8y settings update mode dev`, or add `--sessionMode dev` to one command.
* Two terminals in the same folder. Terminal 1 is the device. Terminal 2 is you.
* `jq` for the device user and for the script of your own.

The examples use `dev01` as the client ID. Choose an ID which no real device uses. A client ID can be connected once, so a second connection can take a real device offline.

## 1. Choose how the device logs in

MQTT accepts a username with a password, or a device certificate. It does not accept tokens. Choose one of the three.

### Your own username and password

There is nothing to do. The commands use the username and password of the session. Continue with step 2.

This does not work for a session which only has a token, for example after single sign-on. Use a device user or a certificate then.

For the MQTT Service (`--endpoint service`) your user also needs the permission `ADMIN` for "Mqtt service". This tutorial uses Core MQTT, which is the default.

### A device user with a password

Register the device. The command creates the device and a user for it, and prints a password:

```bash
DEVICE_PASSWORD=$(c8y deviceregistration register-basic --id dev01 | jq -r .password)
```

Then add these two flags to every `c8y mqtt` and `c8y smartrest send` command in this tutorial, in both terminals:

```bash
--sessionUsername device_dev01 --sessionPassword "$DEVICE_PASSWORD"
```

Terminal 2 needs the value of `DEVICE_PASSWORD` too. Other programs on your computer can see the arguments of a command. Use a certificate if that matters.

The device user may not be allowed to read the inventory. The commands then print a warning that they could not check the device.

### A device certificate

Your tenant needs the certificate authority feature. Enroll the device:

```bash
c8y devices enroll --id dev01
```

If the command prints a link, open it and accept the registration. The command writes `dev01.key` and `dev01.crt` into the current folder. The `mqtt` and `smartrest` commands find both files there, so run them in this folder. They print `Using the certificate dev01.crt with the key dev01.key`.

## 2. Check the connection

```bash
c8y mqtt check --clientId dev01 --endpoint core
```

`login` is `ok` when the credentials work. Otherwise the output has an `error` and a `hint`.

## 3. Create the device

The SmartREST row `100` creates the device with a name and a type. A device which exists stays as it is.

```bash
c8y mqtt publish --clientId dev01 --topic s/us --payload "100,dev01,c8y_TestDevice"
```

Ask for its ID, and wait for the reply:

```bash
c8y mqtt publish --clientId dev01 --topic s/us --payload 123 --replyTopic s/ds --count 1
```

The reply is the row `124,<id>`.

`mqtt publish` sends the payload as it is. It does not show errors of the platform: a wrong row ends with exit code 0. `smartrest send` (step 4) checks the rows first and prints the errors.

`mqtt publish`, `mqtt subscribe`, `mqtt connect`, `mqtt agent` and `smartrest send` ask for a confirmation when your session is set up to ask. Answer the question, or add `--force`. A script has no terminal to answer in, so it needs `--force` (or `C8Y_SETTINGS_CI=true`). When the device exists and this computer did not connect it before, the commands print a warning. When the platform shows it as connected, they ask first.

## 4. Watch in one terminal, send in the other

Start to receive in terminal 1:

```bash title="Terminal 1"
c8y mqtt subscribe --clientId dev01 --topic s/ds --topic s/e --decode
```

`s/ds` has the operations for the device. `s/e` has the errors of the platform. In a terminal the output is a table with the columns `time`, `topic`, `id`, `name` and `fields`. Pipe it, or add `-o json`, for the whole JSON documents.

Send data in terminal 2:

```bash title="Terminal 2"
c8y smartrest send temperature --clientId dev01 --temperature 25
c8y smartrest send criticalAlarm --clientId dev01 --type c8y_Overheat --text "Too hot, stop"
c8y measurements list --device dev01
c8y alarms list --device dev01
```

Terminal 2 prints `Using the open connection of dev01`. Both terminals use one connection, because a client ID can be connected once.

`c8y smartrest send` has a command for each static template. Tab completion shows the names, and `--help` shows the fields. `c8y smartrest templates list` lists them all.

## 5. Answer an operation by hand

Create an operation in terminal 2:

```bash title="Terminal 2"
c8y operations create --device dev01 --description "Restart" --template "{c8y_Restart: {}}"
```

Terminal 1 prints the operation, template `510`. Now answer as the device:

```bash title="Terminal 2"
c8y smartrest send executing --clientId dev01 --fragment c8y_Restart
c8y smartrest send successful --clientId dev01 --fragment c8y_Restart
```

The operation is now `SUCCESSFUL`:

```bash title="Terminal 2"
c8y operations list --device dev01
```

Stop terminal 1 with Ctrl-C.

## 6. Let the test agent answer

The agent registers the operations which the device supports, and answers each one.

```bash title="Terminal 1"
c8y mqtt agent --clientId dev01 --supports c8y_Restart,c8y_Command
```

Create an operation and wait for it:

```bash title="Terminal 2"
c8y operations create --device dev01 --template "{c8y_Restart: {}}" | c8y operations wait --duration 30s
```

Terminal 1 prints one document for each step: `PENDING`, `EXECUTING` and `SUCCESSFUL`. The agent executes nothing. It only pretends.

To see a slow and a failing device, stop the agent with Ctrl-C and start it again:

```bash title="Terminal 1"
c8y mqtt agent --clientId dev01 --supports c8y_Restart --delay 10s --result failed --reason "No power"
```

```bash title="Terminal 2"
c8y operations create --device dev01 --template "{c8y_Restart: {}}" | c8y operations wait --duration 30s --status SUCCESSFUL --status FAILED
```

With both `--status` flags `operations wait` ends with exit code 0 also for a `FAILED` operation. In a script, leave out `--status FAILED` when a failed operation must fail the script.

## 7. Run a script of your own

With `--on` the agent starts your program for an operation. The program gets the operation as JSON on standard input, for example:

```json
{"id":"511","name":"command","device":"dev01","command":"uptime","fragment":"c8y_Command"}
```

Its exit code sets the result. `0` is `SUCCESSFUL`, and for `c8y_Command` the output of the program is the result of the operation. Any other code is `FAILED`, and the last line of standard error is the reason.

:::caution
Everybody who may create operations for the device can send text to your program. Never give this text to a shell, for example with `eval` or `sh -c`. Compare it with a fixed list instead.
:::

Create the script `handle-command.sh`. It runs only the commands of its own list:

```bash title="handle-command.sh"
#!/bin/sh
command=$(jq -r '.command')
case "$command" in
    uptime) uptime ;;
    "disk usage") df -h / ;;
    *) echo "command not allowed" >&2; exit 1 ;;
esac
```

```bash title="Terminal 1"
chmod +x handle-command.sh
c8y mqtt agent --clientId dev01 --on c8y_Command=./handle-command.sh
```

```bash title="Terminal 2"
c8y operations create --device dev01 --template "{c8y_Command: {text: 'uptime'}}" | c8y operations wait --duration 30s
c8y operations create --device dev01 --template "{c8y_Command: {text: 'reboot'}}" | c8y operations wait --duration 30s --status SUCCESSFUL --status FAILED
```

The first operation is `SUCCESSFUL` with the output of `uptime`. The second one is `FAILED` with `command not allowed`.

The program runs without arguments and without a shell, and its environment has none of the passwords and tokens of c8y. It is stopped after `--onTimeout` (default 60 seconds). On Windows give an `.exe`, `.bat` or `.cmd` file.

## Exit codes for scripts

| Exit code | Meaning |
|---|---|
| 0 | done. Also an empty pipe (nothing is sent, with a warning), the end of `--duration` without `--count`, and Ctrl-C |
| 1 | the login failed. Nothing was sent |
| 3 | the broker refused a subscription or a message |
| 4 | `mqtt disconnect` found no open connection |
| 100 | failed. For example a refused port, an error of the platform on `s/e`, or `connect --background` while another command holds the connection. Also an unknown flag or a wrong duration |
| 101 | wrong use. For example no payload and no pipe, a refused row or topic, or a confirmation which is needed without a terminal |
| 102 | no session is loaded |
| 106 | `--count` was not reached within `--duration` or before a disconnect, or no reply arrived with `--replyTopic` |
| 143 | SIGTERM ended the command before `--count` was reached |

With `--count`, Ctrl-C keeps exit code 0 and SIGTERM gives 143. Both print `received 0 of 1 messages` (the agent: `handled 0 of 1 operations`) on standard error. `publish` exits with 0 also when the platform reports the row on `s/e`.

## 8. Clean up

Stop the agent with Ctrl-C. Then delete the device in terminal 2, and the local files:

```bash title="Terminal 2"
c8y devices delete --id dev01 --withDeviceUser
rm -f handle-command.sh dev01.key dev01.crt
```

## What to read next

* [MQTT connections](../concepts/mqtt-connection.md): how commands share a connection, several sessions, the protection of real devices and the known limits.
* For a real device, use an agent like [thin-edge.io](https://thin-edge.io).
