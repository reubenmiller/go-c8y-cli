---
title: Upgrade from version 2 to version 3
---

This page lists what you notice when you switch from %%c8y%% v2.60.0 to version 3. It describes the newest beta. If you use an older one, see the [release notes](https://github.com/reubenmiller/go-c8y-cli/releases) for what changed since then. Version 3 works with the same sessions, settings, views, templates and extensions. To try it next to version 2, see [Version 3 (beta)](./4-v3-beta.md).

Version 3 keeps the commands and flags of v2.60.0. Commands, output, exit codes and requests are meant to be the same. The differences below are intended. If you find another one, please [report it](https://github.com/reubenmiller/go-c8y-cli/issues).

## Check your scripts first

### Expired tokens are renewed

Version 3 renews the token of a session when it has expired, and saves the new token in the session file. It also takes over a new token which the platform sends for an active session. A script which relied on the command failing then, or which reads `C8Y_PASSWORD` after `set-session` of a session with a token, needs a change. To turn the renewal off, set `session.autoRenewToken` to `false`. See [Renewal of session tokens](../concepts/sessions.md#renewal-of-session-tokens).

### Query values are percent-encoded once

Version 3 encodes every query value. Version 2 sent some values as they were, so a `+` reached Cumulocity as a space. If your script encodes a value itself to work around this, remove the workaround.

```bash
# version 2 needed %2B to send a "+"
c8y devices list --query "name eq 'a%2Bb'"

# version 3
c8y devices list --query "name eq 'a+b'"
```

In version 3, `%2B` is searched as the three characters `%2B`. In the URL of `c8y api`, a `%` which is not followed by two hex digits is an error (`invalid URL escape`, exit code 101). Version 2 dropped such a parameter without a message.

### Exit codes and error messages

| Situation | v2.60.0 | Version 3 |
|---|---|---|
| A request for a later page fails (`--includeAll`, `--totalPages`), for example with status 500, 429 or 404 | `Failed to parse response`, exit code 100 | The error of the server, and the exit code of its status (50, 29, 4) |
| A name cannot be looked up, for example with status 401 or 503 | `Could not fetch by id`, exit code 101 | The error of the server, and the exit code of its status (1, 53) |
| An upload without `--file` (for example `binaries create`) | Sends a request without the file, or crashes | `--file is required`, exit code 101 |
| `microservices serviceusers get` with an unknown name | No output, exit code 0 | Exit code 4 |
| `operations wait` with several failing ids | Only the last error, exit code 100 | One error per id, exit code 104 |
| `ui applications plugins list` with an unknown application | No output, exit code 0 | Exit code 4 |
| `ui applications plugins install`, `replace`, `update` or `delete` with an unknown application id | Exit code 99 | Exit code 4 |
| `userreferences addUserToGroup` with an unknown user, `userroles addRoleToGroup` with an unknown role | Exit code 101 | Exit code 4 |
| A list response which is cut off before the end | Prints the broken body, exit code 0 | Error, exit code 99 |
| A successful response which claims to be JSON and is not | Prints it (lists) | Error, exit code 101 |
| An unsupported `--filter` operator | A warning, the request is sent | Error, nothing is sent |
| `userreferences addUserToGroup` without `--user` | Exit code 101 | Exit code 100 |
| `features tenants enable`, `disable`, `update` or `delete` with piped input which has no key | Exit code 100 | Exit code 4 |
| `notification2 subscriptions subscribe` when the platform refuses a reconnect | Tries again until `--duration` ends | Error, exit code 100 |

### Commands which now stop before they send a request

Version 2 sent the request in these cases, without the value or with the wrong one. Version 3 reports the missing or wrong value and sends nothing.

- `tenants applications enable` without `--application`
- `applications createHostedApplication` without a name
- `userroles addRoleToGroup` without `--role`
- A date which can not be read, such as `--dateTo yesterday`. This holds for the date filters of alarms, events, measurements, operations, bulk operations, audit records and statistics, for example of `alarms deleteCollection` or `events list`. Version 2 sent the value as it was, and the platform had to reject it. Use a date (`2026-01-31`), a time (`2026-01-31T10:00:00Z`) or a relative time (`-1d`).
- `firmware versions install` and `software versions install` with neither a name nor a version

A few messages also differ, for example the list of missing properties of `software versions uninstall`.

### Values which start with `id:`, `name:`, `ext:` or `query:`

A flag which takes a device or another object now reads these prefixes, see [reference by name](../concepts/reference-by-name.md). Version 2 used the whole text as a name. If the name of an object starts with one of them, write `name:` in front of it, for example `--device "name:ext:my device"`. Everything after `name:` is the name, so no character in it needs to be escaped, also not another colon.

The same applies to a name which starts with `id`, `name`, `ext` or `query` and one of the characters `|`, `#`, `~`, `^`, `!` or `;`, such as `name#1`: write `name:name#1`.

## A second run which is no error

Version 2 failed with status 409 when what was asked for was there already. Version 3 checks that it is there, prints it and exits with 0:

- `userreferences addUserToGroup` (now `users groups assign`) for a user who is in the group
- `microservices enable` and `tenants applications enable` for an application which the tenant has

A script which used the error to find this out needs another check.

## Requests

- With `--includeAll`, a list can send one more request than version 2 after a page which is not full. The output is the same. For example, `c8y inventory list --includeAll` sends 3 requests instead of 2 for 3,000 objects. The lists which page by id or by time, such as devices, alarms and events, don't send more requests.
- `--totalPages` on the inventory lists (devices, device groups, software, firmware and similar) keeps the order by name. Version 2 ordered by id.
- `--includeAll` with an explicit `--orderBy` keeps your order. Version 2 replaced it with the order by id.
- Some name lookups request another page size or another order.
- Some requests differ in details which don't change the result: content types, the `Accept` header, the order of the keys of a body, and a fixed name which is looked up once for each item of the input.
- `sessions login` requests the token without a `tenant_id` parameter.

## Input which is not used

Version 3 stops with an error and sends nothing in these cases. Version 2 sent a request which did not do what was asked, or which matched more than you meant.

- An empty `--device`, such as `--device ''` or `--device "$DEVICE"` with an unset variable (exit code 100). Version 2 ignored the flag for the commands where it is a filter. `alarms deleteCollection --device ''` deleted the alarms of all devices. To use all devices, leave the flag out.
- An empty filter of a delete, such as `events deleteCollection --device 11 --type ''` (exit code 100), or a filter which refers to an empty property of the input, such as `--type -.type` with `{"type":""}` (exit code 4). Version 2 left the filter out and deleted all events of the device. This also applies to the delete commands of extensions.
- An empty filter of `alarms updateCollection`, such as `--device 11 --severity '' --newStatus CLEARED`, with the same exit codes. Version 2 left the filter out and changed the alarms of every severity.
- A list flag which only has separators, such as `--device ","`. Version 2 ignored the flag. `alarms deleteCollection --device ","` deleted the alarms of all devices.
- `applications versions delete` without `--version` and `--tag`. Version 2 sent the delete without a filter.
- `userroles addRoleToUser` and `addRoleToGroup` without a role, and `userreferences addUserToGroup` with a `--user` of only spaces. Version 2 sent a body without the role or the user.
- Piped input without a usable id, such as `{}`, for `deviceregistration register` and `getCredentials`. Version 2 sent it. The same applies to an id which is `null`, such as `{"id":null}`, for `notification2 tokens unsubscribe` and `userroles addRoleToGroup`. Version 2 sent the text `null`.
- `devices statistics list --type` with a value other than `daily` or `monthly`. Version 2 sent it as a part of the path.
- A date which refers to an empty property of the input, such as `--dateFrom -.start` with `{"start":""}`. Version 2 used the current time.
- A filter of an inventory list which refers to an empty property of the input, such as `devices list --name -.name` with `{"name":""}`. Version 2 sent a query for the empty name, which matches nothing.
- `c8y api` with a url such as `/x/%s` and without input. Version 2 sent the text `%s`.

Version 3 also reads these values in another way:

- An empty part of a list flag is ignored. `--device "11,"` is the device 11. Version 2 used the device 11 twice.
- `-` and `-.property` refer to the input for more flags, for example `inventory update --id 11 --newName -.name`, and several flags can read the same input, for example `devices list --name -.name --type -.type`. Version 2 sent the text `-.name` for some flags, and for others it left the flag out or used it as the name of the property.

## Output

- `--withTotalPages` and `--withTotalElements` with `--output csv` or `--output table` and without `--select` show each value of the response in its own column. Version 2 printed the response as JSON (csv) or one column per top-level property (table). With `--select`, for example `--select statistics.totalElements`, the output is the same.
- With `--includeAll` and an explicit `--orderBy`, the list is paged by offset. Deleting the listed items at the same time can skip items.
- `--confirm` on a command which only reads, such as `devices list`, does not ask.
- With `--dryFormat json`, `&` is written as it is, not as `\u0026`.
- The body of an error response which is not JSON, such as an HTML page, is not shown.
- `--dry` sends nothing in cases where version 2 uploaded a file, for example `configuration create --file`.
- `--dry` shows every request of a command which sends several, for example `software versions create --file` or `microservices create`. Version 2 left some of them out. A script which reads this output gets more items, and the first one can be another request, such as the upload of the file. An id which does not exist yet is shown as `{id}` or `{binaryId}`.
- `--withError` prints the error document once. Version 2 printed it twice.
- `measurements getSeries` prints a message on stderr that it is deprecated. Its output is the same.
- An answer to a confirmation prompt which is not known, such as a typo, is asked again. Version 2 used the default answer, which is yes for most commands.
- With `--outputFile`, piped input and `--totalPages` write every document. Version 2 kept only the last item of the input, or only the first page.

## Flags which accept several values

Commands which only read, such as `applications get --id` or `tenants get --id`, use every value of a repeated flag. Version 2 used the last one. A value with a comma, such as `--id "a,b"`, is two values.

These commands use every given value too. Version 2 used the first one and ignored the others, so check your scripts, as the delete commands can now remove more.

- `userreferences addUserToGroup` and `deleteUserFromGroup` with several groups, such as `--group a,b`. Several users worked in version 2 already.
- `userroles addRoleToUser` and `deleteRoleFromUser` with several users, such as `--user a,b`
- `userroles addRoleToGroup` and `deleteRoleFromGroup` with several groups

`tenants applications enable` and `disable` use every application of `--application a,b`. Version 2 used one of them and ignored the others.

## User groups keep their applications

`usergroups update` no longer removes the applications of the user group. The platform removes all of them when an update does not send them, so version 2 took the access to the applications away when you only changed the description. Version 3 sends them again, which needs one more request to read the group.

To remove all applications, use `c8y usergroups applications unassign --group mygroup --application "*"`. An update with `--template "{applications: []}"` also still removes them.

## New names of the user group and role commands

The commands for the groups and roles of users, and for inventory roles, have new names. The old ones still work in version 3, but they are not shown in the help, and print a message on stderr that they are deprecated.

| Old name | New name | Change your script |
|---|---|---|
| `userreferences addUserToGroup` | `users groups assign` | |
| `userreferences deleteUserFromGroup` | `users groups unassign` | |
| `userreferences listGroupMembership` | `usergroups users list` | `--id` is now `--group` |
| `users listUserMembership` | `users groups list` | `--id` is now `--user` |
| `userroles addRoleToUser` | `users roles assign` | add `--role -` if you pipe roles |
| `userroles deleteRoleFromUser` | `users roles unassign` | add `--role -` if you pipe roles |
| `userroles getRoleReferenceCollectionFromUser` | `users roles list` | |
| `userroles addRoleToGroup` | `usergroups roles assign` | add `--role -` if you pipe roles |
| `userroles deleteRoleFromGroup` | `usergroups roles unassign` | add `--role -` if you pipe roles |
| `userroles getRoleReferenceCollectionFromGroup` | `usergroups roles list` | |
| `users listInventoryRoles` | `inventoryroles list` | |
| `users getInventoryRole` | `inventoryroles get` | `--id` also accepts a name, under both names |

- With `--user a,b --group -`, the new commands use every piped group for every user. The old ones use the first group for the first user, the second group for the second user, and so on.
- With a name pattern, `unassign` removes everything which the user or group has and which matches. `--role "*"` removes all its roles, and `--group "*"` removes the user from all its groups. `deleteUserFromGroup --group "a*"` uses the first group of the tenant which matches, and `deleteRoleFromUser` does not support patterns.
- The PowerShell cmdlets, such as `Add-UserToGroup`, keep their names and parameters. They use the new commands, so `Remove-RoleFromUser -User jdoe -Role "*"` removes all roles, and `Remove-UserFromGroup -User jdoe -Group "*"` removes the user from all its groups.
- If you restrict the [MCP server](../concepts/ai-agents.md): a `--deny` pattern for an old name also denies the new one. `--allow users` and `--allow usergroups` now also allow the agent to assign roles, groups and applications. Add `--deny "users roles"`, `--deny "users groups"`, `--deny "users inventoryroles"`, `--deny "usergroups roles"` and `--deny "usergroups applications"` to prevent it.

## New in version 3

- An active session stays signed in: **c8y** takes over the new token which the platform sends after the renewal timeout. In version 2, the token was refused then.
- An expired or revoked token is renewed with the password of the session, so you don't need to run `set-session` again. For an encrypted session, the `pinEntry` command can give the passphrase. Set `session.autoRenewToken` to `false` to turn it off. For a session with a token, `C8Y_PASSWORD` is no longer set in your terminal.
- If a script sets `C8Y_TOKEN`, `C8Y_USER` and `C8Y_PASSWORD` itself, an expired token causes a login. Version 2 failed with status 401.
- A flag which takes a device, a group or another object also accepts an external id (`ext:c8y_Serial:ABC123`) or an inventory query (`query:...`), see [reference by name](../concepts/reference-by-name.md).
- `upsert` commands create an object or update the existing one, for example `c8y devices upsert --id ext:c8y_Serial:ABC123 --name "Pump 01"`. They exist for devices, inventory, alarms, software, firmware, configuration, users, user groups, applications and more. With `--createOnly`, most of them return an existing object unchanged.
- `c8y microservices create` can change the manifest of the zip file, for example with `--cpu`, `--memory`, `--replicas` or `--manifest`, see [Use other resources for each environment](../examples/microservices.md#use-other-resources-for-each-environment). Its `--data` and `--template` still have no effect, as in version 2, but now print a warning.
- `c8y microservices build` makes the zip file of a microservice from its source with Docker or Podman, and `c8y microservices deploy` also uploads and subscribes it. They replace the `microservice` script of the Cumulocity examples, see [Build and deploy from source](../examples/microservices.md#build-and-deploy-from-source).
- `c8y measurements series list` lists the values of measurement series, one item per time and series, and can aggregate them. It replaces `c8y measurements getSeries`, which still works.
- `c8y devicemanagement certificates create` uses the Common Name (CN) of the certificate when you leave out `--name`.
- `c8y remoteaccess configurations create-webssh --privateKey` uses the credentials type `KEY_PAIR` when no password is given. Version 2 sent `USER_PASS`, which the platform refuses.
- A name or version with a single quote works as you write it, for example `devices list --name "it's"`. Version 2 sent the quote unchanged and the platform refused the query with status 422, unless you wrote the quote twice (`it''s`). Filter flags such as `--name` still accept that. A flag which takes an object, such as `--device`, does not: write the name with one quote.
- An alias or an extension with the name `mqtt` or `smartrest` is hidden by the new built-in command. Use another name for it.
- `c8y mqtt` sends and receives MQTT messages as a device.
- `c8y smartrest` sends, converts and looks up SmartREST messages.
- `c8y datahub configuration list`, `c8y datahub scheduler list`, `c8y datahub tenant get`, `c8y datahub users list` and `c8y identity find`.
- `--paginationStrategy` chooses how a list is paged.
- More commands have `--data`, `--template` and `--templateVars`.

## Extensions

Your installed extensions work with both versions.

If you build a binary extension with [extsdk](https://github.com/reubenmiller/go-c8y-cli/tree/v3/pkg/extsdk), `Context.Client()` now returns the client of version 2 of the [Go SDK](https://github.com/reubenmiller/go-c8y). A built extension keeps working. When you update `extsdk`, change the code which uses the client.

Go programs which import packages of %%c8y%% itself are affected: several internal packages were removed or merged.
