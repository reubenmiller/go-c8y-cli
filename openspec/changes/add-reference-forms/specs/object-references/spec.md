## ADDED Requirements

### Requirement: Reference forms
A flag which takes an object SHALL accept an id, a name, and the forms `id:<id>`, `name:<name>`, `ext:<type>:<external id>` and `query:<inventory query>`, given on the command line, in piped input or in the body of a request. A flag which takes an application, microservice, UI plugin, user group or remote access configuration SHALL accept `id:` and `name:` only.

#### Scenario: External id
- **WHEN** `c8y alarms list --device ext:c8y_Serial:ABC` runs and the external id belongs to device 123
- **THEN** the alarms of device 123 are listed

#### Scenario: Name of digits
- **WHEN** `c8y devices get --id name:12345` runs
- **THEN** the device with the name `12345` is returned

#### Scenario: Name which looks like a form
- **WHEN** `c8y devices get --id name:ext:foo` runs
- **THEN** the device with the name `ext:foo` is returned

#### Scenario: Other prefix
- **WHEN** `c8y devices get --id line1:pump` runs
- **THEN** the device with the name `line1:pump` is returned, as in v2.60.0

#### Scenario: Piped
- **WHEN** the line `ext:c8y_Serial:ABC` is piped to `c8y devices get`
- **THEN** the device with this external id is returned

### Requirement: No request for a reference which can not be used
A command SHALL fail before it sends the request of the call when a form has no value, `ext:` has no type, the external id belongs to an object of another kind, nothing matches, or `query:` matches more than one object.

#### Scenario: A reference which holds a comma

- **WHEN** `c8y inventory delete --id "query:name eq 'a,1'"` runs
- **THEN** the value is one reference, and one object at most is deleted

#### Scenario: Empty form on a delete
- **WHEN** `c8y alarms deleteCollection --device id:` runs
- **THEN** no request is sent and the exit code is not 0

#### Scenario: Query with two matches
- **WHEN** `c8y devices delete --id "query:type eq 'x'"` runs and two devices match
- **THEN** the error lists the ids of two matches, and nothing is deleted

#### Scenario: External id of another kind
- **WHEN** `c8y devices delete --id ext:c8y_Serial:G1` runs and the external id belongs to a group
- **THEN** the error names the id of the group, and nothing is deleted

### Requirement: Ids and plain names are unchanged
A value of digits SHALL be used as an id without a lookup. A plain name SHALL be looked up with the same requests as before.

#### Scenario: Plain values
- **WHEN** a command runs with `--device 123` or `--device dev01`
- **THEN** it sends the same requests as before this change
