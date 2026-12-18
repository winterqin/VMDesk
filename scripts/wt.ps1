<#
.SYNOPSIS
  One-command Git Worktree lifecycle manager for VMDesk solo-dev workflow.
.EXAMPLE
  .\scripts\wt.ps1 new feat/proxy-lock
  .\scripts\wt.ps1 list
  .\scripts\wt.ps1 clean feat/proxy-lock
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true, Position = 0)]
  [ValidateSet("new", "list", "clean")]
  [string]$Action,

  [Parameter(Position = 1)]
  [string]$Target,

  [Parameter(Position = 2)]
  [string]$Slug,

  [string]$Base = "origin/master",

  [switch]$NoFetch,
  [switch]$Force
)

$ErrorActionPreference = "Stop"

function Get-MainRepoRoot {
  $commonDir = (git rev-parse --git-common-dir).Trim()
  if ($LASTEXITCODE -ne 0 -or -not $commonDir) { throw "Not inside a git repository." }
  $absCommon = if ([System.IO.Path]::IsPathRooted($commonDir)) {
    [System.IO.Path]::GetFullPath($commonDir)
  } else {
    [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $commonDir))
  }
  return Split-Path $absCommon -Parent
}

function Convert-BranchToSlug([string]$branchName) {
  $s = $branchName -replace '^(feat|fix|chore|docs|refactor|test|perf)/', ''
  $s = $s -replace '[^a-zA-Z0-9._-]', '-'
  $s = $s.Trim('-')
  if (-not $s -or $s -eq '.' -or $s -eq '..') {
    throw "Could not derive a valid slug from '$branchName'. Pass -Slug explicitly."
  }
  return $s
}

function Assert-SafeSlug([string]$s) {
  if ([string]::IsNullOrWhiteSpace($s) -or $s -eq '.' -or $s -eq '..' -or $s -match '[\\/]' -or $s -notmatch '^[a-zA-Z0-9._-]+$') {
    throw "Invalid slug '$s': must be a single path segment containing only [a-zA-Z0-9._-]."
  }
}

$mainRoot = Get-MainRepoRoot
$wtRoot = Join-Path $mainRoot ".worktrees"

