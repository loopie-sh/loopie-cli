# Loopie CLI End-to-End Integration Test Script
# Validates: error envelope, JSON format, doctor state, fast-fail, network error
#
# Usage:
#   .\test\e2e_test.ps1 -BinaryPath .\dist\loopie.exe -ApiURL https://api.loopie.one

param(
    [string]$BinaryPath = ".\dist\loopie.exe",
    [string]$ApiURL = $env:LOOPIE_API_URL,
    [switch]$AllowInsecureHTTP
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($ApiURL)) {
    Write-Error "ApiURL is required. Pass -ApiURL <url> or set LOOPIE_API_URL environment variable."
    exit 1
}

$ApiUri = [Uri]$ApiURL
$ExtraSecurityArgs = @()
if ($AllowInsecureHTTP -or ($ApiUri.Scheme -eq "http" -and $ApiUri.Host -notin @("127.0.0.1", "localhost", "::1"))) {
    $ExtraSecurityArgs = @("--allow-insecure-http")
}

# Force UTF-8 encoding to handle non-ASCII characters in remedy/message fields
# Must be placed after param() block (PowerShell requirement)
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
[Console]::InputEncoding  = [System.Text.Encoding]::UTF8
$OutputEncoding           = [System.Text.Encoding]::UTF8

$PASS = 0
$FAIL = 0

function Run-Test {
    param([string]$Name, [scriptblock]$Body)
    try {
        & $Body
        Write-Host "  [PASS] $Name" -ForegroundColor Green
        $script:PASS++
    } catch {
        Write-Host "  [FAIL] $Name : $_" -ForegroundColor Red
        $script:FAIL++
    }
}

function Assert-Eq {
    param($Actual, $Expected, $Field)
    if ($Actual -ne $Expected) {
        throw ($Field + ": expected='" + $Expected + "' got='" + $Actual + "'")
    }
}

function Assert-NotEmpty {
    param($Value, $Field)
    if ($null -eq $Value -or "$Value" -eq "") {
        throw ($Field + " must not be null or empty")
    }
}

function Assert-True {
    param($Value, $Msg)
    if (-not $Value) { throw $Msg }
}

function Invoke-CLI {
    param([string[]]$CliArgs)
    # Use a temp file to capture only stdout (avoid PS mixing stderr with 2>&1)
    $tmpFile = [System.IO.Path]::GetTempFileName()
    try {
        & $BinaryPath @CliArgs > $tmpFile 2>$null
        $content = Get-Content -Path $tmpFile -Raw -Encoding UTF8
        if ($null -eq $content) { return "" }
        return $content.Trim()
    } finally {
        Remove-Item $tmpFile -ErrorAction SilentlyContinue
    }
}

function Invoke-CLI-JSON {
    param([string[]]$CliArgs)
    $raw = Invoke-CLI -CliArgs $CliArgs
    if (-not $raw) { throw "Empty output from CLI" }
    try {
        return $raw | ConvertFrom-Json
    } catch {
        throw ("Output is not valid JSON: " + $raw)
    }
}

function Get-FirstLine {
    param([string]$Text)
    return ($Text -split "`r`n|`n" | Where-Object { $_.Trim() -ne "" } | Select-Object -First 1).Trim()
}

function Get-NonEmptyLines {
    param([string]$Text)
    return @($Text -split "`r`n|`n" | Where-Object { $_.Trim() -ne "" } | ForEach-Object { $_.Trim() })
}

Write-Host ""
Write-Host "========================================================"
Write-Host "  Loopie CLI Full-Stack Integration Test"
Write-Host "  Binary : $BinaryPath"
Write-Host "  API URL: $ApiURL"
Write-Host "========================================================"
Write-Host ""

# ============================================================
Write-Host "[A] JSON Format & Error Envelope Tests" -ForegroundColor Cyan
# ============================================================

Run-Test "version --json returns valid JSON with ok=true" {
    $j = Invoke-CLI-JSON @("version", "--json")
    Assert-Eq $j.ok $true "ok"
    Assert-NotEmpty $j.version "version"
    Assert-NotEmpty $j.platform "platform"
}

Run-Test "version --json output is single line (compact)" {
    $raw = Invoke-CLI @("version", "--json")
    $lines = Get-NonEmptyLines $raw
    Assert-Eq $lines.Count 1 "line count"
}

Run-Test "summary --json with bad app-id returns JSON error envelope (ok=false, code set)" {
    # Note: Invoke-CLI-JSON reads from temp file with explicit UTF-8 encoding
    $raw = Invoke-CLI (@("summary", "--json", "--api-url", $ApiURL, "--app-id", "NONEXISTENT_APP_TEST_123") + $ExtraSecurityArgs)
    $firstLine = Get-FirstLine $raw
    $j = ConvertFrom-Json -InputObject $firstLine
    Assert-Eq $j.ok $false "ok"
    Assert-NotEmpty $j.code "code"
    Assert-NotEmpty $j.message "message"
}

Run-Test "error envelope contains remedy field (non-empty)" {
    $raw = Invoke-CLI (@("summary", "--json", "--api-url", $ApiURL, "--app-id", "NONEXISTENT_APP_TEST_123") + $ExtraSecurityArgs)
    $firstLine = Get-FirstLine $raw
    $j = ConvertFrom-Json -InputObject $firstLine
    Assert-NotEmpty $j.remedy "remedy"
}

