# Compila la proxy DLL modular de parches para AstraClient (Win32 x86) usando zig cc
param(
    [switch]$Deploy
)

$dir = $PSScriptRoot
$sources = Get-ChildItem -Path $dir -Filter "*.c" | ForEach-Object { $_.FullName }
$defFile = Join-Path $dir "dinput8.def"
$outDll  = Join-Path $dir "dinput8.dll"

Write-Host "Compilando dinput8.dll ($($sources.Count) archivos .c)..." -ForegroundColor Cyan
& zig cc -target x86-windows-gnu -O2 -fno-omit-frame-pointer -Wall -Wextra -shared -o $outDll @sources $defFile
if ($LASTEXITCODE -ne 0) {
    Write-Error "Error compilando dinput8.dll"
    exit 1
}

Write-Host "OK -> $outDll" -ForegroundColor Green

if ($Deploy) {
    $target = "C:\Users\fperez\Desktop\Xelion\AstraClient\dinput8.dll"
    Copy-Item -Force $outDll $target
    Write-Host "Desplegada en $target" -ForegroundColor Green
}
