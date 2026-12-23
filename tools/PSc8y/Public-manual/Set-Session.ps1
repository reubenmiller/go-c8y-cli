Function Set-Session {
    <#
.SYNOPSIS
Set/activate a Cumulocity Session.

.DESCRIPTION
Log in to a Cumulocity session and set the session environment variables in the current PowerShell session.

The command is a wrapper around "c8y sessions login", so all of its options are supported, either through the
named parameters of this cmdlet or by passing the c8y flags directly, e.g. "--from-extension bitwarden".

By default (when no other session provider is configured) the user will be prompted to select from
Cumulocity sessions found in their home folder under .cumulocity.

The session filter, "customer dev", will be split in to two search terms, "customer" and "dev", and only results which
contain these two search terms will be includes in the results. The search is applied to the following fields of the session:

* index
* filename (basename only)
* host
* tenant
* username

.NOTES
On MacOS, you need to hold "shift"+Arrow keys to navigate the list of sessions. Otherwise the VIM style "j" (down) and "k" (up) keys can be also used for navigation

.LINK
c8y sessions login

.EXAMPLE
Set-Session

Prompt for a list of Cumulocity sessions to select from

.EXAMPLE
Set-Session customer

Set a session interactively but only include sessions where the details contain "customer" in any of the fields

.EXAMPLE
Set-Session customer dev

Set a session interactively but only includes session where the details includes "customer" and "dev" in any of the fields

.EXAMPLE
Set-Session -FromExtension bitwarden

Set a session using the session provider "bitwarden" of an installed extension

.EXAMPLE
Set-Session --from-extension bitwarden --select "bitwarden://3f0b9d4e-1c2a-4f5b-9e8d-7a6b5c4d3e2f"

Set a session from the session provider "bitwarden" without selecting it interactively. Any "c8y sessions login" flag can be passed as is

.EXAMPLE
Set-Session -LoginType DEVICE

Set a session and login using the OAuth2 device flow

.OUTPUTS
None
#>
    [cmdletbinding()]
    Param(
        # Session filter terms and/or additional "c8y sessions login" arguments, e.g. --from-file .env
        [Parameter(
            Position = 0,
            ValueFromRemainingArguments = $true
        )]
        [Alias("Arguments")]
        [string[]] $SessionFilter,

        # Session provider of an installed extension, i.e. <provider> or <extension>/<provider>
        [string] $FromExtension,

        # Login type preference, e.g. OAUTH2_INTERNAL, DEVICE, BROWSER, BASIC or CERTIFICATE
        [string] $LoginType,

        # Session mode which controls which commands are allowed, e.g. dev, qual or prod
        [string] $Mode,

        # Two Factor Authentication code
        [string] $TfaCode,

        # Clear existing token (if present)
        [switch] $Clear
    )

    DynamicParam {
        Get-ClientCommonParameters -Type Get
    }

    Begin {
        # Parameters which do not map 1:1 to a c8y flag name are added manually
        $c8yargs = New-ClientArgument -Parameters $PSBoundParameters -Command "sessions login" -Exclude "SessionFilter", "FromExtension"
    }

    Process {
        if (-Not [string]::IsNullOrWhiteSpace($FromExtension)) {
            $null = $c8yargs.AddRange(@("--from-extension", $FromExtension))
        }

        # Filters and extra flags are passed as is. c8y passes positional arguments
        # on to the session provider (e.g. as the filter of "c8y sessions set")
        if ($SessionFilter -and $SessionFilter.Count -gt 0) {
            $null = $c8yargs.AddRange(@($SessionFilter))
        }

        $null = $c8yargs.AddRange(@("--shell", "powershell"))

        $envvars = c8y sessions login $c8yargs

        if ($LASTEXITCODE -ne 0) {
            return
        }

        $envvars | Out-String | Invoke-Expression
    }
}
