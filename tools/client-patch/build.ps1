# Compila la proxy DLL modular de parches para el cliente (Win32 x86) usando zig cc
# Con -Deploy tambien sincroniza xelion-ui-host.exe, DLLs/resources de Ultralight 2.0 y client-ui/dist en rescore/
param(
    [switch]$Deploy,
    [switch]$SkipUI,
    [string]$Target = ""
)

$ErrorActionPreference = "Stop"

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
    if (-not (Test-Path $destDir)) {
        New-Item -ItemType Directory -Force -Path $destDir | Out-Null
    }
    Copy-Item -Force $outDll $dest
    Write-Host "Desplegada en $dest" -ForegroundColor Green

    if (-not $SkipUI) {
        $rescoreDir = Join-Path $destDir "rescore"
        $uiDestDir  = Join-Path $rescoreDir "ui"

        # 1) Compilar y desplegar xelion-ui-host.exe + Ultralight 2.0 DLLs + resources/
        $hostBuild = Join-Path $repoRoot "tools\ultralight-host\build.ps1"
        if (Test-Path $hostBuild) {
            & $hostBuild -Deploy -TargetDir $rescoreDir
            if ($LASTEXITCODE -ne 0) {
                Write-Error "Error compilando/desplegando xelion-ui-host.exe"
                exit 1
            }
        }

        # 2) Compilar y desplegar tools/client-ui/dist -> rescore/ui/
        $uiDir = Join-Path $repoRoot "tools\client-ui"
        if (Test-Path (Join-Path $uiDir "package.json")) {
            Write-Host "Compilando tools/client-ui (Vite + Vue 3 + Tailwind)..." -ForegroundColor Cyan
            Push-Location $uiDir
            try {
                if (-not (Test-Path (Join-Path $uiDir "node_modules"))) {
                    & npm install --no-audit --no-fund
                    if ($LASTEXITCODE -ne 0) { throw "npm install fallo" }
                }
                & npm run build
                if ($LASTEXITCODE -ne 0) { throw "npm run build fallo" }
            } finally {
                Pop-Location
            }

            if (Test-Path $uiDestDir) {
                Remove-Item -Recurse -Force $uiDestDir
            }
            New-Item -ItemType Directory -Force -Path $uiDestDir | Out-Null
            Copy-Item -Recurse -Force (Join-Path $uiDir "dist\*") $uiDestDir
            Write-Host "UI desplegada en $uiDestDir" -ForegroundColor Green
        }

        # 3) Plantilla opcional para Vite HMR en vivo
        $iniExample = Join-Path $rescoreDir "xelion_ui.ini.example"
        Set-Content -Path $iniExample -Value "; Renombra a xelion_ui.ini para usar Vite HMR en vivo dentro de Fiesta.bin`r`n[ui]`r`nurl=http://127.0.0.1:5173`r`n"
    }
}
