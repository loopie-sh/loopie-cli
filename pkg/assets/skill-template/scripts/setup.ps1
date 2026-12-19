# Loopie Agent Skill — Runtime Installer
# Dual-channel installer: GitHub Native (Default, Zero-Node) & NPM (Expert)

param(
    [string]$Channel = "github"
)

$ErrorActionPreference = "Stop"

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$SkillDir = Split-Path -Parent $ScriptDir
$ManifestPath = Join-Path $SkillDir "manifest.json"

$Manifest = $null
if (Test-Path $ManifestPath -PathType Leaf) {
    try {
        $Manifest = Get-Content $ManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
    } catch {}
}

$OwnerRepo = "loopie-sh/loopie-cli"
if ($Manifest -and $Manifest.cli.github_repo) {
    $OwnerRepo = [string]$Manifest.cli.github_repo
}
$PkgName = if ($Manifest -and $Manifest.cli.npm_package) { [string]$Manifest.cli.npm_package } else { "@loopie-sh/cli" }

# Channel 1: NPM Expert Mode
if ($Channel -eq "npm") {
    try {
        & npm.cmd install -g $PkgName | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "npm install -g $PkgName exited with code $LASTEXITCODE"
        }
    } catch {
        @{ ok = $false; error = @{ code = "INSTALL_FAILED"; message = "npm install -g $PkgName failed: $($_.Exception.Message)" } } | ConvertTo-Json -Compress
        exit 1
    }

    $cmd = Get-Command "loopie.cmd" -ErrorAction SilentlyContinue
    $Binary = if ($cmd) { $cmd.Source } else { Join-Path $env:APPDATA "npm\loopie.cmd" }

    if (Test-Path $Binary -PathType Leaf) {
        $verOut = & $Binary --version
        $ver = ""
        if ($verOut -match 'v?(\d+\.\d+\.\d+)') { $ver = $Matches[1] }
        @{
            ok = $true
            installed = $true
            channel = "npm"
            binary_path = $Binary
            version = $ver
            message = "Loopie CLI (NPM expert channel) installed successfully"
        } | ConvertTo-Json -Compress
        exit 0
    } else {
        @{ ok = $false; error = @{ code = "BINARY_NOT_FOUND"; message = "NPM installation finished but binary not found in PATH" } } | ConvertTo-Json -Compress
        exit 1
    }
}

# Channel 2: GitHub Native Single-Binary Mode (Default & Preferred)
$InstallDir = Join-Path $env:LOCALAPPDATA "Loopie\bin"
$BinaryPath = Join-Path $InstallDir "loopie.exe"

try {
    if (-not (Test-Path $InstallDir)) {
        New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    }

    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

    # 1. Bootstrap via official SHA-256 verified init.ps1 (never fall back to unverified raw binary downloads)
    $initUrl = "https://raw.githubusercontent.com/$OwnerRepo/main/init.ps1"
    $tmpInit = Join-Path ([IO.Path]::GetTempPath()) ("loopie-init-" + [Guid]::NewGuid().ToString("N") + ".ps1")
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $initUrl -OutFile $tmpInit -TimeoutSec 15
        & pwsh.exe -NoProfile -ExecutionPolicy Bypass -File $tmpInit | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "init.ps1 exited with code $LASTEXITCODE"
        }
    } finally {
        Remove-Item -Force $tmpInit -ErrorAction SilentlyContinue
    }
} catch {
    # 2. If init.ps1 fetch or execution fails, fall back only to the trusted npm package channel (never overwrite with unverified binaries)
    $hasNpm = Get-Command "npm.cmd" -ErrorAction SilentlyContinue
    if ($hasNpm) {
        try {
            & npm.cmd install -g $PkgName | Out-Null
            if ($LASTEXITCODE -ne 0) {
                throw "npm install exited with code $LASTEXITCODE"
            }
            $cmd = Get-Command "loopie.cmd" -ErrorAction SilentlyContinue
            $npmBin = if ($cmd) { $cmd.Source } else { Join-Path $env:APPDATA "npm\loopie.cmd" }
            if (Test-Path $npmBin -PathType Leaf) {
                $verOut = & $npmBin --version
                $ver = if ($verOut -match 'v?(\d+\.\d+\.\d+)') { $Matches[1] } else { "unknown" }
                @{
                    ok = $true
                    installed = $true
                    channel = "npm-fallback"
                    binary_path = $npmBin
                    version = $ver
                    message = "Loopie CLI installed via fallback NPM channel"
                } | ConvertTo-Json -Compress
                exit 0
            }
        } catch {}
    }
    @{
        ok = $false
        error = @{
            code = "NATIVE_DOWNLOAD_FAILED"
            message = "Failed to install verified native binary via init.ps1 ($($_.Exception.Message)). You can install via NPM: npm install -g $PkgName"
        }
    } | ConvertTo-Json -Compress
    exit 1
}

# Register install directory in current session PATH and user PATH
if ($env:PATH -notlike "*$InstallDir*") {
    $env:PATH = "$InstallDir;" + $env:PATH
}
try {
    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if ($UserPath -notlike "*$InstallDir*") {
        [Environment]::SetEnvironmentVariable("Path", "$InstallDir;$UserPath", "User")
    }
} catch {}

if (Test-Path $BinaryPath -PathType Leaf) {
    $verOut = & $BinaryPath --version
    $ver = ""
    if ($verOut -match 'v?(\d+\.\d+\.\d+)') { $ver = $Matches[1] }
    @{
        ok = $true
        installed = $true
        channel = "github-native"
        binary_path = $BinaryPath
        version = $ver
        message = "Loopie CLI native binary installed successfully (Zero-Node)"
    } | ConvertTo-Json -Compress
    exit 0
} else {
    @{ ok = $false; error = @{ code = "BINARY_NOT_FOUND"; message = "GitHub native installation completed but binary not found at $BinaryPath" } } | ConvertTo-Json -Compress
    exit 1
}
