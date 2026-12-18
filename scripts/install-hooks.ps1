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
if ($LASTEXITCODE -ne 0 -or -not $repoRoot) {
  throw "Not inside a git repository."
}

$commonDir = (git -C $repoRoot rev-parse --git-common-dir).Trim()
if ($LASTEXITCODE -ne 0 -or -not $commonDir) {
  throw "Failed to resolve git common directory."
}
if (-not [System.IO.Path]::IsPathRooted($commonDir)) {
  $commonDir = [System.IO.Path]::GetFullPath((Join-Path $repoRoot $commonDir))
}

# 1. Point git hooks to versioned .githooks directory
git -C $repoRoot config core.hooksPath .githooks
if ($LASTEXITCODE -ne 0) { throw "Failed to set core.hooksPath." }
Write-Host "[ok] Set git config core.hooksPath = .githooks" -ForegroundColor Green

# 2. Ensure local-only agent rules & TODO are excluded across main repo and all worktrees
$excludeFile = Join-Path $commonDir "info\exclude"
New-Item -ItemType Directory -Force -Path (Split-Path $excludeFile -Parent) | Out-Null
if (-not (Test-Path $excludeFile)) {
  [System.IO.File]::WriteAllText($excludeFile, "", [System.Text.UTF8Encoding]::new($false))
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
  $prefix = if ($existing.Length -gt 0 -and -not $existing.EndsWith("`n")) { "`n" } else { "" }
  $block = "${prefix}`n# Local-only solo-dev agent workflow files (managed by scripts/install-hooks.ps1)`n" + ($added -join "`n") + "`n"
  [System.IO.File]::AppendAllText($excludeFile, $block, [System.Text.UTF8Encoding]::new($false))
  Write-Host "[ok] Added to ${excludeFile}: $($added -join ', ')" -ForegroundColor Green
} else {
  Write-Host "[ok] All local-only patterns already present in $excludeFile" -ForegroundColor Cyan
}
