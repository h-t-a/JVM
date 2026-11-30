# Verified bootstrap installer for jvm on Windows (PowerShell 5.1 / 7+).
# Enforces HTTPS TLS 1.2+, verifies SHA-256 against SHA256SUMS, installs to %USERPROFILE%\.jvm\bin\jvm.exe,
# and automatically runs `jvm init powershell --apply` (which configures PowerShell, jvm.cmd, and User HKCU env safely).
[CmdletBinding()]
param(
    [string]$Version = $(if ($env:JVM_VERSION) { $env:JVM_VERSION } else { "latest" }),
    [string]$Repo = $(if ($env:JVM_REPO) { $env:JVM_REPO } else { "h-t-a/JVM" })
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$JvmHome = if ($env:JVM_HOME) { $env:JVM_HOME } else { Join-Path $env:USERPROFILE ".jvm" }
$ReleaseBase = if ($env:JVM_RELEASE_MIRROR) { $env:JVM_RELEASE_MIRROR.TrimEnd("/") } else { "https://github.com/$Repo/releases" }

if (-not $ReleaseBase.StartsWith("https://")) {
    throw "JVM_RELEASE_MIRROR must use https:// (got: $ReleaseBase)"
}

$Arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    "ARM64" { "arm64" }
    "AMD64" { "amd64" }
    default { throw "Unsupported Windows architecture: $env:PROCESSOR_ARCHITECTURE" }
}

if ($Version -eq "latest") {
    $apiUrl = "https://api.github.com/repos/$Repo/releases/latest"
    $release = Invoke-RestMethod -Uri $apiUrl -Headers @{ "User-Agent" = "jvm-installer/0.1" }
    $Version = $release.tag_name
    if (-not $Version) {
        throw "Failed to resolve latest jvm release tag from $apiUrl"
    }
}

$verNum = $Version.TrimStart("v")
$archive = "jvm_${verNum}_windows_${Arch}.zip"
$downloadBase = "$ReleaseBase/download/$Version"
$archiveUrl = "$downloadBase/$archive"
$sumsUrl = "$downloadBase/SHA256SUMS"

$tmpDir = Join-Path ([IO.Path]::GetTempPath()) ("jvm-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

try {
    $archivePath = Join-Path $tmpDir $archive
    $sumsPath = Join-Path $tmpDir "SHA256SUMS"

    Write-Host "Downloading jvm $Version (windows/$Arch)..."
    Invoke-WebRequest -Uri $archiveUrl -OutFile $archivePath -UseBasicParsing
    Invoke-WebRequest -Uri $sumsUrl -OutFile $sumsPath -UseBasicParsing

    $expectedSha = $null
    foreach ($line in Get-Content -Path $sumsPath) {
        $parts = $line.Trim() -split "\s+"
        if ($parts.Length -ge 2 -and ($parts[1] -eq $archive -or $parts[1] -eq "*$archive")) {
            $expectedSha = $parts[0].ToLowerInvariant()
            break
        }
    }
    if (-not $expectedSha) {
        throw "Could not find SHA-256 entry for $archive in SHA256SUMS"
    }

    $actualSha = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualSha -ne $expectedSha) {
        throw "SHA-256 mismatch for $archive (expected $expectedSha, got $actualSha)"
    }
    Write-Host "SHA-256 verified ($actualSha)"

    $unpackDir = Join-Path $tmpDir "unpacked"
    Expand-Archive -Path $archivePath -DestinationPath $unpackDir -Force

    $srcExe = Join-Path $unpackDir "jvm.exe"
    if (-not (Test-Path $srcExe)) {
        throw "Archive did not contain jvm.exe"
    }

    $binDir = Join-Path $JvmHome "bin"
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    $dstExe = Join-Path $binDir "jvm.exe"
    Copy-Item -Path $srcExe -Destination $dstExe -Force

    Write-Host "Installed jvm to $dstExe"
    & $dstExe init powershell --apply
    if ($LASTEXITCODE -ne 0) {
        throw "jvm init powershell --apply failed with exit code $LASTEXITCODE"
    }

    Write-Host ""
    Write-Host "Done! Open a new PowerShell or CMD terminal and run:"
    Write-Host "  jvm ls"
    Write-Host "  jvm ls-remote"
    Write-Host "  jvm install 21"
} finally {
    if (Test-Path $tmpDir) {
        Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
