# Proposal: create or update with one command

Status: accepted on 2026-12-25. The answers to all questions are the recommended ones (column a).

## Goal

A script can say what should exist, and run again without an error and without a second object. Today that needs `get`, a check of the exit code, and then `create` or `update`.

Everything is new. No existing command changes.

## The commands

```bash
c8y devices upsert --id ext:c8y_Serial:ABC123 --name "Pump 01" --type c8y_Pump
c8y inventory upsert --name "Berlin 01" --type myapp_Site
c8y agents upsert --name agent01
c8y devicegroups upsert --name "Building A"
c8y smartgroups upsert --name "Pumps" --query "type eq 'c8y_Pump'"
c8y software upsert --name python3-requests --softwareType apt
c8y firmware upsert --name iot-linux --description "Linux image"
c8y configuration upsert --name "agent config" --configurationType agentConfig --file agent.toml
c8y alarms upsert --device ext:c8y_Serial:ABC123 --type myapp_Leak --severity MAJOR --text "Leak"
```

| The object | Request | Message in a terminal |
|---|---|---|
| does not exist | create | `✓ Created 10029 (Pump 01)` |
| exists with other values | update with the given values | `✓ Updated 10029 (Pump 01)` |
| already has the given values | none | `✓ Unchanged 10029 (Pump 01)` |

The output is the object in all three cases, so the next command of a pipeline always gets it. The exit code is 0. A script which needs to know what happened reads the method of the request: `--outputTemplate "{method: request.method}"` gives `POST`, `PUT` or `GET`.

### Get or create

With `--createOnly` a missing object is created, and an existing one is returned as it is. Other values on the command line are then ignored, and no update is sent.

```bash
c8y devices upsert --id ext:c8y_Serial:ABC123 --name "Pump 01" --type c8y_Pump --createOnly
```

`--dry` sends the lookup, and shows the create or the update which would follow.

### Many devices from a csv file

```bash
c8y util repeatcsv devices.csv \
| c8y devices upsert --id "ext:c8y_Serial:-.serial" --template "{name: input.value.name, type: input.value.type}"
```

`-.serial` is the column of the file. It works today as the whole value of a flag, and new in this proposal as the last part of `ext:<type>:` and `name:`.

## How the object is found

| `--id` | Missing object | Note |
|---|---|---|
| `ext:<type>:<external id>` | created with the external id, in one request | The safest key. The platform accepts an external id once, so two scripts at the same time do not create two objects. |
| `name:<name>`, or a plain name for devices | created with the name | Names are not unique. Two scripts at the same time can create two. |
| not given | as `name:`, with the name of `--name`, `--template` or the piped object | |
| an id, `query:<query>` | error | The new object would not have this id, or not match the query. Each run would create one more. |

Nothing is sent when:

- a name or a query matches more than one object. This is stricter than the other commands, which use the first match of a name.
- the name has a `*`, which is a wildcard in a lookup.
- the key is a name, and the body has another name. The next run would not find the object again. Use the external id or the id to rename an object.
- the external id belongs to another kind of object, for example a group for `devices upsert`.
- the key is empty, for example from an unset variable or an empty column.

The `id` of a piped object is not used as the key. The object can come from another tenant, where the same id is another object.

## How it is updated

The update is the one of `c8y devices update`: only the given properties are sent, a given fragment replaces the whole fragment, and `null` removes it. No update is sent when it would change nothing, so `lastUpdated` does not change either.

`c8y_IsDevice` is only sent with the create. An update would reset its content.

Alarms are different. The platform finds the alarm itself, by its device and type (`POST /alarm/alarms/upsert`). It ignores cleared alarms, and always writes.

The session has to allow both create and update. `--createOnly` needs create only.

## SDK

```go
result := client.Devices.Upsert(ctx, managedobjects.ByExternalID("c8y_Serial", "ABC123"), devices.UpsertOptions{
	Name: "Pump 01",
	Type: "c8y_Pump",
})
// result.Status is op.StatusCreated, op.StatusUpdated or op.StatusSkipped
```

`ManagedObjects.Upsert` and `Devices.Upsert` are new, and hold all the rules above. Their options are not the `CreateOptions` which the other `Upsert` methods take, because `KeepExisting` and `CreateFragments` (values which are only sent with a create) have no meaning for a create.

The `Upsert` of software, firmware and configuration follows the same rules, so a fragment is compared as a whole there too. Their options are `UpsertOptions`. Versions and patches are not changed.

### Software, firmware and configuration

- A name is used together with `--softwareType` or `--configurationType` when it is given, as the same name with another type is another item.
- `type` and `c8y_Global` are only sent with a create. A new item gets the type of its kind: a name or an external id with another `type` is an error, as the item would not be found again.
- A new item needs a name, also with an external id.
- With `--file` an existing configuration is always updated, as the file is uploaded again. Nothing is uploaded with `--createOnly` for a configuration which exists, or when the upsert fails.

### Versions, patches and services

```bash
c8y software versions upsert --software python3-requests --version 1.0.0 --url https://example.com/a.deb
c8y firmware versions upsert --firmware iot-linux --version 1.0.0 --file iot-linux-1.0.0.mender
c8y firmware patches upsert --firmware iot-linux --version 1.0.1 --dependencyVersion 1.0.0 --url https://example.com/p
c8y devices services upsert --device 12345 --name ntp --serviceType systemd --status up
```

| Command | The object is found by |
|---|---|
| `software versions upsert`, `firmware versions upsert` | the package and the version |
| `firmware patches upsert` | the firmware and the version |
| `devices services upsert` | the device, the name and, when given, the service type |

