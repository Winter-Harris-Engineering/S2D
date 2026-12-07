param(
  [string]$Version = '',
  [string]$InstallDir = '',
  [string]$ReleaseApi = ''
)

$ErrorActionPreference = 'Stop'
if (-not $ReleaseApi) {
  $ReleaseApi = if ($env:S2D_RELEASE_API) { $env:S2D_RELEASE_API } else { 'https://api.github.com/repos/Winter-Harris-Engineering/S2D/releases' }
}
if (-not $InstallDir) {
  $InstallDir = if ($env:S2D_INSTALL_DIR) { $env:S2D_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 's2d\bin' }
}

function Test-ReleaseUrl([string]$Value) {
  $uri = [Uri]$Value
  if (-not $uri.IsAbsoluteUri -or $uri.UserInfo -or $uri.Query -or $uri.Fragment -or -not $uri.AbsolutePath.EndsWith('/releases')) {
    throw 'Release API must be an HTTPS /releases URL without credentials or query.'
  }
  if ($uri.Scheme -ne 'https' -and -not ($uri.Scheme -eq 'http' -and ($uri.Host -eq 'localhost' -or $uri.IsLoopback))) {
    throw 'Release API must use HTTPS (HTTP is allowed only for loopback tests).'
  }
  return $uri
}

$origin = Test-ReleaseUrl $ReleaseApi
if ($Version -and $Version -notmatch '^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') {
  throw 'Version must be X.Y.Z.'
}
$arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
switch ($arch.ToUpperInvariant()) {
  'AMD64' { $asset = 's2d-windows-amd64.exe' }
  'ARM64' { $asset = 's2d-windows-arm64.exe' }
  default { throw "No s2d CLI release exists for Windows/$arch." }
}

$endpoint = $ReleaseApi.TrimEnd('/') + '/latest'
if ($Version) { $endpoint = $ReleaseApi.TrimEnd('/') + '/tags/v' + $Version.TrimStart('v') }
$release = Invoke-RestMethod -Uri $endpoint -Method Get -MaximumRedirection 0 -TimeoutSec 30
$tag = [string]$release.tag_name
if ($release.draft -or $release.prerelease -or $tag -notmatch '^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') {
  throw 'Release is not a stable s2d version.'
}
$targetVersion = $tag.TrimStart('v')
if ($Version -and $Version.TrimStart('v') -ne $targetVersion) { throw 'Release tag does not match requested version.' }

function Get-ReleaseAsset([string]$Name) {
  $matches = @($release.assets | Where-Object { $_.name -eq $Name })
  if ($matches.Count -ne 1) { throw "Release must contain exactly one $Name." }
  $uri = [Uri]([string]$matches[0].browser_download_url)
  $repo = $origin.AbsolutePath -replace '^/repos/', '' -replace '/releases$', ''
  $githubAsset = $origin.Host -eq 'api.github.com' -and $origin.Scheme -eq 'https' -and $origin.AbsolutePath -eq "/repos/$repo/releases" -and ($repo -split '/').Count -eq 2 -and $uri.Scheme -eq 'https' -and $uri.Host -eq 'github.com' -and $uri.AbsolutePath -eq "/$repo/releases/download/$tag/$Name"
  $sameOrigin = $origin.Host -ne 'api.github.com' -and $uri.Scheme -eq $origin.Scheme -and $uri.Authority -eq $origin.Authority -and $uri.AbsolutePath
  if (-not $uri.IsAbsoluteUri -or -not ($githubAsset -or $sameOrigin) -or $uri.UserInfo -or $uri.Query -or $uri.Fragment) {
    throw "Unsafe release asset URL for $Name."
  }
  return $uri.AbsoluteUri
}

$sumsUrl = Get-ReleaseAsset 'SHA256SUMS'
$binaryUrl = Get-ReleaseAsset $asset
New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
$temp = Join-Path $InstallDir ('.s2d-install-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
  $sumsPath = Join-Path $temp 'SHA256SUMS'
  $binaryPath = Join-Path $temp $asset
  Invoke-WebRequest -Uri $sumsUrl -OutFile $sumsPath -UseBasicParsing -MaximumRedirection 3 -TimeoutSec 30 | Out-Null
  if ((Get-Item -LiteralPath $sumsPath).Length -gt 65536) { throw 'Checksum file exceeds size limit.' }
  $checksumLines = @(Get-Content -LiteralPath $sumsPath | Where-Object { $_ -match ('^[0-9a-fA-F]{64}\s+\*?' + [regex]::Escape($asset) + '$') })
  if ($checksumLines.Count -ne 1) { throw "Missing or duplicate checksum for $asset." }
  $expected = ($checksumLines[0] -split '\s+')[0].ToLowerInvariant()
  Invoke-WebRequest -Uri $binaryUrl -OutFile $binaryPath -UseBasicParsing -MaximumRedirection 3 -TimeoutSec 120 | Out-Null
  $length = (Get-Item -LiteralPath $binaryPath).Length
  if ($length -eq 0 -or $length -gt 134217728) { throw 'CLI asset is empty or exceeds size limit.' }
  $actual = (Get-FileHash -LiteralPath $binaryPath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($actual -ne $expected) { throw 'CLI asset SHA256 mismatch.' }
  $identity = (& $binaryPath version --json | ConvertFrom-Json)
  if ($LASTEXITCODE -ne 0 -or $identity.version -ne $targetVersion) { throw 'CLI asset reports the wrong version.' }

  $target = Join-Path $InstallDir 's2d.exe'
  $backup = Join-Path $InstallDir 's2d.exe.previous'
  if (Test-Path -LiteralPath $target) {
    if (Test-Path -LiteralPath $backup) { Remove-Item -LiteralPath $backup -Force }
    Move-Item -LiteralPath $target -Destination $backup
  }
  try { Move-Item -LiteralPath $binaryPath -Destination $target }
  catch {
    if (Test-Path -LiteralPath $backup) { Move-Item -LiteralPath $backup -Destination $target }
    throw
  }
  Write-Host "Installed s2d v$targetVersion at $target"
  $fullInstallDir = [IO.Path]::GetFullPath($InstallDir)
  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (($userPath -split ';') -notcontains $fullInstallDir) {
    $newUserPath = if ([string]::IsNullOrWhiteSpace($userPath)) { $fullInstallDir } else { $userPath.TrimEnd(';') + ';' + $fullInstallDir }
    [Environment]::SetEnvironmentVariable('Path', $newUserPath, 'User')
    Write-Host 'Added the s2d install directory to your user PATH. Open a new terminal to use s2d.'
  }
  if (($env:PATH -split ';') -notcontains $fullInstallDir) { $env:PATH += ';' + $fullInstallDir }
} finally {
  Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
}