Run-Test "error envelope contains exit_code field (>0)" {
    $raw = Invoke-CLI (@("summary", "--json", "--api-url", $ApiURL, "--app-id", "NONEXISTENT_APP_TEST_123") + $ExtraSecurityArgs)
    $firstLine = Get-FirstLine $raw
    $j = ConvertFrom-Json -InputObject $firstLine
    Assert-True ($j.exit_code -gt 0) "exit_code must be > 0"
}

Run-Test "error envelope has flat top-level code, not nested error object" {
    $raw = Invoke-CLI (@("summary", "--json", "--api-url", $ApiURL, "--app-id", "NONEXISTENT_APP_TEST_123") + $ExtraSecurityArgs)
    $firstLine = Get-FirstLine $raw
    $j = ConvertFrom-Json -InputObject $firstLine
    Assert-True ($null -eq $j.error) "nested 'error' object must not exist"
    Assert-NotEmpty $j.code "top-level code field"
}

Write-Host ""
# ============================================================
Write-Host "[B] Doctor State Machine Tests" -ForegroundColor Cyan
# ============================================================

Run-Test "doctor --json contains installed=true" {
    $j = Invoke-CLI-JSON (@("doctor", "--json", "--api-url", $ApiURL) + $ExtraSecurityArgs)
    Assert-Eq $j.installed $true "installed"
}

Run-Test "doctor --json contains binary_path (non-empty)" {
    $j = Invoke-CLI-JSON (@("doctor", "--json", "--api-url", $ApiURL) + $ExtraSecurityArgs)
    Assert-NotEmpty $j.binary_path "binary_path"
}

Run-Test "doctor --json contains version field" {
    $j = Invoke-CLI-JSON (@("doctor", "--json", "--api-url", $ApiURL) + $ExtraSecurityArgs)
    Assert-NotEmpty $j.version "version"
}

Run-Test "doctor --json overall is one of healthy/warning/unhealthy" {
    $j = Invoke-CLI-JSON (@("doctor", "--json", "--api-url", $ApiURL) + $ExtraSecurityArgs)
    $valid = @("healthy", "warning", "unhealthy")
    Assert-True ($j.overall -in $valid) ("overall value '" + $j.overall + "' is not valid")
}

Run-Test "doctor --json ingestion_connectivity.status=pass for test server" {
    $j = Invoke-CLI-JSON (@("doctor", "--json", "--api-url", $ApiURL) + $ExtraSecurityArgs)
    $conn = $j.checks.ingestion_connectivity
    Assert-NotEmpty $conn "checks.ingestion_connectivity"
    Assert-Eq $conn.status "pass" "ingestion_connectivity.status"
}

Write-Host ""
# ============================================================
Write-Host "[C] Fail-Fast & Network Error Tests" -ForegroundColor Cyan
# ============================================================

Run-Test "unreachable API URL causes doctor ok=false (fail-fast)" {
    $j = Invoke-CLI-JSON @("doctor", "--json", "--api-url", "http://127.0.0.1:19997")
    Assert-Eq $j.ok $false "ok"
    Assert-Eq $j.overall "unhealthy" "overall"
}

Run-Test "unreachable server sets ingestion_connectivity.status=fail" {
    $j = Invoke-CLI-JSON @("doctor", "--json", "--api-url", "http://127.0.0.1:19997")
    Assert-Eq $j.checks.ingestion_connectivity.status "fail" "ingestion_connectivity.status"
}

Run-Test "summary to unreachable server returns NETWORK_ERROR code" {
    $raw = Invoke-CLI @("summary", "--json", "--api-url", "http://127.0.0.1:19997", "--app-id", "any", "--secret", "sk_test_dummy")
    $firstLine = Get-FirstLine $raw
    $j = ConvertFrom-Json -InputObject $firstLine
    Assert-Eq $j.ok $false "ok"
    Assert-Eq $j.code "NETWORK_ERROR" "code"
}

Write-Host ""
# ============================================================
Write-Host "[D] Auth Status Tests" -ForegroundColor Cyan
# ============================================================

Run-Test "auth status --json returns ok=true" {
    $j = Invoke-CLI-JSON @("auth", "status", "--json")
    Assert-Eq $j.ok $true "ok"
}

Run-Test "auth status --json contains 'configured' field" {
    $j = Invoke-CLI-JSON @("auth", "status", "--json")
    Assert-True ($null -ne $j.configured) "configured field must exist"
}

Write-Host ""
# ============================================================
Write-Host "[E] Capabilities Machine-Readable Test" -ForegroundColor Cyan
# ============================================================

Run-Test "capabilities outputs valid JSON with cli_version and commands" {
    $j = Invoke-CLI-JSON @("capabilities")
    Assert-NotEmpty $j.cli_version "cli_version"
    Assert-NotEmpty $j.commands "commands"
}

Write-Host ""
Write-Host "========================================================"
Write-Host "  Test Results Summary"
Write-Host "========================================================"
$total = $PASS + $FAIL
if ($FAIL -eq 0) {
    Write-Host ("  PASS: " + $PASS + " / " + $total + "  -- ALL PASSED") -ForegroundColor Green
    exit 0
} else {
    Write-Host ("  PASS: " + $PASS + " / " + $total) -ForegroundColor Yellow
    Write-Host ("  FAIL: " + $FAIL + " / " + $total) -ForegroundColor Red
    exit 1
}
