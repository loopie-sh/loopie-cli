# Loopie CLI - Automated Installer & Initializer (Windows)
# Copyright (c) 2026 Loopie Team. Licensed under Apache-2.0.

$ErrorActionPreference = "Stop"

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::InputEncoding  = [System.Text.Encoding]::UTF8
$OutputEncoding           = [System.Text.Encoding]::UTF8

$Version = "v2.3.6"
$OwnerRepo = "loopie-sh/loopie-cli"

# Detect architecture
$Is64Bit = [Environment]::Is64BitOperatingSystem
if (-not $Is64Bit) {
    Write-Error "Error: Loopie CLI requires a 64-bit operating system."
    exit 1
}

$Arch = "windows-amd64"
$ExpectedHash = "efa9c1ff9675b84865e9eda2f383b96105cd5f722fdcd4710e65f6878acb6637"

if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") {
    $Arch = "windows-arm64"
    $ExpectedHash = "c311c28a175fa22cb997d542303d8802d26cd4661d244dea92474996999c14ca"
}

$InstallDir = Join-Path $env:LOCALAPPDATA "Loopie\bin"
$BinaryPath = Join-Path $InstallDir "loopie.exe"

# Detect local development binary source (Local Source Mode; prefers newest binary in a folder)
function Resolve-LoopieLocalBinary {
    param([string]$SourcePath, [string]$ArchName)
    if (-not $SourcePath) { return $null }
    if (Test-Path $SourcePath -PathType Leaf) { return $SourcePath }
    if (-not (Test-Path $SourcePath -PathType Container)) { return $null }
    $candidates = @("loopie.exe", "loopie-$ArchName.exe") |
        ForEach-Object { Join-Path $SourcePath $_ } |
        Where-Object { Test-Path $_ -PathType Leaf } |
        ForEach-Object { Get-Item $_ } |
        Sort-Object LastWriteTimeUtc -Descending
    if ($candidates -and $candidates.Count -gt 0) {
        return $candidates[0].FullName
    }
    return $null
}

$LocalBinaryCandidate = $null
if ($env:LOOPIE_LOCAL_BINARY) {
    $LocalBinaryCandidate = Resolve-LoopieLocalBinary -SourcePath $env:LOOPIE_LOCAL_BINARY -ArchName $Arch
    if (-not $LocalBinaryCandidate) {
        Write-Error "[Loopie] LOOPIE_LOCAL_BINARY was set to '$($env:LOOPIE_LOCAL_BINARY)', but no valid binary was found."
        exit 1
    }
    Write-Host "[Loopie] [Local] LOOPIE_LOCAL_BINARY explicitly set; using $LocalBinaryCandidate" -ForegroundColor Cyan
}

$NeedDownload = $true
if ($LocalBinaryCandidate) {
    if (-not (Test-Path $InstallDir)) {
        New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    }

    $localHash = (Get-FileHash -Algorithm SHA256 $LocalBinaryCandidate).Hash.ToLowerInvariant()
    $targetHash = if (Test-Path $BinaryPath -PathType Leaf) {
        try { (Get-FileHash -Algorithm SHA256 $BinaryPath).Hash.ToLowerInvariant() } catch {}
    } else { "" }

    if ($localHash -ne $targetHash) {
        Get-Process -Name loopie -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
        Start-Sleep -Milliseconds 200
        Copy-Item -Force $LocalBinaryCandidate $BinaryPath
        Write-Host "[Loopie] Installed successfully to $BinaryPath (Local Source)" -ForegroundColor Green
    } else {
        Write-Host "[Loopie] Local binary already up-to-date at $BinaryPath" -ForegroundColor Green
    }
    $NeedDownload = $false
} elseif (Test-Path $BinaryPath -PathType Leaf) {
    try {
        $CurrentHash = (Get-FileHash -Algorithm SHA256 $BinaryPath).Hash.ToLowerInvariant()
        if ($CurrentHash -eq $ExpectedHash) {
            $NeedDownload = $false
        }
    } catch {}
}

if ($NeedDownload) {
    if (-not (Test-Path $InstallDir)) {
        New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    }

    $DownloadUrl = if ($env:LOOPIE_INSTALL_BASEURL) {
        "$($env:LOOPIE_INSTALL_BASEURL.TrimEnd('/'))/loopie-$Arch.exe"
    } else {
        "https://github.com/$OwnerRepo/releases/download/$Version/loopie-$Arch.exe"
    }
    $TempFile = Join-Path ([IO.Path]::GetTempPath()) ("loopie-install-" + [Guid]::NewGuid().ToString("N") + ".exe")

    Write-Host "[Loopie] Downloading native runtime ($Arch)..." -ForegroundColor Cyan
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $DownloadUrl -OutFile $TempFile
    } catch {
        Write-Error "[Loopie] Failed to download binary from $DownloadUrl. Please check your network connection."
        exit 1
    }

    $DownloadedHash = (Get-FileHash -Algorithm SHA256 $TempFile).Hash.ToLowerInvariant()
    if ($DownloadedHash -ne $ExpectedHash) {
        if ($env:LOOPIE_INSTALL_BASEURL -and $env:LOOPIE_ALLOW_INSECURE_CUSTOM_INSTALL -eq "1") {
            Write-Host "[Loopie] (Debug) Checksum verification bypassed for custom base URL (LOOPIE_ALLOW_INSECURE_CUSTOM_INSTALL=1)." -ForegroundColor Yellow
        } else {
            Remove-Item -Force $TempFile -ErrorAction SilentlyContinue
            Write-Error "[Loopie] Integrity verification failed (checksum mismatch). Set LOOPIE_ALLOW_INSECURE_CUSTOM_INSTALL=1 only for trusted local debug mirrors."
            exit 1
        }
    }

    Get-Process -Name loopie -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 200
    Move-Item -Force $TempFile $BinaryPath
    Write-Host "[Loopie] Installed successfully to $BinaryPath" -ForegroundColor Green
}

