# extension-runtime-context Specification

## Purpose
TBD - created by archiving change add-binary-extensions. Update Purpose after archive.
## Requirements
### Requirement: Session variables are passed to extension commands
For every extension command (script or binary, including passthrough mounts), the system SHALL add the session variables for the active session to the child process environment, using the same variable set that `c8y sessions set` exports (`C8Y_HOST`, `C8Y_TENANT`, `C8Y_USER`, `C8Y_TOKEN`, `C8Y_HEADER_AUTHORIZATION`, `C8Y_SESSION`, and the others), without the password.

#### Scenario: Session flag applies to script extensions
- **WHEN** the user runs `c8y --session prod.json foo list` and the script runs `c8y devices list`
- **THEN** the inner `c8y devices list` runs against the `prod.json` tenant

#### Scenario: Password not passed
- **WHEN** the active session uses basic authentication with a password stored in the session file
- **THEN** c8y does not add `C8Y_PASSWORD` to the child environment
- **AND** `C8Y_HEADER_AUTHORIZATION` is set
- **AND** a `C8Y_PASSWORD` value which the user already set in the environment is left unchanged

#### Scenario: No active session
- **WHEN** no session is active and the user runs a binary command
- **THEN** the binary still runs, and session variables that have no value are not set
- **AND** script commands keep their existing behavior of requiring an active session

### Requirement: Extension variables
The system SHALL set `C8Y_EXTENSION_NAME` (name without `c8y-`), `C8Y_EXTENSION_DIR` (extension folder), `C8Y_BIN` (absolute path of the running c8y executable), and `C8Y_EXTENSION_CONTEXT_VERSION` (`2`) for every extension command.

#### Scenario: Access to extension files
- **WHEN** an extension command reads `$C8Y_EXTENSION_DIR/templates/x.jsonnet`
- **THEN** it reads the file from the installed extension, for git, local, and binary installs

#### Scenario: Calling back into the same c8y
- **WHEN** an extension command runs `$C8Y_BIN devices list`
- **THEN** the same c8y executable that launched the extension is used, even if a different `c8y` is first in `PATH`

### Requirement: Global settings are passed
The system SHALL set `C8Y_SETTINGS_DEFAULTS_DRY=true` when dry run is active, `C8Y_SETTINGS_DEFAULTS_INSECURE=true` when TLS verification is turned off, and `C8Y_SETTINGS_MODE` and `C8Y_MODE` to the effective session mode for every extension command. c8y flags placed before the extension name (for example `c8y --session prod.json --dry foo list`) SHALL be applied by c8y and SHALL NOT be passed to the extension as arguments.

The system SHALL set `C8Y_EXTENSION_NULL_INPUT=true` when the null input mode (`--nullInput` or `-n`) is active, so the extension does not read stdin. c8y commands SHALL NOT read this variable, so pipes between c8y commands within an extension are not affected. Extension commands started by an extension SHALL inherit it.

#### Scenario: Null input propagates to nested extension commands
- **WHEN** the c8y MCP server runs `c8y -n foo start` without input, and the extension runs `c8y foo bootstrap`
- **THEN** `C8Y_EXTENSION_NULL_INPUT` is `true` for both extension commands, and a pipe such as `c8y identity get | c8y devices delete` within the extension still passes the input

#### Scenario: Dry run propagates
- **WHEN** the user runs `c8y --dry foo cleanup` and the extension calls `c8y devices delete`
- **THEN** the inner command runs in dry run mode

#### Scenario: Session mode propagates
- **WHEN** the user runs `c8y --sessionMode prod foo cleanup`
- **THEN** `C8Y_SETTINGS_MODE` is `prod` in the child environment

### Requirement: Workers are passed when set explicitly
The system SHALL set `C8Y_SETTINGS_DEFAULTS_WORKERS` to the number of workers, capped to `settings.defaults.maxWorkers`, and `C8Y_SETTINGS_DEFAULTS_MAXWORKERS` to the maximum workers, when the workers were set explicitly by the `--workers` flag, the `C8Y_SETTINGS_DEFAULTS_WORKERS` environment variable, or a settings file. The system SHALL NOT set either variable when only the built-in default applies, so the extension can use its own default.

#### Scenario: Workers flag propagates
- **WHEN** the user runs `c8y --workers 4 foo sync`
- **THEN** `C8Y_SETTINGS_DEFAULTS_WORKERS` is `4` in the child environment

#### Scenario: Built-in default is not passed
- **WHEN** the user runs `c8y foo sync` without setting the workers
- **THEN** `C8Y_SETTINGS_DEFAULTS_WORKERS` and `C8Y_SETTINGS_DEFAULTS_MAXWORKERS` are not set in the child environment

#### Scenario: Workers are capped
- **WHEN** the user runs `c8y --workers 100 foo sync` and `settings.defaults.maxWorkers` is `10`
- **THEN** `C8Y_SETTINGS_DEFAULTS_WORKERS` is `10` in the child environment

### Requirement: No forced login
The system SHALL NOT perform a login before running an extension command. It SHALL pass the credentials that are already available.

#### Scenario: Offline extension command
- **WHEN** the user runs an extension command that does not contact Cumulocity and no tenant is reachable
- **THEN** the command runs without a login attempt

