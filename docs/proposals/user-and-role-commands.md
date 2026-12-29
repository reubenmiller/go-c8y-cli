# Proposal: one place for user groups and roles

Status: accepted on 2026-12-28, with the recommended answer (a) to Q1 to Q5. Step 1 is merged ([PR 986](https://github.com/reubenmiller/go-c8y-cli/pull/986)). Step 2 (inventory roles) is implemented on a branch, and its commands were run on a real tenant.

Issue: [reubenmiller/go-c8y-cli#173](https://github.com/reubenmiller/go-c8y-cli/issues/173). The related [reubenmiller/go-c8y-cli#172](https://github.com/reubenmiller/go-c8y-cli/issues/172) (inventory roles) is step 2.

## Short answer

- Add ten commands with the verbs `list`, `assign` and `unassign`, below `users` and `usergroups`. These are the verbs of `devices children`.
- Keep the ten old commands working for all of version 3, but hide them and print a deprecation notice, as `devices assignChild` does. No script breaks.
- Keep the flag names `--user`, `--group` and `--role`, so most scripts only need the new command name.
- Inventory roles follow the same pattern in a second step.

## The problem

To put a user in a group and give the group a role, you needed three top level commands, and the names follow the REST API:

| Question | Command before |
|---|---|
| Which groups is a user in? | `users listUserMembership` |
| Which users are in a group? | `userreferences listGroupMembership` |
| Put a user in a group | `userreferences addUserToGroup` |
| Which roles does a group have? | `userroles getRoleReferenceCollectionFromGroup` |
| Give a role to a group | `userroles addRoleToGroup` |

The pipe has problems too. These were measured with a build of `v3` (`990e92dbb`) and the fake server:

- **Copying the roles of a group fails.** `userroles getRoleReferenceCollectionFromGroup --group a | userroles addRoleToGroup --group b` sends the link of the assignment (`.../groups/<a>/roles/ROLE_ALARM_READ`) instead of the link of the role. The fake server answers 404. The spec of `v2.60.0` reads the same fields. It has not been tried on a real tenant. `userroles upsert` and `deleteRoleFromGroup` read the right field.
- **Users cannot be piped into a role command with `--user -`.** `users list | userroles addRoleToUser --role ROLE_ALARM_READ --user -` stops with `missing required parameters. [user]`. It needs `--user -.id`.

## The commands

| | `list` | `assign` | `unassign` |
|---|---|---|---|
| `c8y users groups` | groups of a user | put a user in a group | take a user out of a group |
| `c8y users roles` | roles of a user | give a role to a user | take a role from a user |
| `c8y usergroups roles` | roles of a group | give a role to a group | take a role from a group |
| `c8y usergroups users` | users of a group | – (Q3) | – (Q3) |

`c8y userroles list` stays: it lists the roles which the platform defines. `c8y userroles upsert` stays as it is.

```bash
# put all users in a group, and take one out again
c8y users list | c8y users groups assign --group operators
c8y users groups unassign --user jdoe --group operators

# several at once
c8y users groups assign --user jdoe,bkim --group operators,readers

# roles
c8y usergroups roles assign --group operators --role ROLE_ALARM_READ,ROLE_EVENT_READ
c8y users roles list --user jdoe

# copy the roles of a group, and the groups of a user
c8y usergroups roles list --group operators | c8y usergroups roles assign --group supervisors --role -
c8y users groups list --user jdoe | c8y users groups assign --user bkim --group -
```

### Rules

1. **The first word is what you pipe.** `users groups` and `users roles` read users from the pipe. `usergroups roles` and `usergroups users` read groups. To pipe the other side, use `-`, as in `--role -`.
2. **Every flag accepts `-`.** Each flag knows the id field of its object, so `-` works without a path. `--role` reads `role.id` first, which fixes the copy above.
3. **Several values work in every flag.** Everything is combined: `--user a,b --group -` puts both users in every piped group. The old `addUserToGroup` and `deleteUserFromGroup` use the first group for the first user, the second group for the second user, and so on. They keep doing that, as `v2.60.0`.
4. **A pattern in `unassign` means everything assigned which matches** (decided on 2026-12-28). `--role "*"` removes all roles of the user or group, and `--group "*"` removes the user from all its groups. It is matched against what is assigned, not against all roles or groups of the tenant. Each removal is confirmed on its own. If nothing matches, the exit code is 4. `assign` still uses the first match, as the old commands do, and so does `--user`.
5. **The rest is unchanged**: output, views, session mode, confirmation, `--tenant`, `--data` and `--template` where the old command has them, and the exit codes. Assigning twice is no error. Unassigning something which is not assigned ends with exit code 4, until topic 1 of [BREAKING_CHANGE_CANDIDATES.md](BREAKING_CHANGE_CANDIDATES.md) is decided for all commands.

## Moving from the old commands

| Old command, hidden and deprecated | New command | Also changes |
|---|---|---|
| `userreferences addUserToGroup` | `users groups assign` | |
| `userreferences deleteUserFromGroup` | `users groups unassign` | |
| `userreferences listGroupMembership` | `usergroups users list` | `--id` is `--group` |
| `users listUserMembership` | `users groups list` | `--id` is `--user` |
| `userroles addRoleToUser` | `users roles assign` | piped roles need `--role -` |
| `userroles deleteRoleFromUser` | `users roles unassign` | piped roles need `--role -` |
| `userroles getRoleReferenceCollectionFromUser` | `users roles list` | |
| `userroles addRoleToGroup` | `usergroups roles assign` | piped roles need `--role -` |
| `userroles deleteRoleFromGroup` | `usergroups roles unassign` | piped roles need `--role -` |
| `userroles getRoleReferenceCollectionFromGroup` | `usergroups roles list` | |

A script which pipes roles and forgets `--role -` gets an error, as `--role` is required. Nothing is assigned by mistake.

- The notice goes to stderr, so the output of a script stays the same.
- `userreferences` itself is hidden, as all its commands are.
- The old commands are removed in version 4 at the earliest.
- The PowerShell cmdlets, such as `Add-UserToGroup`, keep their names, parameters and piping. They run the new commands (`powershell.command` in `api/spec`), so they do not show the notice, and a pattern in `Remove-RoleFromUser`, `Remove-RoleFromGroup` and `Remove-UserFromGroup` removes everything assigned which matches.

### Command policies of the MCP server

A policy of `c8y mcp serve` names commands by their path, so new paths matter:

- `--deny userroles` or `--deny userreferences` would no longer stop an agent from assigning roles or groups. The server therefore knows the old name of each new command, and a deny pattern which matches either one denies the command (`formerCommands` in `pkg/mcpserver/policy.go`).
- `--allow users` and `--allow usergroups` would now also allow the agent to assign roles and groups. The upgrade page has to say so, and how to prevent it, for example with `--deny "users roles"`.

## Step 2: inventory roles

An inventory role gives a user permissions for one device or device group. Before, the CLI could only read the roles (`users listInventoryRoles`, `users getInventoryRole`).

| Command | Does |
|---|---|
| `c8y inventoryroles list`, `get`, `create`, `update`, `delete` | manage the roles. `--id` also accepts a name |
| `c8y users inventoryroles list`, `assign`, `unassign` | the roles of a user for a device or device group |

`users listInventoryRoles` and `users getInventoryRole` send the same requests as `inventoryroles list` and `get`. They are hidden and deprecated, as the commands of step 1.

### What the platform does

Checked on a real tenant on 2026-12-29:

| Request | Result |
|---|---|
| a second `POST` for the same user and object, also with another role | 409 `users/Duplicate`, nothing changes |
| `PUT` of an assignment | replaces the whole list of roles |
| `PUT` with an empty list | keeps an assignment without roles |
| `PUT` with an unknown role | 404, nothing changes |
| `DELETE` of an inventory role which is assigned | 422, the role stays |
| the list of a user's assignments | all in one response: `currentPage=2` returns the same ones. Also with `pageSize=1`, two assignments came back |
| `PUT` of an inventory role without its permissions | removes all permissions of the role |

### Rules

1. **`assign` adds.** It reads the assignment and sends the merged list. If the user has all the roles already, nothing is sent. After a 409, because someone else was faster, it reads the assignment again and adds to that one.
2. **`unassign` removes one role after the other**, each with its own confirmation. The last role deletes the assignment.
3. **`--device` and `--devicegroup`** (decided on 2026-12-29): each flag looks up the names of its own kind. At least one is required, and both can be used together. For `list` they are optional filters.
4. **A pattern is matched against what is assigned**, for the role and also for the device or device group. `--device "*" --devicegroup "*" --role "*"` removes everything. A device or group which the user of the CLI may not read has no name, so a pattern does not find it. Its id works.
5. **`inventoryroles update` keeps what is not given.** It reads the role and sends it back with the changes, so that a new name does not remove the permissions.
6. Changes of the same assignment run one after the other, also with `--workers`, as each one sends the whole list. Two people who change the same assignment at the same moment can still overwrite each other. The read before a change never comes from the cache (`--cache`), as an old list would remove roles.

## Work

| Step | Content | Result |
|---|---|---|
| 1a | The ten commands, the old ones on top of the same code, `role.id` in the pipe of the old `addRoleTo...` commands | works offline, tested with the fake server |
| 1b | Hide and deprecate the old commands, the deny rule of the MCP server, PowerShell cmdlets, docs, upgrade page | closes #173 |
| 2 | Inventory roles | closes #172 |

- Step 1 needs no change of the SDK.
- `internal/clisurface/compat_test.go` lists each difference from `v2.60.0`. The new commands are added there, and the ten old ones and the `userreferences` group as "deprecated". The test keeps failing for a removed command.
- Tests: `pkg/c8ystream/memberships_cli_test.go` has the requests of the new commands, with several values and with `-`, and the lists under both names. The two copy examples run against the fake server (`tests/offline/userroles/memberships.yaml`). Step 2 has `pkg/c8ystream/inventoryroles_cli_test.go`, with a test server which answers as in the table above, and `tests/offline/userroles/inventoryroles.yaml`.
- One check on a real tenant: the role link which `addRoleToGroup` sends in the copy case.

## Questions

| | Question | a (recommended) | b |
|---|---|---|---|
| Q1 | When do the old commands go? | hidden and deprecated in v3, removed in v4 at the earliest | removed before v3.0.0 |
| Q2 | Flag of the first object | `--user` and `--group`: the names of the old commands, and no doubt which id is meant | `--id`, as written in the issue and used by `devices children` |
| Q3 | `usergroups users assign` and `unassign` too? | no, only `list`: one way to put a user in a group. They can be added later | yes, so that both sides have all three verbs |
| Q4 | What do the role commands read from the pipe? | the user or group, so one rule holds for all new commands | the role, as the old commands do |
| Q5 | Inventory roles | step 2, as the top level command `c8y inventoryroles` | step 2, as `c8y inventory roles`, next to the managed objects |

`userroles upsert` was only released in a beta. If it should be replaced by `users roles assign` and `usergroups roles assign`, that is only possible without a break before v3.0.0. This proposal keeps it.
