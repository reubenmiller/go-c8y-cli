# Proposal: `--session` works with every session, also from an ssh config

Status: accepted on 2026-12-31 with answer (a) to Q1 to Q6. Nothing is built yet.

## Short answer

- Pin the tenant of a device in the ssh config, with `--session`. Then `ssh <device>` works from any terminal, without `set-session`, and nobody has to remember the tenant.
- For this, `--session` has to load the session completely. Today it reads the file, but it never asks for the passphrase, and it does not know the sessions of a password manager.
- Accept the address of a password manager session: `--session bitwarden://<id>` or `--session "op://<vault>/<item>"`. The extensions can already return one session without a picker, for `c8y mcp serve`.
- Stop with a clear message when the session can not be loaded. Today a request is sent without credentials, and in one case to the wrong tenant.
- Use only the settings of the given session. Today the mode of the terminal wins, so `--session prod.json` in a `dev` terminal allows deletes (Q3).
- Add `c8y remoteaccess ssh-config`, which prints the entry for the ssh config.
- Later, and only if it is switched on: keep the token in the keyring, so not every connection has to unlock the session.

## The workflows

| | Workflow | Today | New |
|---|---|---|---|
| 1 | `ssh` to a device, whatever session the terminal has | find the tenant, `set-session`, then `ssh` | `ssh <device>` |
| 2 | The same with an encrypted session file | 401 | asks for the passphrase, or uses the pin entry command |
| 3 | The same with Bitwarden or 1Password | "session has not been loaded", or 401 | the extension returns the session |
| 4 | Add a device to the ssh config | copy the example of the docs, and find the address of the session | `c8y remoteaccess ssh-config --device <name> >> ~/.ssh/config` |
| 5 | `scp`, `rsync`, `git` and editors, which use the ssh config | as 1 to 3 | as 1 to 3, but see [Without a terminal](#without-a-terminal) |
| 6 | One command on another tenant: `c8y devices list --session other` | only for a session which is not encrypted | every session |

## The problem

An entry like this does not work when the session file is encrypted:

```text
Host my-device
    User root
    ProxyCommand c8y remoteaccess server --device %n --session ~/.cumulocity/my-tenant.json --listen -
```

These cases were run on 2026-12-31 with a build of v3 (`2423e69d4`), with made-up sessions and a small local test server:

| `--session` | Terminal | Result |
|---|---|---|
| a file without encryption | | works |
| an encrypted file | `C8Y_PASSPHRASE` is set | works |
| an encrypted file | nothing is set | the request is sent **without credentials**, 401 |
| an encrypted file | a pin entry command is set | the same. The pin entry command is **not called** |
| `bitwarden://<id>` | no active session | "A c8y session has not been loaded" |
| `bitwarden://<id>` | another session is active | the request goes to **the host of the active session**, without credentials |
| a file with the mode `prod` | none | a delete is refused |
| a file with the mode `prod` | `C8Y_MODE=dev`, as `set-session` exports it | **the delete is sent** |
| a file with a password | `C8Y_SETTINGS_LOGIN_TYPE=OAUTH2_INTERNAL`, as `set-session` exports it | the request is sent **without credentials** |

The released `v2.60.0` was run with the same cases, and has the same problems. So they are not new in version 3, but a fix is a change of behavior (see [Compatibility](#compatibility)).

The reasons in the code:

- `CmdRoot.Configure` in `pkg/cmd/root/root.go` reads the file of `--session` into the configuration and does no more. `decryptSession`, which asks for the passphrase, is only used by `sessions login`. `sessions set` has its own check.
- The renewal of tokens can call the pin entry command, but only for a session whose token could be read.
- An address with `://` is not a file, so nothing is loaded. `GetHostWithEnvironment` then falls back to the host of the terminal.
- `BindAuthorization` is skipped with `--session`, so `C8Y_TOKEN` and `C8Y_PASSWORD` of the terminal are ignored. The mode and the login type are settings, and are still read from the environment.

### What works today

`sessions login` can do all of this, so a longer entry works, if the pin entry command or `C8Y_PASSPHRASE` is set:

```text
ProxyCommand sh -c 'eval "$(c8y sessions login --from-file ~/.cumulocity/my-tenant.json --shell bash --no-banner </dev/null)" && exec c8y remoteaccess server --device %n --listen -'
```

For a password manager, `--from-file <file>` becomes `--from-extension bitwarden --select bitwarden://<id>`. Both forms were run through `ssh`, up to the first remote access request with credentials, the second one with a made-up extension. The proposal makes this the behavior of `--session`.

## How `--session` loads a session

| Value | Source |
|---|---|
| a path, a file name, or a name in the session home folder, with or without `file://` | the session file, as today |
| `<scheme>://...` | the session provider of an extension which has this scheme |

### Rules

1. **Only the flag does this.** `C8Y_SESSION` also has the address of a password manager session after `set-session`, together with `C8Y_TOKEN`. It must not start the password manager on each command.
2. **The session is unlocked when the first client is created**, once for each command, not when the command line is read. So `--help`, the tab completion and commands which need no session never ask.
3. **`sessions set`, `sessions login` and `mcp serve` keep their own login.**
4. **A dry run never asks.** It uses `C8Y_PASSPHRASE` if it is set, and otherwise continues as today. A password manager session is an error with `--dry`, as its host is not known.
5. **No request is sent when the session can not be loaded** (Q4). The message names the session and what to do.
6. **Nothing comes from the session of the terminal**: not the host, the tenant or the credentials, and not the mode and the login type (Q3). `C8Y_PASSPHRASE` is still tried, and only used if it opens the file.
7. **The terminal is not changed.** No variables are exported. An extension or a program which is started by the command gets the variables of the given session.

### Encrypted session files

The passphrase comes from the first of these which opens the file:

1. `C8Y_PASSPHRASE`
2. the pin entry command (`settings.pinEntry`)
3. a prompt in the terminal

Nobody is asked with `C8Y_SETTINGS_CI=true`.

**The prompt must not use the standard input.** In a `ProxyCommand` it has the traffic of ssh, and in a pipe it has the data. The existing prompt reads `os.Stdin`. The new one opens `/dev/tty` (`CONIN$` and `CONOUT$` on Windows). A `ProxyCommand` which writes to `/dev/tty` was tested with OpenSSH on macOS; reading a passphrase, Linux and Windows still have to be tested. The pin entry command also gets no standard input (`NoStdin` exists for this).

The condition for the pin entry command also changes. The renewal of tokens only calls it at a terminal (`CanShowPrompt`). Behind an editor there is no terminal, but a pin entry command which shows its own window works there. With an explicit `--session` it is always called, except in CI mode.

After the file is unlocked, the existing code does the rest: it uses the token, and renews it with the password when it has expired. The passphrase is known by then, so the user is asked once.

### Password managers

`login.FromExtensionProvider` runs the `select` command of a provider and gets one session. Two parts are missing.

**Which provider has the address?** The scheme is not always the name of the provider: 1Password has `op://`, and its provider is called `onepassword`. So `extension.yaml` gets a new list (Q2):

```yaml
sessionProviders:
  - name: onepassword
    schemes: [op]
    list: [--list]
    select: [--reveal]
```

- Without `schemes`, the name of the provider is the scheme. So the Bitwarden extension works without a change.
- `file`, `http` and `https` are refused by `c8y extensions validate`.
- If two installed extensions have the scheme, the command fails and names both. An extension must not be able to take over the sessions of another one by its order.
- If no extension has the scheme, the message lists the known ones and how to install an extension.
- The secrets of the provider, such as `BW_SESSION`, come from the environment, or from the pin entry command. This exists.

The 1Password extension can add this at any time: `v2.60.0` and the current v3 were checked, and still load an extension with the unknown property. Only `c8y extensions validate` reads the manifest strictly.

**The login.** The provider returns a user and a password, and the platform may need a token. The login part of `CmdLogin.RunE` moves to a package of its own, so `sessions login` and `--session` do the same. Differences for `--session`:

- It never asks for a mode. A session without one has the mode `prod`, which is the default of the setting.
- It uses the two-factor code which the provider returns. If a code is needed and there is none, it fails.
- The login types `BROWSER` and `DEVICE` fail with a hint to use `set-session`. They could work from a `ProxyCommand`, but a login window for each connection is not useful before the token is kept (step 3).
- The token is only in memory. The login asks for one which the platform does not replace, as `mcp serve` does.
- **A refused login is remembered**, as the renewal of tokens does for files. An editor which connects again and again with an old password could otherwise lock the account.

### Messages

```text
The session my-tenant.json is encrypted, and there is no terminal to ask for the passphrase.
Set a pin entry command (c8y settings update pinEntry "<command>"), or C8Y_PASSPHRASE

No session provider for op://. Known: bitwarden://
Install an extension for it, or update the extension if it is installed

bitwarden could not return the session: BW_SESSION is not set
```

They go to the standard error. ssh shows it in the terminal, and the standard output has the traffic.

## `c8y remoteaccess ssh-config`

Prints an entry for the ssh config. It uses the active session, or the one of `--session`:

```bash
c8y remoteaccess ssh-config --device my-device --user root
```

```text
# my-tenant.json, device 12345
Host my-device
    User root
    ServerAliveInterval 120
    ProxyCommand c8y remoteaccess server --device 12345 --session '/Users/me/.cumulocity/my-tenant.json' --listen -
```

| Flag | Does |
|---|---|
| `--device` | the devices, also from a pipe: one entry for each |
| `--host` | the name for `Host`. Default: the name of the device |
| `--user` | default: the setting `remoteaccess.sshuser` |
| `--configuration` | is added to the command, if the device has several |
| `--identityFile` | adds `IdentityFile` |

1. **It only prints** (Q6). The user adds it with `>>`, or uses a file of its own with `Include`.
2. **The device is an id.** A name can be found twice, and needs one more request for each connection.
3. **The address is escaped.** ssh expands `%`, and the addresses of 1Password can have it (`?target_url=https%3A%2F%2F...`). ssh then fails with `unknown key %3`, so `%` has to be `%%`. `?` and `&` need quotes for the shell. This is hard to get right by hand.
4. **Names which are not valid for `Host` are changed.** Spaces become `-`, and `*`, `?` and `!` are removed, as they are patterns. A line break in a name must never reach the output, as the rest could be read as another option of ssh.
5. **`StrictHostKeyChecking no` is not printed.** The example of the docs has it, together with an empty `UserKnownHostsFile`. Each entry has a name of its own here, so the check of the host key works. The docs should explain when to turn it off.
6. **A session which only exists in the environment is an error**, as there is nothing to write down.

For many devices of one tenant, one entry is enough, as `%n` is the name which was typed:

```text
Host pump-*
    User root
    ProxyCommand c8y remoteaccess server --device %n --session my-tenant.json --listen -
```

## Without a terminal

An editor or a git client which is started from the desktop often has no terminal, and a shorter `PATH`:

- The pin entry command has to show its own window. It must be in the settings, not only in the profile of the shell.
- `c8y`, and `bw` or `op`, have to be found. If not, use the full path in the entry.

## Several connections

Each connection starts a command of its own, and unlocks the session again. ssh can share one connection, which works today:

```text
Host my-device
    ControlMaster auto
    ControlPath ~/.ssh/cm-%C
    ControlPersist 10m
```

### Keep the token (step 3)

With a setting which is off by default (Q5), the token of a `--session` command is kept in the keyring of the operating system, with the host, the tenant, the user, the mode and the expiry time. The key is a hash of the resolved session. The next command uses it without the passphrase or the password manager.

- **Only in the keyring.** There is no old token here to encrypt a file with, as the renewal of tokens does.
- **Only the token**, never the password or the passphrase.
- It is removed when it has expired, when the platform refuses it, by `c8y currentuser logout`, and when the session file has changed.
- A change in the password manager is not seen until the token expires.
- **It is less safe.** Until the token expires, a program which runs as the user can usually read it. Someone who set up a fingerprint for each use may not want this, so it is not the default.

## Not part of this proposal

- **Search all tenants for a device.** It would have to unlock and sign in to each tenant, it is slow, and the same name can exist on several tenants. The ssh config is the better place for this.
- **A session picker inside `ssh`.** It has the same problem as today: the user has to know the tenant.
- **Session files with a link to a password manager**, for example `password: "op://..."`. This is possible later.

## Compatibility

| Change | Who notices |
|---|---|
| An encrypted `--session` asks, instead of a 401 | a script at a terminal, which waits now. It never worked before |
| An error before the request (Q4) | a script which looks for the exit code of the 401 |
| The mode and the login type of the terminal are ignored with `--session` (Q3) | a script which sets `C8Y_MODE` for a command with `--session`. `--sessionMode` still works |

Q3 and Q4 are recorded in [BREAKING_CHANGE_CANDIDATES.md](BREAKING_CHANGE_CANDIDATES.md), entry 35.

`c8y mcp serve` refuses `--session` in the commands of an agent. This stays, so an agent can not unlock another session.

## Work

| Step | Content | Result |
|---|---|---|
| 0 | With `--session`, ignore the mode, the login type and the host of the terminal (Q3), and stop if the session can not be loaded (Q4) | no request to the wrong tenant, and no `dev` rights on `prod`. A small pull request of its own |
| 1a | Prompt on the terminal device, and unlock encrypted files | workflows 1, 2 and 6 |
| 1b | Move the login out of the command, `schemes` in the manifest and its schema, password manager addresses | workflow 3 |
| 1c | `schemes: [op]` in the 1Password extension, in its own repository (`thomaswinkler/c8y-session-1password`) | 1Password |
| 2 | `ssh-config`, and the docs `remoteaccess.md` and `sessions.md` | workflow 4 |
| 3 | Keep the token (Q5) | no unlock for each connection |

Tests:

- A stand-in extension, a pin entry script and the fake server of the SDK, for each row of the table in [The problem](#the-problem).
- A pseudo terminal with piped standard input: the prompt appears, and all bytes of the pipe arrive.
- That `--help`, the completion and `--dry` never start the pin entry command or the provider.
- `ssh` runs the output of `ssh-config` with a stand-in for `c8y`, which prints its arguments, also with `%`, quotes and line breaks in the names. `ssh -G` is not enough, as it does not expand `%`.
- By hand before the release: a real device, with a file, Bitwarden and 1Password, on macOS, Linux and Windows.

## Questions

| | Question | a (recommended) | b |
|---|---|---|---|
| Q1 | Which commands unlock the session of `--session`? | all. The flag is global, and the problem is the same everywhere | only `remoteaccess`. Smaller, but the flag then means two things |
| Q2 | How is the provider found? | by the scheme of the address, with `schemes` in the manifest. The address is the one which `C8Y_SESSION` and `sessions list --from-extension` show | a prefix, `--session onepassword:op://...`. No change in the manifest, but one more format to learn |
| Q3 | Mode and login type of the terminal | ignored with `--session`. `--sessionMode` changes the mode | as today. A `dev` terminal can then change a `prod` tenant |
| Q4 | The session can not be loaded | stop before the first request | warn and continue, as today |
| Q5 | Keep the token in the keyring | later, as a setting which is off | never, only `ControlPersist` |
| Q6 | `ssh-config` | prints the entry | also changes `~/.ssh/config`. Easier, but it edits a file which the user maintains |
