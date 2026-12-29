# Proposal: manage the applications of a user group

Status: draft of 2026-12-29, not decided. Q1 to Q5 are open. The checks on a real tenant are done, see [What the platform does](#what-the-platform-does). They found a bug in `usergroups update` (Q5).

Issue: [reubenmiller/go-c8y-cli#130](https://github.com/reubenmiller/go-c8y-cli/issues/130). It builds on [user-and-role-commands.md](user-and-role-commands.md).

## Short answer

- Add `c8y usergroups applications` with `list`, `assign` and `unassign`, next to `usergroups roles` and `usergroups users`.
- Add `set` for the second case of the issue: replace the whole list in one request.
- The platform has no request for a single application of a group. Each change reads the group and sends the whole list, as `users inventoryroles` does.
- Fix `usergroups update` and `upsert` first: today they remove all applications of the group, unless the list is given (Q5).
- The SDK has the requests already. Its fake server and its `Upsert` for groups need work.

A user group is called a global role in the web UI.

## The problem

There is no command for it. The issue shows two workarounds, which need a subshell, jsonnet, and for the second one `jq`:

```bash
# add an application
c8y usergroups get --id 276 \
| c8y api --method PUT --template "input.value + {applications+:[$( c8y applications get --id helloworld --select id,type)]}"
```

The shorter way with the existing commands has traps:

- **`usergroups update` removes the applications.** `c8y usergroups update --id 276 --name operators --description "new text"` changes the description, and the users of the group lose the access to all its applications. There is no message. The platform treats a missing `applications` as an empty list.
- **`usergroups upsert` does the same** when it changes something, as it sends the given values and the name. This follows from the code of the SDK; it was not run on the tenant.
- **`usergroups update --template "{applications: [{id: '4'}]}"` fails twice**: without `--name` (422), and without the `type` of the application (500, "Unsupported application type null").
- **It replaces the list**, so giving one application removes the others.
- **`usergroups upsert` with `applications` sends an update every time.** The platform answers with complete application documents, and they never equal the given ones. This also follows from the code.

## What the platform does

Checked on a real tenant on 2026-12-29, with a temporary group which was deleted afterwards:

| Request | Result |
|---|---|
| `GET` of a group | `applications` has the complete documents, with their manifests. One group with two applications was more than 100,000 characters. Without any, it is `[]` |
| `PUT` with the name and `[{id, type}]` | replaces the whole list |
| the same, for the rest of the group | the description, the custom properties and the roles stay |
| `PUT` with only the `id` of an application | 500 `Unsupported application type null` |
| `PUT` with the wrong type (`HOSTED` for a microservice) | accepted, and the group has the right type |
| `PUT` with `applications: []` | removes all |
| `PUT` **without** `applications` | **removes all** |
| `PUT` without the name | 422 |
| `PUT` with an unknown application | 422, **but the list is changed anyway**: the old applications are removed, and the ones before the unknown one are added |
| `PUT` with a microservice, or with an own application which is not in the list of the tenant's subscribed ones | accepted |

Not checked: whether the users and the device permissions of the group stay. The temporary group had none. The list was empty before the two requests which failed for the name and the type, so it is not known whether they remove applications too.

From the [API description](https://cumulocity.com/api/core/): changes need `ROLE_USER_MANAGEMENT_ADMIN`. It calls `applications` read-only, which the checks disprove. No request for a single application of a group was found in the parts which were read.

## The commands

| Command | Does | Session mode |
|---|---|---|
| `c8y usergroups applications list` | the applications of a group | read |
| `c8y usergroups applications assign` | adds applications, keeps the others | create |
| `c8y usergroups applications unassign` | removes applications, keeps the others | delete |
| `c8y usergroups applications set` (Q2) | the group has exactly these applications | update |

```bash
# the two cases of the issue
c8y usergroups applications assign --group "Global Manager" --application helloworld
c8y usergroups applications set --group "Global Manager" --application helloworld,cockpit,devicemanagement

# several at once
c8y usergroups applications assign --group operators,readers --application cockpit,devicemanagement

# take them away again
c8y usergroups applications unassign --group operators --application cockpit
c8y usergroups applications unassign --group operators --application "*"

# all groups which match, or all applications which match
c8y usergroups list --filter "name like ops-*" | c8y usergroups applications assign --application cockpit
c8y applications list --type HOSTED --filter "name like ops-*" | c8y usergroups applications assign --group operators --application -

# copy the applications of a group
c8y usergroups applications list --group operators | c8y usergroups applications assign --group supervisors --application -
```

### Rules

The rules of `usergroups roles` apply: `--group` reads the pipe, `-` works for every flag, each flag takes several values, and `--tenant` is optional. These are added:

1. **Only the name, the ids and the types are sent**: `{"name": "operators", "applications": [{"id": "4", "type": "HOSTED"}]}`. The complete documents are not sent back.
2. **Every given application is read before the first change**, also when it is given by its id. This gives the type, and an unknown one is found before the platform has removed the others.
3. **`assign` sends one request for each group**, with all new applications. If the group has them all, nothing is sent and the message is `Unchanged`. With `--application -` it is one request for each piped application.
4. **`unassign` looks in the group, not in the tenant.** A name, with or without `*`, is compared with the applications which the group has. This matters because names are not unique. On the tenant which was checked, `applications get --id devicemanagement` returns the tenant's own copy, while the groups have the one of the platform. A lookup in the tenant would not find the assigned one.
5. **Each removal is confirmed on its own**, as for roles. If nothing matches, or an application is not assigned, the exit code is 4.
6. **`assign` and `set` look a name up as `applications get` does**: own applications first, and one result. The confirmation shows the id too, as in `devicemanagement (5)`.
7. **`set` does not accept `--application -`.** Each piped line would replace the one before, and only the last application would be left. It also refuses an empty list; that is `unassign --application "*"`. The confirmation shows what is added and what is removed.
8. **The read before a change never comes from the cache**, and changes of the same group run one after the other, also with `--workers`. Two people who change the same group at the same moment can still overwrite each other, as the platform has no version check here.

### Output

- `list` returns the applications, so the views and `--select` of `applications list` work. All of them come in one response, so the paging flags change nothing.
- `assign` and `set` return the group, as `usergroups update` does. As JSON this is large, so the examples in the help use `--select id,name`.
- `unassign` has no output, as the other `unassign` commands.

### Command policies of the MCP server

`--allow usergroups` would now also let an agent change the access to applications. The upgrade page already lists the patterns which prevent this for roles; `--deny "usergroups applications"` is added there. `list` counts as a read, the others as a write, without a change in `policy.go`.

## Not part of this proposal

- **`--application` on `usergroups create`, `update` or `upsert`.** `--role` on `usergroups upsert` was declined on 2026-12-28, so this is not proposed either.
- **PowerShell cmdlets.** The other commands which are new in version 3, such as `inventoryroles` and the `upsert` commands, have none.

## Work

| Step | Content | Result |
|---|---|---|
| 0 | Fix `usergroups update` and `upsert` (Q5): if `applications` is not given, read the group without the cache and send its list back. `upsert` is changed in the SDK, which reads the group already | a new description no longer removes the access |
| 1a | Fake server of the SDK: answer as in the table above | the offline tests see what a tenant sends. Today it stores and returns what was sent, and keeps the list when it is missing, so no test could find the bug |
| 1b | The commands, tests, completion of `--application`, help, `docs/examples/users.md`, upgrade page | closes #130 |
| 2 | The same for single users (Q3) | |

- The lock for each group, the read without the cache and the state of a dry run exist in `InventoryRoleAssigner` (`pkg/c8ystream/inventoryroles.go`). They can be shared instead of copied.
- `Resolver.Applications` reads a `string` flag for `tenants applications`. The new `--application` is a list flag (`ReferenceFlag`), so it needs a variant.
- Tests: `pkg/c8ystream` for the requests, with a test server which answers as in the table above, `tests/offline/userroles` for the examples above, and `internal/clisurface/compat_test.go` for the new commands.

## Questions

| | Question | a (recommended) | b |
|---|---|---|---|
| Q1 | Name of the commands | `usergroups applications assign`, as `usergroups roles assign` | `usergroups assignApplication`, as written in the issue in 2022. Version 3 has just moved away from such names |
| Q2 | How to replace the whole list? | a command `set`: one request, and its own name for modes and policies | leave it out: `unassign --application "*"`, then `assign`. The users have no access in between |
| Q3 | Applications of a single user (`c8y users applications`) | later, as step 2 with its own checks. The issue is only about groups | together with the groups |
| Q4 | Output of `assign` and `set` | the group, as `usergroups update`. Large as JSON, but it can be piped to the next `usergroups` command | the assigned applications, as `list`. Smaller, but the group is not in the output |
| Q5 | `usergroups update` and `upsert` without `applications` | keep the applications, as `inventoryroles update` keeps the permissions. In its own pull request, before the new commands. It differs from `v2.60.0`, which sends the same request as today, so it is recorded in [BREAKING_CHANGE_CANDIDATES.md](BREAKING_CHANGE_CANDIDATES.md) | leave them as they are, and warn in the help |
