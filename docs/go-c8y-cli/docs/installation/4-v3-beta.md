---
title: Version 3 (beta)
---

Version 3 of %%c8y%% is available as a beta. You can install it next to version 2 and decide in each terminal which one to use. The `c8y` command of your existing installation is not changed.

Betas are published as [GitHub pre-releases](https://github.com/reubenmiller/go-c8y-cli/releases), for example `v3.0.0-beta.10`. The apt, rpm and apk repositories, the PowerShell Gallery and the `latest` Docker images stay on version 2.

Before you switch scripts to version 3, read [what changes when you upgrade](./5-upgrade-to-v3.md).

## macOS and Linux (Homebrew)

1. Install the beta

    ```bash
    brew install reubenmiller/go-c8y-cli/go-c8y-cli@3
    ```

2. Use it in the current terminal

    ```bash
    export PATH="$(brew --prefix go-c8y-cli@3)/bin:$PATH"
    c8y version
    ```

    Open a new terminal to go back to version 2. The shell helpers, such as `set-session`, use the version which is active in the terminal.

:::caution
Don't run `brew link go-c8y-cli@3`, or add the `export` line to your shell profile, unless you want to use version 3 in every terminal.
:::

Update to the newest beta:

```bash
brew update
brew upgrade go-c8y-cli@3
```

Remove the beta (version 2 stays installed):

```bash
brew uninstall go-c8y-cli@3
```

## Other systems

Download the binary for your system from the [pre-release](https://github.com/reubenmiller/go-c8y-cli/releases), for example `c8y_linux_amd64` or `c8y_windows_amd64.exe`. Rename it to `c8y` (`c8y.exe` on Windows), and put it in its own folder. Then add this folder to the start of `PATH` in the terminal where you want to use it.

Keep the name `c8y`, as the shell helpers and some completions call the command by this name.

:::caution
The `deb`, `rpm` and `apk` packages of the pre-release have the same package name as version 2, so they replace it.
:::

## Docker

Use the tag of the [newest beta](https://github.com/reubenmiller/go-c8y-cli/releases), for example:

```bash
docker run -it -v $HOME/.cumulocity:/sessions --rm ghcr.io/reubenmiller/c8y-shell:v3.0.0-beta.10
```

## New commands

| Commands | What they do |
|----------|--------------|
| `c8y mqtt` | Connect as a device over Core MQTT or the MQTT Service, and answer operations with a test agent. See [Try a device with MQTT](../tutorials/mqtt-device.md) |
| `c8y smartrest` | Send SmartREST messages by name, and encode or decode them |
| `upsert`, for example `c8y devices upsert` | Create an object, or update it when it exists |
| `c8y measurements series list` | List and aggregate the values of measurement series |

An extension or alias with the name `mqtt` or `smartrest` is hidden by the built-in command. Install the extension under another name to keep it.

## What is shared with version 2

| Item | Shared | Note |
|------|--------|------|
| Sessions | Yes | Both versions can read and update the same session files, including encrypted ones. |
| Extensions | Yes | An extension which is installed, updated or removed with one version is also changed for the other. |
| Settings, views and templates | Yes | |

To keep the sessions and extensions of version 3 separate, set another folder before you use it:

```bash
export C8Y_SESSION_HOME="$HOME/.cumulocity-v3"
```

## Expired tokens are renewed

Version 3 renews the token of a session when it has expired or was revoked, and saves the new token in the session file. In version 2 the command fails until you run `set-session` again. See [Renewal of session tokens](../concepts/sessions.md#renewal-of-session-tokens), also for how to turn it off.

## `--session` uses only the given session

`--session` can now unlock an encrypted session file, and use a session from a password manager. See [Use another session for one command](/docs/concepts/sessions/#use-another-session-for-one-command).

This also changes what it takes from your terminal. In version 2 the mode and the login type of the active session were used, so a command with `--session prod.json` could delete data when the terminal had the mode `dev`. Now they are ignored. If your script sets `C8Y_MODE` for a command with `--session`, use `--sessionMode` instead. If the session can't be loaded, the command stops with exit code 102 or 108 and sends no request.

## Known problem on Windows

The betas are built with Go 1.27, which has an open problem on 64-bit Windows: the recovery from an exception can write below a goroutine stack and corrupt the memory of the program ([golang/go#81238](https://github.com/golang/go/issues/81238)). If `c8y.exe` crashes with a memory fault, report it with the output.

## Report a problem

Create an [issue](https://github.com/reubenmiller/go-c8y-cli/issues) and include the output of `c8y version`. Mention if the same command works with version 2, and don't include credentials or tenant names.
