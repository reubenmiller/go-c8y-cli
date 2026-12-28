---
title: Reference By Name
---

import CodeExample from '@site/src/components/CodeExample';

### Accessing devices by name

A flag which takes a device also accepts the name of the device (the `.name` property) instead of its id.

If more than one device has the same name, then only the first result will be matched.

The following gets the alarms of a device by its name:

<CodeExample>

```bash
c8y alarms list --device myDevice
```

</CodeExample>

:::info
The `--id` flag of the `c8y inventory` commands which take a parent, such as `c8y inventory children create`, reads a plain text as an id, because a name is often not unique. Use `name:<name>` to look the name up.
:::

### Use an external id, a query or an exact form

You can say what a value is by starting it with a prefix. This works with version 3 only.

| Form | Meaning | Example |
|---|---|---|
| `ext:<type>:<external id>` | The object with this external id | `ext:c8y_Serial:ABC123` |
| `name:<name>` | The object with this name, also when the name is a number | `name:12345` |
| `id:<id>` | The object with this id | `id:12345` |
| `query:<query>` | The only object which matches this inventory query | `query:c8y_Hardware.serialNumber eq 'ABC123'` |

A value without a prefix works as before: a number is an id, and anything else is a name.

<CodeExample>

```bash
c8y alarms list --device ext:c8y_Serial:ABC123
c8y operations create --device ext:c8y_Serial:ABC123 --template "{c8y_Restart: {}}"
c8y devices get --id "query:c8y_Hardware.serialNumber eq 'ABC123'"
```

</CodeExample>

You can also pipe these values, or use them in the body of a request:

<CodeExample>

```bash
echo "ext:c8y_Serial:ABC123" | c8y events list
```

</CodeExample>

The rules are:

- All forms work for devices, agents, groups, smart groups, device profiles, software, firmware and configuration, and for the `--id` flag of the `c8y inventory` commands. Applications, microservices, UI plugins, user groups and remote access configurations have no external id, so they accept `name:` and `id:` only.
- The object must be of the right kind. For example, `--device` with the external id of a group is an error.
- `query:` must match exactly one object. If it matches none or more than one, the command stops with an error. A plain name still uses the first match.
- The type of an external id ends at the first colon. The external id itself can contain colons, for example `ext:c8y_Serial:00:1A:2B`.
- Instead of the colon you can use one of the characters `|`, `#`, `~`, `^`, `!` or `;`. The character after the prefix is the delimiter. You only need this for an external id whose type contains a colon: `"ext|my:type|ABC123"`. Put the value in quotes, as these characters have a meaning in a shell. In bash and zsh use single quotes with `!`.
- Characters which are common in names are not a delimiter, so `ext-gateway-01` and `name_1` are plain names.
- A prefix is in lower case, and only the first one counts. If a name itself starts with `ext:`, write `name:ext:my name`.
- A value with a prefix is a single value, also when it contains a comma. To give several values, repeat the flag: `--id ext:c8y_Serial:A --id ext:c8y_Serial:B`.
- `--software` and `--firmware` of the `install` commands take a plain name or an id, because the device receives the name.

### Get application by name

You can also give the name of an application:

<CodeExample>

```bash
c8y applications get --id cockpit
```

</CodeExample>