- They follow the rules above: one match, or nothing is sent. They have `--createOnly`.
- A version with a quote or a `*` is refused, as it could not be found again.
- With `--file` an existing version or patch is always updated, as the file is uploaded again. `--url` wins over `--file`.
- A new file or url replaces the old one, and the binary which was uploaded for the old url is deleted.
- A patch only gets the given dependency and url. A new patch needs `--dependencyVersion`.

### Users, groups, options, rules, applications, profiles and remote access

```bash
c8y users upsert --userName jdoe --email jdoe@example.com --sendPasswordResetEmail
c8y usergroups upsert --name operators --description "Operators of the plant"
c8y tenantoptions upsert --category myapp --key mode --value on
c8y retentionrules upsert --dataType ALARM --maximumAge 180
c8y applications upsert --name myapp --type HOSTED --key myapp-key --contextPath myapp
c8y deviceprofiles upsert --name "python3-requests" --deviceType c8y_Linux
c8y remoteaccess configurations upsert-webssh --device 12345 --username admin --password "$PASSWORD"
```

| Command | The object is found by |
|---|---|
| `users upsert` | the user name (`--userName`), in `--tenant` |
| `usergroups upsert` | the name, in `--tenant` |
| `tenantoptions upsert` | the category and the key |
| `retentionrules upsert` | the data type, fragment type, type and source, a missing one is `*` |
| `applications upsert` | the name and, when given, the type, among the applications of the current tenant |
| `deviceprofiles upsert` | `--id`, else the name, as `devicegroups upsert` |
| `remoteaccess configurations upsert-passthrough`, `-webssh`, `-vnc`, `-telnet` | the device, the name and the protocol |

- They follow the rules above: one match, or nothing is sent. An empty key, also one of an unset variable, is an error. So is a key in `--data` which says something else than the flag or the piped value.
- The defaults of the create commands (a maximum age of 365 days, a hostname, a port, a credentials type) are only used for a new object.
- `--password`, `--sendPasswordResetEmail` and `--shouldResetPassword` are only used for a new user. A warning says so when the user exists.
- Values which the platform does not return are sent each time: `resourcesPassword` of an application, an encrypted tenant option (`credentials.*`), and the password and private key of a remote access configuration.
- A remote access configuration with a password or private key can only be changed together with it. A given password or private key sets the matching credentials type.

### Identities, certificates, subscriptions and tenants

```bash
c8y identity upsert --device 12345 --type c8y_Serial --name ABC123
c8y devicemanagement certificate-authority upsert
c8y devicemanagement certificates upsert --file device-ca.pem
c8y notification2 subscriptions upsert --name myapp --context mo --device 12345 --apiFilter alarms
c8y tenants upsert --domain mycompany.cumulocity.com --contactName "Jane Doe"
```

| Command | The object is found by | An existing one with other values |
|---|---|---|
| `identity upsert` | the type and value of the external id | of the same device: unchanged. Of another device: an error, it is not moved. No `--createOnly` |
| `devicemanagement certificate-authority upsert` | the tenant has at most one | update of the given status and autoRegistrationEnabled |
| `devicemanagement certificates upsert` | the fingerprint of the certificate | update of the given name, status and autoRegistrationEnabled |
| `notification2 subscriptions upsert` | the name, context and device | an error, unless `--replace` is given |
| `tenants upsert` | the domain | update of what was given |

- A new certificate authority has auto registration enabled, and a new certificate is `ENABLED` and named after its Common Name. An existing one is never set back to these defaults.
- A subscription cannot be updated. `--replace` deletes and creates it, and needs a session which allows to delete. The new one has another id, a connected consumer gets nothing more and is not told, and waiting messages are lost.
- `--adminName`, `--adminPass`, `--sendPasswordResetEmail` and `--allowCreateTenants` are only used for a new tenant. A warning says so when the tenant exists.

### Roles

```bash
c8y userroles upsert --group operators --role ROLE_ALARM_READ
c8y userroles upsert --user jdoe,asmith --role ROLE_ALARM_READ,ROLE_EVENT_READ
```

- The platform defines the roles, so there is no create command which this one could be the upsert of. It is the upsert of the assignment: a user or a user group gets the role unless it has it. It exists because users look for `upsert` in each command group.
- It reads the roles of the user or the group first, and sends nothing when the role is one of them. A `*` in the user, group or role is an error.
- It does not create a missing user group. The error names the group, and is reported once for all roles, with exit code 4.
- `userroles addRoleToUser` and `addRoleToGroup` can also be repeated: the platform accepts a role which is assigned already.

`userreferences addUserToGroup`, `microservices enable` and `tenants applications enable` need no upsert: a user who is in the group, and an application which the tenant has, are a success.

## Try it without a tenant

The SDK has a small fake platform. In a checkout of this branch:

```bash
go build -o .bin/c8y-upsert ./cmd/c8y
go build -o .bin/c8y-fakeserver github.com/reubenmiller/go-c8y/v2/cmd/c8y-fakeserver
.bin/c8y-fakeserver -tenant t1
```

It prints its address as `C8Y_HOST=...`. Set that in a second terminal, with `C8Y_TENANT=t1`, `C8Y_USER=admin` and `C8Y_PASSWORD=admin-pass`.

## Decisions

| | Question | a (chosen) | b |
|---|---|---|---|
| Q1 | A new command, or a flag of `create`? | `upsert` | `create --ifExists update` |
| Q2 | May `--id` be left out? | yes, the name is the key | no, `--id` is required |
| Q3 | An id or a query which matches nothing | error | create anyway |
| Q4 | Create only when missing | the flag `--createOnly` | a separate command `getOrCreate` |
| Q5 | A given fragment | replaces the whole fragment, as `update` | is merged into it |
| Q6 | What comes next? | agents, device groups, smart groups, then software, firmware and configuration | only the three commands |
