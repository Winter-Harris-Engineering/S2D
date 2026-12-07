# Set up an S2D installation in the current folder. Run it piped from the
# release, as the README shows:
#   irm https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/setup-s2d.ps1 | iex
# To skip the prompt, pass the hostname without saving the script:
#   & ([scriptblock]::Create((irm https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/setup-s2d.ps1))) s2d.example.com
# Piped, it runs in the caller's session, so its work happens in a child scope:
# the session's variables and preferences stay as they were, and a failure
# throws an error instead of closing the window.
& {
    [CmdletBinding()]
    param([string]$Hostname = '')

    $ErrorActionPreference = 'Stop'
    $folder = (Get-Location).ProviderPath
    # Windows PowerShell's file APIs expect a regular DOS or UNC path.
    if ($folder.StartsWith('\\?\UNC\')) {
        $folder = '\\' + $folder.Substring(8)
    } elseif ($folder.StartsWith('\\?\')) {
        $folder = $folder.Substring(4)
    }
    $compose = Join-Path $folder 'compose.yaml'
    $envFile = Join-Path $folder '.env'
    $updateScript = Join-Path $folder 'update-s2d.ps1'
    if ((Test-Path -LiteralPath $compose) -or (Test-Path -LiteralPath $envFile) -or (Test-Path -LiteralPath $updateScript)) {
        throw 'Use a fresh installation folder. compose.yaml, .env, or update-s2d.ps1 already exists.'
    }

    $server = $Hostname
    if (-not $server) {
        $server = Read-Host 'S2D server hostname (for example s2d.example.com)'
    }
    $server = $server -replace '/$', '' -creplace '^https://', ''
    $label = '[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?'
    if ($server -notmatch "^($label\.)*$label(:[0-9]{1,5})?$") {
        throw 'Enter a hostname or HTTPS origin, such as https://s2d.example.com.'
    }
    if ($server -match ':(\d+)$' -and ([int]$Matches[1] -lt 1 -or [int]$Matches[1] -gt 65535)) {
        throw 'Enter an HTTPS port between 1 and 65535.'
    }

    $publicUrl = "https://$server"
    $url = $env:S2D_COMPOSE_URL
    if (-not $url) {
        $url = 'https://github.com/Winter-Harris-Engineering/S2D/releases/latest/download/compose.yaml'
    }
    $scratch = Join-Path $folder ('.s2d-setup-' + [guid]::NewGuid())
    [IO.Directory]::CreateDirectory($scratch) | Out-Null
    $download = Join-Path $scratch 'compose.yaml'
    $settings = Join-Path $scratch '.env'
    $updateDownload = Join-Path $scratch 'update-s2d.ps1'
    try {
        $content = (Invoke-WebRequest -UseBasicParsing -Uri $url).RawContentStream.ToArray()
        # The update script is published beside the Compose file in the same release.
        $updateContent = (Invoke-WebRequest -UseBasicParsing -Uri ($url.Substring(0, $url.LastIndexOf('/')) + '/update-s2d.ps1')).RawContentStream.ToArray()
        if ($content.Length -eq 0 -or $updateContent.Length -eq 0) {
            throw 'A downloaded release file is empty.'
        }
        [IO.File]::WriteAllBytes($download, $content)
        [IO.File]::WriteAllBytes($updateDownload, $updateContent)
        [IO.File]::WriteAllText($settings, "S2D_PUBLIC_URL=$publicUrl`n")
        [IO.File]::Move($download, $compose)
        try {
            [IO.File]::Move($settings, $envFile)
        } catch {
            [IO.File]::Delete($compose)
            throw
        }
        try {
            [IO.File]::Move($updateDownload, $updateScript)
        } catch {
            [IO.File]::Delete($compose)
            [IO.File]::Delete($envFile)
            throw
        }
    } finally {
        [IO.File]::Delete($download)
        [IO.File]::Delete($settings)
        [IO.File]::Delete($updateDownload)
        [IO.Directory]::Delete($scratch)
    }
    Write-Output 'Ready. Run docker compose up -d.'
} @args
