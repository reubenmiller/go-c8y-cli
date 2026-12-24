## Why

A flag such as `--device` takes an id or a name. Devices are often known by an external id (serial number, IMEI), which needs a separate `identity get` today. A device whose name is all digits can not be looked up at all, because the value is read as an id. The go-c8y v2 SDK already resolves other references, but the CLI does not pass them on.

The maintainer approved the four forms below on 2026-12-24.

## What Changes

A value can start with one of four prefixes, on the command line, in piped input and in a request body:

| Value | Finds |
|---|---|
| `ext:<type>:<external id>` | the object with this external id |
| `name:<name>` | the object with this name, also when it is all digits |
| `id:<id>` | the object with this id |
| `query:<inventory query>` | the one object which matches |

- **Breaking (small):** a name which starts with `ext:`, `name:`, `id:` or `query:` is now read as a reference. `name:ext:foo` finds the object named `ext:foo`. All other values, also other names with a ":", work as before.
- `query:` fails when more than one object matches. A plain name still takes the first match (candidate 26).
- `ext:` and `query:` of a device flag only find a device. The same holds for agents, groups, software and so on.

Not included: a new prefix for tenants, users and certificates, and a change for ambiguous names.

## Capabilities

### New Capabilities
- `object-references`: the forms of a value which refers to an object of the platform.

## Impact

- go-c8y v2: `ext:` for agents, groups, device profiles and repository items, device-only references, strict `query:`.
- go-c8y-cli: `pkg/c8ystream`, `pkg/cmdparser`, `pkg/repodetails`, the commands of the inventory, and the docs.
