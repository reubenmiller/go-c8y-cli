# Proposal: manage the applications of a user group

Status: accepted on 2026-12-29 with answer (a) to Q1 to Q6. Steps 0, 1a, 1b and 1c are built, step 2 is open. The checks of the platform were made on a real tenant, see [What the platform does](#what-the-platform-does). They found a bug in `usergroups update` (Q5). The new commands and the fix were then run on a tenant too, on 2026-12-29 with one temporary group: `list`, `assign`, `set`, `unassign`, `usergroups list --application`, and that `update` and `upsert` keep the applications and the roles. Changes to several groups at once, and copying the applications of a group, were run against the fake server only.

Issue: [reubenmiller/go-c8y-cli#130](https://github.com/reubenmiller/go-c8y-cli/issues/130). It builds on [user-and-role-commands.md](user-and-role-commands.md).

## Short answer

- Add `c8y usergroups applications` with `list`, `assign` and `unassign`, next to `usergroups roles` and `usergroups users`.
- Add `set` for the second case of the issue: replace the whole list in one request.
- Add `--application` to `usergroups list`, to find the groups which have an application (Q6).
- The platform has no request for a single application of a group. Each change reads the group and sends the whole list, as `users inventoryroles` does.
- Fix `usergroups update` and `upsert` first: before, they removed all applications of the group, unless the list was given (Q5).
- The SDK has the requests already. Its fake server and its `Upsert` for groups need work.

A user group is called a global role in the web UI.

## The workflows

The first two are from the issue. The others were added and confirmed on 2026-12-29.

| | Workflow | Example | Today | New |
|---|---|---|---|---|
| 1 | Give a group one more application | A new application is deployed, and the global managers should see it | the first workaround below | `assign` |
| 2 | Give a group exactly these applications | A setup script which has the same result on each tenant | the second workaround of the issue, with `jq` | `set` |
| 3 | See the applications of a group | Check what the operators can open | `usergroups get`, with the complete documents in the answer | `list` |
| 4 | Take an application away from a group | The operators no longer need the cockpit | build the list without it, and send it back | `unassign` |
| 5 | Give an application to many groups | Roll out an application to all `ops-*` groups | a shell loop around workflow 1 | pipe the groups to `assign` |
| 6 | Give a group the applications of another one | A new group for supervisors, who need what the operators have | copy the list by hand | pipe `list` to `assign` |
| 7 | See which groups have an application | Before an application is removed or replaced | `usergroups list --filter`, with traps (see [Which groups have an application?](#which-groups-have-an-application)) | `usergroups list --application` |

## The problem

There is no command for a change. The issue shows two workarounds, which need a subshell, jsonnet, and for the second one `jq`:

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
| `GET` of the list of groups | each group has its `applications` too, with id, name and type, so one request can answer which groups have an application |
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
| `c8y usergroups list --application` (Q6) | the groups which have an application | read |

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
c8y usergroups list --includeAll --filter "name like ops-*" | c8y usergroups applications assign --application cockpit
c8y applications list --includeAll --type HOSTED --filter "name like ops-*" | c8y usergroups applications assign --group operators --application -

# copy the applications of a group
c8y usergroups applications list --group operators | c8y usergroups applications assign --group supervisors --application -

# which groups have an application?
c8y usergroups list --application helloworld

# take it away from all of them
c8y usergroups list --application helloworld | c8y usergroups applications unassign --application helloworld
```

`--includeAll` is needed with `--filter`: the filter only sees the groups of the pages which were read. On the tenant which was checked, `usergroups list --filter "name like Cockpit*"` returned nothing without it, and the group with it.

### Rules

The rules of `usergroups roles` apply: `--group` reads the pipe, `-` works for every flag, each flag takes several values, and `--tenant` is optional. These are added:

1. **Only the name, the ids and the types are sent**: `{"name": "operators", "applications": [{"id": "4", "type": "HOSTED"}]}`. The complete documents are not sent back.
2. **Every given application is read before the first change**, also when it is given by its id. This gives the type, and an unknown one is found before the platform has removed the others.
3. **`assign` sends one request for each group**, with all new applications. If the group has them all, nothing is sent and the message is `Unchanged`. With `--application -` it is one request for each piped application.
4. **`unassign` looks in the group, not in the tenant.** A name, with or without `*`, is compared with the applications which the group has. This matters because names are not unique. On the tenant which was checked, `applications get --id devicemanagement` returns the tenant's own copy, while the groups have the one of the platform. A lookup in the tenant would not find the assigned one.
5. **Each removal is confirmed on its own**, as for roles. If nothing matches, or an application is not assigned, the exit code is 4.
6. **`assign` and `set` look a name up as `applications get` does**: the first application with the name in the order of the platform. If the tenant and the platform both have one with the name, use the id. The confirmation shows it too, as in `devicemanagement (5)`.
7. **`set` does not accept `--application -`.** Each piped line would replace the one before, and only the last application would be left. It also refuses an empty list; that is `unassign --application "*"`. The confirmation shows what is added and what is removed.
8. **The read before a change never comes from the cache**, and changes of the same group run one after the other, also with `--workers`. Two people who change the same group at the same moment can still overwrite each other, as the platform has no version check here.

### Which groups have an application?

The nearest command today is `c8y usergroups list --includeAll --filter "applications like *helloworld*"`. It has traps:

- Without `--includeAll` it misses groups without a message. On the tenant which was checked, it returned one of the two groups with the cockpit.
- It searches the text of everything which the answer has about the applications, so an application which only mentions the name can match too.
- The exact form, `--filter "applications.*.name like cockpit"`, returns nothing, also when groups have the application. The filter does not look into lists.

`usergroups list --application` works like this:

1. **All groups are read**, whatever the page size is, and the client picks the matching ones. The platform has no such filter in the parts of its API description which were read. `--currentPage`, `--totalPages`, `--withTotalElements` and `--withTotalPages` are refused together with `--application`, as the platform would count all groups.
2. **The value is an id, a name or a name with `*`**, and is compared with the applications which the groups have (see rule 4). If two applications have the same name, the groups of both are returned; an id is exact.
3. **Several values** return the groups which have at least one of them, each group once. With `--application -`, each piped application is a lookup of its own, so a group can be returned more than once.
4. **No match is an empty list with exit code 0**, if the application exists. If no group matches a name or an id, it is looked up in the tenant, and an unknown one is an error with exit code 4. Otherwise a typing error would look like "no group uses it", and the application might be removed for that reason.
5. **It returns groups**, so the output can be piped to the next `usergroups` command.

It only answers for groups. A user can also have applications of their own (Q3); `c8y applications list --name helloworld --user <user>` checks one user.

### Output

- `list` returns the applications, so the views and `--select` of `applications list` work. All of them come in one response, so the paging flags change nothing.
- `assign` and `set` return the group, as `usergroups update` does. As JSON this is large, so the examples in the help use `--select id,name`.
- `unassign` has no output, as the other `unassign` commands.

### Command policies of the MCP server

`--allow usergroups` would now also let an agent change the access to applications. The upgrade page already lists the patterns which prevent this for roles; `--deny "usergroups applications"` is added there. `list` and `usergroups list --application` count as a read, the others as a write, without a change in `policy.go`.

## Not part of this proposal

- **`--application` on `usergroups create`, `update` or `upsert`.** `--role` on `usergroups upsert` was declined on 2026-12-28, so this is not proposed either.
- **PowerShell cmdlets.** The other commands which are new in version 3, such as `inventoryroles` and the `upsert` commands, have none.

## Work

| Step | Content | Result |
|---|---|---|
| 0 | Fix `usergroups update` and `upsert` (Q5): if `applications` is not given, read the group without the cache and send its list back. `upsert` is changed in the SDK, which reads the group already | a new description no longer removes the access |
| 1a | Fake server of the SDK: answer as in the table above | the offline tests see what a tenant sends. Today it stores and returns what was sent, and keeps the list when it is missing, so no test could find the bug |
| 1b | The commands, tests, completion of `--application`, help, `docs/examples/users.md`, upgrade page | closes #130 |
| 1c | `usergroups list --application` (Q6), with tests and help. It does not need the other steps, only the fake server for its tests | workflow 7 |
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
| Q6 | Where is the lookup of the groups of an application? | a flag, `usergroups list --application`, as `applications list --user`. It returns groups, so it can be piped | a new command, `applications usergroups list --application`. Easier to find from the application, but a new sub command for one read |
