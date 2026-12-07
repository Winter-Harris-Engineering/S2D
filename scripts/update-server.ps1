# Update an S2D installation to the newest release from the release repository
# selected under Administration -> Updates. Run it in the installation folder.
param(
    [string]$Version = '',
    [string]$ComposeFile = ''
)
$ErrorActionPreference = 'Stop'
# Release files are UTF-8, so read the server's output as UTF-8.
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
$utf8 = New-Object System.Text.UTF8Encoding $false
$pattern = '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'

function Get-RunningVersion {
    $lines = & docker compose exec -T s2d s2d-server version
    if ($LASTEXITCODE -ne 0) {
        return ''
    }
    foreach ($line in $lines) {
        try {
            $version = [string]($line | ConvertFrom-Json).version
            if ($version -match $pattern) {
                return $version
            }
        } catch {
        }
    }
    return ''
}

$folder = (Get-Location).ProviderPath
# Windows PowerShell's file APIs expect a regular DOS or UNC path.
if ($folder.StartsWith('\\?\UNC\')) {
    $folder = '\\' + $folder.Substring(8)
} elseif ($folder.StartsWith('\\?\')) {
    $folder = $folder.Substring(4)
}
$compose = Join-Path $folder 'compose.yaml'
$scratch = Join-Path $folder ('.s2d-update-' + [guid]::NewGuid())
try {
    $Version = $Version -replace '^v', ''
    if ($Version -and $Version -notmatch $pattern) {
        throw 'Enter a version such as 0.2.0.'
    }
    if (-not (Test-Path -LiteralPath $compose) -or -not (Test-Path -LiteralPath (Join-Path $folder '.env'))) {
        throw 'Run update-s2d.ps1 in the S2D installation folder, beside compose.yaml and .env.'
    }
    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
        throw 'Docker is required.'
    }
    $current = Get-RunningVersion
    if (-not $current) {
        throw 'S2D is not running. Start it with docker compose up -d, then run the update again.'
    }

    [IO.Directory]::CreateDirectory($scratch) | Out-Null
    $newCompose = Join-Path $scratch 'compose.yaml'
    $newScript = Join-Path $scratch 'update-s2d.ps1'
    $target = ''
    if ($ComposeFile) {
        if (-not (Test-Path -LiteralPath $ComposeFile -PathType Leaf)) {
            throw "$ComposeFile was not found."
        }
        Copy-Item -LiteralPath $ComposeFile -Destination $newCompose
    } else {
        # The running server reads the release repository and access token saved
        # on the Updates page, so the token never leaves it.
        $arguments = @('release-version')
        if ($Version) {
            $arguments += $Version
        }
        $target = [string](& docker compose exec -T s2d s2d-server @arguments | Select-Object -Last 1)
        if ($LASTEXITCODE -ne 0 -or $target.Trim() -notmatch $pattern) {
            throw 'Could not find the release; the message above explains why.'
        }
        $target = $target.Trim()
        $content = & docker compose exec -T s2d s2d-server release-asset compose.yaml $target
        if ($LASTEXITCODE -ne 0) {
            throw 'Could not download the release Compose file.'
        }
        [IO.File]::WriteAllText($newCompose, (($content -join "`n") + "`n"), $utf8)
        # A newer release can also improve this script; keep it for after the update.
        $ErrorActionPreference = 'Continue'
        $content = & docker compose exec -T s2d s2d-server release-asset update-s2d.ps1 $target 2>$null
        $scriptAvailable = $LASTEXITCODE -eq 0 -and $content
        $ErrorActionPreference = 'Stop'
        if ($scriptAvailable) {
            [IO.File]::WriteAllText($newScript, (($content -join "`n") + "`n"), $utf8)
        }
    }

    $images = @(& docker compose --project-directory $folder -f $newCompose config --images)
    if ($LASTEXITCODE -ne 0 -or $images.Count -ne 1) {
        throw 'The release Compose file is not valid for this installation; compose.yaml was not changed.'
    }
    $release = $images[0].Substring($images[0].LastIndexOf(':') + 1)
    if ($release -notmatch $pattern) {
        throw "The release Compose file pins $($images[0]), not a release version."
    }
    if ($target -and $release -ne $target) {
        throw "The S2D $target release Compose file installs $release."
    }
    if ($release -eq $current) {
        Write-Output "S2D $current is already running."
        return
    }
    if (([version]$release -lt [version]$current) -and $Version -ne $release) {
        throw "This would replace S2D $current with older $release. Add -Version $release to confirm."
    }

    $backup = "/data/s2d-before-$release-$((Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ')).db"
    $output = & docker compose exec -T s2d s2d-server backup $backup
    if ($LASTEXITCODE -ne 0) {
        $output | ForEach-Object { [Console]::Error.WriteLine($_) }
        throw 'The database backup failed, so S2D was not updated.'
    }
    Write-Output "Backed up the database to $backup in the s2d-data volume."

    Copy-Item -LiteralPath $compose -Destination (Join-Path $folder 'compose.yaml.previous') -Force
    Move-Item -LiteralPath $newCompose -Destination $compose -Force
    Write-Output "Updating S2D $current to $release."
    & docker compose up -d --remove-orphans --wait --wait-timeout 300
    if ($LASTEXITCODE -ne 0) {
        throw "S2D $release did not become ready. The earlier Compose file is saved as compose.yaml.previous, and the database backup is $backup. See `"Recover from a failed update`" in the hosting guide."
    }
    $now = Get-RunningVersion
    if ($now -ne $release) {
        throw "S2D reports version $now after the update; expected $release."
    }
    if (Test-Path -LiteralPath $newScript) {
        Move-Item -LiteralPath $newScript -Destination (Join-Path $folder 'update-s2d.ps1') -Force
    }
    Write-Output "S2D $release is running."
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
} finally {
    if (Test-Path -LiteralPath $scratch) {
        Remove-Item -LiteralPath $scratch -Recurse -Force
    }
}
