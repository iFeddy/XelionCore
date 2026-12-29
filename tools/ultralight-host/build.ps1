# Compila xelion-ui-host.exe (Win64 x64, C puro + Ultralight 2.0 CAPI) usando zig cc
param(
    [switch]$Deploy,
    [string]$TargetDir = ""
)

$ErrorActionPreference = "Stop"

$hostDir  = $PSScriptRoot
$sdkDir   = Join-Path $hostDir "sdk"
$incDir   = Join-Path $sdkDir "include"
$libDir   = Join-Path $sdkDir "lib"
$binDir   = Join-Path $sdkDir "bin"
$resDir   = Join-Path $sdkDir "resources"
$srcFile  = Join-Path $hostDir "main.c"
$assetsFile = Join-Path $hostDir "game_assets.c"
$outExe   = Join-Path $hostDir "xelion-ui-host.exe"

if (-not (Test-Path (Join-Path $incDir "Ultralight\CAPI.h"))) {
    Write-Host "SDK no encontrado en $sdkDir. Ejecutando download_sdk.ps1..." -ForegroundColor Yellow
    & (Join-Path $hostDir "download_sdk.ps1")
    if ($LASTEXITCODE -ne 0) {
        Write-Error "No se pudo descargar el SDK de Ultralight."
        exit 1
    }
}

Write-Host "Compilando xelion-ui-host.exe (x86_64-windows-gnu)..." -ForegroundColor Cyan
& zig cc -target x86_64-windows-gnu -O2 -Wall -Wextra `
    "-I$incDir" `
    -o $outExe `
    $srcFile `
    $assetsFile `
    (Join-Path $libDir "Ultralight.lib") `
    (Join-Path $libDir "UltralightCore.lib") `
    (Join-Path $libDir "WebCore.lib") `
    -lgdi32 -lwinmm

if ($LASTEXITCODE -ne 0) {
    Write-Error "Error compilando xelion-ui-host.exe"
    exit 1
}

Write-Host "OK -> $outExe" -ForegroundColor Green

if ($Deploy) {
    $repoRoot = Split-Path (Split-Path $hostDir -Parent) -Parent
    $destDir  = if ($TargetDir -ne "") { $TargetDir } else { Join-Path $repoRoot "bin\Client\rescore" }
    $destRes  = Join-Path $destDir "resources"

    New-Item -ItemType Directory -Force -Path $destDir | Out-Null
    New-Item -ItemType Directory -Force -Path $destRes | Out-Null

    Copy-Item -Force $outExe (Join-Path $destDir "xelion-ui-host.exe")
    Copy-Item -Force (Join-Path $binDir "*.dll") $destDir
    Copy-Item -Force (Join-Path $resDir "*") $destRes

    Write-Host "Desplegado en $destDir" -ForegroundColor Green
}
