<#
.SYNOPSIS
  Automated repository guard for VMDesk public documentation, links, secrets, and tracked files.
.DESCRIPTION
  Compatible with both Windows PowerShell 5.1 and PowerShell 7+.
  Runs in CI and pre-commit hooks to catch:
    1. Accidentally tracked local-only files (AGENTS.md, TODO.md, .agents/rules/*, config.json, .env*)
    2. Broken relative Markdown links OR links pointing to local-only/untracked files
    3. Public-facing redline regressions (private-test geo terms, eye-care marketing gimmick, private keys)
.EXAMPLE
  pwsh -NoProfile -File scripts/check-docs-guard.ps1
#>
[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"

$repoRoot = (git rev-parse --show-toplevel).Trim()
if ($LASTEXITCODE -ne 0 -or -not $repoRoot) {
  throw "Not inside a git repository."
}
$repoRootFull = [System.IO.Path]::GetFullPath($repoRoot).TrimEnd('\', '/')

function Get-RepoRelativePath([string]$FullPath) {
  $p = [System.IO.Path]::GetFullPath($FullPath)
  if ($p.StartsWith($repoRootFull, [System.StringComparison]::OrdinalIgnoreCase)) {
    return $p.Substring($repoRootFull.Length).TrimStart('\', '/').Replace('\', '/')
  }
  return $p.Replace('\', '/')
}

$failures = New-Object System.Collections.Generic.List[string]

# 1. Ensure local-only files are NOT tracked in git index
$tracked = git -C $repoRoot -c core.quotepath=false ls-files
if ($LASTEXITCODE -ne 0) { throw "git ls-files failed." }

$forbiddenTrackedPatterns = @(
  '(?i)(^|/)AGENTS\.md$',
  '(?i)(^|/)TODO\.md$',
  '(?i)(^|/)\.agents/rules/',
  '(?i)(^|/)config\.json$',
  '(?i)(^|/)\.env($|\.(?!example$))'
)
foreach ($f in $tracked) {
  foreach ($pat in $forbiddenTrackedPatterns) {
    if ($f -match $pat) {
      $failures.Add("Forbidden local-only file is tracked by Git: $f")
    }
  }
}

# 2. Collect public markdown & metadata files to inspect
$mdFiles = @()
foreach ($rel in @("README.md", "README_EN.md", "CHANGELOG.md")) {
  $full = Join-Path $repoRoot $rel
  if (Test-Path $full) { $mdFiles += Get-Item $full }
}
foreach ($dir in @("docs", "skills")) {
  $fullDir = Join-Path $repoRoot $dir
  if (Test-Path $fullDir) {
    $mdFiles += Get-ChildItem -Path $fullDir -Recurse -Filter "*.md" -File
  }
}

$publicScanFiles = @()
$publicScanFiles += $mdFiles
$siteDir = Join-Path $repoRoot "site"
if (Test-Path $siteDir) {
  $publicScanFiles += Get-ChildItem -Path $siteDir -Recurse -Include "*.html","*.js","*.css" -File
}
$pkgJson = Join-Path $repoRoot "desktop\package.json"
if (Test-Path $pkgJson) { $publicScanFiles += Get-Item $pkgJson }

# 3. Validate relative Markdown links in public markdown files
$linkRegex = [regex]'!?\[[^\]]*\]\(([^)]+)\)'
foreach ($file in $mdFiles) {
  $content = Get-Content -Path $file.FullName -Raw -Encoding UTF8
  if ([string]::IsNullOrEmpty($content)) { continue }

  # Strip fenced code blocks and inline code spans before scanning links
  $stripped = [regex]::Replace($content, '(?s)```.*?```', '')
  $stripped = [regex]::Replace($stripped, '`[^`\r\n]+`', '')
  $relFile = Get-RepoRelativePath $file.FullName

  foreach ($m in $linkRegex.Matches($stripped)) {
    $rawTarget = $m.Groups[1].Value.Trim()
    if ($rawTarget -match '^(https?://|mailto:|#|data:)') { continue }
    $target = (($rawTarget -split '\s+')[0] -split '#')[0] -split '\?' | Select-Object -First 1
    if (-not $target) { continue }

    $resolved = if ($target.StartsWith("/")) {
      Join-Path $repoRootFull $target.TrimStart("/")
    } else {
      Join-Path $file.DirectoryName $target
    }

    $resolvedRel = Get-RepoRelativePath $resolved
    $pointsToLocalOnly = $false
    foreach ($pat in $forbiddenTrackedPatterns) {
      if ($resolvedRel -match $pat) {
        $pointsToLocalOnly = $true
        break
      }
    }
    if ($pointsToLocalOnly) {
      $failures.Add("Public doc links to local-only file in ${relFile}: '$rawTarget' ($resolvedRel)")
      continue
    }

    if (-not (Test-Path $resolved)) {
      $failures.Add("Broken relative link in ${relFile}: '$rawTarget'")
    }
  }
}

# 4. Scan public assets for private-test geo leakage, deprecated gimmicks, and private keys
$redlineRules = @(
  @{ Name = "Private-test geo term (印尼)"; Pattern = '印尼' },
  @{ Name = "Private-test relay term (香港中转)"; Pattern = '香港中转' },
  @{ Name = "Private-test timezone (Asia/Jakarta)"; Pattern = 'Asia/Jakarta' },
  @{ Name = "Deprecated eye-care gimmick"; Pattern = '淡黄色护眼|护眼风格' },
  @{ Name = "Private key material"; Pattern = '-----BEGIN (OPENSSH |RSA |EC |DSA |ENCRYPTED )?PRIVATE KEY-----' }
)

foreach ($file in $publicScanFiles) {
  $content = Get-Content -Path $file.FullName -Raw -Encoding UTF8
  if ([string]::IsNullOrEmpty($content)) { continue }
  $relFile = Get-RepoRelativePath $file.FullName
  foreach ($rule in $redlineRules) {
    if ($content -match $rule.Pattern) {
      $failures.Add("Redline violation [$($rule.Name)] in $relFile")
    }
  }
}

if ($failures.Count -gt 0) {
  Write-Host "=== VMDesk Docs & Repo Guard FAILED ($($failures.Count) issue(s)) ===" -ForegroundColor Red
  foreach ($err in $failures) {
    Write-Host "  [FAIL] $err" -ForegroundColor Red
  }
  exit 1
}

Write-Host "[ok] VMDesk Docs & Repo Guard passed ($($mdFiles.Count) markdown files, $($publicScanFiles.Count) public files checked)." -ForegroundColor Green
exit 0