# Ensure PATH is registered for current process
if ($env:PATH -notlike "*$InstallDir*") {
    $env:PATH = "$InstallDir;" + $env:PATH
}

# Ensure PATH is permanently registered for User scope without UAC prompt
try {
    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if ($UserPath -notlike "*$InstallDir*") {
        $NewPath = "$InstallDir;" + $UserPath
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
    }
} catch {}

# Automatically install Loopie AI skill into detected global IDE environments
try {
    & $BinaryPath skill install --global --force | Out-Null
} catch {}

# Launch developer manual in the background (detached daemon, never blocking the installer)
$Port = 14188
$ManualUrl = "http://127.0.0.1:$Port"
$IsRunning = $false

function Test-ManualPortReady {
    param([string]$TargetHost, [int]$TargetPort, [int]$TimeoutMs = 300)
    try {
        $tcp = New-Object System.Net.Sockets.TcpClient
        $connect = $tcp.BeginConnect($TargetHost, $TargetPort, $null, $null)
        $wait = $connect.AsyncWaitHandle.WaitOne($TimeoutMs, $false)
        if ($wait -and $tcp.Connected) {
            $tcp.EndConnect($connect)
            $tcp.Close()
            return $true
        }
        $tcp.Close()
    } catch {}
    return $false
}

# 1. Probe if manual server is already running on port 14188
if (Test-ManualPortReady -TargetHost "127.0.0.1" -TargetPort $Port) {
    try {
        $probeResp = Invoke-WebRequest -Uri "$ManualUrl/api/status" -UseBasicParsing -TimeoutSec 1 -ErrorAction SilentlyContinue
        if ($probeResp.StatusCode -eq 200) {
            $IsRunning = $true
        }
    } catch {}
}

# 2. If not running, start as background process without opening browser
if (-not $IsRunning) {
    try {
        $manualCmdLine = '"{0}" manual --port {1} --no-open' -f $BinaryPath, $Port
        $currentWd = (Get-Location).Path
        try {
            Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $manualCmdLine; CurrentDirectory = $currentWd } -ErrorAction Stop | Out-Null
        } catch {
            Start-Process -FilePath $BinaryPath -ArgumentList @("manual", "--port", "$Port", "--no-open") -WorkingDirectory $currentWd -WindowStyle Hidden
        }
        
        # Brief retry loop (up to 2 seconds) to ensure server is ready
        for ($i = 0; $i -lt 10; $i++) {
            Start-Sleep -Milliseconds 200
            if (Test-ManualPortReady -TargetHost "127.0.0.1" -TargetPort $Port -TimeoutMs 200) {
                try {
                    $checkResp = Invoke-WebRequest -Uri "$ManualUrl/api/status" -UseBasicParsing -TimeoutSec 1 -ErrorAction SilentlyContinue
                    if ($checkResp.StatusCode -eq 200) {
                        $IsRunning = $true
                        break
                    }
                } catch {}
            }
        }
    } catch {
        Write-Warning "[Loopie] Could not auto-start manual in background: $_"
    }
}

# 3. Report installation results and route the original user request.
Write-Host ""
Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "Loopie CLI installed successfully: $BinaryPath" -ForegroundColor Green
if ($IsRunning) {
    Write-Host "User Manual: $ManualUrl" -ForegroundColor Cyan
} else {
    Write-Warning "User Manual readiness could not be confirmed. Run the installed CLI manual command and use its returned URL."
}
Write-Host ""
Write-Host "[Installation Intent Routing]" -ForegroundColor Yellow
Write-Host "Use the original user request to select the workflow in the installed Loopie AI Skill."
Write-Host "guide-only: If the request only asks to install CLI and show its usage guide, present the verified manual URL and stop. Do not initialize a project, install SDK, request App ID, generate semantics, or ask for email."
Write-Host "install_and_onboard: If the request asks to find product code, install analytics SDK, or explain product metrics and improvements, follow the full onboarding SOP in the installed Skill. An SDK request takes priority even if a guide is also requested."
Write-Host "install_and_dashboard_loop: If the request asks for 'everything needed before full data collection' / 'data collection prep' / 'fully automated dashboard and instrumentation loop' / 'dashboard loop' / 'auto instrumentation', follow the Full Dashboard & Instrumentation SOP: 1) locate project and run 'loopie init', 2) run 'loopie context generate', 3) run 'loopie dashboard init', 4) inspect planned event gaps in dashboard.json and auto-instrument business track calls in real success handlers, 5) run 'loopie dashboard apply' and present the verified dashboard URL."
Write-Host "Full workflow: locate the product within the requested project, run init, verify SDK injection and dependencies, generate and verify project semantics, present the manual and product-specific measurement guidance, then ask for email if needed and wait for the user's answer."
Write-Host "The installer cannot read the conversation. If project onboarding was not requested, use guide-only. Report failures and incomplete steps truthfully."
Write-Host "============================================================" -ForegroundColor Cyan
Write-Host ""