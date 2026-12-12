param(
    [string]$Go117Root = "e:\googleAI\kindle\.tools\go1.17.13"
)

$ErrorActionPreference = "Stop"
$env:GOROOT = $Go117Root
$env:PATH = "$Go117Root\bin;$env:PATH"

Push-Location $PSScriptRoot
try {
    # Ensure LF line endings for BusyBox shell scripts
    foreach ($sh in @("package\extensions\shuku\bin\start.sh", "package\extensions\shuku\bin\autostart.sh")) {
        $full = Resolve-Path $sh
        $c = [IO.File]::ReadAllText($full) -replace "`r`n", "`n"
        [IO.File]::WriteAllText($full, $c)
    }

    $env:CGO_ENABLED = "0"
    $env:GOOS = "linux"
    $env:GOARCH = "arm"
    $env:GOARM = "7"
    & go build -ldflags="-s -w" -o "package\extensions\shuku\bin\shuku-kindle" .
    $size = (Get-Item "package\extensions\shuku\bin\shuku-kindle").Length
    Write-Host "Build succeeded: package\extensions\shuku\bin\shuku-kindle ($size bytes)" -ForegroundColor Green
} finally {
    Pop-Location
}
