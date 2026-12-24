## Context

- `c8ystream.NameOrID` and `DeviceRef` turn the value of nearly every flag into an SDK reference. They mark everything that is not an id as a name, so that `id:1` or `query:x` can not select another object by accident (finding P3 of the production audit).
- The SDK resolves `id:`, `name:`, `ext:` and `query:` for managed objects. For agents, groups, device profiles and repository items `ext:` is missing. Applications, microservices and UI plugins have no external ids.
- The CLI sets `NameLookupFirstMatch`, so today a `query:` which matches many objects would silently take the first one.

## Decisions

**D1: Two kinds of flags.**

| Kind | Forms | Flags |
|---|---|---|
| Object | all four | devices, agents, groups, smart groups, device profiles, software, firmware, configuration, and `--id` of the inventory commands |
| Named | `id:`, `name:` | applications, microservices, UI plugins, user groups, remote access configurations |

A value with another prefix stays a name. So `ext:x` is still a name of an application.

`--id` of `inventory update`, `delete` and a few others takes only an id today, and still sends any other text as it is. The four forms are added, as such a value could never work before.

**D2: Exact prefixes.** Lower case, without a space in front of the ":". Only the first prefix counts: `name:ext:foo` is the name `ext:foo`, and `ext:c8y_Serial:a:b` is the external id `a:b`.

**D3: The prefix is never dropped.** A form without a value (`id:`, `name: `, `ext:c8y_Serial:`), `ext:` without a type and a second match of `query:` are errors, and no request that changes data is sent. A dropped filter would make a `deleteCollection` delete for every device.

**D4: The kind is checked.** `name:` and `query:` get the filter of the kind (`has(c8y_IsDevice)` for a device). For `ext:` the object is read after the identity, which is one request more. An object of another kind is an error which names its id. It is not a "not found" error: the get-or-create of the SDK would create a second object. An id is not checked, as today.

**D5: `query:` is always strict**, also in the first match mode of the SDK. The mode is for names, where scripts of v2.60.0 rely on it.

**D6: Commas.** The flags are lists, so `--device a,b` are two values. A value which starts with a prefix and holds a comma is one reference, on the command line and from piped input (`c8ystream.ReferenceFlag`). As a list, `inventory delete --id "query:name eq 'a,1'"` would also send a delete for the text after the comma. To give several references, repeat the flag.

**D7: Where a name is data.** `software versions install --software`, `firmware versions install --firmware` and the like write the name into the operation. These flags keep taking a plain name, and a prefix is part of it.

**D8: SDK.** `Devices.ResolveID` and two new schemes next to `devicename:` keep `ext:` and `query:` to devices (`deviceext:`, `devicequery:`). They are for programs. The CLI does not read them from the user.

## Risks

- A device named `ext:...` is no longer found by its plain name. This is unlikely, `name:` still finds it, and the upgrade guide says so.
- `ext:` needs `ROLE_IDENTITY_READ` or access to the device. A 403 is reported as it is.
