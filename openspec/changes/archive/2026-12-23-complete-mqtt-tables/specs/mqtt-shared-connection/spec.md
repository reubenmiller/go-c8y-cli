## ADDED Requirements

### Requirement: The end of a background connection is reported
When a background connection ends on its own, the next command which connects the client ID, and `disconnect`, SHALL print once when and why it ended.

#### Scenario: The platform closed the connection
- **WHEN** the platform closes a background connection and `publish` runs for the same client ID
- **THEN** standard error says when and why the background connection ended

### Requirement: The table of connections shows the tenant
The table of `connections` SHALL have the client ID, tenant and user as its first columns.

#### Scenario: Two tenants
- **WHEN** two tenants have a connection with the same client ID
- **THEN** the table shows the tenant of each one
