<#
.SYNOPSIS
  Automated repository guard for VMDesk public documentation, links, secrets, and tracked files.
.DESCRIPTION
  Runs in CI and pre-commit hooks to catch:
    1. Accidentally tracked local-only files (AGENTS.md, TODO.md, .agents/rules/*, config.json)
    2. Broken relative Markdown links in README*.md, docs/*.md, skills/**/*.md
    3. Public-facing redline regressions (private-test geo terms, eye-care marketing gimmick, private keys)
.EXAMPLE
  pwsh -File scripts/check-docs-guard.ps1
#>
[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"

$repoRoot = (git rev-parse --show-toplevel).Trim()
if (-not $repoRoot) {
  throw "Not inside a git repository."
}

$failures = New-Object System.Collections.Generic.List[string]

# 1. Ensure local-only files are NOT tracked in git index
$tracked = git -C $repoRoot ls-files
$forbiddenTrackedPatterns = @(
  '^AGENTS\.md$',
  '^TODO\.md$',
  '^\.agents/rules/',
  '^config\.json$',
  '^\.env($|\.)'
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
  # Strip fenced code blocks before scanning links
  $stripped = [regex]::Replace($content, '(?s)```.*?```', '')
  $relFile = [System.IO.Path]::GetRelativePath($repoRoot, $file.FullName)

  foreach ($m in $linkRegex.Matches($stripped)) {
    $rawTarget = $m.Groups[1].Value.Trim()
    # Ignore external URLs, anchors, mailto, data URIs
    if ($rawTarget -match '^(https?://|mailto:|#|data:)') { continue }
    # Strip optional title and fragment
    $target = ($rawTarget -split '\s+')[0]
    $target = ($target -split '#')[0]
    $target = ($target -split '\?')[0]
    if (-not $target) { continue }

    $resolved = if ($target.StartsWith("/")) {
      Join-Path $repoRoot $target.TrimStart("/")
    } else {
      Join-Path $file.DirectoryName $target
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
  @{ Name = "Private key material"; Pattern = '-----BEGIN (OPENSSH |RSA |EC |DSA )?PRIVATE KEY-----' }
)

foreach ($file in $publicScanFiles) {
  $content = Get-Content -Path $file.FullName -Raw -Encoding UTF8
  $relFile = [System.IO.Path]::GetRelativePath($repoRoot, $file.FullName)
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