switch ($Action) {
  "list" {
    git -C $mainRoot worktree list
    if ($LASTEXITCODE -ne 0) { throw "git worktree list failed." }
    break
  }

  "new" {
    if (-not $Target) {
      throw "Usage: .\scripts\wt.ps1 new <branch-name> [slug]"
    }
    if (-not $Slug) {
      $Slug = Convert-BranchToSlug $Target
    }
    Assert-SafeSlug $Slug
    $wtPath = Join-Path $wtRoot $Slug
    if (Test-Path $wtPath) {
      throw "Worktree path already exists: $wtPath"
    }

    if (-not $NoFetch) {
      Write-Host "[wt] Fetching latest origin/master..." -ForegroundColor Cyan
      git -C $mainRoot fetch origin master
      if ($LASTEXITCODE -ne 0) { throw "git fetch origin master failed (pass -NoFetch to work offline)." }
    }

    New-Item -ItemType Directory -Force -Path $wtRoot | Out-Null

    git -C $mainRoot show-ref --verify --quiet "refs/heads/$Target"
    if ($LASTEXITCODE -eq 0) {
      Write-Host "[wt] Attaching existing local branch '$Target' at $wtPath" -ForegroundColor Cyan
      git -C $mainRoot worktree add $wtPath $Target
    } else {
      Write-Host "[wt] Creating branch '$Target' from '$Base' at $wtPath" -ForegroundColor Cyan
      git -C $mainRoot worktree add $wtPath -b $Target $Base
    }
    if ($LASTEXITCODE -ne 0) { throw "git worktree add failed." }

    # Sync local-only workflow & agent rules into worktree (excluded by .git/info/exclude)
    $localAgents = Join-Path $mainRoot "AGENTS.md"
    if (Test-Path $localAgents) {
      Copy-Item -Force $localAgents (Join-Path $wtPath "AGENTS.md")
    }
    $localRulesDir = Join-Path $mainRoot ".agents\rules"
    if (Test-Path $localRulesDir) {
      $dstRulesDir = Join-Path $wtPath ".agents\rules"
      New-Item -ItemType Directory -Force -Path $dstRulesDir | Out-Null
      Get-ChildItem -Path $localRulesDir -Filter "*.md" -File | ForEach-Object {
        Copy-Item -Force $_.FullName (Join-Path $dstRulesDir $_.Name)
      }
    }

    Write-Host ""
    Write-Host "[ok] Worktree ready: $wtPath" -ForegroundColor Green
    Write-Host "     Branch:         $Target" -ForegroundColor Green
    Write-Host "     Next:           Set-Location '$wtPath'" -ForegroundColor Yellow
    break
  }

  "clean" {
    if (-not $Target) {
      throw "Usage: .\scripts\wt.ps1 clean <branch-name-or-slug> [-Force]"
    }

    $lines = git -C $mainRoot worktree list --porcelain
    if ($LASTEXITCODE -ne 0) { throw "git worktree list failed." }
    $entries = @()
    $cur = @{}
    foreach ($line in $lines) {
      if ($line -match '^worktree (.+)$') {
        if ($cur.Count -gt 0) { $entries += [pscustomobject]$cur }
        $cur = @{ Path = $Matches[1]; Branch = "" }
      } elseif ($line -match '^branch refs/heads/(.+)$') {
        $cur.Branch = $Matches[1]
      }
    }
    if ($cur.Count -gt 0) { $entries += [pscustomobject]$cur }

    $candidateSlug = Convert-BranchToSlug $Target
    $expectedPath = [System.IO.Path]::GetFullPath((Join-Path $wtRoot $candidateSlug))
    $match = $entries | Where-Object {
      ($_.Branch -eq $Target) -or
      ([System.IO.Path]::GetFullPath($_.Path) -eq $expectedPath) -or
      ((Split-Path $_.Path -Leaf) -eq $Target)
    } | Select-Object -First 1

    if ($match) {
      $wtPath = $match.Path
      $branchName = $match.Branch
      if ([System.IO.Path]::GetFullPath($wtPath) -eq [System.IO.Path]::GetFullPath($mainRoot)) {
        throw "Refusing to remove the main worktree ($mainRoot)."
      }
      Write-Host "[wt] Removing worktree $wtPath..." -ForegroundColor Cyan
      if ($Force) {
        git -C $mainRoot worktree remove --force $wtPath
      } else {
        git -C $mainRoot worktree remove $wtPath
      }
      if ($LASTEXITCODE -ne 0) { throw "git worktree remove failed (pass -Force if you want to discard uncommitted files)." }

      if ($branchName -and $branchName -ne "master" -and $branchName -ne "main") {
        Write-Host "[wt] Deleting local branch $branchName..." -ForegroundColor Cyan
        if ($Force) {
          git -C $mainRoot branch -D $branchName
          if ($LASTEXITCODE -ne 0) { throw "git branch -D $branchName failed." }
        } else {
          git -C $mainRoot branch -d $branchName
          if ($LASTEXITCODE -ne 0) {
            Write-Warning "Branch '$branchName' is not marked fully merged (normal for squash-merged PRs). Delete it with: .\scripts\wt.ps1 clean $branchName -Force"
          }
        }
      }
    } else {
      Write-Warning "No active worktree matched '$Target'. Checking for leftover branch..."
      git -C $mainRoot show-ref --verify --quiet "refs/heads/$Target"
      if ($LASTEXITCODE -eq 0 -and $Target -ne "master" -and $Target -ne "main") {
        $flag = if ($Force) { "-D" } else { "-d" }
        git -C $mainRoot branch $flag $Target
        if ($LASTEXITCODE -ne 0) { throw "git branch $flag $Target failed." }
      }
    }

    git -C $mainRoot worktree prune
    if ($LASTEXITCODE -ne 0) { throw "git worktree prune failed." }
    Write-Host "[ok] Worktree cleanup complete." -ForegroundColor Green
    break
  }
}
