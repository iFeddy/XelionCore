# Descarga y extrae el SDK oficial de Ultralight (win-x64) en tools/ultralight-host/sdk/
param(
    [string]$Version = "2.0.0-beta.3",
    [switch]$Force
)

$ErrorActionPreference = "Stop"

$hostDir = $PSScriptRoot
$sdkDir  = Join-Path $hostDir "sdk"
$capiHdr = Join-Path $sdkDir "include\Ultralight\CAPI.h"

if ((Test-Path $capiHdr) -and (-not $Force)) {
    Write-Host "SDK ya presente en $sdkDir (usa -Force para reinstalar)." -ForegroundColor Green
    exit 0
}

$url = "https://ultralig.ht/api/v1/sdk/download?platform=windows-x64&version=$Version"
$archive = Join-Path $hostDir "ultralight-sdk-$Version-win-x64.7z"

Write-Host "Descargando Ultralight SDK $Version (windows-x64)..." -ForegroundColor Cyan
& curl.exe -fL --retry 3 -o $archive $url
if ($LASTEXITCODE -ne 0) {
    Write-Error "Fallo la descarga desde $url"
    exit 1
}

if (Test-Path $sdkDir) {
    Remove-Item -Recurse -Force $sdkDir
}
New-Item -ItemType Directory -Force -Path $sdkDir | Out-Null

Write-Host "Extrayendo $archive -> $sdkDir ..." -ForegroundColor Cyan
$sevenZip = Get-Command 7z -ErrorAction SilentlyContinue
if ($sevenZip) {
    & 7z x $archive "-o$sdkDir" -y | Out-Null
} else {
    & tar.exe -xf $archive -C $sdkDir
}
if ($LASTEXITCODE -ne 0) {
    Write-Error "Fallo la extraccion de $archive. Instala 7-Zip o usa Windows tar con soporte .7z."
    exit 1
}

Remove-Item -Force $archive -ErrorAction SilentlyContinue

# Si el archivo venia envuelto en una subcarpeta unica, aplanar hacia sdk/
if (-not (Test-Path $capiHdr)) {
    $subDirs = Get-ChildItem -Path $sdkDir -Directory
    if ($subDirs.Count -eq 1 -and (Test-Path (Join-Path $subDirs[0].FullName "include\Ultralight\CAPI.h"))) {
        $inner = $subDirs[0].FullName
        Get-ChildItem -Path $inner -Force | Move-Item -Destination $sdkDir -Force
        Remove-Item -Force $inner
    }
}

if (-not (Test-Path $capiHdr)) {
    Write-Error "No se encontro include\Ultralight\CAPI.h tras extraer el SDK."
    exit 1
}

Write-Host "OK -> Ultralight SDK $Version listo en $sdkDir" -ForegroundColor Green
Get-ChildItem -Path (Join-Path $sdkDir "bin") -Filter "*.dll" | ForEach-Object {
    Write-Host "  DLL: $($_.Name)" -ForegroundColor Gray
}
