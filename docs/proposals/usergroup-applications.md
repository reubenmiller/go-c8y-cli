# Proposal: manage the applications of a user group

Status: draft of 2026-12-29, not decided. Q1 to Q4 are open, and the [checks on a real tenant](#checks-before-building) come before the code.

Issue: [reubenmiller/go-c8y-cli#130](https://github.com/reubenmiller/go-c8y-cli/issues/130). It builds on [user-and-role-commands.md](user-and-role-commands.md).

## Short answer

- Add `c8y usergroups applications` with `list`, `assign` and `unassign`, next to `usergroups roles` and `usergroups users`.
- Add `set` for the second case of the issue: replace the whole list in one request.
- The platform has no request for a single application of a group. Each change reads the group and sends the whole list, as `users inventoryroles` does.
- Nothing existing changes. The SDK has the requests already; only its fake server needs work.

A user group is called a global role in the web UI.

## The problem

There is no command for it. The issue shows two workarounds, which need a subshell, jsonnet, and for the second one `jq`:

```bash
# add an application
c8y usergroups get --id 276 \
| c8y api --method PUT --template "input.value + {applications+:[$( c8y applications get --id helloworld --select id,type)]}"
```

The shorter way with the existing commands has traps:

- **`usergroups update --template "{applications: [{id: '4'}]}"` fails without `--name`**: the fake server answers 422, "A Groupname has to be provided".
- **It is meant to replace the list**, so giving one application removes the others.
- **`usergroups upsert` with `applications` sends an update every time.** The platform answers with complete application documents, and they never equal the given `{id: '4'}`. This follows from the comparison in the SDK and the response of a real tenant.

## What the platform does

| | Result | Source |
|---|---|---|
| Where the applications are | in the property `applications` of the group. A group without any does not have the property | real tenant, read only |
| What an item is | the complete application, with its manifest. One group with two applications was more than 100,000 characters | real tenant, read only |
| Requests for one application of a group | none found in the parts of the API description which were read | [OpenAPI](https://cumulocity.com/api/core/) |
| Is `applications` writable? | the API description says read-only, but the workarounds in the issue write it | OpenAPI, issue |
| Does `PUT` replace the list? | not documented. The second workaround relies on it | issue |
| Needed permission | `ROLE_USER_MANAGEMENT_ADMIN` | OpenAPI |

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

1. **Only the name and the ids are sent**: `{"name": "operators", "applications": [{"id": "4"}, {"id": "10"}]}`. The complete documents are not sent back.
2. **`assign` sends one request for each group**, with all new applications. If the group has them all, nothing is sent and the message is `Unchanged`.
3. **`unassign` looks in the group, not in the tenant.** A name, with or without `*`, is compared with the applications which the group has. This matters because names are not unique. On the tenant which was checked, `applications get --id devicemanagement` returns the tenant's own copy, while the groups have the one of the platform. A lookup in the tenant would not find the assigned one.
4. **Each removal is confirmed on its own**, as for roles. If nothing matches, or an application is not assigned, the exit code is 4.
5. **`assign` and `set` look a name up as `applications get` does**: own applications first, and one result. The confirmation shows the id too, as in `devicemanagement (5)`. All names are looked up before the first change.
6. **`set` does not accept `--application -`.** Each piped line would replace the one before, and only the last application would be left. It also refuses an empty list; that is `unassign --application "*"`. The confirmation shows what is added and what is removed.
7. **The read before a change never comes from the cache**, and changes of the same group run one after the other, also with `--workers`. Two people who change the same group at the same moment can still overwrite each other, as the platform has no version check here.

### Output

- `list` returns the applications, so the views and `--select` of `applications list` work. All of them come in one response, so the paging flags change nothing.
- `assign` and `set` return the group, as `usergroups update` does. As JSON this is large, so the examples in the help use `--select id,name`.
- `unassign` has no output, as the other `unassign` commands.

### Command policies of the MCP server

`--allow usergroups` would now also let an agent change the access to applications. The upgrade page already lists the patterns which prevent this for roles; `--deny "usergroups applications"` is added there. `list` counts as a read, the others as a write, without a change in `policy.go`.

## Not part of this proposal

- **`--application` on `usergroups create`, `update` or `upsert`.** `--role` on `usergroups upsert` was declined on 2026-12-28, so this is not proposed either.
- **PowerShell cmdlets.** The other commands which are new in version 3, such as `inventoryroles` and the `upsert` commands, have none.

## Checks before building

They change data, so they were not run for this proposal. They need one temporary user group on a test tenant.

| | Check | If the answer is no |
|---|---|---|
| C1 | Does `PUT` with the name and `[{id}]` replace the list? | if it adds, `unassign` and `set` need another way |
| C2 | Does it keep the description, roles, users and other properties of the group? | send them too, as `inventoryroles update` does |
| C3 | Does `applications: []` remove all? | try `null`. Otherwise the last application cannot be removed |
| C4 | Does `PUT` **without** `applications` keep the list? | `usergroups update --name` removes the access today. That is a bug of its own |
| C5 | Is an unknown application an error, with nothing changed? | check the ids first |
| C6 | Are microservices accepted, and applications which the tenant is not subscribed to? | say so in the help |

## Work

| Step | Content | Result |
|---|---|---|
| 0 | C1 to C6 on a test tenant, results added to this document | the rules above are confirmed or corrected |
| 1a | Fake server of the SDK: store the ids of a group's applications and answer with the complete documents, leave the property out when there are none, answer as the platform for an unknown one | the offline tests see what a tenant sends. Today it returns what was sent |
| 1b | The commands, tests, completion of `--application`, help, `docs/examples/users.md`, upgrade page | closes #130 |
| 2 | The same for single users (Q3) | |

- The lock for each group, the read without the cache and the state of a dry run exist in `InventoryRoleAssigner` (`pkg/c8ystream/inventoryroles.go`). They can be shared instead of copied.
- `Resolver.Applications` reads a `string` flag for `tenants applications`. The new `--application` is a list flag (`ReferenceFlag`), so it needs a variant.
- Tests: `pkg/c8ystream` for the requests, with a test server which answers as in C1 to C6, `tests/offline/userroles` for the examples above, and `internal/clisurface/compat_test.go` for the new commands.

## Questions

| | Question | a (recommended) | b |
|---|---|---|---|
| Q1 | Name of the commands | `usergroups applications assign`, as `usergroups roles assign` | `usergroups assignApplication`, as written in the issue in 2022. Version 3 has just moved away from such names |
| Q2 | How to replace the whole list? | a command `set`: one request, no moment without access, and its own name for modes and policies | leave it out: `unassign --application "*"`, then `assign`. The users have no access in between |
| Q3 | Applications of a single user (`c8y users applications`) | later, as step 2 with its own checks. The issue is only about groups | together with the groups |
| Q4 | Output of `assign` and `set` | the group, as `usergroups update`. Large as JSON, but it can be piped to the next `usergroups` command | the assigned applications, as `list`. Smaller, but the group is not in the output |
