# Compila la proxy DLL modular de parches para el cliente (Win32 x86) usando zig cc
param(
    [switch]$Deploy,
    [string]$Target = ""
)

$dir = $PSScriptRoot
$sources = Get-ChildItem -Path $dir -Filter "*.c" | ForEach-Object { $_.FullName }
$defFile = Join-Path $dir "dinput8.def"
$outDll  = Join-Path $dir "dinput8.dll"

Write-Host "Compilando dinput8.dll ($($sources.Count) archivos .c)..." -ForegroundColor Cyan
& zig cc -target x86-windows-gnu -O2 -fno-omit-frame-pointer -Wall -Wextra -shared -o $outDll @sources $defFile -lgdi32
if ($LASTEXITCODE -ne 0) {
    Write-Error "Error compilando dinput8.dll"
    exit 1
}

Write-Host "OK -> $outDll" -ForegroundColor Green

if ($Deploy) {
    $repoRoot = Split-Path (Split-Path $dir -Parent) -Parent
    $dest = if ($Target -ne "") { $Target } else { Join-Path $repoRoot "bin\Client\dinput8.dll" }
    $destDir = Split-Path $dest -Parent
    if (Test-Path $destDir) {
        Copy-Item -Force $outDll $dest
        Write-Host "Desplegada en $dest" -ForegroundColor Green
    } else {
        Write-Warning "Carpeta destino no encontrada: $destDir"
    }
}
