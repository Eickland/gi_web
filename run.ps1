param(
    [int]$Port = 8080,
    [string]$Content = "",
    [string]$Config = "content.json"
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$exe = Join-Path $PSScriptRoot "giweb.exe"

$goPath = $null
$goCmd = Get-Command go -ErrorAction SilentlyContinue
if ($goCmd) {
    $goPath = $goCmd.Source
} else {
    $candidate = Join-Path $env:ProgramFiles "Go\bin\go.exe"
    if (Test-Path $candidate) {
        $goPath = $candidate
    }
}

if ($goPath) {
    Write-Host "Сборка giweb.exe…"
    & $goPath build -trimpath -o $exe .
    if ($LASTEXITCODE -ne 0) {
        throw "Сборка не удалась."
    }
} elseif (-not (Test-Path $exe)) {
    throw "Go не найден и готового giweb.exe нет. Установите Go 1.22+."
} else {
    Write-Host "Go не найден — запускаю готовый giweb.exe."
}

$runArgs = @("-addr", "127.0.0.1:$Port", "-config", $Config)
if ($Content) {
    $runArgs += @("-content", $Content)
}

Write-Host "http://127.0.0.1:$Port"
& $exe @runArgs
