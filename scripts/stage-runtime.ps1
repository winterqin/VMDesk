param(
    [string]$QemuSrc = "E:\VMDesk\runtime\qemu",
    [string]$SingBoxExe = "E:\VMDesk\runtime\sing-box\sing-box.exe",
    [string]$VmdeskExe = "E:\VMDesk\bin\vmdesk.exe",
    [string]$OutDir = "E:\VMDesk\desktop\build-runtime"
)

$ErrorActionPreference = "Stop"

Write-Output "=== Staging minimal VMDesk runtime into $OutDir ==="
if (Test-Path $OutDir) {
    Remove-Item -Recurse -Force $OutDir
}
New-Item -ItemType Directory -Force -Path "$OutDir\bin", "$OutDir\sing-box", "$OutDir\qemu\share" | Out-Null

# 1. Core CLI / Daemon
if (-not (Test-Path $VmdeskExe)) { throw "Missing vmdesk.exe at $VmdeskExe" }
Copy-Item -Force $VmdeskExe "$OutDir\bin\vmdesk.exe"

# 2. sing-box dual-layer proxy core
if (-not (Test-Path $SingBoxExe)) { throw "Missing sing-box.exe at $SingBoxExe" }
Copy-Item -Force $SingBoxExe "$OutDir\sing-box\sing-box.exe"

# 3. Minimal x86_64 QEMU runtime (skips arm/mips/riscv/ppc/docs to cut ~1.2GB down to ~170MB)
foreach ($exeName in @("qemu-system-x86_64.exe", "qemu-img.exe")) {
    $src = Join-Path $QemuSrc $exeName
    if (-not (Test-Path $src)) { throw "Missing $exeName at $src" }
    Copy-Item -Force $src "$OutDir\qemu\$exeName"
}
Get-ChildItem -Path $QemuSrc -Filter "*.dll" | Copy-Item -Destination "$OutDir\qemu\" -Force

$shareSrc = Join-Path $QemuSrc "share"
if (Test-Path $shareSrc) {
    $romPatterns = @(
        "bios*.bin",
        "vgabios*.bin",
        "kvmvapic.bin",
        "linuxboot*.bin",
        "multiboot*.bin",
        "pvh.bin",
        "qboot.rom",
        "efi-e1000e.rom",
        "pxe-e1000e.rom",
        "efi-virtio.rom",
        "pxe-virtio.rom"
    )
    foreach ($pat in $romPatterns) {
        Get-ChildItem -Path $shareSrc -Filter $pat -File -ErrorAction SilentlyContinue |
            Copy-Item -Destination "$OutDir\qemu\share\" -Force
    }
    if (Test-Path "$shareSrc\keymaps") {
        Copy-Item -Recurse -Force "$shareSrc\keymaps" "$OutDir\qemu\share\keymaps"
    }
}

# Verify staged binaries actually execute cleanly
Write-Output "=== Verifying staged binaries ==="
& "$OutDir\qemu\qemu-system-x86_64.exe" --version | Select-Object -First 1
& "$OutDir\qemu\qemu-img.exe" --version | Select-Object -First 1
& "$OutDir\sing-box\sing-box.exe" version | Select-Object -First 1

$totalMB = [math]::Round((Get-ChildItem $OutDir -Recurse -File | Measure-Object Length -Sum).Sum / 1MB, 2)
Write-Output "Staged runtime ready: $totalMB MB total"
