param(
    [string]$Version = $env:GOVEX_VERSION,
    [string]$InstallDir = $env:GOVEX_INSTALL_DIR,
    [string]$ReleaseBaseUrl = $env:GOVEX_RELEASE_BASE_URL,
    [switch]$NoPathUpdate
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

if (-not $NoPathUpdate -and $env:GOVEX_NO_PATH_UPDATE -eq "1") {
    $NoPathUpdate = $true
}

$repo = "newoxanamerym/GoVex"
if ([string]::IsNullOrWhiteSpace($ReleaseBaseUrl)) {
    $ReleaseBaseUrl = "https://github.com/$repo/releases"
}
$ReleaseBaseUrl = $ReleaseBaseUrl.TrimEnd('/')

if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    $InstallDir = Join-Path $env:LOCALAPPDATA "govex\bin"
}

$asset = "govex-windows-amd64.exe"
if ([string]::IsNullOrWhiteSpace($Version) -or $Version -eq "latest") {
    $downloadBase = "$ReleaseBaseUrl/latest/download"
} else {
    $tag = if ($Version.StartsWith("v")) { $Version } else { "v$Version" }
    $downloadBase = "$ReleaseBaseUrl/download/$tag"
}

$tmpDir = Join-Path ([IO.Path]::GetTempPath()) ("govex-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

try {
    $binPath = Join-Path $tmpDir $asset
    $checksumsPath = Join-Path $tmpDir "checksums.txt"

    Write-Host "Downloading $asset..."
    Invoke-WebRequest -Uri "$downloadBase/$asset" -OutFile $binPath -UseBasicParsing
    Invoke-WebRequest -Uri "$downloadBase/checksums.txt" -OutFile $checksumsPath -UseBasicParsing

    $expected = $null
    foreach ($line in Get-Content -Path $checksumsPath) {
        $trimmed = $line.Trim()
        if ($trimmed -match '^([0-9a-fA-F]{64})\s+\*?(.+)$') {
            if ($Matches[2].Trim() -eq $asset) {
                $expected = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $expected) {
        throw "Checksum entry for $asset not found in checksums.txt"
    }

    $sha256 = [System.Security.Cryptography.SHA256]::Create()
    try {
        $stream = [System.IO.File]::OpenRead($binPath)
        try {
            $actual = ([System.BitConverter]::ToString($sha256.ComputeHash($stream)) -replace '-', '').ToLowerInvariant()
        } finally {
            $stream.Dispose()
        }
    } finally {
        $sha256.Dispose()
    }
    if ($actual -ne $expected) {
        throw "Checksum mismatch for $asset (expected $expected, got $actual)"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $destPath = Join-Path $InstallDir "govex.exe"
    Move-Item -Path $binPath -Destination $destPath -Force

    Write-Host "Installed govex to $destPath"

    if (-not $NoPathUpdate) {
        $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        $entries = @()
        if (-not [string]::IsNullOrWhiteSpace($userPath)) {
            $entries = $userPath -split ';' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
        }
        $normalizedTarget = $InstallDir.TrimEnd('\')
        $inPath = $false
        foreach ($entry in $entries) {
            if ($entry.TrimEnd('\') -ieq $normalizedTarget) {
                $inPath = $true
                break
            }
        }
        if (-not $inPath) {
            $newUserPath = if ([string]::IsNullOrWhiteSpace($userPath)) {
                $InstallDir
            } else {
                "$($userPath.TrimEnd(';'));$InstallDir"
            }
            [Environment]::SetEnvironmentVariable("Path", $newUserPath, "User")
            Write-Host "Added $InstallDir to your User PATH. Restart your terminal for changes to take effect."
        }

        $sessionEntries = ($env:Path -split ';') | Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
        $inSession = $false
        foreach ($entry in $sessionEntries) {
            if ($entry.TrimEnd('\') -ieq $normalizedTarget) {
                $inSession = $true
                break
            }
        }
        if (-not $inSession) {
            $env:Path = "$InstallDir;$env:Path"
        }
    }

    & $destPath -v
} finally {
    if (Test-Path $tmpDir) {
        Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
