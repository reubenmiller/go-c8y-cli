[cmdletbinding()]
Param()

if (Get-Command "c8y" -ErrorAction SilentlyContinue) {
    c8y completion powershell | Out-String | Invoke-Expression
}

[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

# PSReadline settings
Set-PSReadLineOption -EditMode Windows
Set-PSReadlineKeyHandler -Key Tab -Function MenuComplete
# Set-PSReadLineKeyHandler -Key Tab -Function Complete
# Autocompletion for arrow keys
Set-PSReadlineKeyHandler -Key UpArrow -Function HistorySearchBackward
Set-PSReadlineKeyHandler -Key DownArrow -Function HistorySearchForward
Set-PSReadLineOption -HistorySearchCursorMovesToEnd

########################################################################
# c8y helpers
########################################################################

# Note: PSc8y provides a richer Set-Session/Clear-Session (which supports all of the "c8y sessions login" options),
# so only define the helpers when the commands are not already available (e.g. PSc8y is not installed)
if (-Not (Get-Command "Set-Session" -ErrorAction SilentlyContinue)) {
    Function global:set-session {
        <#
        .SYNOPSIS
        Switch Cumulocity session interactively

        .EXAMPLE
        Set-Session myhost

        Set session and only show session matching "myhost"
        #>
        Param()

        $c8yenv = c8y sessions login --noColor=false $args
        if ($LASTEXITCODE -ne 0) {
            Write-Warning "Set session failed"
            return
        }
        $c8yenv | Out-String | Invoke-Expression
    }
}

if (-Not (Get-Command "Clear-Session" -ErrorAction SilentlyContinue)) {
    Function global:clear-session {
        <#
        .SYNOPSIS
        Clear all cumulocity session variables

        .EXAMPLE
        Clear-Session

        Clear session variables
        #>
        [cmdletbinding()]
        Param()
        c8y sessions clear | Out-String | Invoke-Expression
    }
}
