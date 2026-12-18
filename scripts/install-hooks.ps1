<#
.SYNOPSIS
  Install VMDesk repository git hooks and configure local-only .git/info/exclude entries.
.EXAMPLE
  .\scripts\install-hooks.ps1
#>
[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"

$repoRoot = (git rev-parse --show-toplevel).Trim()
if (-not $repoRoot) {
  throw "Not inside a git repository."
}

$commonDir = (git rev-parse --git-common-dir).Trim()
if (-not [System.IO.Path]::IsPathRooted($commonDir)) {
  $commonDir = [System.IO.Path]::GetFullPath((Join-Path $repoRoot $commonDir))
}

# 1. Point git hooks to versioned .githooks directory
git config core.hooksPath .githooks
Write-Host "[ok] Set git config core.hooksPath = .githooks" -ForegroundColor Green

# 2. Ensure local-only agent rules & TODO are excluded across main repo and all worktrees
$excludeFile = Join-Path $commonDir "info\exclude"
New-Item -ItemType Directory -Force -Path (Split-Path $excludeFile -Parent) | Out-Null
if (-not (Test-Path $excludeFile)) {
  New-Item -ItemType File -Force -Path $excludeFile | Out-Null
}

$existing = Get-Content -Path $excludeFile -Raw -ErrorAction SilentlyContinue
if ($null -eq $existing) { $existing = "" }

$requiredEntries = @(
  "/.worktrees/",
  "AGENTS.md",
  "TODO.md",
  ".agents/rules/"
)

$added = @()
foreach ($entry in $requiredEntries) {
  $escaped = [regex]::Escape($entry)
  if ($existing -notmatch "(?m)^$escaped\s*$") {
    $added += $entry
  }
}

if ($added.Count -gt 0) {
  $block = "`n# Local-only solo-dev agent workflow files (managed by scripts/install-hooks.ps1)`n" + ($added -join "`n") + "`n"
  Add-Content -Path $excludeFile -Value $block -Encoding UTF8
  Write-Host "[ok] Added to ${excludeFile}: $($added -join ', ')" -ForegroundColor Green
} else {
  Write-Host "[ok] All local-only patterns already present in $excludeFile" -ForegroundColor Cyan
}
