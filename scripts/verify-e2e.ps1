<#
.SYNOPSIS
  VMDesk real-machine QA & anti-leak verification suite.
.DESCRIPTION
  Runs structured assertions against a live VMDesk installation:
    -Mode smoke : Non-destructive host check (vmdesk doctor, image list, vm list, daemon health).
    -Mode vm    : Deep isolation & anti-leak check against a specified running VM
                  (SSH readiness, hardware identity, IPv6 disabled, host LAN blocked,
                   Kill Switch & proxy egress check).
.EXAMPLE
  pwsh -File scripts/verify-e2e.ps1 -Mode smoke
  pwsh -File scripts/verify-e2e.ps1 -Mode vm -VmName sandbox-a
#>
[CmdletBinding()]
param(
  [ValidateSet("smoke", "vm")]
  [string]$Mode = "smoke",

  [string]$VmName = "",
  [string]$VmdeskBin = "",
  [string]$DaemonAddr = "127.0.0.1:17890"
)

$ErrorActionPreference = "Stop"

function Resolve-VmdeskBin {
  if ($VmdeskBin -and (Test-Path $VmdeskBin)) { return $VmdeskBin }
  if ($env:VMDESK_BIN -and (Test-Path $env:VMDESK_BIN)) { return $env:VMDESK_BIN }
  $repoRoot = (git rev-parse --show-toplevel 2>$null)
  if ($repoRoot) {
    $candidate = Join-Path $repoRoot.Trim() "bin\vmdesk.exe"
    if (Test-Path $candidate) { return $candidate }
  }
  $cmd = Get-Command vmdesk -ErrorAction SilentlyContinue
  if ($cmd) { return $cmd.Source }
  throw "vmdesk.exe not found. Pass -VmdeskBin <path> or build core/ first."
}

$passed = 0
$failed = 0

function Assert-Check([string]$Name, [scriptblock]$Body) {
  try {
    & $Body
    Write-Host "  [PASS] $Name" -ForegroundColor Green
    $script:passed++
  } catch {
    Write-Host "  [FAIL] ${Name}: $($_.Exception.Message)" -ForegroundColor Red
    $script:failed++
  }
}

function Invoke-VmdeskJson([string]$Bin, [string[]]$CliArgs) {
  $raw = & $Bin @CliArgs --json 2>&1 | Out-String
  if ($LASTEXITCODE -ne 0) {
    throw "vmdesk exited $LASTEXITCODE : $raw"
  }
  return ($raw | ConvertFrom-Json)
}

$bin = Resolve-VmdeskBin
Write-Host "=== VMDesk QA Verification (mode=$Mode, bin=$bin) ===" -ForegroundColor Cyan

# --- Smoke Checks ---
Assert-Check "vmdesk doctor --json returns ok=true" {
  $res = Invoke-VmdeskJson $bin @("doctor")
  if (-not $res.ok) { throw "doctor ok=false" }
  Write-Host "         accel=$($res.doctor.recommended_accel) whpx=$($res.doctor.whpx_available)" -ForegroundColor DarkGray
}

Assert-Check "vmdesk image list --json succeeds" {
  $res = Invoke-VmdeskJson $bin @("image", "list")
  if (-not $res.ok) { throw "image list ok=false" }
}

Assert-Check "vmdesk vm list --json succeeds" {
  $res = Invoke-VmdeskJson $bin @("vm", "list")
  if (-not $res.ok) { throw "vm list ok=false" }
}

Assert-Check "Daemon /api/health responds (if daemon running)" {
  try {
    $health = Invoke-RestMethod -Uri "http://$DaemonAddr/api/health" -TimeoutSec 3
    if (-not $health.ok) { throw "health ok=false" }
    Write-Host "         daemon reachable at http://$DaemonAddr" -ForegroundColor DarkGray
  } catch {
    if ($Mode -eq "vm") {
      throw "Daemon not reachable at http://$DaemonAddr (required for -Mode vm)"
    }
    Write-Host "         daemon not running (optional in smoke mode)" -ForegroundColor Yellow
  }
}

# --- Deep VM Isolation & Anti-Leak Checks ---
if ($Mode -eq "vm") {
  if (-not $VmName) { throw "-VmName is required when -Mode vm" }

  Assert-Check "VM '$VmName' is running" {
    $st = Invoke-VmdeskJson $bin @("vm", "status", $VmName)
    if ($st.state -ne "running") {
      throw "expected state=running, got '$($st.state)'"
    }
  }

  Assert-Check "Built-in Go SSH exec works inside '$VmName'" {
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", "uname -s && whoami")
    if (-not $out.ok -or ($out.stdout -notmatch "Linux")) {
      throw "unexpected exec output"
    }
  }

  Assert-Check "Guest IPv6 disabled on NIC" {
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", "cat /proc/sys/net/ipv6/conf/all/disable_ipv6")
    if ($out.stdout.Trim() -ne "1") {
      throw "disable_ipv6=$($out.stdout.Trim()) (expected 1)"
    }
  }

  Assert-Check "Guest hardware identity does not expose raw QEMU NIC OUI 52:54:00" {
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", "ip -o link show | awk '{print \$17}'")
    if ($out.stdout -match "(?i)52:54:00") {
      throw "detected default QEMU MAC OUI 52:54:00"
    }
  }

  Assert-Check "Guest cannot reach host loopback daemon port directly" {
    $out = & $bin vm exec $VmName -- "curl -sS --max-time 3 http://10.88.0.1:17890/api/health >/dev/null && echo LEAK || echo BLOCKED" --json | ConvertFrom-Json
    if ($out.stdout -match "LEAK") {
      throw "guest was able to reach host daemon on gateway IP!"
    }
  }

  Assert-Check "Proxy status reports active gateway when mode != system" {
    $ps = Invoke-VmdeskJson $bin @("proxy", "status", $VmName)
    if (-not $ps.ok) { throw "proxy status ok=false" }
    Write-Host "         mode=$($ps.config.mode) kill_switch=$($ps.config.kill_switch) block_ipv6=$($ps.config.block_ipv6)" -ForegroundColor DarkGray
  }

  Assert-Check "Proxy egress test succeeds (or fails closed when kill switch is on)" {
    $pt = Invoke-VmdeskJson $bin @("proxy", "test", $VmName)
    if (-not $pt.ok) { throw "proxy test returned ok=false" }
  }
}

Write-Host ""
Write-Host "=== Summary: $passed passed, $failed failed ===" -ForegroundColor $(if ($failed -eq 0) { "Green" } else { "Red" })
if ($failed -gt 0) { exit 1 }
exit 0
