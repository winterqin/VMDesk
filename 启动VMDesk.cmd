@echo off
chcp 65001 >nul
if exist "E:\VMDesk\bin\vmdesk-new.exe" (
    tasklist /FI "IMAGENAME eq qemu-system-x86_64.exe" 2>nul | find /I "qemu-system-x86_64.exe" >nul
    if errorlevel 1 (
        taskkill /F /IM vmdesk.exe >nul 2>&1
        timeout /t 1 /nobreak >nul
        move /y "E:\VMDesk\bin\vmdesk-new.exe" "E:\VMDesk\bin\vmdesk.exe" >nul 2>&1
    )
)
cd /d E:\VMDesk\desktop
start "" "E:\VMDesk\desktop\node_modules\electron\dist\electron.exe" .
