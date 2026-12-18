<#
.SYNOPSIS
  VMDesk real-machine QA & anti-leak verification suite.
.DESCRIPTION
  Runs structured assertions against a live VMDesk installation:
    -Mode smoke : Non-destructive host check (vmdesk doctor, image list, vm list, daemon health).
    -Mode vm    : Deep isolation & anti-leak check against a specified running VM
                  (SSH readiness, hardware identity, IPv6 disabled, RFC1918/metadata LAN blocked,
                   active netgw & proxy egress verification).
.EXAMPLE
  pwsh -NoProfile -File scripts/verify-e2e.ps1 -Mode smoke
  pwsh -NoProfile -File scripts/verify-e2e.ps1 -Mode vm -VmName sandbox-a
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
  if ($LASTEXITCODE -eq 0 -and $repoRoot) {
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
  # Global --json MUST appear before any `--` separator (e.g. `vm exec <name> -- <cmd>`).
  # Keep stderr separate from stdout so non-JSON warnings never corrupt parsing.
  $stdout = (& $Bin --json @CliArgs) | Out-String
  $code = $LASTEXITCODE
  if ($code -ne 0) {
    throw "vmdesk exited $code : $($stdout.Trim())"
  }
  if ([string]::IsNullOrWhiteSpace($stdout)) {
    throw "vmdesk produced empty stdout"
  }
  return ($stdout | ConvertFrom-Json)
}

$bin = Resolve-VmdeskBin
Write-Host "=== VMDesk QA Verification (mode=$Mode, bin=$bin) ===" -ForegroundColor Cyan

# --- Smoke Checks ---
Assert-Check "vmdesk --json doctor returns ok=true" {
  $res = Invoke-VmdeskJson $bin @("doctor")
  if (-not $res.ok) { throw "doctor ok=false" }
  Write-Host "         accel=$($res.doctor.recommended_accel) whpx=$($res.doctor.whpx_available)" -ForegroundColor DarkGray
}

Assert-Check "vmdesk --json image list succeeds" {
  $res = Invoke-VmdeskJson $bin @("image", "list")
  if (-not $res.ok) { throw "image list ok=false" }
}

Assert-Check "vmdesk --json vm list succeeds" {
  $res = Invoke-VmdeskJson $bin @("vm", "list")
  if (-not $res.ok) { throw "vm list ok=false" }
}

Assert-Check "Daemon /api/health responds (required in vm mode)" {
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
    $state = $st.status.state
    if ($state -ne "running") {
      throw "expected status.state=running, got '$state'"
    }
  }

  Assert-Check "Built-in Go SSH exec works inside '$VmName'" {
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", "uname -s && whoami")
    if (-not $out.ok -or ($out.stdout -notmatch "Linux")) {
      throw "unexpected exec output: $($out.stdout)"
    }
  }

  Assert-Check "Guest IPv6 disabled on NIC" {
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", "cat /proc/sys/net/ipv6/conf/all/disable_ipv6")
    if ($out.stdout.Trim() -ne "1") {
      throw "disable_ipv6=$($out.stdout.Trim()) (expected 1)"
    }
  }

  Assert-Check "Guest hardware identity does not expose raw QEMU NIC OUI 52:54:00" {
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", 'cat /sys/class/net/*/address')
    $macs = $out.stdout.Trim()
    if ([string]::IsNullOrWhiteSpace($macs)) {
      throw "failed to read guest NIC MAC addresses"
    }
    if ($macs -match "(?i)52:54:00") {
      throw "detected default QEMU MAC OUI 52:54:00 in:`n$macs"
    }
  }

  Assert-Check "Guest cannot reach link-local metadata / blocked gateway port (netgw LAN isolation)" {
    $before = Invoke-VmdeskJson $bin @("proxy", "status", $VmName)
    $beforeBlocked = if ($before.gateway -and $null -ne $before.gateway.blocked_lan_conns) { [int64]$before.gateway.blocked_lan_conns } else { 0 }

    $probeCmd = 'curl -sS --max-time 3 http://169.254.169.254/ >/dev/null 2>&1 && echo LEAK || echo BLOCKED'
    $out = Invoke-VmdeskJson $bin @("vm", "exec", $VmName, "--", $probeCmd)
    if ($out.stdout.Trim() -ne "BLOCKED") {
      throw "expected BLOCKED for link-local probe, got: '$($out.stdout.Trim())'"
    }

    $after = Invoke-VmdeskJson $bin @("proxy", "status", $VmName)
    if ($after.gateway -and $after.gateway.active) {
      $afterBlocked = [int64]$after.gateway.blocked_lan_conns
      if ($afterBlocked -le $beforeBlocked) {
        throw "expected gateway.blocked_lan_conns to increment ($beforeBlocked -> $afterBlocked)"
      }
      Write-Host "         blocked_lan_conns: $beforeBlocked -> $afterBlocked" -ForegroundColor DarkGray
    }
  }

  Assert-Check "Proxy status reports active gateway when mode != system" {
    $ps = Invoke-VmdeskJson $bin @("proxy", "status", $VmName)
    if (-not $ps.ok) { throw "proxy status ok=false" }
    $pmode = $ps.proxy.mode
    if ($pmode -ne "system" -and (-not $ps.gateway -or -not $ps.gateway.active)) {
      throw "proxy mode is '$pmode' but gateway.active is not true"
    }
    Write-Host "         mode=$pmode kill_switch=$($ps.proxy.kill_switch) block_ipv6=$($ps.proxy.block_ipv6) gw_active=$($ps.gateway.active)" -ForegroundColor DarkGray
  }

  Assert-Check "Proxy egress test returns ok=true" {
    $pt = Invoke-VmdeskJson $bin @("proxy", "test", $VmName)
    if (-not $pt.ok) { throw "proxy test returned ok=false" }
  }
}

Write-Host ""
Write-Host "=== Summary: $passed passed, $failed failed ===" -ForegroundColor $(if ($failed -eq 0) { "Green" } else { "Red" })
if ($failed -gt 0) { exit 1 }
exit 0
